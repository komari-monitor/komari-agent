//go:build !linux

package monitoring

func cgroupCPUUsage() (float64, bool) { return 0, false }
