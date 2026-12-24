package terminal

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveStartWorkingDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-dir.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	const fallback = "/fallback"
	cases := []struct {
		name string
		req  string
		want string
	}{
		{name: "empty uses fallback", req: "", want: fallback},
		{name: "whitespace uses fallback", req: "   ", want: fallback},
		{name: "nul byte uses fallback", req: dir + "\x00bad", want: fallback},
		{name: "missing path uses fallback", req: filepath.Join(dir, "missing"), want: fallback},
		{name: "file path uses fallback", req: file, want: fallback},
		{name: "valid dir trimmed", req: "  " + dir + "  ", want: dir},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveStartWorkingDir(tc.req, fallback); got != tc.want {
				t.Fatalf("resolveStartWorkingDir(%q, %q) = %q, want %q", tc.req, fallback, got, tc.want)
			}
		})
	}
}
