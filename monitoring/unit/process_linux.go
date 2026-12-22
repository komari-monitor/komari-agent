//go:build !windows
// +build !windows

package monitoring

import (
	"os"
)

// ProcessCount returns the number of running processes
func ProcessCount() (count int) {
	return processCountLinux()
}

func isAllASCIIDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// processCountLinux counts processes by reading /proc directory
func processCountLinux() (count int) {
	procDir := "/proc"

	if flags.HostProc != "" {
		if info, err := os.Stat(flags.HostProc); err == nil && info.IsDir() {
			procDir = flags.HostProc
		}
	}

	f, err := os.Open(procDir)
	if err != nil {
		return 0
	}
	defer f.Close()

	for {
		names, readErr := f.Readdirnames(256)
		for _, name := range names {
			if isAllASCIIDigits(name) {
				count++
			}
		}
		if readErr != nil {
			break
		}
	}

	return count
}
