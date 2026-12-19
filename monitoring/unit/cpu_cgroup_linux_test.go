package monitoring

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestContainerCPUFiles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		cores float64
	}{
		{"v2 fractional quota", map[string]string{"cpu.stat": "user_usec 10\nusage_usec 250000\n", "cpu.max": "50000 100000", "cpuset.cpus.effective": "0-3,8"}, .5},
		{"v2 cpuset", map[string]string{"cpu.stat": "usage_usec 250000", "cpu.max": "max 100000", "cpuset.cpus.effective": "0-1,8"}, 3},
		{"v1 split", map[string]string{"cpuacct/cpuacct.usage": "250000000", "cpu/cpu.cfs_quota_us": "200000", "cpu/cpu.cfs_period_us": "100000"}, 2},
		{"v1 combined", map[string]string{"cpu,cpuacct/cpuacct.usage": "250000000", "cpu,cpuacct/cpu.cfs_quota_us": "-1"}, 4},
		{"missing", nil, 0},
		{"bad counter", map[string]string{"cpu.stat": "usage_usec -2"}, 0},
		{"bad quota", map[string]string{"cpu.stat": "usage_usec 250000", "cpu.max": "10000 0"}, 0},
		{"bad cpuset", map[string]string{"cpu.stat": "usage_usec 250000", "cpuset.cpus.effective": "8-3"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, value := range tc.files {
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			sample, ok := readContainerCPU(root, 4)
			if ok != (tc.cores > 0) || ok && (sample.usage != 250000000 || sample.cores != tc.cores) {
				t.Fatalf("sample %+v, ok=%v", sample, ok)
			}
		})
	}
}

func TestContainerCPUInterval(t *testing.T) {
	var sampler cpuSampler
	now := time.Now()
	for i, tc := range []struct {
		usage       uint64
		cores, want float64
		valid       bool
	}{
		{100, .5, 0, false}, {250000100, .5, 50, true}, {250000100, .5, 0, true},
		{1050000100, .5, 100, true}, {100, .5, 0, false}, {110, 2, 0, false}, {1000000110, 2, 50, true},
	} {
		v, ok := sampler.update(cpuSample{at: now.Add(time.Duration(i) * time.Second), usage: tc.usage, cores: tc.cores})
		if ok != tc.valid || v != tc.want {
			t.Fatalf("sample %d = %v, %v", i, v, ok)
		}
	}
}
