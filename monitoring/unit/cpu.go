package monitoring

import (
	"bufio"
	"os"
	"runtime"
	"strings"
	"sync"

	pkg_flags "github.com/komari-monitor/komari-agent/cmd/flags"
	"github.com/shirou/gopsutil/v4/cpu"
)

var flags = pkg_flags.GlobalConfig

var (
	cpuStaticOnce   sync.Once
	cpuStaticCached CpuInfo
)

type CpuInfo struct {
	CPUName          string  `json:"cpu_name"`
	CPUArchitecture  string  `json:"cpu_architecture"`
	CPUCores         int     `json:"cpu_cores"`
	CPUPhysicalCores int     `json:"cpu_physical_cores"`
	CPUUsage         float64 `json:"cpu_usage"`
}

// CpuUsage returns the current overall CPU utilization percentage without
// re-reading static hardware metadata.
func CpuUsage() float64 {
	if flags.CgroupCPU {
		if pct, ok := cgroupCPUUsage(); ok {
			return pct
		}
	}
	percentages, err := cpu.Percent(0, false)
	if err == nil && len(percentages) > 0 {
		return percentages[0]
	}
	return 0.0
}

func Cpu() CpuInfo {
	cpuinfo := CpuStaticInfo()
	cpuinfo.CPUUsage = CpuUsage()
	return cpuinfo
}

func CpuStaticInfo() CpuInfo {
	cpuStaticOnce.Do(func() {
		cpuinfo := CpuInfo{
			CPUName:          "Unknown",
			CPUArchitecture:  runtime.GOARCH,
			CPUCores:         1,
			CPUPhysicalCores: 0, // 为兼容旧版 agent，0 表示未上报或未知，避免与实际核心数混淆
			CPUUsage:         0.0,
		}

		// 优先使用 gopsutil 获取 CPU 信息，避免触发 lscpu 在部分内核上的 lockdown 日志刷屏。
		info, err := cpu.Info()
		if err == nil && len(info) > 0 {
			cpuinfo.CPUName = strings.TrimSpace(info[0].ModelName)
			if cpuinfo.CPUName == "" {
				if info[0].VendorID != "" || info[0].Family != "" {
					cpuinfo.CPUName = strings.TrimSpace(info[0].VendorID + " " + info[0].Family)
				}
			}
		}

		if cpuinfo.CPUName == "Unknown" {
			name, err := readCPUNameFromProc()
			if err == nil && name != "" {
				cpuinfo.CPUName = strings.TrimSpace(name)
			}
		}

		cores, err := cpu.Counts(true)
		if err == nil && cores > 0 {
			cpuinfo.CPUCores = cores
		}

		physicalCores, err := cpu.Counts(false)
		if err == nil && physicalCores > 0 {
			cpuinfo.CPUPhysicalCores = physicalCores
		}

		cpuStaticCached = cpuinfo
	})

	return cpuStaticCached
}

// readCPUNameFromProc 从 /proc/cpuinfo 读取 CPU 名称
func readCPUNameFromProc() (string, error) {
	file, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return "", err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "Model\t") || strings.HasPrefix(line, "Hardware\t") || strings.HasPrefix(line, "Processor\t") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				return strings.TrimSpace(parts[1]), nil
			}
		}
	}

	return "", scanner.Err()
}
