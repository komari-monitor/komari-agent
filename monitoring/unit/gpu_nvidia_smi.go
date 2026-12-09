package monitoring

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type NvidiaSMI struct {
	BinPath string
	data    []byte
}

// NVIDIAGPUInfo 包含详细的NVIDIA GPU信息
type NVIDIAGPUInfo struct {
	Name        string  // GPU型号
	MemoryTotal uint64  // 总显存 (字节)
	MemoryUsed  uint64  // 已用显存 (字节)
	Utilization float64 // GPU使用率 (0-100)
	Temperature float64 // 温度 (摄氏度)
}

func (smi *NvidiaSMI) GatherModel() ([]string, error) {
	return smi.gatherModel()
}

func (smi *NvidiaSMI) GatherUsage() ([]float64, error) {
	return smi.gatherUsage()
}

// GatherDetailedInfo 获取详细GPU信息
func (smi *NvidiaSMI) GatherDetailedInfo() ([]NVIDIAGPUInfo, error) {
	return smi.gatherDetailedInfo()
}

func (smi *NvidiaSMI) Start() error {
	if _, err := os.Stat(smi.BinPath); os.IsNotExist(err) {
		binPath, err := exec.LookPath("nvidia-smi")
		if err != nil {
			return errors.New("nvidia-smi tool not found")
		}
		smi.BinPath = binPath
	}
	smi.data = smi.pollNvidiaSMI()
	return nil
}

func (smi *NvidiaSMI) pollNvidiaSMI() []byte {
	cmd := exec.Command(smi.BinPath, "--query-gpu=name,memory.total,memory.used,utilization.gpu,temperature.gpu", "--format=csv,noheader,nounits")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil
	}
	return output
}

func isNvidiaSMIUnavailable(s string) bool {
	trimmed := strings.TrimSpace(s)
	return trimmed == "" ||
		strings.EqualFold(trimmed, "N/A") ||
		strings.EqualFold(trimmed, "[N/A]") ||
		strings.EqualFold(trimmed, "[Not Supported]")
}

func splitNvidiaSMICSVLine(line string) (name, memTotal, memUsed, util, temp string, ok bool) {
	c4 := strings.LastIndexByte(line, ',')
	if c4 < 0 {
		return "", "", "", "", "", false
	}
	temp = strings.TrimSpace(line[c4+1:])
	rest := line[:c4]

	c3 := strings.LastIndexByte(rest, ',')
	if c3 < 0 {
		return "", "", "", "", "", false
	}
	util = strings.TrimSpace(rest[c3+1:])
	rest = rest[:c3]

	c2 := strings.LastIndexByte(rest, ',')
	if c2 < 0 {
		return "", "", "", "", "", false
	}
	memUsed = strings.TrimSpace(rest[c2+1:])
	rest = rest[:c2]

	c1 := strings.LastIndexByte(rest, ',')
	if c1 < 0 {
		return "", "", "", "", "", false
	}
	memTotal = strings.TrimSpace(rest[c1+1:])
	name = strings.TrimSpace(rest[:c1])
	return name, memTotal, memUsed, util, temp, name != ""
}

func parseNvidiaSMICSV(data []byte) ([]NVIDIAGPUInfo, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("empty nvidia-smi output")
	}

	var infos []NVIDIAGPUInfo
	raw := string(data)
	for len(raw) > 0 {
		var line string
		if idx := strings.IndexByte(raw, '\n'); idx >= 0 {
			line = raw[:idx]
			raw = raw[idx+1:]
		} else {
			line = raw
			raw = ""
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		name, memTotalStr, memUsedStr, utilStr, tempStr, ok := splitNvidiaSMICSVLine(line)
		if !ok {
			return nil, fmt.Errorf("invalid nvidia-smi csv output: %q", line)
		}

		var info NVIDIAGPUInfo
		info.Name = name
		if !isNvidiaSMIUnavailable(memTotalStr) {
			info.MemoryTotal, _ = parseMemoryValue(memTotalStr)
		}
		if !isNvidiaSMIUnavailable(memUsedStr) {
			info.MemoryUsed, _ = parseMemoryValue(memUsedStr)
		}
		if !isNvidiaSMIUnavailable(utilStr) {
			info.Utilization, _ = parsePercentageValue(utilStr)
		}
		if !isNvidiaSMIUnavailable(tempStr) {
			info.Temperature, _ = parseTemperatureValue(tempStr)
		}
		infos = append(infos, info)
	}
	if len(infos) == 0 {
		return nil, errors.New("no gpu records found in nvidia-smi output")
	}
	return infos, nil
}

func (smi *NvidiaSMI) gatherModel() ([]string, error) {
	infos, err := parseNvidiaSMICSV(smi.data)
	if err != nil {
		return nil, err
	}
	models := make([]string, 0, len(infos))
	for _, info := range infos {
		if info.Name != "" {
			models = append(models, info.Name)
		}
	}
	return models, nil
}

func (smi *NvidiaSMI) gatherUsage() ([]float64, error) {
	infos, err := parseNvidiaSMICSV(smi.data)
	if err != nil {
		return nil, err
	}
	usageList := make([]float64, len(infos))
	for i, info := range infos {
		usageList[i] = info.Utilization
	}
	return usageList, nil
}

func (smi *NvidiaSMI) gatherDetailedInfo() ([]NVIDIAGPUInfo, error) {
	return parseNvidiaSMICSV(smi.data)
}

// 解析百分比值 (例如 "25 %" 或 "25" -> 25.0)
func parsePercentageValue(value string) (float64, error) {
	cleaned := strings.TrimSpace(value)
	cleaned = strings.TrimSuffix(cleaned, "%")
	cleaned = strings.TrimSpace(cleaned)

	if cleaned == "" {
		return 0.0, nil
	}

	result, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0.0, err
	}

	return result, nil
}

// 解析内存值 (例如 "1024 MiB" 或 "1024" -> 1073741824字节)
func parseMemoryValue(value string) (uint64, error) {
	cleaned := strings.TrimSpace(value)
	cleaned = strings.TrimSuffix(cleaned, "MiB")
	cleaned = strings.TrimSpace(cleaned)

	if cleaned == "" {
		return 0, nil
	}

	if result, err := strconv.ParseUint(cleaned, 10, 64); err == nil {
		return result * 1024 * 1024, nil
	}
	f, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("invalid NVIDIA GPU memory %q", value)
	}
	return uint64(f) * 1024 * 1024, nil
}

// 解析 nvidia-smi 输出的整数或小数温度。
func parseTemperatureValue(value string) (float64, error) {
	cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "C"))
	if cleaned == "" {
		return 0, nil
	}

	result, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, err
	}

	if math.IsNaN(result) || result < 0 || math.IsInf(result, 0) {
		return 0, fmt.Errorf("invalid NVIDIA GPU temperature %q", value)
	}
	return result, nil
}
