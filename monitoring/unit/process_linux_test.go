//go:build !windows
// +build !windows

package monitoring

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProcessCountLinuxFakeProc(t *testing.T) {
	fakeProc := t.TempDir()
	for _, dir := range []string{"1", "42", "1234", "99999", "self", "thread-self", "12a", "a12", "sys"} {
		if err := os.Mkdir(filepath.Join(fakeProc, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"cpuinfo", "meminfo", "007"} {
		if err := os.WriteFile(filepath.Join(fakeProc, file), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	oldHostProc := flags.HostProc
	flags.HostProc = fakeProc
	t.Cleanup(func() { flags.HostProc = oldHostProc })

	// 1, 42, 1234, 99999, 007 => 5 all-digit entries (same as ParseInt behavior on /proc)
	if got := processCountLinux(); got != 5 {
		t.Fatalf("processCountLinux() = %d, want 5", got)
	}
}

func TestIsAllASCIIDigits(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"0", true},
		{"123456", true},
		{"12a", false},
		{"-1", false},
		{"+1", false},
		{"self", false},
	}
	for _, tt := range tests {
		if got := isAllASCIIDigits(tt.in); got != tt.want {
			t.Errorf("isAllASCIIDigits(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}
