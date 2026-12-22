package monitoring

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
		{
			name:        "tailscale tunnel excluded by default",
			nicName:     "tailscale0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "wireguard tunnel excluded by default",
			nicName:     "wg0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "tun interface excluded by default",
			nicName:     "tun0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "utun interface excluded by default",
			nicName:     "utun0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "mqvpn tunnel excluded by default",
			nicName:     "mqvpn0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "xray tun excluded by default",
			nicName:     "xray_tun",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "zerotier interface excluded by default",
			nicName:     "zt0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:    "explicit includeNics overrides default tunnel exclusion",
			nicName: "wg0",
			includeNics: map[string]struct{}{
				"wg*": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "explicit includeNics allows tun0",
			nicName: "tun0",
			includeNics: map[string]struct{}{
				"tun0": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		{
			name:        "physical ens3 included by default",
			nicName:     "ens3",
			includeNics: nil,
			excludeNics: nil,
			expected:    true,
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

func TestCountProcNetFile(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		content string
		want    int
	}{
		{name: "empty", content: "", want: 0},
		{name: "header only", content: "  sl  local_address rem_address\n", want: 0},
		{name: "two rows with trailing newline", content: "header\n row1\n row2\n", want: 2},
		{name: "no trailing newline", content: "header\n row1\n row2", want: 2},
		{name: "skips blank lines", content: "header\n\n   \t \n row1\n\n row2\n", want: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_"))
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := countProcNetFile(path)
			if err != nil {
				t.Fatalf("countProcNetFile error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("countProcNetFile = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestIsDefaultVirtualTunnel(t *testing.T) {
	excluded := []string{
		"tailscale0", "wg0", "wg-home", "tun", "tun0", "utun3", "tunl0",
		"sit0", "gre0", "gretap0", "vxlan0", "geneve0", "nebula1", "clash0",
		"Meta", "meta0", "sing-box", "singbox0", "mihomo0", "zt1234",
	}
	for _, name := range excluded {
		if shouldInclude(name, nil, nil) {
			t.Errorf("expected virtual tunnel %q to be excluded by default", name)
		}
	}
	included := []string{"eth0", "ens3", "enp0s3", "eno1", "bond0", "wlan0", "site0", "green0", "metal0"}
	for _, name := range included {
		if !shouldInclude(name, nil, nil) {
			t.Errorf("expected interface %q to remain included by default", name)
		}
	}
}
