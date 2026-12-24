package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/komari-monitor/komari-agent/dnsresolver"
	"github.com/komari-monitor/komari-agent/monitoring"
	v2 "github.com/komari-monitor/komari-agent/protocol/v2"
	"github.com/komari-monitor/komari-agent/terminal"
	"github.com/komari-monitor/komari-agent/utils"
	"github.com/komari-monitor/komari-agent/ws"
)

var (
	v2AckMu        sync.Mutex
	v2AckEventIDs  []string
	v2SeenEvents   = make(map[string]time.Time)
	terminalDialMu sync.Mutex
	terminalDials  = make(map[string]struct{})
)

const (
	v2SeenEventTTL   = 10 * time.Minute
	v2SeenEventLimit = 4096
)

// minPositiveInterval 将定时器间隔钳制为至少 1（单位由调用方决定：秒或分钟），
// 避免配置为 0 或负数时 time.NewTicker / time.NewTimer 对非正 Duration panic。
func minPositiveInterval(v int) int {
	if v <= 0 {
		return 1
	}
	return v
}

func EstablishWebSocketConnection(onRestartRequired func()) {
	var conn *ws.SafeConn
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()
	var err error
	interval := math.Max(1, flags.Interval)

	// Connection recovery must not wait for the (possibly much longer) report
	// interval. Poll the connection frequently and gate reports separately.
	dataTicker := time.NewTicker(time.Second)
	defer dataTicker.Stop()
	reportInterval := time.Duration(interval * float64(time.Second))
	nextReportAt := time.Now()

	heartbeatTicker := time.NewTicker(30 * time.Second)
	defer heartbeatTicker.Stop()

	var readDone <-chan struct{}

	for {
		select {
		case <-dataTicker.C:
			if conn == nil {
				log.Println("Attempting to connect to WebSocket...")
				retry := 0
				for retry <= flags.MaxRetries {
					if retry > 0 {
						log.Println("Retrying websocket connection, attempt:", retry)
					}
					websocketEndpoint := buildWebSocketEndpoint()
					conn, err = connectWebSocket(websocketEndpoint)
					if err == nil {
						log.Println("WebSocket connected using v2 protocol")
						done := make(chan struct{})
						readDone = done
						go handleWebSocketMessages(conn, done, onRestartRequired)
						break
					} else {
						log.Println("Failed to connect to WebSocket:", err)
					}
					retry++
					time.Sleep(time.Duration(flags.ReconnectInterval) * time.Second)
				}

				if retry > flags.MaxRetries {
					log.Println("Max retries reached.")
					conn, err = runPostFallback(buildWebSocketEndpoint(), interval, onRestartRequired)
					if err != nil {
						log.Println("POST fallback stopped:", err)
						return
					}
					log.Println("WebSocket recovered from POST fallback")
					done := make(chan struct{})
					readDone = done
					go handleWebSocketMessages(conn, done, onRestartRequired)
				}
			}
			if conn == nil || time.Now().Before(nextReportAt) {
				continue
			}
			nextReportAt = time.Now().Add(reportInterval)

			data := v2.BuildReportPayload(monitoring.GenerateReport())
			err = conn.WriteMessage(websocket.TextMessage, data)
			if err != nil {
				log.Println("Failed to send WebSocket message:", err)
				conn.Close()
				conn = nil // Mark connection as dead
				readDone = nil
				continue
			}
		case <-heartbeatTicker.C:
			if conn != nil {
				err := conn.WriteMessage(websocket.PingMessage, nil)
				if err != nil {
					log.Println("Failed to send heartbeat:", err)
					conn.Close()
					conn = nil // Mark connection as dead
					readDone = nil
				}
			}
		case <-readDone:
			log.Println("WebSocket disconnected")
			if conn != nil {
				conn.Close()
				conn = nil
			}
			readDone = nil
		}
	}
}

func buildWebSocketEndpoint() string {
	websocketEndpoint := strings.TrimSuffix(flags.Endpoint, "/") + "/api/clients/v2/rpc?token=" + flags.Token
	websocketEndpoint = "ws" + strings.TrimPrefix(websocketEndpoint, "http")
	if convertedEndpoint, err := utils.ConvertIDNToASCII(websocketEndpoint); err == nil {
		return convertedEndpoint
	} else {
		log.Printf("Warning: Failed to convert WebSocket IDN to ASCII: %v", err)
	}
	return websocketEndpoint
}

func runPostFallback(websocketEndpoint string, interval float64, onRestartRequired func()) (*ws.SafeConn, error) {
	log.Println("Entering v2 POST fallback mode")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runV2PullLoop(ctx, onRestartRequired)

	reportTicker := time.NewTicker(time.Duration(interval * float64(time.Second)))
	defer reportTicker.Stop()
	reconnectTicker := time.NewTicker(time.Duration(minPositiveInterval(flags.ReconnectInterval)) * time.Second)
	defer reconnectTicker.Stop()

	for {
		select {
		case <-reportTicker.C:
			reportID := fmt.Sprintf("report-%d", time.Now().UnixNano())
			ackIDs := snapshotV2AckEventIDs()
			resp, err := postV2Request(v2.BuildReportRequest(reportID, monitoring.GenerateReport(), ackIDs))
			if err != nil {
				log.Println("Failed to POST v2 report:", err)
				continue
			}
			clearV2AckEventIDs(ackIDs)
			processV2ResponseEvents(resp, onRestartRequired)
		case <-reconnectTicker.C:
			conn, err := connectWebSocket(websocketEndpoint)
			if err == nil {
				return conn, nil
			}
			log.Println("POST fallback WebSocket recovery failed:", err)
		}
	}
}

func runV2PullLoop(ctx context.Context, onRestartRequired func()) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		pullID := fmt.Sprintf("pull-%d", time.Now().UnixNano())
		ackIDs := snapshotV2AckEventIDs()
		payload := v2.NewRequest(pullID, v2.MethodAgentPull, map[string]interface{}{
			"capabilities":  []string{"exec", "ping", "message", "event", "terminal", "file", "startup_config", "switch_version"},
			"ack_event_ids": ackIDs,
		})
		resp, err := postV2RequestContext(ctx, payload)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Println("Failed to POST v2 pull:", err)
			timer := time.NewTimer(time.Duration(minPositiveInterval(flags.ReconnectInterval)) * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}
		clearV2AckEventIDs(ackIDs)
		processV2ResponseEvents(resp, onRestartRequired)
	}
}

func postV2Request(payload []byte) (*v2.Response, error) {
	return postV2RequestContext(context.Background(), payload)
}

func postV2RequestContext(ctx context.Context, payload []byte) (*v2.Response, error) {
	endpoint := strings.TrimSuffix(flags.Endpoint, "/") + "/api/clients/v2/rpc?token=" + flags.Token
	body := payload
	compressed := false
	if !flags.DisableCompression {
		if gz, err := gzipBytes(payload); err == nil {
			body = gz
			compressed = true
		}
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if compressed {
		req.Header.Set("Content-Encoding", "gzip")
	}
	client := dnsresolver.GetHTTPClientWithPreference(35*time.Second, flags.PreferIPVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	bytesBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &httpStatusError{StatusCode: resp.StatusCode, Status: resp.Status, Body: string(bytesBody)}
	}
	rpcResp, err := parseV2Response(bytesBody)
	if err != nil {
		return nil, err
	}
	return rpcResp, nil
}

func processV2ResponseEvents(resp *v2.Response, onRestartRequired func()) {
	if resp == nil || resp.Result == nil {
		return
	}
	var result v2.EventResult
	if err := v2.BindResult(resp.Result, &result); err != nil {
		log.Println("Failed to bind v2 event result:", err)
		return
	}
	for _, event := range result.Events {
		if processV2Event(nil, event.Method, event.Params, event.ID, onRestartRequired) {
			addV2AckEventID(event.ID)
		}
	}
}

func snapshotV2AckEventIDs() []string {
	v2AckMu.Lock()
	defer v2AckMu.Unlock()
	return append([]string{}, v2AckEventIDs...)
}

func clearV2AckEventIDs(sent []string) {
	if len(sent) == 0 {
		return
	}
	sentSet := make(map[string]struct{}, len(sent))
	for _, id := range sent {
		sentSet[id] = struct{}{}
	}
	v2AckMu.Lock()
	defer v2AckMu.Unlock()
	remaining := v2AckEventIDs[:0]
	for _, id := range v2AckEventIDs {
		if _, ok := sentSet[id]; !ok {
			remaining = append(remaining, id)
		}
	}
	v2AckEventIDs = remaining
}

func addV2AckEventID(id string) {
	if id == "" {
		return
	}
	v2AckMu.Lock()
	defer v2AckMu.Unlock()
	v2AckEventIDs = append(v2AckEventIDs, id)
}

func markV2EventSeen(id string) bool {
	if id == "" {
		return true
	}
	v2AckMu.Lock()
	defer v2AckMu.Unlock()
	now := time.Now()
	for eventID, seenAt := range v2SeenEvents {
		if now.Sub(seenAt) > v2SeenEventTTL {
			delete(v2SeenEvents, eventID)
		}
	}
	if _, ok := v2SeenEvents[id]; ok {
		return false
	}
	if len(v2SeenEvents) >= v2SeenEventLimit {
		var oldestID string
		var oldest time.Time
		for eventID, seenAt := range v2SeenEvents {
			if oldestID == "" || seenAt.Before(oldest) {
				oldestID, oldest = eventID, seenAt
			}
		}
		if oldestID != "" {
			delete(v2SeenEvents, oldestID)
		}
	}
	v2SeenEvents[id] = now
	return true
}

func connectWebSocket(websocketEndpoint string) (*ws.SafeConn, error) {
	dialer := newWSDialer()

	conn, resp, err := dialer.Dial(websocketEndpoint, nil)
	if err != nil {
		if resp != nil && resp.StatusCode != 101 {
			return nil, &httpStatusError{StatusCode: resp.StatusCode, Status: resp.Status}
		}
		return nil, err
	}

	return ws.NewSafeConn(conn), nil
}

func handleWebSocketMessages(conn *ws.SafeConn, done chan<- struct{}, onRestartRequired func()) {
	defer close(done)
	for {
		_, message_raw, err := conn.ReadMessage()
		if err != nil {
			log.Println("WebSocket read error:", err)
			return
		}
		var message v2.Request
		err = json.Unmarshal(message_raw, &message)
		if err != nil {
			log.Println("Bad ws message:", err)
			continue
		}
		if message.JSONRPC != v2.Version {
			log.Printf("Bad v2 ws message version %q", message.JSONRPC)
			continue
		}
		processV2Event(conn, message.Method, message.Params, "", onRestartRequired)
	}
}

func processV2Event(conn *ws.SafeConn, method string, params interface{}, eventID string, onRestartRequired func()) bool {
	if !markV2EventSeen(eventID) {
		return true
	}
	switch method {
	case v2.MethodAgentExec:
		var p struct {
			TaskID  string `json:"task_id"`
			Command string `json:"command"`
		}
		if err := v2.BindParams(params, &p); err == nil {
			go NewTask(p.TaskID, p.Command)
			return true
		} else {
			log.Printf("bad v2 exec params: %v", err)
		}
	case v2.MethodAgentPing:
		var p struct {
			TaskID uint   `json:"ping_task_id"`
			Type   string `json:"ping_type"`
			Target string `json:"ping_target"`
		}
		if err := v2.BindParams(params, &p); err == nil {
			go NewPingTask(conn, p.TaskID, p.Type, p.Target)
			return true
		} else {
			log.Printf("bad v2 ping params: %v", err)
		}
	case v2.MethodAgentTerminal:
		var p struct {
			RequestID        string `json:"request_id"`
			ShellIntegration *bool  `json:"shell_integration,omitempty"`
			RetentionSeconds int    `json:"retention_seconds,omitempty"`
			Cwd              string `json:"cwd,omitempty"`
		}
		if err := v2.BindParams(params, &p); err == nil {
			// 空 request_id 会绕过 terminalDials 去重且无法定位会话，拒绝以防 DoS。
			if strings.TrimSpace(p.RequestID) == "" {
				log.Print("bad v2 terminal params: empty request_id")
				return false
			}
			shellIntegration := true
			if p.ShellIntegration != nil {
				shellIntegration = *p.ShellIntegration
			}
			retention := parseTerminalRetentionSeconds(p.RetentionSeconds)
			go establishTerminalConnectionWithCwd(flags.Token, p.RequestID, flags.Endpoint, shellIntegration, retention, p.Cwd)
			return true
		} else {
			log.Printf("bad v2 terminal params: %v", err)
		}
	case v2.MethodAgentMessage, v2.MethodAgentEvent:
		log.Printf("received v2 %s: %+v", method, params)
		return true
	case v2.MethodAgentFile:
		var operation v2.FileOperation
		if err := v2.BindParams(params, &operation); err == nil {
			go handleFileOperation(operation)
			return true
		} else {
			log.Printf("bad v2 file params: %v", err)
		}
	case v2.MethodAgentStartupConfig:
		var p v2.StartupConfigParams
		if err := v2.BindParams(params, &p); err == nil && p.RequestID != "" {
			go handleStartupConfig(p)
			return true
		}
		log.Print("bad v2 startup configuration params")
	case v2.MethodAgentSwitchVersion:
		var p v2.SwitchVersionParams
		if err := v2.BindParams(params, &p); err != nil {
			log.Printf("bad v2 switch version params: %v", err)
		} else {
			go switchAgentVersion(p.Version, onRestartRequired)
			return true
		}
	default:
		log.Printf("unknown v2 event method %s", method)
	}
	return false
}

// connectWebSocket attempts to establish a WebSocket connection and upload basic info

const defaultTerminalRetryWindow = 30 * time.Minute

func parseTerminalRetentionSeconds(seconds int) time.Duration {
	if seconds <= 0 {
		return 0
	}
	d := time.Duration(seconds) * time.Second
	if d < 10*time.Second {
		return 10 * time.Second
	}
	if d > 24*time.Hour {
		return 24 * time.Hour
	}
	return d
}

// establishTerminalConnection 建立终端连接并使用terminal包处理终端操作
func establishTerminalConnection(token, id, endpoint string) {
	establishTerminalConnectionWithRetention(token, id, endpoint, true, 0)
}

func establishTerminalConnectionWithOptions(token, id, endpoint string, shellIntegration bool) {
	establishTerminalConnectionWithRetention(token, id, endpoint, shellIntegration, 0)
}

func establishTerminalConnectionWithRetention(token, id, endpoint string, shellIntegration bool, retention time.Duration) {
	establishTerminalConnectionWithCwd(token, id, endpoint, shellIntegration, retention, "")
}

func establishTerminalConnectionWithCwd(token, id, endpoint string, shellIntegration bool, retention time.Duration, cwd string) {
	// 空 request_id 无法定位会话且会绕过拨号去重，直接拒绝。
	if strings.TrimSpace(id) == "" {
		return
	}
	terminalDialMu.Lock()
	if _, active := terminalDials[id]; active {
		terminalDialMu.Unlock()
		return
	}
	terminalDials[id] = struct{}{}
	terminalDialMu.Unlock()
	defer func() {
		terminalDialMu.Lock()
		delete(terminalDials, id)
		terminalDialMu.Unlock()
	}()

	endpoint = strings.TrimSuffix(endpoint, "/") + "/api/clients/terminal?token=" + token + "&id=" + url.QueryEscape(id)
	endpoint = "ws" + strings.TrimPrefix(endpoint, "http")

	// 转换中文域名为 ASCII 兼容编码
	if convertedEndpoint, err := utils.ConvertIDNToASCII(endpoint); err == nil {
		endpoint = convertedEndpoint
	} else {
		log.Printf("Warning: Failed to convert Terminal WebSocket IDN to ASCII: %v", err)
	}

	// 会话保留期间持续重试，避免一次临时网络失败让终端请求永久丢失。
	retryWindow := defaultTerminalRetryWindow
	if retention > 0 {
		retryWindow = retention
	}
	deadline := time.Now().Add(retryWindow)
	established := false
	for time.Now().Before(deadline) {
		dialer := newWSDialer()
		conn, resp, err := dialer.Dial(endpoint, nil)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err != nil {
			if resp != nil && isTerminalPermanentReject(resp.StatusCode) {
				log.Printf("Terminal session %s rejected by server (%s), closing local session", id, resp.Status)
				terminal.CloseSession(id)
				return
			}
			if flags.DisableWebSsh {
				// 远程控制已禁用：首个拨号失败即退出，绝不进入 5 分钟重试风暴。
				return
			}
			if established && !terminal.HasSession(id) {
				return
			}
			log.Println("Failed to establish terminal connection, retrying in 15s:", err)
			wait := 15 * time.Second
			if remaining := time.Until(deadline); remaining < wait {
				wait = remaining
			}
			if wait > 0 {
				time.Sleep(wait)
			}
			continue
		}

		if flags.DisableWebSsh {
			// 远程控制已禁用：至多单次拨号交付 terminate 后立刻退出，
			// 绝不进入循环重试；非 101 状态由上层 err 分支处理。
			terminal.StartTerminal(conn, id)
			_ = conn.Close()
			return
		}

		var retry bool
		if established {
			retry = terminal.ReattachTerminal(conn, id)
		} else {
			established = true
			retry = terminal.StartTerminalWithOptions(conn, id, terminal.StartOptions{
				ShellIntegration: shellIntegration,
				Retention:        retention,
				Cwd:              cwd,
			})
		}
		_ = conn.Close()
		if !retry {
			break
		}
		// 严格对齐本地会话的保留截止时间：若会话处于浏览器挂起倒计时中，不因
		// 反复断连而无限延长重试窗口；正常活跃连接断线则获得完整 5 分钟窗口。
		if sessionDeadline, ok := terminal.SessionDeadline(id); ok {
			deadline = sessionDeadline
		} else if !terminal.HasSession(id) {
			shortDeadline := time.Now().Add(5 * time.Second)
			if shortDeadline.Before(deadline) {
				deadline = shortDeadline
			}
		} else {
			deadline = time.Now().Add(retryWindow)
		}
		// 会话已建连后因对端断线返回 retry，短暂间隔后即可重连，不必等满 15s。
		wait := 2 * time.Second
		if remaining := time.Until(deadline); remaining < wait {
			wait = remaining
		}
		if wait > 0 {
			time.Sleep(wait)
		}
	}
}

func isTerminalPermanentReject(statusCode int) bool {
	switch statusCode {
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden, http.StatusGone:
		return true
	default:
		return false
	}
}

// newWSDialer 构造统一的 WebSocket 拨号器（自定义解析、IPv4/IPv6 动态排序、可选 TLS 忽略）
func newWSDialer() *websocket.Dialer {
	d := &websocket.Dialer{
		HandshakeTimeout:  15 * time.Second,
		NetDialContext:    dnsresolver.GetDialContextWithPreference(15*time.Second, flags.PreferIPVersion),
		Proxy:             http.ProxyFromEnvironment,
		EnableCompression: !flags.DisableCompression,
	}
	if flags.IgnoreUnsafeCert {
		d.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return d
}
