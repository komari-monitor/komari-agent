package monitoring

import (
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

func TestIsPhysicalDisk(t *testing.T) {
	tests := []struct {
		name string
		part disk.PartitionStat
		want bool
	}{
		{
			name: "Android sdcard FUSE storage",
			part: disk.PartitionStat{
				Device:     "/dev/fuse",
				Mountpoint: "/sdcard",
				Fstype:     "fuse",
			},
			want: true,
		},
		{
			name: "other FUSE mount",
			part: disk.PartitionStat{
				Device:     "/dev/fuse",
				Mountpoint: "/mnt/fuse",
				Fstype:     "fuse",
			},
			want: false,
		},
		{
			name: "SSHFS mount",
			part: disk.PartitionStat{
				Device:     "user@example.com:/path",
				Mountpoint: "/mnt/sshfs",
				Fstype:     "fuse.sshfs",
			},
			want: false,
		},
		{
			name: "NTFS-3G mount",
			part: disk.PartitionStat{
				Device:     "/dev/sda1",
				Mountpoint: "/mnt/ntfs",
				Fstype:     "fuseblk",
			},
			want: true,
		},
		{
			name: "Docker overlay mount",
			part: disk.PartitionStat{
				Device:     "overlay",
				Mountpoint: "/var/lib/docker/overlay2/test/merged",
				Fstype:     "overlay",
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isPhysicalDisk(tt.part); got != tt.want {
				t.Errorf("isPhysicalDisk() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDiskDeviceKey(t *testing.T) {
	tests := []struct {
		name string
		part disk.PartitionStat
		want string
	}{
		{
			name: "APFS system volume snapshot",
			part: disk.PartitionStat{
				Device:     "/dev/disk3s1s1",
				Mountpoint: "/",
				Fstype:     "apfs",
			},
			want: "/dev/disk3",
		},
		{
			name: "APFS recovery volume in the same container",
			part: disk.PartitionStat{
				Device:     "/dev/disk3s3",
				Mountpoint: "/Volumes/Recovery",
				Fstype:     "apfs",
			},
			want: "/dev/disk3",
		},
		{
			name: "APFS volume on another container",
			part: disk.PartitionStat{
				Device:     "/dev/disk5s1",
				Mountpoint: "/Volumes/External",
				Fstype:     "apfs",
			},
			want: "/dev/disk5",
		},
		{
			name: "HFS+ partition is not merged",
			part: disk.PartitionStat{
				Device:     "/dev/disk4s2",
				Mountpoint: "/Volumes/WD",
				Fstype:     "hfs",
			},
			want: "/dev/disk4s2",
		},
		{
			name: "ZFS dataset",
			part: disk.PartitionStat{
				Device:     "tank/data",
				Mountpoint: "/tank/data",
				Fstype:     "zfs",
			},
			want: "tank",
		},
		{
			name: "Linux ext4 partition",
			part: disk.PartitionStat{
				Device:     "/dev/sda1",
				Mountpoint: "/",
				Fstype:     "ext4",
			},
			want: "/dev/sda1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := diskDeviceKey(tt.part); got != tt.want {
				t.Errorf("diskDeviceKey() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAPFSContainerDeviceAndRemoteOptHelpers(t *testing.T) {
	for _, tc := range []struct {
		device string
		want   string
		ok     bool
	}{
		{"/dev/disk3s1s1", "/dev/disk3", true},
		{"/dev/disk12s3", "/dev/disk12", true},
		{"/dev/disk3", "", false},
		{"/dev/disk3s", "", false},
		{"/dev/disks1", "", false},
		{"/dev/disk3slice", "", false},
	} {
		got, ok := apfsContainerDevice(tc.device)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("apfsContainerDevice(%q) = (%q, %v), want (%q, %v)", tc.device, got, ok, tc.want, tc.ok)
		}
	}

	if !hasRemoteOrNetworkOpt([]string{"rw", "ReMoTe_fs"}) {
		t.Fatal("expected ReMoTe_fs to match remote opt")
	}
	if !hasRemoteOrNetworkOpt([]string{"NETWORK"}) {
		t.Fatal("expected NETWORK to match network opt")
	}
	if hasRemoteOrNetworkOpt([]string{"rw", "relatime", "discard"}) {
		t.Fatal("unexpected match on local opts")
	}
}

func TestDiskPartitionsCacheTTL(t *testing.T) {
	resetDiskPartitionsCache()
	t.Cleanup(resetDiskPartitionsCache)

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	oldNow := diskCacheNow
	oldParts := diskPartitionsFunc
	oldUsage := diskUsageFunc
	t.Cleanup(func() {
		diskCacheNow = oldNow
		diskPartitionsFunc = oldParts
		diskUsageFunc = oldUsage
	})

	calls := 0
	diskCacheNow = func() time.Time { return now }
	diskPartitionsFunc = func(all bool) ([]disk.PartitionStat, error) {
		calls++
		return []disk.PartitionStat{{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4"}}, nil
	}
	diskUsageFunc = func(path string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Path: path, Total: 1000, Used: 400}, nil
	}

	d1 := Disk()
	if calls != 1 || d1.Total != 1000 || d1.Used != 400 {
		t.Fatalf("first Disk() = %+v calls=%d", d1, calls)
	}
	now = now.Add(15 * time.Second)
	_ = Disk()
	if calls != 1 {
		t.Fatalf("expected cache hit within 30s TTL, calls=%d", calls)
	}
	now = now.Add(20 * time.Second)
	_ = Disk()
	if calls != 2 {
		t.Fatalf("expected cache refresh after 30s TTL, calls=%d", calls)
	}
}
