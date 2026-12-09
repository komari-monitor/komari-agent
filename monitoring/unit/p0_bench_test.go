package monitoring

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkUnitCpu(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = Cpu()
	}
}

func BenchmarkUnitCpuUsage(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = CpuUsage()
	}
}

func BenchmarkCountProcNetFile(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "tcp")
	var sb strings.Builder
	sb.WriteString("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n")
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&sb, "%4d: 0100007F:64AE 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 %d 1 0000000000000000 100 0 0 10 0\n", i, 10000+i)
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := countProcNetFile(path)
		if err != nil {
			b.Fatal(err)
		}
		if n != 2000 {
			b.Fatalf("got %d, want 2000", n)
		}
	}
}

func BenchmarkProcessCount(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if n := ProcessCount(); n <= 0 {
			b.Fatalf("expected > 0 processes, got %d", n)
		}
	}
}
