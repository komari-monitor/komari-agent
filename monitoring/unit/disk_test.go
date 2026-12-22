package monitoring

import (
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

func TestCachedDiskPartitionsTTL(t *testing.T) {
	origParts := diskPartitionsFunc
	origNow := diskCacheNow
	t.Cleanup(func() {
		diskPartitionsFunc = origParts
		diskCacheNow = origNow
		resetDiskPartitionsCache()
	})
	resetDiskPartitionsCache()

	now := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	diskCacheNow = func() time.Time { return now }

	calls := 0
	diskPartitionsFunc = func(bool) ([]disk.PartitionStat, error) {
		calls++
		return []disk.PartitionStat{{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4"}}, nil
	}

	if parts, err := cachedDiskPartitions(); err != nil || len(parts) != 1 || calls != 1 {
		t.Fatalf("first call: parts=%v err=%v calls=%d", parts, err, calls)
	}
	now = now.Add(29 * time.Second)
	if _, err := cachedDiskPartitions(); err != nil || calls != 1 {
		t.Fatalf("cached call: err=%v calls=%d, want 1", err, calls)
	}
	now = now.Add(2 * time.Second)
	if _, err := cachedDiskPartitions(); err != nil || calls != 2 {
		t.Fatalf("expired call: err=%v calls=%d, want 2", err, calls)
	}
}
