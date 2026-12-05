package netstatic

import (
	"testing"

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
