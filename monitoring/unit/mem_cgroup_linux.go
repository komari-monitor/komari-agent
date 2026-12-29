//go:build linux

package monitoring

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Use the same mounted container root as --cgroup-cpu. A systemd service's
// own cgroup may only account for the agent. Never mix host and cgroup data.
func readContainerMemory(root string) (RamInfo, bool) {
	limit, err := os.ReadFile(filepath.Join(root, "memory.max"))
	usageFile := "memory.current"
	if os.IsNotExist(err) {
		limit, err = os.ReadFile(filepath.Join(root, "memory", "memory.limit_in_bytes"))
		usageFile = "memory/memory.usage_in_bytes"
	}
	if err != nil {
		return RamInfo{}, false
	}
	total, err := strconv.ParseUint(strings.TrimSpace(string(limit)), 10, 64)
	// v2 uses "max". v1 exposes a page-aligned LONG_MAX without a limit.
	if err != nil || total == 0 || total >= 1<<60 {
		return RamInfo{}, false
	}
	usage, err := os.ReadFile(filepath.Join(root, usageFile))
	if err != nil {
		return RamInfo{}, false
	}
	used, err := strconv.ParseUint(strings.TrimSpace(string(usage)), 10, 64)
	if err != nil {
		return RamInfo{}, false
	}
	return RamInfo{Total: total, Used: used, Mode: "cgroup"}, true
}
