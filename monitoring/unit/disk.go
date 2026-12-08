package monitoring

import (
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
)

var diskUsageFunc = disk.Usage

// apfsContainerRe 匹配 macOS APFS 卷的设备节点，取出所属容器，
// 例如 /dev/disk3s3 -> /dev/disk3，/dev/disk3s1s1（系统卷快照）-> /dev/disk3
var apfsContainerRe = regexp.MustCompile(`^(/dev/disk\d+)s\d+`)

// diskDeviceKey 返回分区去重用的设备标识
func diskDeviceKey(part disk.PartitionStat) string {
	deviceID := part.Device
	switch strings.ToLower(part.Fstype) {
	case "zfs":
		// ZFS去重: 基于 pool 名称 (例如 pool/dataset -> pool)
		if idx := strings.Index(deviceID, "/"); idx != -1 {
			deviceID = deviceID[:idx]
		}
	case "apfs":
		// APFS去重: 同一容器内的每个卷都报告整个容器的容量，按容器只统计一次
		// (例如 / 与 /Volumes/Recovery 同属 /dev/disk3)
		if m := apfsContainerRe.FindStringSubmatch(deviceID); m != nil {
			deviceID = m[1]
		}
	}
	return deviceID
}

type DiskInfo struct {
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
}

func parseIncludeMountpoints(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	mounts := make([]string, 0, len(parts))
	for _, part := range parts {
		mountpoint := strings.TrimSpace(part)
		if mountpoint != "" {
			mounts = append(mounts, mountpoint)
		}
	}
	return mounts
}

func Disk() DiskInfo {
	diskinfo := DiskInfo{}
	mountpoints := parseIncludeMountpoints(flags.IncludeMountpoints)
	hasZfsPools := hasZfsPoolsConfig(flags.ZfsPools)

	// 如果指定了自定义挂载点和/或 ZFS 存储池，直接按指定口径统计
	if len(mountpoints) > 0 || hasZfsPools {
		for _, mountpoint := range mountpoints {
			u, err := diskUsageFunc(mountpoint)
			if err != nil {
				continue
			}
			total, used := u.Total, u.Used
			// btrfs 子卷设了 qgroup 配额时，用配额（statfs 返回的是整个存储池）
			if limit, qused, ok := BtrfsQuotaFor(mountpoint); ok {
				total, used = QuotaOrStatfs(total, used, limit, qused)
			}
			diskinfo.Total += total
			diskinfo.Used += used
		}
		if hasZfsPools {
			zfsInfo, warnMsg, err := zfsPoolDiskUsage(flags.ZfsPools)
			if err != nil {
				logZfsWarning(fmt.Sprintf("Failed to query ZFS pools: %v", err))
			} else {
				diskinfo.Total += zfsInfo.Total
				diskinfo.Used += zfsInfo.Used
				if warnMsg != "" {
					logZfsWarning(warnMsg)
				} else {
					clearZfsWarning()
				}
			}
		}
	} else {
		// 获取所有分区，使用 true 避免物理磁盘被 gopsutil 错误排除
		usage, err := disk.Partitions(true)
		if err != nil {
			diskinfo.Total = 0
			diskinfo.Used = 0
		} else {
			// 使用默认逻辑，排除临时文件系统和网络驱动器
			deviceMap := make(map[string]*disk.UsageStat)

			for _, part := range usage {
				if isPhysicalDisk(part) {
					u, err := disk.Usage(part.Mountpoint)
					if err != nil {
						continue
					}
					// btrfs 子卷设了 qgroup 配额时，用配额（statfs 返回的是整个存储池）
					if strings.ToLower(part.Fstype) == "btrfs" {
						if limit, qused, ok := BtrfsQuotaFor(part.Mountpoint); ok {
							total, used := QuotaOrStatfs(u.Total, u.Used, limit, qused)
							u = &disk.UsageStat{Path: u.Path, Fstype: u.Fstype, Total: total, Used: used}
						}
					}

					deviceID := diskDeviceKey(part)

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
	// 配额模式：--disk-total 指定总量，已用量改为扫描文件占用（用于 btrfs 配额、容器存储等 statfs 不准的环境）
	if flags.DiskTotal != "" {
		diskinfo = applyDiskTotal(diskinfo, flags.DiskTotal)
	}
	return diskinfo
}

// isPhysicalDisk 判断分区是否为物理磁盘
func isPhysicalDisk(part disk.PartitionStat) bool {
	// 对于LXC等基于loop的根文件系统，始终包含根挂载点
	if part.Mountpoint == "/" {
		return true
	}
	mountpoint := strings.ToLower(part.Mountpoint)
	// 排除挂载点
	var mountpointsToExcludePerfix = []string{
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
	for _, mp := range mountpointsToExcludePerfix {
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

	// Android 的 /sdcard 通过 FUSE (/dev/fuse) 挂载真实存储，不是网络文件系统。
	// 限定挂载点，避免将其他 FUSE 文件系统计入磁盘统计。
	if part.Device == "/dev/fuse" && fstype == "fuse" && mountpoint == "/sdcard" {
		return true
	}

	var fstypeToExclude = []string{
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
		"nullfs",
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

// defaultDiskPartitions 返回默认模式下被监控的分区：同一物理设备只保留路径最短的根挂载点。
// 结果按挂载点排序，保证输出稳定。
func defaultDiskPartitions() ([]disk.PartitionStat, error) {
	usage, err := disk.Partitions(true)
	if err != nil {
		return nil, err
	}

	deviceMap := make(map[string]disk.PartitionStat)
	for _, part := range usage {
		if isPhysicalDisk(part) {
			deviceID := diskDeviceKey(part)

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

	parts := make([]disk.PartitionStat, 0, len(deviceMap))
	for _, part := range deviceMap {
		parts = append(parts, part)
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].Mountpoint < parts[j].Mountpoint })
	return parts, nil
}

// DiskMountpoints 返回当前被监控的挂载点路径（不含文件系统类型）。
func DiskMountpoints() ([]string, error) {
	if mountpoints := parseIncludeMountpoints(flags.IncludeMountpoints); len(mountpoints) > 0 {
		return mountpoints, nil
	}
	if hasZfsPoolsConfig(flags.ZfsPools) {
		return nil, nil
	}
	parts, err := defaultDiskPartitions()
	if err != nil {
		return nil, err
	}
	mounts := make([]string, 0, len(parts))
	for _, part := range parts {
		mounts = append(mounts, part.Mountpoint)
	}
	return mounts, nil
}

func DiskList() ([]string, error) {
	diskList := []string{}
	mountpoints := parseIncludeMountpoints(flags.IncludeMountpoints)
	hasZfsPools := hasZfsPoolsConfig(flags.ZfsPools)

	if len(mountpoints) > 0 || hasZfsPools {
		diskList = append(diskList, mountpoints...)
		if hasZfsPools {
			pools, err := ZfsPoolList()
			if err != nil {
				return diskList, err
			}
			matched, missing := selectZfsPools(flags.ZfsPools, pools)
			for _, pool := range matched {
				diskList = append(diskList, fmt.Sprintf("%s (zfs pool)", pool.Name))
			}
			if len(missing) > 0 {
				log.Printf("WARNING: ZFS pool(s) not found or unavailable: %s", strings.Join(missing, ", "))
			}
		}
	} else {
		parts, err := defaultDiskPartitions()
		if err != nil {
			return nil, err
		}
		for _, part := range parts {
			diskList = append(diskList, fmt.Sprintf("%s (%s)", part.Mountpoint, part.Fstype))
		}
	}
	return diskList, nil
}
