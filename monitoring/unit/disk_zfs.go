package monitoring

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ZfsPoolStat 保存 `zpool list -Hp -o name,size,alloc,free` 解析出的单个 ZFS 存储池容量信息。
type ZfsPoolStat struct {
	Name  string
	Size  uint64
	Alloc uint64
	Free  uint64
}

const zpoolCommandTimeout = 5 * time.Second

// zpoolListRunner 用于执行 `zpool list` 命令；测试中可替换以便隔离系统环境。
var zpoolListRunner = defaultZpoolListRunner

var (
	zfsWarnMu   sync.Mutex
	lastZfsWarn string
)

func defaultZpoolListRunner(ctx context.Context) (string, error) {
	bin, err := resolveZpoolBinary()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, "list", "-Hp", "-o", "name,size,alloc,free")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return "", fmt.Errorf("zpool list failed (%s): %w", errMsg, err)
		}
		return "", err
	}
	return stdout.String(), nil
}

func resolveZpoolBinary() (string, error) {
	if path, err := exec.LookPath("zpool"); err == nil {
		return path, nil
	}
	// Proxmox VE / Debian 等 systemd 服务常见精简 PATH，回退探测常见 sbin 路径。
	if runtime.GOOS != "windows" {
		for _, candidate := range []string{
			"/sbin/zpool",
			"/usr/sbin/zpool",
			"/usr/local/sbin/zpool",
			"/usr/bin/zpool",
		} {
			info, err := os.Stat(candidate)
			if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				return candidate, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

func parseZfsPoolsFlag(raw string) (pools []string, wildcard bool) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	})
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if name == "*" {
			return nil, true
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		pools = append(pools, name)
	}
	return pools, false
}

func hasZfsPoolsConfig(raw string) bool {
	pools, wildcard := parseZfsPoolsFlag(raw)
	return wildcard || len(pools) > 0
}

func parseZpoolListOutput(output string) []ZfsPoolStat {
	lines := strings.Split(output, "\n")
	stats := make([]ZfsPoolStat, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		name := fields[0]
		if _, exists := seen[name]; exists {
			continue
		}
		size, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		alloc, err := strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			continue
		}
		var free uint64
		if len(fields) >= 4 {
			if parsedFree, err := strconv.ParseUint(fields[3], 10, 64); err == nil {
				free = parsedFree
			} else if size >= alloc {
				free = size - alloc
			}
		} else if size >= alloc {
			free = size - alloc
		}

		seen[name] = struct{}{}
		stats = append(stats, ZfsPoolStat{
			Name:  name,
			Size:  size,
			Alloc: alloc,
			Free:  free,
		})
	}
	return stats
}

// ZfsPoolList 查询当前主机可用的 ZFS 存储池及其 SIZE / ALLOC / FREE 字节数。
func ZfsPoolList() ([]ZfsPoolStat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), zpoolCommandTimeout)
	defer cancel()

	out, err := zpoolListRunner(ctx)
	if err != nil {
		return nil, err
	}
	return parseZpoolListOutput(out), nil
}

func selectZfsPools(raw string, all []ZfsPoolStat) (matched []ZfsPoolStat, missing []string) {
	requested, wildcard := parseZfsPoolsFlag(raw)
	if wildcard {
		seen := make(map[string]struct{}, len(all))
		for _, stat := range all {
			if _, exists := seen[stat.Name]; exists {
				continue
			}
			seen[stat.Name] = struct{}{}
			matched = append(matched, stat)
		}
		return matched, nil
	}

	byName := make(map[string]ZfsPoolStat, len(all))
	for _, stat := range all {
		if _, exists := byName[stat.Name]; !exists {
			byName[stat.Name] = stat
		}
	}
	for _, name := range requested {
		if stat, ok := byName[name]; ok {
			matched = append(matched, stat)
		} else {
			missing = append(missing, name)
		}
	}
	return matched, missing
}

func zfsPoolDiskUsage(raw string) (info DiskInfo, warnMsg string, err error) {
	pools, err := ZfsPoolList()
	if err != nil {
		return DiskInfo{}, "", err
	}
	matched, missing := selectZfsPools(raw, pools)
	for _, p := range matched {
		info.Total += p.Size
		info.Used += p.Alloc
	}
	_, wildcard := parseZfsPoolsFlag(raw)
	if len(missing) > 0 {
		warnMsg = fmt.Sprintf("ZFS pool(s) not found or unavailable: %s", strings.Join(missing, ", "))
	} else if wildcard && len(matched) == 0 {
		warnMsg = "no active ZFS pools found"
	}
	return info, warnMsg, nil
}

func logZfsWarning(msg string) {
	if msg == "" {
		return
	}
	zfsWarnMu.Lock()
	shouldLog := msg != lastZfsWarn
	if shouldLog {
		lastZfsWarn = msg
	}
	zfsWarnMu.Unlock()
	if shouldLog {
		log.Printf("WARNING: %s", msg)
	}
}

func clearZfsWarning() {
	zfsWarnMu.Lock()
	lastZfsWarn = ""
	zfsWarnMu.Unlock()
}
