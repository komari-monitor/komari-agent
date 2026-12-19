//go:build linux

package monitoring

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Read the container's mounted hierarchy root, including descendants. Using
// /proc/self/cgroup here would measure only the Agent's service in systemd LXC.
var containerCPU cpuSampler

type cpuSampler struct {
	mu       sync.Mutex
	previous cpuSample
}

type cpuSample struct {
	at    time.Time
	usage uint64 // nanoseconds
	cores float64
}

func cgroupCPUUsage() (float64, bool) {
	containerCPU.mu.Lock()
	defer containerCPU.mu.Unlock()
	sample, ok := readContainerCPU("/sys/fs/cgroup", runtime.NumCPU())
	if !ok {
		containerCPU.previous = cpuSample{}
		return 0, false
	}
	sample.at = time.Now()
	return containerCPU.update(sample)
}

func (s *cpuSampler) update(current cpuSample) (float64, bool) {
	prev := s.previous
	s.previous = current
	elapsed := current.at.Sub(prev.at)
	if prev.at.IsZero() || elapsed <= 0 || current.usage < prev.usage || current.cores <= 0 || current.cores != prev.cores {
		return 0, false
	}
	pct := 100 * float64(current.usage-prev.usage) / float64(elapsed) / current.cores
	return min(100, pct), true
}

func readContainerCPU(root string, cpus int) (cpuSample, bool) {
	read := func(path string) string {
		b, _ := os.ReadFile(filepath.Join(root, path))
		return strings.TrimSpace(string(b))
	}
	cores := float64(cpus)
	var usage uint64
	var quota, period, cpuset string
	if stat := read("cpu.stat"); stat != "" {
		found := false
		for line := range strings.SplitSeq(stat, "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 || fields[0] != "usage_usec" {
				continue
			}
			us, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil || us > ^uint64(0)/1000 {
				return cpuSample{}, false
			}
			usage = us * 1000
			found = true
			break
		}
		if !found {
			return cpuSample{}, false
		}
		if maxCPU := read("cpu.max"); maxCPU != "" {
			fields := strings.Fields(maxCPU)
			if len(fields) != 2 {
				return cpuSample{}, false
			}
			quota, period = fields[0], fields[1]
		}
		cpuset = read("cpuset.cpus.effective")
	} else {
		// cgroup v1 can mount cpu and cpuacct separately or together.
		var counter string
		for _, dir := range []string{"cpuacct/", "cpu,cpuacct/", "cpuacct,cpu/"} {
			if counter = read(dir + "cpuacct.usage"); counter != "" {
				break
			}
		}
		ns, err := strconv.ParseUint(counter, 10, 64)
		if err != nil {
			return cpuSample{}, false
		}
		usage = ns
		for _, dir := range []string{"cpu/", "cpu,cpuacct/", "cpuacct,cpu/"} {
			if quota = read(dir + "cpu.cfs_quota_us"); quota != "" {
				period = read(dir + "cpu.cfs_period_us")
				break
			}
		}
		cpuset = read("cpuset/cpuset.cpus")
	}
	if quota != "" && quota != "max" && quota != "-1" {
		q, e1 := strconv.ParseUint(quota, 10, 64)
		p, e2 := strconv.ParseUint(period, 10, 64)
		if e1 != nil || e2 != nil || q == 0 || p == 0 {
			return cpuSample{}, false
		}
		cores = min(cores, float64(q)/float64(p))
	}
	if cpuset != "" {
		count := 0
		for span := range strings.SplitSeq(cpuset, ",") {
			a, b, ranged := strings.Cut(span, "-")
			lo, err := strconv.Atoi(a)
			if err != nil || lo < 0 {
				return cpuSample{}, false
			}
			hi := lo
			if ranged {
				hi, err = strconv.Atoi(b)
				if err != nil || hi < lo {
					return cpuSample{}, false
				}
			}
			count += hi - lo + 1
		}
		cores = min(cores, float64(count))
	}
	return cpuSample{usage: usage, cores: cores}, cores > 0
}
