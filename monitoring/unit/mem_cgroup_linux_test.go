//go:build linux

package monitoring

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContainerMemoryFiles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  RamInfo
	}{
		{"v2", map[string]string{"memory.max": "4294967296\n", "memory.current": "210763776\n"}, RamInfo{Total: 4 << 30, Used: 201 << 20, Mode: "cgroup"}},
		{"v1", map[string]string{"memory/memory.limit_in_bytes": "536870912", "memory/memory.usage_in_bytes": "0"}, RamInfo{Total: 512 << 20, Mode: "cgroup"}},
		{"unlimited v2", map[string]string{"memory.max": "max", "memory.current": "3"}, RamInfo{}},
		{"unlimited v1", map[string]string{"memory/memory.limit_in_bytes": "9223372036854771712", "memory/memory.usage_in_bytes": "3"}, RamInfo{}},
		{"missing", nil, RamInfo{}},
		{"missing usage", map[string]string{"memory.max": "100", "memory/memory.usage_in_bytes": "42"}, RamInfo{}},
		{"zero limit", map[string]string{"memory.max": "0", "memory.current": "0"}, RamInfo{}},
		{"bad limit", map[string]string{"memory.max": "bad", "memory.current": "5"}, RamInfo{}},
		{"bad counter", map[string]string{"memory.max": "100", "memory.current": "-1"}, RamInfo{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, value := range tc.files {
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(value), 0644); err != nil {
					t.Fatal(err)
				}
			}
			got, ok := readContainerMemory(root)
			if got != tc.want || ok != (tc.want.Total != 0) {
				t.Fatalf("got %+v, ok=%v, want %+v", got, ok, tc.want)
			}
		})
	}
}
