package monitoring

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/komari-monitor/komari-agent/monitoring/netstatic"
	"github.com/komari-monitor/komari-agent/utils"
	"github.com/shirou/gopsutil/v4/net"
)

func ConnectionsCount() (tcpCount, udpCount int, err error) {
	if runtime.GOOS == "linux" {
		return connectionsCountWithProcFallback(procRoot(), gopsutilConnectionsCount)
	}

	return gopsutilConnectionsCount()
}

func connectionsCountWithProcFallback(root string, fallback func() (int, int, error)) (tcpCount, udpCount int, err error) {
	var procErr error
	tcpCount, udpCount, procErr = procNetConnectionsCount(root)
	if procErr == nil {
		return tcpCount, udpCount, nil
	}

	tcpCount, udpCount, err = fallback()
	if err != nil && procErr != nil {
		return 0, 0, fmt.Errorf("proc net fast path failed: %w; gopsutil fallback failed: %w", procErr, err)
	}
	return tcpCount, udpCount, err
}

func gopsutilConnectionsCount() (tcpCount, udpCount int, err error) {
	tcps, err := net.Connections("tcp")
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get TCP connections: %w", err)
	}
	udps, err := net.Connections("udp")
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get UDP connections: %w", err)
	}

	return len(tcps), len(udps), nil
}

func procRoot() string {
	if flags.HostProc != "" {
		return flags.HostProc
	}
	return "/proc"
}

func procNetConnectionsCount(root string) (tcpCount, udpCount int, err error) {
	tcpCount, err = countProcNetFiles(root, "tcp", "tcp6")
	if err != nil {
		return 0, 0, err
	}
	udpCount, err = countProcNetFiles(root, "udp", "udp6")
	if err != nil {
		return 0, 0, err
	}
	return tcpCount, udpCount, nil
}

func countProcNetFiles(root string, names ...string) (int, error) {
	total := 0
	readAny := false
	for _, name := range names {
		count, err := countProcNetFile(filepath.Join(root, "net", name))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return 0, err
		}
		total += count
		readAny = true
	}
	if !readAny {
		return 0, fmt.Errorf("no proc net files found under %s", filepath.Join(root, "net"))
	}
	return total, nil
}

var procNetBufPool = sync.Pool{
	New: func() any {
		buf := make([]byte, 8192)
		return &buf
	},
}

func countProcNetFile(path string) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	bufPtr := procNetBufPool.Get().(*[]byte)
	buf := *bufPtr
	defer procNetBufPool.Put(bufPtr)

	count := 0
	inHeader := true
	hasNonSpace := false
	for {
		n, readErr := file.Read(buf)
		for _, c := range buf[:n] {
			if c == '\n' {
				if inHeader {
					inHeader = false
				} else if hasNonSpace {
					count++
				}
				hasNonSpace = false
			} else if c != ' ' && c != '\t' && c != '\r' && c != '\v' && c != '\f' {
				hasNonSpace = true
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				if !inHeader && hasNonSpace {
					count++
				}
				return count, nil
			}
			return 0, readErr
		}
	}
}

var (
	// 预定义常见的回环和虚拟接口名称
	loopbackNames = map[string]struct{}{
		"br":      {},
		"cni":     {},
		"docker":  {},
		"podman":  {},
		"flannel": {},
		"lo":      {},
		"veth":    {}, // Docker
		"virbr":   {}, // KVM
		"vmbr":    {}, // Proxmox
		"tap":     {},
		"fwbr":    {},
		"fwpr":    {},
	}
)

// VnstatInterface represents a network interface in vnstat output
type VnstatInterface struct {
	Name    string        `json:"name"`
	Alias   string        `json:"alias"`
	Created VnstatDate    `json:"created"`
	Updated VnstatUpdated `json:"updated"`
	Traffic VnstatTraffic `json:"traffic"`
}

// VnstatDate represents date information
type VnstatDate struct {
	Date      VnstatDateInfo `json:"date"`
	Timestamp int64          `json:"timestamp"`
}

// VnstatUpdated represents updated information
type VnstatUpdated struct {
	Date      VnstatDateInfo `json:"date"`
	Time      VnstatTimeInfo `json:"time"`
	Timestamp int64          `json:"timestamp"`
}

// VnstatDateInfo represents date components
type VnstatDateInfo struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// VnstatTimeInfo represents time components
type VnstatTimeInfo struct {
	Hour   int `json:"hour"`
	Minute int `json:"minute"`
}

// VnstatTraffic represents traffic data from vnstat
type VnstatTraffic struct {
	Total      VnstatTotal        `json:"total"`
	FiveMinute []VnstatTimeEntry  `json:"fiveminute"`
	Hour       []VnstatTimeEntry  `json:"hour"`
	Day        []VnstatTimeEntry  `json:"day"`
	Month      []VnstatMonthEntry `json:"month"`
	Year       []VnstatYearEntry  `json:"year"`
	Top        []VnstatTimeEntry  `json:"top"`
}

// VnstatTotal represents total traffic data
type VnstatTotal struct {
	Rx uint64 `json:"rx"`
	Tx uint64 `json:"tx"`
}

// VnstatTimeEntry represents a time-based traffic entry
type VnstatTimeEntry struct {
	ID        int            `json:"id"`
	Date      VnstatDateInfo `json:"date"`
	Time      VnstatTimeInfo `json:"time,omitempty"`
	Timestamp int64          `json:"timestamp"`
	Rx        uint64         `json:"rx"`
	Tx        uint64         `json:"tx"`
}

// VnstatMonthEntry represents a monthly traffic entry
type VnstatMonthEntry struct {
	ID        int            `json:"id"`
	Date      VnstatDateInfo `json:"date"`
	Timestamp int64          `json:"timestamp"`
	Rx        uint64         `json:"rx"`
	Tx        uint64         `json:"tx"`
}

// VnstatYearEntry represents a yearly traffic entry
type VnstatYearEntry struct {
	ID        int            `json:"id"`
	Date      VnstatDateInfo `json:"date"`
	Timestamp int64          `json:"timestamp"`
	Rx        uint64         `json:"rx"`
	Tx        uint64         `json:"tx"`
}

// VnstatOutput represents the complete vnstat JSON output
type VnstatOutput struct {
	VnstatVersion string            `json:"vnstatversion"`
	JsonVersion   string            `json:"jsonversion"`
	Interfaces    []VnstatInterface `json:"interfaces"`
}

func NetworkSpeed() (totalUp, totalDown, upSpeed, downSpeed uint64, err error) {
	includeNics := parseNics(flags.IncludeNics)
	excludeNics := parseNics(flags.ExcludeNics)

	if flags.MonthRotate != 0 || flags.RollingDays != 0 {
		netstatic.StartOrContinue() // 确保netstatic在运行
		now := time.Now()
		start := trafficWindowStart(now, flags.MonthRotate, flags.RollingDays)
		nicStatics, err := netstatic.GetTotalTrafficBetween(start, uint64(now.Unix()))
		if err != nil {
			// 如果netstatic失败，回退到原来的方法，并返回额外的错误信息
			fallbackUp, fallbackDown, fallbackUpSpeed, fallbackDownSpeed, fallbackErr := getNetworkSpeedFallback(includeNics, excludeNics)
			if fallbackErr != nil {
				return fallbackUp, fallbackDown, fallbackUpSpeed, fallbackDownSpeed, fmt.Errorf("failed to call GetTotalTrafficBetween: %v; fallback error: %w", err, fallbackErr)
			}
			return fallbackUp, fallbackDown, fallbackUpSpeed, fallbackDownSpeed, fmt.Errorf("failed to call GetTotalTrafficBetween: %w", err)
		}

		for interfaceName, stats := range nicStatics {
			if shouldInclude(interfaceName, includeNics, excludeNics) {
				totalUp += stats.Tx
				totalDown += stats.Rx
			}
		}

		// 对于实时速度，仍然使用网卡累计计数器差值
		_, _, upSpeed, downSpeed, err = getNetworkSpeedFallback(includeNics, excludeNics)
		if err != nil {
			return totalUp, totalDown, 0, 0, err
		}

		return totalUp, totalDown, upSpeed, downSpeed, nil
	}

	return getNetworkSpeedFallback(includeNics, excludeNics)
}

func trafficWindowStart(now time.Time, monthRotate, rollingDays int) uint64 {
	if rollingDays > 0 {
		// GetTotalTrafficBetween includes both endpoints. Expire samples
		// exactly N days old, even across daylight saving transitions.
		return uint64(now.Add(-time.Duration(rollingDays)*24*time.Hour).Unix() + 1)
	}
	return uint64(utils.GetLastResetDate(monthRotate, now).Unix())
}

func getNetworkSpeedFallback(includeNics, excludeNics map[string]struct{}) (totalUp, totalDown, upSpeed, downSpeed uint64, err error) {
	counters, totalUp, totalDown, err := collectNetworkCounters(includeNics, excludeNics)
	if err != nil {
		return 0, 0, 0, 0, err
	}

	upSpeed, downSpeed = updateNetworkSpeedSample(counters, time.Now())
	return totalUp, totalDown, upSpeed, downSpeed, nil
}

type nicByteCounters struct {
	up   uint64
	down uint64
}

func collectNetworkCounters(includeNics, excludeNics map[string]struct{}) (counters map[string]nicByteCounters, totalUp, totalDown uint64, err error) {
	ioCounters, err := net.IOCounters(true)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("failed to get network IO counters: %w", err)
	}

	if len(ioCounters) == 0 {
		return nil, 0, 0, fmt.Errorf("no network interfaces found")
	}

	counters = make(map[string]nicByteCounters, len(ioCounters))
	for _, interfaceStats := range ioCounters {
		if shouldInclude(interfaceStats.Name, includeNics, excludeNics) {
			entry := counters[interfaceStats.Name]
			entry.up += interfaceStats.BytesSent
			entry.down += interfaceStats.BytesRecv
			counters[interfaceStats.Name] = entry

			totalUp += interfaceStats.BytesSent
			totalDown += interfaceStats.BytesRecv
		}
	}

	return counters, totalUp, totalDown, nil
}

const (
	// maxSleepClockSkew detects system suspend/hibernate where monotonic time
	// pauses while wall-clock time advances significantly further.
	maxSleepClockSkew = 15 * time.Second
	// counterReboundActiveSamples is the number of active increasing samples
	// required before a counter drop is treated as a permanent reset instead of
	// a transient zero/dip that may rebound to its pre-drop high-water mark.
	counterReboundActiveSamples = 30
	// staleNicCounterRetention bounds memory for disappeared ephemeral NICs.
	staleNicCounterRetention = 24 * time.Hour
)

type counterTrackState struct {
	value          uint64
	rebound        uint64
	reboundSamples int
}

func (s *counterTrackState) advance(current uint64) uint64 {
	if current < s.value {
		if s.value > s.rebound {
			s.rebound = s.value
		}
		s.reboundSamples = 0
		s.value = current
		return 0
	}

	if s.rebound > 0 {
		if current >= s.rebound {
			s.rebound = 0
			s.reboundSamples = 0
			s.value = current
			return 0
		}
		delta := current - s.value
		s.value = current
		if delta > 0 {
			s.reboundSamples++
			if s.reboundSamples >= counterReboundActiveSamples {
				s.rebound = 0
				s.reboundSamples = 0
			}
		}
		return delta
	}

	delta := current - s.value
	s.value = current
	return delta
}

type nicSpeedTrackState struct {
	up       counterTrackState
	down     counterTrackState
	present  bool
	lastSeen time.Time
}

type networkSpeedState struct {
	sync.Mutex
	counters  map[string]*nicSpeedTrackState
	sampledAt time.Time
}

var networkSpeedSample networkSpeedState

func isSleepWakeJump(prev, now time.Time) bool {
	monoElapsed := now.Sub(prev)
	wallElapsed := now.Round(0).Sub(prev.Round(0))
	return wallElapsed-monoElapsed > maxSleepClockSkew
}

func updateNetworkSpeedSample(counters map[string]nicByteCounters, now time.Time) (upSpeed, downSpeed uint64) {
	networkSpeedSample.Lock()
	defer networkSpeedSample.Unlock()
	return networkSpeedSample.updateLocked(counters, now)
}

func (s *networkSpeedState) updateLocked(counters map[string]nicByteCounters, now time.Time) (upSpeed, downSpeed uint64) {
	return s.updateLockedWithSleep(counters, now, !s.sampledAt.IsZero() && isSleepWakeJump(s.sampledAt, now))
}

func (s *networkSpeedState) updateLockedWithSleep(counters map[string]nicByteCounters, now time.Time, sleepWake bool) (upSpeed, downSpeed uint64) {
	if s.counters == nil {
		s.counters = make(map[string]*nicSpeedTrackState, len(counters))
	}

	if s.sampledAt.IsZero() {
		for name, cur := range counters {
			s.counters[name] = &nicSpeedTrackState{
				up:       counterTrackState{value: cur.up},
				down:     counterTrackState{value: cur.down},
				present:  true,
				lastSeen: now,
			}
		}
		s.sampledAt = now
		return 0, 0
	}

	elapsed := now.Sub(s.sampledAt).Seconds()
	if elapsed <= 0 {
		return 0, 0
	}

	var upDelta, downDelta uint64
	for name, cur := range counters {
		state, exists := s.counters[name]
		if !exists {
			s.counters[name] = &nicSpeedTrackState{
				up:       counterTrackState{value: cur.up},
				down:     counterTrackState{value: cur.down},
				present:  true,
				lastSeen: now,
			}
			continue
		}

		wasPresent := state.present
		du := state.up.advance(cur.up)
		dd := state.down.advance(cur.down)
		state.present = true
		state.lastSeen = now

		if wasPresent && !sleepWake {
			upDelta += du
			downDelta += dd
		}
	}

	for name, state := range s.counters {
		if _, ok := counters[name]; !ok {
			state.present = false
			if !sleepWake && now.Sub(state.lastSeen) > staleNicCounterRetention {
				delete(s.counters, name)
			}
		}
	}

	s.sampledAt = now
	if sleepWake {
		return 0, 0
	}

	return uint64(float64(upDelta) / elapsed), uint64(float64(downDelta) / elapsed)
}

func parseNics(nics string) map[string]struct{} {
	if nics == "" {
		return nil
	}
	nicSet := make(map[string]struct{})
	for _, nic := range strings.Split(nics, ",") {
		nicSet[strings.TrimSpace(nic)] = struct{}{}
	}
	return nicSet
}

func shouldInclude(nicName string, includeNics, excludeNics map[string]struct{}) bool {
	// 默认排除回环接口
	for loopbackName := range loopbackNames {
		if strings.HasPrefix(nicName, loopbackName) {
			return false
		}
	}

	// 如果定义了白名单，则只包括白名单中的接口
	for pattern := range includeNics {
		if matched, _ := filepath.Match(pattern, nicName); matched {
			return true
		}
	}

	// 如果定义了黑名单，则排除黑名单中的接口
	for pattern := range excludeNics {
		if matched, _ := filepath.Match(pattern, nicName); matched {
			return false
		}
	}

	return len(includeNics) == 0 // 如果没有定义白名单，则默认包含所有非回环接口
}

func InterfaceList() ([]string, error) {
	includeNics := parseNics(flags.IncludeNics)
	excludeNics := parseNics(flags.ExcludeNics)
	interfaces := []string{}

	ioCounters, err := net.IOCounters(true)
	if err != nil {
		return nil, err
	}
	for _, interfaceStats := range ioCounters {
		if shouldInclude(interfaceStats.Name, includeNics, excludeNics) {
			interfaces = append(interfaces, interfaceStats.Name)
		}
	}
	return interfaces, nil
}
