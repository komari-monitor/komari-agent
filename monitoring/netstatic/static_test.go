package netstatic

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
)

func resetNetStaticForTest(t *testing.T) {
	t.Helper()
	mu.Lock()
	oldStore := store
	oldCache := staticCache
	oldLast := lastCounters
	oldCfg := config
	store = NetStatic{Interfaces: map[string][]TrafficData{}}
	staticCache = map[string][]TrafficData{}
	lastCounters = map[string]*nicCounterState{}
	config = NetStaticConfig{}
	mu.Unlock()

	t.Cleanup(func() {
		mu.Lock()
		store = oldStore
		staticCache = oldCache
		lastCounters = oldLast
		config = oldCfg
		mu.Unlock()
	})
}

func sumCache(name string) (tx, rx uint64) {
	for _, td := range staticCache[name] {
		tx += td.Tx
		rx += td.Rx
	}
	return tx, rx
}

func TestRecordSampleSuppressesTransientZeroRebound(t *testing.T) {
	resetNetStaticForTest(t)

	const (
		hiTx = 12_770_000_000
		hiRx = 228_470_000_000
	)

	mu.Lock()
	defer mu.Unlock()

	// Baseline
	recordSampleLocked([]gnet.IOCountersStat{{Name: "WLAN", BytesSent: hiTx, BytesRecv: hiRx}}, 100)
	// Normal traffic
	recordSampleLocked([]gnet.IOCountersStat{{Name: "WLAN", BytesSent: hiTx + 1000, BytesRecv: hiRx + 5000}}, 102)
	// Transient zero during sleep/wake (multiple ticks)
	recordSampleLocked([]gnet.IOCountersStat{{Name: "WLAN", BytesSent: 0, BytesRecv: 0}}, 104)
	recordSampleLocked([]gnet.IOCountersStat{{Name: "WLAN", BytesSent: 0, BytesRecv: 0}}, 106)
	// Rebound back to kernel counter + 2000 tx / 10000 rx real delta
	recordSampleLocked([]gnet.IOCountersStat{{Name: "WLAN", BytesSent: hiTx + 3000, BytesRecv: hiRx + 15000}}, 108)

	tx, rx := sumCache("WLAN")
	if tx != 3000 || rx != 15000 {
		t.Fatalf("expected true delta 3000/15000 without 228GB rebound spike, got tx=%d rx=%d", tx, rx)
	}
}

func TestRecordSampleGenuineResetContinuesTracking(t *testing.T) {
	resetNetStaticForTest(t)

	mu.Lock()
	defer mu.Unlock()

	recordSampleLocked([]gnet.IOCountersStat{{Name: "eth0", BytesSent: 50_000, BytesRecv: 50_000}}, 100)
	// Genuine reset to 0
	recordSampleLocked([]gnet.IOCountersStat{{Name: "eth0", BytesSent: 0, BytesRecv: 0}}, 102)

	var cur uint64
	ts := uint64(104)
	for i := 0; i < counterReboundActiveSamples; i++ {
		cur += 1000
		recordSampleLocked([]gnet.IOCountersStat{{Name: "eth0", BytesSent: cur, BytesRecv: cur}}, ts)
		ts += 2
	}

	// Rebound protection should now be cleared; crossing old 50_000 should record full delta
	recordSampleLocked([]gnet.IOCountersStat{{Name: "eth0", BytesSent: 52_000, BytesRecv: 52_000}}, ts)

	tx, rx := sumCache("eth0")
	if tx != 52_000 || rx != 52_000 {
		t.Fatalf("expected 52000/52000 after genuine reset, got tx=%d rx=%d", tx, rx)
	}
}

// resetNetStaticState 复位包级统计状态，避免用例之间互相串扰。
// 必须在设置 SaveFilePath 之后调用（Stop 可能触发落盘）。
func resetNetStaticState(t *testing.T) {
	t.Helper()
	if err := Stop(); err != nil {
		t.Fatalf("reset: Stop failed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	store = NetStatic{}
	staticCache = make(map[string][]TrafficData)
	lastCounters = map[string]*nicCounterState{}
	config = NetStaticConfig{}
	detectTicker = nil
	saveTicker = nil
	stopCh = nil
	running = false
}

// waitForGoroutineCountLe 轮询直到 goroutine 数量降到 target 及以下，
// 用于断言旧代 goroutine 及时退出、无泄漏。仅在测试主 goroutine 调用。
func waitForGoroutineCountLe(t *testing.T, target int, timeout time.Duration, stage string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for runtime.NumGoroutine() > target {
		if time.Now().After(deadline) {
			t.Fatalf("%s: goroutine leak: expected <= %d, got %d", stage, target, runtime.NumGoroutine())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestConcurrentStartStopReconfig 是热重配数据竞态的回归测试：
// 高频并发 StartOrContinue / SetNewConfig / Stop 并混入只读查询，
// 要求在 go test -race 下零竞态、零 goroutine 泄漏、无 panic。
func TestConcurrentStartStopReconfig(t *testing.T) {
	SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
	resetNetStaticState(t)
	time.Sleep(200 * time.Millisecond) // 等待前序用例残留 goroutine 完全退出
	base := runtime.NumGoroutine()

	const workers = 8
	const rounds = 40
	var wg sync.WaitGroup
	start := make(chan struct{})
	errCh := make(chan error, workers*rounds)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			for r := 0; r < rounds; r++ {
				var err error
				switch (id + r) % 4 {
				case 0:
					err = StartOrContinue()
				case 1:
					err = SetNewConfig(NetStaticConfig{DetectInterval: 0.02, SaveInterval: 0.03})
				case 2:
					err = Stop()
				default:
					// 只读查询必须与写路径互斥（回归 ensureInitLocked 读锁惰性初始化写入）
					_, err = GetNetStatic()
				}
				if err != nil {
					errCh <- err
					return
				}
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent call failed: %v", err)
	}

	// 收尾：停止后所有 goroutine 必须退出，数量回到基线
	if err := Stop(); err != nil {
		t.Fatalf("final Stop failed: %v", err)
	}
	waitForGoroutineCountLe(t, base, 10*time.Second, "after final Stop")
}

// TestOldGenerationGoroutinesExitOnReconfig 是 goroutine 泄漏的回归测试：
// 热重配后旧代 goroutine 必须凭本轮 stopCh 及时退出，而不是挂在被覆盖的
// 包级全局变量上永不退出（参数化传入 detectTicker/saveTicker/stopCh 的意义）。
func TestOldGenerationGoroutinesExitOnReconfig(t *testing.T) {
	SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
	resetNetStaticState(t)
	time.Sleep(300 * time.Millisecond)
	runtime.GC() // 首次 GC 会启动后台 mark worker，先将其计入基线
	base := runtime.NumGoroutine()

	if err := StartOrContinue(); err != nil {
		t.Fatalf("StartOrContinue failed: %v", err)
	}
	// 启动后应恰好新增采集与保存两个 goroutine
	if n := runtime.NumGoroutine(); n < base+2 {
		t.Fatalf("expected at least base+2 goroutines after start, got %d (base=%d)", n, base)
	}

	if err := SetNewConfig(NetStaticConfig{DetectInterval: 0.02, SaveInterval: 0.02}); err != nil {
		t.Fatalf("SetNewConfig failed: %v", err)
	}
	// 热重配后旧代 goroutine 必须已退出，数量应回到 base+2
	waitForGoroutineCountLe(t, base+2, 10*time.Second, "after SetNewConfig")

	if err := Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	waitForGoroutineCountLe(t, base, 10*time.Second, "after Stop")
}

// TestInvalidConfigPreservesTraffic 回归旧脏配置启动与运行中无效重配：
// 间隔必须能表示正 Duration，零值仍表示不修改，历史记录不能被清空。
func TestInvalidConfigPreservesTraffic(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  NetStaticConfig
	}{
		{name: "negative_detect", cfg: NetStaticConfig{DetectInterval: -1}},
		{name: "subnanosecond_detect", cfg: NetStaticConfig{DetectInterval: 1e-12}},
		{name: "negative_save", cfg: NetStaticConfig{SaveInterval: -5}},
		{name: "subnanosecond_save", cfg: NetStaticConfig{SaveInterval: 1e-12}},
		{name: "negative_preserve", cfg: NetStaticConfig{DataPreserveDay: -1}},
		{name: "zero_sentinel", cfg: NetStaticConfig{DetectInterval: 0}},
		{name: "nan_intervals", cfg: NetStaticConfig{DetectInterval: math.NaN(), SaveInterval: math.NaN()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldPath := SaveFilePath
			SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
			t.Cleanup(func() { SaveFilePath = oldPath })
			runtime.GC()
			base := runtime.NumGoroutine()
			t.Cleanup(func() {
				resetNetStaticState(t)
				waitForGoroutineCountLe(t, base, 10*time.Second, "invalid config cleanup")
			})
			resetNetStaticState(t)
			record := TrafficData{Timestamp: nowUnix() - 24*60*60, Tx: 123, Rx: 456}
			seed := NetStatic{Config: tc.cfg, Interfaces: map[string][]TrafficData{"test-nic": {record}}}
			if math.IsNaN(tc.cfg.DetectInterval) || math.IsNaN(tc.cfg.SaveInterval) {
				// JSON 不允许 NaN；从未初始化的内存配置走同一启动路径。
				mu.Lock()
				config, store = tc.cfg, seed
				mu.Unlock()
			} else {
				data, err := json.Marshal(seed)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(SaveFilePath, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(stage string, ns *NetStatic, want NetStaticConfig) {
				t.Helper()
				if ns.Config.DetectInterval != want.DetectInterval || ns.Config.SaveInterval != want.SaveInterval || ns.Config.DataPreserveDay != want.DataPreserveDay {
					t.Fatalf("%s: config = %+v, want %+v", stage, ns.Config, want)
				}
				if got := ns.Interfaces["test-nic"]; len(got) != 1 || got[0] != record {
					t.Fatalf("%s: history = %+v, want [%+v]", stage, got, record)
				}
			}
			checkMemory := func(stage string, want NetStaticConfig) {
				t.Helper()
				ns, err := GetNetStatic()
				if err != nil {
					t.Fatal(err)
				}
				check(stage, ns, want)
			}
			if err := StartOrContinue(); err != nil {
				t.Fatalf("StartOrContinue: %v", err)
			}
			checkMemory("start", NetStaticConfig{DetectInterval: DefaultDetectInterval, SaveInterval: DefaultSaveInterval, DataPreserveDay: DefaultDataPreserveDay})
			valid := NetStaticConfig{DetectInterval: 10, SaveInterval: 20, DataPreserveDay: 3, Nics: []string{"test-nic"}}
			if err := SetNewConfig(valid); err != nil {
				t.Fatalf("valid SetNewConfig: %v", err)
			}
			checkMemory("valid update", valid)
			if err := SetNewConfig(tc.cfg); err != nil {
				t.Fatalf("invalid SetNewConfig: %v", err)
			}
			checkMemory("invalid update", valid)
			data, err := os.ReadFile(SaveFilePath)
			if err != nil {
				t.Fatal(err)
			}
			var persisted NetStatic
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			check("persisted", &persisted, valid)
		})
	}
}
