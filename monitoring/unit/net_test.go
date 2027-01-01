package monitoring

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestConnectionsCount(t *testing.T) {
	tcpCount, udpCount, err := ConnectionsCount()
	if err != nil {
		t.Fatalf("ConnectionsCount failed: %v", err)
	}

	if tcpCount < 0 {
		t.Errorf("Expected non-negative TCP count, got %d", tcpCount)
	}

	if udpCount < 0 {
		t.Errorf("Expected non-negative UDP count, got %d", udpCount)
	}

	t.Logf("TCP connections: %d, UDP connections: %d", tcpCount, udpCount)
}

func TestConnectionsCountCombinesProcAndFallbackErrors(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("proc net fast path only runs on linux")
	}

	fallbackErr := errors.New("fallback unavailable")
	fallback := func() (int, int, error) {
		return 0, 0, fallbackErr
	}

	tcpCount, udpCount, err := connectionsCountWithProcFallback(t.TempDir(), fallback)
	if err == nil {
		t.Fatal("expected combined error, got nil")
	}
	if tcpCount != 0 || udpCount != 0 {
		t.Fatalf("expected zero counts on failure, got tcp=%d udp=%d", tcpCount, udpCount)
	}
	if !errors.Is(err, fallbackErr) {
		t.Fatalf("expected combined error to wrap fallback error, got %v", err)
	}

	errText := err.Error()
	for _, want := range []string{"proc net fast path failed", "no proc net files found", "gopsutil fallback failed"} {
		if !strings.Contains(errText, want) {
			t.Fatalf("expected error %q to contain %q", errText, want)
		}
	}
}

func TestParseNics(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected map[string]struct{}
	}{
		{
			name:     "empty string",
			input:    "",
			expected: nil,
		},
		{
			name:  "single nic",
			input: "eth0",
			expected: map[string]struct{}{
				"eth0": {},
			},
		},
		{
			name:  "multiple nics",
			input: "eth0,wlan0,enp0s3",
			expected: map[string]struct{}{
				"eth0":   {},
				"wlan0":  {},
				"enp0s3": {},
			},
		},
		{
			name:  "nics with spaces",
			input: " eth0 , wlan0 , enp0s3 ",
			expected: map[string]struct{}{
				"eth0":   {},
				"wlan0":  {},
				"enp0s3": {},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseNics(tt.input)

			if tt.expected == nil && result != nil {
				t.Errorf("Expected nil, got %v", result)
				return
			}

			if tt.expected != nil && result == nil {
				t.Errorf("Expected %v, got nil", tt.expected)
				return
			}

			if len(result) != len(tt.expected) {
				t.Errorf("Expected %d items, got %d", len(tt.expected), len(result))
				return
			}

			for key := range tt.expected {
				if _, exists := result[key]; !exists {
					t.Errorf("Expected key %s not found in result", key)
				}
			}
		})
	}
}

func TestShouldInclude(t *testing.T) {
	tests := []struct {
		name        string
		nicName     string
		includeNics map[string]struct{}
		excludeNics map[string]struct{}
		expected    bool
	}{
		{
			name:        "loopback interface should be excluded",
			nicName:     "lo",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "docker interface should be excluded",
			nicName:     "docker0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "normal interface with no filters",
			nicName:     "eth0",
			includeNics: nil,
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "interface in include list",
			nicName: "eth0",
			includeNics: map[string]struct{}{
				"eth0": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "interface not in include list",
			nicName: "wlan0",
			includeNics: map[string]struct{}{
				"eth0": {},
			},
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "interface in exclude list",
			nicName:     "eth0",
			includeNics: nil,
			excludeNics: map[string]struct{}{
				"eth0": {},
			},
			expected: false,
		},
		{
			name:        "interface not in exclude list",
			nicName:     "wlan0",
			includeNics: nil,
			excludeNics: map[string]struct{}{
				"eth0": {},
			},
			expected: true,
		},
		{
			name:    "loopback in include list should still be excluded",
			nicName: "lo",
			includeNics: map[string]struct{}{
				"lo": {},
			},
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "interface with wildcard pattern in exclude list",
			nicName:     "tun0",
			includeNics: nil,
			excludeNics: map[string]struct{}{
				"tun*": {},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := shouldInclude(tt.nicName, tt.includeNics, tt.excludeNics)
			if result != tt.expected {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func TestNetworkSpeedFallback(t *testing.T) {
	// 测试回退方法
	includeNics := map[string]struct{}{}
	excludeNics := map[string]struct{}{}

	totalUp, totalDown, upSpeed, downSpeed, err := getNetworkSpeedFallback(includeNics, excludeNics)
	if err != nil {
		t.Fatalf("getNetworkSpeedFallback failed: %v", err)
	}

	t.Logf("TotalUp: %d, TotalDown: %d, UpSpeed: %d/s, DownSpeed: %d/s",
		totalUp, totalDown, upSpeed, downSpeed)
}

func TestNetworkSpeedWithoutMonthRotate(t *testing.T) {

	flags.MonthRotate = 1

	// 设置测试值
	flags.IncludeNics = ""
	flags.ExcludeNics = ""

	totalUp, totalDown, upSpeed, downSpeed, err := NetworkSpeed()
	if err != nil {
		t.Fatalf("NetworkSpeed failed: %v", err)
	}

	t.Logf("Without MonthRotate - TotalUp: %d, TotalDown: %d, UpSpeed: %d/s, DownSpeed: %d/s",
		totalUp, totalDown, upSpeed, downSpeed)
}

func TestNetworkSpeedWithMonthRotate(t *testing.T) {
	// 保存原始值
	originalMonthRotate := flags.MonthRotate
	originalIncludeNics := flags.IncludeNics
	originalExcludeNics := flags.ExcludeNics

	// 恢复原始值
	defer func() {
		flags.MonthRotate = originalMonthRotate
		flags.IncludeNics = originalIncludeNics
		flags.ExcludeNics = originalExcludeNics
	}()

	// 设置测试值 - 启用月重置
	flags.MonthRotate = 1
	flags.IncludeNics = ""
	flags.ExcludeNics = ""

	totalUp, totalDown, upSpeed, downSpeed, err := NetworkSpeed()

	// 如果vnstat不可用，可能会回退到原来的方法，这是正常的
	if err != nil {
		t.Fatalf("NetworkSpeed failed: %v", err)
	}

	t.Logf("With MonthRotate - TotalUp: %d, TotalDown: %d, UpSpeed: %d/s, DownSpeed: %d/s",
		totalUp, totalDown, upSpeed, downSpeed)
}

func TestNetworkSpeedWithNicFilters(t *testing.T) {
	// 保存原始值
	originalMonthRotate := flags.MonthRotate
	originalIncludeNics := flags.IncludeNics
	originalExcludeNics := flags.ExcludeNics

	// 恢复原始值
	defer func() {
		flags.MonthRotate = originalMonthRotate
		flags.IncludeNics = originalIncludeNics
		flags.ExcludeNics = originalExcludeNics
	}()

	// 测试排除回环接口
	flags.MonthRotate = 0
	flags.IncludeNics = ""
	flags.ExcludeNics = "lo,docker0"

	totalUp, totalDown, upSpeed, downSpeed, err := NetworkSpeed()
	if err != nil {
		t.Fatalf("NetworkSpeed with excludeNics failed: %v", err)
	}

	t.Logf("With excludeNics - TotalUp: %d, TotalDown: %d, UpSpeed: %d/s, DownSpeed: %d/s",
		totalUp, totalDown, upSpeed, downSpeed)
}

func TestNetworkSpeedStateTransientZeroAndRebound(t *testing.T) {
	var state networkSpeedState
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

	const (
		hiUp   = 12_770_000_000
		hiDown = 228_470_000_000
	)

	// Baseline sample
	up, down := state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: hiUp, down: hiDown},
	}, base)
	if up != 0 || down != 0 {
		t.Fatalf("first sample should return 0,0, got up=%d down=%d", up, down)
	}

	// Normal 2s delta
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: hiUp + 2000, down: hiDown + 10000},
	}, base.Add(2*time.Second))
	if up != 1000 || down != 5000 {
		t.Fatalf("expected normal rate 1000/5000, got up=%d down=%d", up, down)
	}

	// Transient drop to 0 during Windows sleep/wake driver reload (stays 0 for 2 ticks)
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: 0, down: 0},
	}, base.Add(4*time.Second))
	if up != 0 || down != 0 {
		t.Fatalf("zero drop should return 0,0, got up=%d down=%d", up, down)
	}
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: 0, down: 0},
	}, base.Add(6*time.Second))
	if up != 0 || down != 0 {
		t.Fatalf("continued zero should return 0,0, got up=%d down=%d", up, down)
	}

	// Rebound back to kernel counter (~4.7s later): must NOT report 48 GB/s spike
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: hiUp + 5000, down: hiDown + 20000},
	}, base.Add(10*time.Second))
	if up != 0 || down != 0 {
		t.Fatalf("rebound after zero drop must be suppressed, got up=%d down=%d", up, down)
	}

	// Subsequent normal sample should resume cleanly
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: hiUp + 9000, down: hiDown + 40000},
	}, base.Add(12*time.Second))
	if up != 2000 || down != 10000 {
		t.Fatalf("expected resumed rate 2000/10000, got up=%d down=%d", up, down)
	}
}

func TestNetworkSpeedStateNicDisappearAndReappear(t *testing.T) {
	var state networkSpeedState
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	const hiDown = 228_470_000_000

	// Initial sample with WLAN and eth0
	state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: 1000, down: hiDown},
		"eth0": {up: 500, down: 500},
	}, base)

	// WLAN disappears while eth0 keeps running
	up, down := state.updateLocked(map[string]nicByteCounters{
		"eth0": {up: 700, down: 1500},
	}, base.Add(2*time.Second))
	if up != 100 || down != 500 {
		t.Fatalf("eth0 rate should remain unaffected when WLAN disappears, got up=%d down=%d", up, down)
	}

	// WLAN reappears at 0 while driver initializes
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: 0, down: 0},
		"eth0": {up: 900, down: 2500},
	}, base.Add(4*time.Second))
	if up != 100 || down != 500 {
		t.Fatalf("WLAN reappearing at 0 should not disturb eth0 rate, got up=%d down=%d", up, down)
	}

	// WLAN rebounds to 228 GB: must still be suppressed because high-water mark was retained
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: 1200, down: hiDown + 5000},
		"eth0": {up: 1100, down: 3500},
	}, base.Add(6*time.Second))
	if up != 100 || down != 500 {
		t.Fatalf("WLAN rebound after disappear+zero must be suppressed, got up=%d down=%d", up, down)
	}

	// Brand-new NIC with huge pre-existing counter must not cause spike
	up, down = state.updateLocked(map[string]nicByteCounters{
		"WLAN": {up: 1200, down: hiDown + 5000},
		"eth0": {up: 1300, down: 4500},
		"wg0":  {up: 50_000_000, down: 500_000_000},
	}, base.Add(8*time.Second))
	if up != 100 || down != 500 {
		t.Fatalf("new NIC baseline must not cause spike, got up=%d down=%d", up, down)
	}
}

func TestNetworkSpeedStateGenuineResetExpiresRebound(t *testing.T) {
	var state networkSpeedState
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

	state.updateLocked(map[string]nicByteCounters{
		"eth0": {up: 100_000, down: 100_000},
	}, base)

	// Genuine counter reset to 0
	up, down := state.updateLocked(map[string]nicByteCounters{
		"eth0": {up: 0, down: 0},
	}, base.Add(2*time.Second))
	if up != 0 || down != 0 {
		t.Fatalf("reset tick should return 0,0, got up=%d down=%d", up, down)
	}

	// 30 active increasing samples should expire rebound protection
	tCur := base.Add(2 * time.Second)
	var cur uint64
	for i := 0; i < counterReboundActiveSamples; i++ {
		cur += 2000
		tCur = tCur.Add(2 * time.Second)
		up, down = state.updateLocked(map[string]nicByteCounters{
			"eth0": {up: cur, down: cur},
		}, tCur)
		if up != 1000 || down != 1000 {
			t.Fatalf("step %d: expected 1000/1000, got up=%d down=%d", i, up, down)
		}
	}

	// Once naturally crossing 100_000 later, traffic should still be counted normally
	cur = 98_000
	tCur = tCur.Add(2 * time.Second)
	state.updateLocked(map[string]nicByteCounters{
		"eth0": {up: cur, down: cur},
	}, tCur)
	tCur = tCur.Add(2 * time.Second)
	up, down = state.updateLocked(map[string]nicByteCounters{
		"eth0": {up: 102_000, down: 102_000},
	}, tCur)
	if up != 2000 || down != 2000 {
		t.Fatalf("after rebound expiry crossing old high-water should count normally, got up=%d down=%d", up, down)
	}
}

func TestIsSleepWakeJump(t *testing.T) {
	now := time.Now()
	if isSleepWakeJump(now, now.Add(3*time.Second)) {
		t.Fatal("normal monotonic step must not be classified as sleep/wake")
	}

	// Simulate wall clock advancing 1 hour while monotonic clock only advances 2 seconds:
	// Strip monotonic from prev? No, both must carry monotonic readings for skew.
	// Instead verify helper directly via wall > mono + maxSleepClockSkew is false when
	// timestamps lack monotonic readings (synthetic time.Date).
	d := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	if isSleepWakeJump(d, d.Add(time.Hour)) {
		t.Fatal("timestamps without monotonic clock have zero skew and must not trigger sleep detection")
	}
}

func TestNetworkSpeedStateSleepWakePreservesRebound(t *testing.T) {
	var state networkSpeedState
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	const hiDown = 228_470_000_000

	// Pre-sleep baseline
	state.updateLockedWithSleep(map[string]nicByteCounters{
		"WLAN": {up: 10_000, down: hiDown},
	}, base, false)

	// Wake tick: sleepWake=true AND NIC transiently reports 0
	up, down := state.updateLockedWithSleep(map[string]nicByteCounters{
		"WLAN": {up: 0, down: 0},
	}, base.Add(3*time.Second), true)
	if up != 0 || down != 0 {
		t.Fatalf("sleep/wake tick must return 0,0, got up=%d down=%d", up, down)
	}

	// Next tick (~4.7s later): NIC restores 228 GB counter -> must still be suppressed
	up, down = state.updateLockedWithSleep(map[string]nicByteCounters{
		"WLAN": {up: 12_000, down: hiDown + 5000},
	}, base.Add(8*time.Second), false)
	if up != 0 || down != 0 {
		t.Fatalf("rebound immediately after sleep/wake zero must be suppressed, got up=%d down=%d", up, down)
	}

	// Also verify sleepWake=true with normal counter growth returns 0,0
	up, down = state.updateLockedWithSleep(map[string]nicByteCounters{
		"WLAN": {up: 12_000 + 5_000_000, down: hiDown + 5000 + 50_000_000},
	}, base.Add(11*time.Second), true)
	if up != 0 || down != 0 {
		t.Fatalf("sleep/wake tick with accumulated delta must return 0,0, got up=%d down=%d", up, down)
	}
}

func TestCountProcNetFileEdgeCases(t *testing.T) {
	dir := t.TempDir()

	// 1. Header-only file
	headerOnly := filepath.Join(dir, "header_only")
	if err := os.WriteFile(headerOnly, []byte("sl local_address\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := countProcNetFile(headerOnly); err != nil || n != 0 {
		t.Fatalf("headerOnly = (%d, %v), want (0, nil)", n, err)
	}

	// 2. Lines with blank lines, whitespace-only lines, and no trailing newline
	mixed := filepath.Join(dir, "mixed")
	if err := os.WriteFile(mixed, []byte("header\n   \n 0: aa\n\t\r\n 1: bb\n 2: cc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := countProcNetFile(mixed); err != nil || n != 3 {
		t.Fatalf("mixed = (%d, %v), want (3, nil)", n, err)
	}

	// 3. Multi-chunk file (> 16 KiB across 8 KiB read buffers)
	large := filepath.Join(dir, "large")
	var sb strings.Builder
	sb.WriteString("  sl  local_address rem_address   st tx_queue rx_queue\n")
	const totalRows = 350
	for i := 0; i < totalRows; i++ {
		fmt.Fprintf(&sb, "%4d: 0100007F:64AE 00000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 %d\n", i, i)
	}
	if sb.Len() <= 16*1024 {
		t.Fatalf("expected >16KB test file, got %d", sb.Len())
	}
	if err := os.WriteFile(large, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := countProcNetFile(large); err != nil || n != totalRows {
		t.Fatalf("large = (%d, %v), want (%d, nil)", n, err, totalRows)
	}
}

func TestTrafficWindowStart(t *testing.T) {
	now := time.Date(2026, time.March, 17, 12, 34, 56, 0, time.UTC)
	for _, days := range []int{1, 30, 31} {
		start := trafficWindowStart(now, 0, days)
		want := uint64(now.Unix()) - uint64(days)*86400 + 1
		if start != want {
			t.Errorf("%d days: got first included second %d, want %d", days, start, want)
		}
		if next := trafficWindowStart(now.Add(time.Second), 0, days); next != start+1 {
			t.Errorf("%d days: window failed to advance by one second", days)
		}
	}

	reset := time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC)
	if got := trafficWindowStart(now, 5, 0); got != uint64(reset.Unix()) {
		t.Errorf("monthly reset: got %d, want %d", got, reset.Unix())
	}
}
