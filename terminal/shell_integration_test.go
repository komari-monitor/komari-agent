package terminal

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type fakeMetaPTY struct {
	*fakePTY
	metaMu sync.Mutex
	meta   TerminalMeta
}

func newFakeMetaPTY(initial TerminalMeta) *fakeMetaPTY {
	return &fakeMetaPTY{
		fakePTY: newFakePTY(),
		meta:    initial,
	}
}

func (f *fakeMetaPTY) SetMeta(meta TerminalMeta) {
	f.metaMu.Lock()
	defer f.metaMu.Unlock()
	f.meta = meta
}

func (f *fakeMetaPTY) InspectMeta() TerminalMeta {
	f.metaMu.Lock()
	defer f.metaMu.Unlock()
	return f.meta
}

func setAgentTestMetaInterval(t *testing.T, interval time.Duration) {
	t.Helper()
	configMu.Lock()
	prev := terminalMetaInterval
	terminalMetaInterval = interval
	configMu.Unlock()
	t.Cleanup(func() {
		configMu.Lock()
		terminalMetaInterval = prev
		configMu.Unlock()
	})
}

func TestPrepareShellIntegrationModes(t *testing.T) {
	baseEnv := []string{"PATH=/usr/bin:/bin", "HOME=/root"}

	disabled := prepareShellIntegration("/bin/bash", baseEnv, false)
	if disabled.enabled || len(disabled.args) != 0 || disabled.cmdline != "/bin/bash" {
		t.Fatalf("expected disabled integration to run plain bash, got %+v", disabled)
	}

	bashLaunch := prepareShellIntegration("/bin/bash", baseEnv, true)
	if !bashLaunch.enabled || len(bashLaunch.args) != 2 || bashLaunch.args[0] != "--init-file" {
		t.Fatalf("expected bash --init-file injection, got %+v", bashLaunch)
	}
	if !strings.HasSuffix(bashLaunch.args[1], "shellIntegration-bash.sh") {
		t.Fatalf("unexpected bash script path %q", bashLaunch.args[1])
	}

	zshLaunch := prepareShellIntegration("/usr/bin/zsh", append(baseEnv, "ZDOTDIR=/custom/zsh"), true)
	if !zshLaunch.enabled {
		t.Fatalf("expected zsh integration enabled")
	}
	if orig, ok := lookupEnv(zshLaunch.env, "KOMARI_ORIG_ZDOTDIR"); !ok || orig != "/custom/zsh" {
		t.Fatalf("expected KOMARI_ORIG_ZDOTDIR=/custom/zsh, got %q (ok=%v)", orig, ok)
	}
	if zdotdir, ok := lookupEnv(zshLaunch.env, "ZDOTDIR"); !ok || zdotdir == "/custom/zsh" || zdotdir == "" {
		t.Fatalf("expected temporary ZDOTDIR override, got %q", zdotdir)
	}

	fishLaunch := prepareShellIntegration("/usr/bin/fish", baseEnv, true)
	if !fishLaunch.enabled {
		t.Fatalf("expected fish integration enabled")
	}
	xdg, ok := lookupEnv(fishLaunch.env, "XDG_DATA_DIRS")
	if !ok || !strings.Contains(xdg, "fish_xdg") {
		t.Fatalf("expected fish XDG_DATA_DIRS to include fish_xdg, got %q", xdg)
	}

	shLaunch := prepareShellIntegration("/bin/sh", baseEnv, true)
	if shLaunch.enabled || len(shLaunch.args) != 0 {
		t.Fatalf("expected POSIX /bin/sh to gracefully skip script injection, got %+v", shLaunch)
	}
}

func TestBashIntegrationScriptSyntaxAndEscaping(t *testing.T) {
	bashBin, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	launch := prepareShellIntegration(bashBin, []string{"PATH=/usr/bin:/bin", "HOME=/root"}, true)
	scriptPath := launch.args[1]

	syntaxCmd := exec.Command(bashBin, "-n", scriptPath)
	if out, err := syntaxCmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n failed for %s: %v\n%s", scriptPath, err, out)
	}

	// 验证 __komari_escape_value 对特殊字符（反斜杠、分号、换行、回车、&、UTF-8）与数组型 PROMPT_COMMAND 的兼容性
	evalScript := `
source "` + filepath.ToSlash(scriptPath) + `"
# 非交互模式下 script 提前 return，手动提取并测试函数体或强制设置交互测试不触发 exit
`
	_ = evalScript

	// 通过 grep 出函数定义并直接跑单元测试，确保 & / ; / \ / \n / UTF-8 不被吞字或错位
	data, err := embeddedShellScripts.ReadFile("scripts/shellIntegration-bash.sh")
	if err != nil {
		t.Fatalf("read embedded script: %v", err)
	}
	content := string(data)
	start := strings.Index(content, "__komari_escape_value()")
	end := strings.Index(content, "__komari_pc_begin()")
	if start < 0 || end <= start {
		t.Fatalf("cannot locate __komari_escape_value in script")
	}
	fnBody := content[start:end]
	testCmd := exec.Command(bashBin, "-c", fnBody+`
out=$(__komari_escape_value $'a\\b;c\nd\re&中文')
printf '%s' "$out"
`)
	outBytes, err := testCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash escape test failed: %v\n%s", err, outBytes)
	}
	want := `a\\b\x3bc\x0ad\x0de&中文`
	if string(outBytes) != want {
		t.Fatalf("escape mismatch:\nwant %q\n got %q", want, string(outBytes))
	}
}

func TestWatchMetaDedupSuspendAndReadyResync(t *testing.T) {
	resetAgentSessions(t)
	setAgentTestTiming(t, 2*time.Second, 500*time.Millisecond, 2*time.Second, time.Second)
	setAgentTestMetaInterval(t, 20*time.Millisecond)

	metaPTY := newFakeMetaPTY(TerminalMeta{
		PID:              1001,
		Shell:            "/bin/bash",
		Cmdline:          "/bin/bash --init-file /tmp/si.sh",
		FgPID:            1001,
		FgProcess:        "bash",
		Cwd:              "/root",
		ShellIntegration: true,
	})

	browserWS, agentWS := newAgentWSPair(t)
	session := &terminalSession{
		id:         "meta-session-1",
		term:       metaPTY,
		conn:       agentWS,
		metaStop:   make(chan struct{}),
		metaNotify: make(chan struct{}, 1),
	}
	sessionsMu.Lock()
	sessions[session.id] = session
	sessionsMu.Unlock()

	go session.watchMeta()
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		session.handleInput(agentWS)
	}()

	metaCh := make(chan TerminalMeta, 16)
	readErrCh := make(chan error, 1)
	go func() {
		for {
			msgType, data, err := browserWS.ReadMessage()
			if err != nil {
				readErrCh <- err
				return
			}
			if msgType != websocket.TextMessage {
				continue
			}
			var ctrl controlMessage
			if err := json.Unmarshal(data, &ctrl); err == nil && ctrl.Type == controlTypeMeta && ctrl.Meta != nil {
				metaCh <- *ctrl.Meta
			}
		}
	}()

	readMetaMsg := func() TerminalMeta {
		select {
		case m := <-metaCh:
			return m
		case err := <-readErrCh:
			t.Fatalf("browserWS read closed unexpectedly: %v", err)
			return TerminalMeta{}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for meta control frame")
			return TerminalMeta{}
		}
	}

	expectNoMeta := func(wait time.Duration, reason string) {
		select {
		case m := <-metaCh:
			t.Fatalf("%s, got unexpected meta: %+v", reason, m)
		case <-time.After(wait):
		}
	}

	// 1. 首次连接应立即收到初始 meta 快照
	first := readMetaMsg()
	if first.PID != 1001 || first.FgProcess != "bash" || first.Cwd != "/root" {
		t.Fatalf("unexpected initial meta: %+v", first)
	}

	// 2. 元信息未变化时经过多个周期也不应重复发送（去重）
	expectNoMeta(80*time.Millisecond, "expected no duplicate meta when unchanged")

	// 3. 元信息变化时应立即在下个周期触发增量更新
	metaPTY.SetMeta(TerminalMeta{
		PID:              1001,
		Shell:            "/bin/bash",
		Cmdline:          "/bin/bash --init-file /tmp/si.sh",
		FgPID:            1042,
		FgProcess:        "sleep",
		Cwd:              "/tmp",
		ShellIntegration: true,
	})
	updated := readMetaMsg()
	if updated.FgProcess != "sleep" || updated.FgPID != 1042 || updated.Cwd != "/tmp" {
		t.Fatalf("unexpected updated meta: %+v", updated)
	}

	// 4. 收到 abort 后挂起期间不应继续推送，即使进程变化
	if err := browserWS.WriteJSON(controlMessage{Type: controlTypeAbort}); err != nil {
		t.Fatalf("send abort: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	metaPTY.SetMeta(TerminalMeta{
		PID:              1001,
		Shell:            "/bin/bash",
		Cmdline:          "/bin/bash --init-file /tmp/si.sh",
		FgPID:            1088,
		FgProcess:        "vim",
		Cwd:              "/var/log",
		ShellIntegration: true,
	})
	expectNoMeta(80*time.Millisecond, "expected no meta while detached/aborted")

	// 5. 收到 ready 恢复后立即补发最新快照
	if err := browserWS.WriteJSON(controlMessage{Type: controlTypeReady}); err != nil {
		t.Fatalf("send ready: %v", err)
	}
	resynced := readMetaMsg()
	if resynced.FgProcess != "vim" || resynced.Cwd != "/var/log" {
		t.Fatalf("expected ready resync meta (vim @ /var/log), got %+v", resynced)
	}

	closeSession(session.id, session, false)
	select {
	case <-inputDone:
	case <-time.After(time.Second):
		t.Fatal("handleInput did not exit after closeSession")
	}
}
