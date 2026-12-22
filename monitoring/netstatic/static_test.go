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
)

func TestConcurrentTrafficLifecycle(t *testing.T) {
	previous := SaveFilePath
	SaveFilePath = filepath.Join(t.TempDir(), "network.json")
	t.Cleanup(func() {
		if err := Stop(); err != nil {
			t.Error(err)
		}
		SaveFilePath = previous
	})
	var workers sync.WaitGroup
	for _, operation := range []func() error{
		StartOrContinue,
		Stop,
		func() error {
			return SetNewConfig(NetStaticConfig{DetectInterval: .002, SaveInterval: .003, Nics: []string{"test"}})
		},
		func() error {
			_, err := GetTotalTrafficBetween(0, 0)
			return err
		},
	} {
		workers.Go(func() {
			for i := 0; i < 32; i++ {
				if err := operation(); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	workers.Wait()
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
	lastCounters = map[string]struct{ Tx, Rx uint64 }{}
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
	oldPath := SaveFilePath
	SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
	t.Cleanup(func() { SaveFilePath = oldPath })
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

	if err := Stop(); err != nil {
		t.Fatalf("final Stop failed: %v", err)
	}
	waitForGoroutineCountLe(t, base, 10*time.Second, "after final Stop")
}

// TestOldGenerationGoroutinesExitOnReconfig 是 goroutine 泄漏的回归测试：
// 热重配后旧代 goroutine 必须凭本轮 stop 及时退出，而不是挂在被覆盖的
// 包级全局变量上永不退出。本地实现将采集与保存合并为单个 goroutine，故断言基线 +1。
func TestOldGenerationGoroutinesExitOnReconfig(t *testing.T) {
	oldPath := SaveFilePath
	SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
	t.Cleanup(func() { SaveFilePath = oldPath })
	resetNetStaticState(t)
	time.Sleep(300 * time.Millisecond)
	runtime.GC()
	base := runtime.NumGoroutine()

	if err := StartOrContinue(); err != nil {
		t.Fatalf("StartOrContinue failed: %v", err)
	}
	if n := runtime.NumGoroutine(); n < base+1 {
		t.Fatalf("expected at least base+1 goroutines after start, got %d (base=%d)", n, base)
	}

	if err := SetNewConfig(NetStaticConfig{DetectInterval: 0.02, SaveInterval: 0.02}); err != nil {
		t.Fatalf("SetNewConfig failed: %v", err)
	}
	waitForGoroutineCountLe(t, base+1, 10*time.Second, "after SetNewConfig")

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
