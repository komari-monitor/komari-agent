package monitoring

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/komari-monitor/komari-agent/core/runtimeconfig"
	"github.com/shirou/gopsutil/v4/disk"
)

var (
	diskUsageFunc      = disk.Usage
	diskPartitionsFunc = disk.Partitions
	diskCacheNow       = time.Now
)

const diskPartitionsCacheTTL = 30 * time.Second

var diskPartitionsCache struct {
	mu         sync.Mutex
	partitions []disk.PartitionStat
	fetchedAt  time.Time
}

func resetDiskPartitionsCache() {
	diskPartitionsCache.mu.Lock()
	diskPartitionsCache.partitions = nil
	diskPartitionsCache.fetchedAt = time.Time{}
	diskPartitionsCache.mu.Unlock()
}

func cachedDiskPartitions() ([]disk.PartitionStat, error) {
	now := diskCacheNow()
	diskPartitionsCache.mu.Lock()
	if diskPartitionsCache.partitions != nil && now.Sub(diskPartitionsCache.fetchedAt) < diskPartitionsCacheTTL {
		cached := diskPartitionsCache.partitions
		diskPartitionsCache.mu.Unlock()
		return cached, nil
	}
	diskPartitionsCache.mu.Unlock()

	parts, err := diskPartitionsFunc(true)
	if err != nil {
		return nil, err
	}

	diskPartitionsCache.mu.Lock()
	diskPartitionsCache.partitions = parts
	diskPartitionsCache.fetchedAt = diskCacheNow()
	diskPartitionsCache.mu.Unlock()
	return parts, nil
}

type DiskInfo struct {
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
}

func Disk() DiskInfo {
	config := runtimeconfig.Current()
	diskinfo := DiskInfo{}
	// 获取所有分区，使用 true 避免物理磁盘被 gopsutil 错误排除
	usage, err := cachedDiskPartitions()
	if err != nil {
		diskinfo.Total = 0
		diskinfo.Used = 0
	} else {
		// 如果指定了自定义挂载点，只统计指定的挂载点
		if len(config.IncludeMountpoints) > 0 {
			includeMounts := config.IncludeMountpoints
			for _, mountpoint := range includeMounts {
				mountpoint = strings.TrimSpace(mountpoint)
				if mountpoint != "" {
					u, err := diskUsageFunc(mountpoint)
					if err != nil {
						continue
					} else {
						diskinfo.Total += u.Total
						diskinfo.Used += u.Used
					}
				}
			}
		} else {
			// 使用默认逻辑，排除临时文件系统和网络驱动器
			deviceMap := make(map[string]*disk.UsageStat)

			for _, part := range usage {
				if isPhysicalDisk(part) {
					u, err := diskUsageFunc(part.Mountpoint)
					if err != nil {
						continue
					}

					deviceID := part.Device
					// ZFS去重: 基于 pool 名称 (例如 pool/dataset -> pool)
					if strings.ToLower(part.Fstype) == "zfs" {
						if idx := strings.Index(deviceID, "/"); idx != -1 {
							deviceID = deviceID[:idx]
						}
					}

					// 如果该设备已存在，且当前挂载点的 Total 更大，则替换（处理 quota 等情况）
					// 否则保留现有的（通常我们希望统计物理 pool 的总量）
					if existing, ok := deviceMap[deviceID]; ok {
						if u.Total > existing.Total {
							deviceMap[deviceID] = u
						}
					} else {
						deviceMap[deviceID] = u
					}
				}
			}

			for _, u := range deviceMap {
				diskinfo.Total += u.Total
				diskinfo.Used += u.Used
			}
		}
	}
	return diskinfo
}

var (
	mountpointsToExcludePrefix = []string{
		"/tmp",
		"/var/tmp",
		"/dev",
		"/run",
		"/var/lib/containers",
		"/var/lib/docker",
		"/proc",
		"/sys",
		"/sys/fs/cgroup",
		"/etc/resolv.conf",
		"/etc/host", // /etc/hosts,/etc/hostname
		"/nix/store",
	}

	fstypeToExclude = []string{
		"tmpfs",
		"devtmpfs",
		"udev",
		"nfs",
		"cifs",
		"smb",
		"vboxsf",
		"9p",
		"fuse",
		"overlay",
		"proc",
		"devpts",
		"sysfs",
		"cgroup",
		"mqueue",
		"hugetlbfs",
		"debugfs",
		"binfmt_misc",
		"securityfs",
	}
)

// isPhysicalDisk 判断分区是否为物理磁盘
func isPhysicalDisk(part disk.PartitionStat) bool {
	// 对于LXC等基于loop的根文件系统，始终包含根挂载点
	if part.Mountpoint == "/" {
		return true
	}
	mountpoint := strings.ToLower(part.Mountpoint)
	for _, mp := range mountpointsToExcludePrefix {
		if mountpoint == mp || strings.HasPrefix(mountpoint, mp) {
			return false
		}
	}

	fstype := strings.ToLower(part.Fstype)

	// 针对 Linux autofs：排除自动挂载的 trigger，真实文件系统会作为单独分区出现不会被排除。
	// 将 autofs 视为“非物理磁盘”可以避免重复统计容量。
	if fstype == "autofs" && !strings.HasPrefix(part.Device, "/dev/") {
		return false
	}

	// 针对 Linux 下通过 ntfs-3g 挂载的 NTFS 分区 (fuseblk)，这是实际物理磁盘，不应排除
	if fstype == "fuseblk" {
		return true
	}
	for _, fs := range fstypeToExclude {
		if fstype == fs || strings.HasPrefix(fstype, fs) {
			return false
		}
	}
	// Windows 网络驱动器通常是映射盘符，但不容易通过fstype判断
	// 可以通过opts判断，Windows网络驱动通常有相关选项
	optsStr := strings.ToLower(strings.Join(part.Opts, ","))
	if strings.Contains(optsStr, "remote") || strings.Contains(optsStr, "network") {
		return false
	}

	// 虚拟内存
	if strings.HasPrefix(part.Device, "/dev/loop") {
		return false
	}

	return true
}

func DiskList() ([]string, error) {
	config := runtimeconfig.Current()
	diskList := []string{}
	if len(config.IncludeMountpoints) > 0 {
		includeMounts := config.IncludeMountpoints
		for _, mountpoint := range includeMounts {
			mountpoint = strings.TrimSpace(mountpoint)
			if mountpoint != "" {
				diskList = append(diskList, mountpoint)
			}
		}
	} else {
		usage, err := cachedDiskPartitions()
		if err != nil {
			return nil, err
		}

		// 同一物理设备只保留路径最短的根挂载点
		deviceMap := make(map[string]disk.PartitionStat)
		for _, part := range usage {
			if isPhysicalDisk(part) {
				deviceID := part.Device
				// ZFS去重: 基于 pool 名称
				if strings.ToLower(part.Fstype) == "zfs" {
					if idx := strings.Index(deviceID, "/"); idx != -1 {
						deviceID = deviceID[:idx]
					}
				}

				if existing, ok := deviceMap[deviceID]; ok {
					// 优先保留路径更短的挂载点 (e.g., /volume1 优于 /volume1/@appdata/...)
					if len(part.Mountpoint) < len(existing.Mountpoint) {
						deviceMap[deviceID] = part
					}
				} else {
					deviceMap[deviceID] = part
				}
			}
		}

		for _, part := range deviceMap {
			diskList = append(diskList, fmt.Sprintf("%s (%s)", part.Mountpoint, part.Fstype))
		}
	}
	return diskList, nil
}
