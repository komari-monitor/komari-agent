//go:build !windows
// +build !windows

package monitoring

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsAllASCIIDigits(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"", false},
		{"0", true},
		{"12345", true},
		{"12a", false},
		{"-1", false},
		{"self", false},
	} {
		if got := isAllASCIIDigits(tc.in); got != tc.want {
			t.Errorf("isAllASCIIDigits(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestProcessCountLinux(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"1", "42", "999", "self", "cpuinfo", "12x"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	prev := flags.HostProc
	flags.HostProc = dir
	t.Cleanup(func() { flags.HostProc = prev })

	if got := processCountLinux(); got != 3 {
		t.Fatalf("processCountLinux() = %d, want 3", got)
	}
}
