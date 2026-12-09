package monitoring

import (
	"fmt"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

func buildSampleNvidiaSMICSV() []byte {
	return []byte("NVIDIA GeForce RTX 4090, 24564, 2048, 35, 52\nNVIDIA GeForce RTX 4090, 24564, 2560, 45, 56\n")
}

func BenchmarkNvidiaSMIParse(b *testing.B) {
	smi := &NvidiaSMI{data: buildSampleNvidiaSMICSV()}
	if infos, err := smi.GatherDetailedInfo(); err != nil || len(infos) != 2 {
		b.Fatalf("unexpected parse result: len=%d err=%v", len(infos), err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		infos, err := smi.GatherDetailedInfo()
		if err != nil || len(infos) != 2 {
			b.Fatal(err)
		}
	}
}

func buildRealisticPartitions40() []disk.PartitionStat {
	parts := []disk.PartitionStat{
		{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4", Opts: []string{"rw", "relatime", "discard"}},
		{Device: "/dev/sda2", Mountpoint: "/boot", Fstype: "ext4", Opts: []string{"rw", "relatime"}},
		{Device: "/dev/sdb1", Mountpoint: "/data", Fstype: "xfs", Opts: []string{"rw", "noatime"}},
		{Device: "/dev/sdc1", Mountpoint: "/mnt/ntfs", Fstype: "fuseblk", Opts: []string{"rw", "user_id=0"}},
		{Device: "proc", Mountpoint: "/proc", Fstype: "proc", Opts: []string{"rw", "nosuid"}},
		{Device: "sysfs", Mountpoint: "/sys", Fstype: "sysfs", Opts: []string{"rw", "nosuid"}},
		{Device: "udev", Mountpoint: "/dev", Fstype: "devtmpfs", Opts: []string{"rw", "nosuid"}},
		{Device: "devpts", Mountpoint: "/dev/pts", Fstype: "devpts", Opts: []string{"rw", "nosuid"}},
		{Device: "tmpfs", Mountpoint: "/run", Fstype: "tmpfs", Opts: []string{"rw", "nosuid"}},
		{Device: "cgroup2", Mountpoint: "/sys/fs/cgroup", Fstype: "cgroup2", Opts: []string{"rw", "nosuid"}},
		{Device: "securityfs", Mountpoint: "/sys/kernel/security", Fstype: "securityfs", Opts: []string{"rw"}},
		{Device: "debugfs", Mountpoint: "/sys/kernel/debug", Fstype: "debugfs", Opts: []string{"rw"}},
		{Device: "hugetlbfs", Mountpoint: "/dev/hugepages", Fstype: "hugetlbfs", Opts: []string{"rw"}},
		{Device: "mqueue", Mountpoint: "/dev/mqueue", Fstype: "mqueue", Opts: []string{"rw"}},
		{Device: "systemd-1", Mountpoint: "/proc/sys/fs/binfmt_misc", Fstype: "autofs", Opts: []string{"rw"}},
		{Device: "10.0.0.5:/share", Mountpoint: "/mnt/nfs", Fstype: "nfs4", Opts: []string{"rw", "vers=4.2", "remote"}},
		{Device: "/dev/loop0", Mountpoint: "/snap/core20/1", Fstype: "squashfs", Opts: []string{"ro", "nodev"}},
		{Device: "/dev/loop1", Mountpoint: "/snap/snapd/2", Fstype: "squashfs", Opts: []string{"ro", "nodev"}},
		{Device: "tmpfs", Mountpoint: "/tmp", Fstype: "tmpfs", Opts: []string{"rw", "nosuid"}},
		{Device: "tmpfs", Mountpoint: "/var/tmp", Fstype: "tmpfs", Opts: []string{"rw", "nosuid"}},
	}
	for i := 0; i < 20; i++ {
		parts = append(parts, disk.PartitionStat{
			Device:     "overlay",
			Mountpoint: fmt.Sprintf("/var/lib/docker/overlay2/container%02d/merged", i),
			Fstype:     "overlay",
			Opts:       []string{"rw", "relatime", "lowerdir=/var/lib/docker/overlay2/l/a"},
		})
	}
	return parts
}

func BenchmarkIsPhysicalDisk40(b *testing.B) {
	parts := buildRealisticPartitions40()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		physical := 0
		for _, part := range parts {
			if isPhysicalDisk(part) {
				physical++
			}
		}
		if physical != 4 {
			b.Fatalf("expected 4 physical disks, got %d", physical)
		}
	}
}

func BenchmarkDiskPeriodic(b *testing.B) {
	parts := buildRealisticPartitions40()
	oldUsage := diskUsageFunc
	diskUsageFunc = func(path string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Path: path, Total: 100 << 30, Used: 40 << 30}, nil
	}
	b.Cleanup(func() { diskUsageFunc = oldUsage })

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deviceMap := make(map[string]*disk.UsageStat, 8)
		for _, part := range parts {
			if !isPhysicalDisk(part) {
				continue
			}
			u, err := diskUsageFunc(part.Mountpoint)
			if err != nil {
				continue
			}
			key := diskDeviceKey(part)
			if existing, ok := deviceMap[key]; !ok || u.Total > existing.Total {
				deviceMap[key] = u
			}
		}
		if len(deviceMap) != 4 {
			b.Fatalf("expected 4 devices, got %d", len(deviceMap))
		}
	}
}
