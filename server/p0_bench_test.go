package server

import (
	"strings"
	"testing"
)

func BenchmarkGzipBytes(b *testing.B) {
	payload := []byte(`{"jsonrpc":"2.0","method":"agent.report","params":{"report":{"cpu":{"usage":12.34},"ram":{"total":8589934592,"used":2147483648},"swap":{"total":2147483648,"used":0},"load":{"load1":0.42,"load5":0.35,"load15":0.28},"disk":{"total":42949672960,"used":10737418240},"network":{"up":123456,"down":654321,"totalUp":987654321,"totalDown":1234567890},"connections":{"tcp":42,"udp":7},"uptime":86400,"process":123,"message":"` + strings.Repeat("ok", 10) + `"}}}`)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := gzipBytes(payload)
		if err != nil {
			b.Fatal(err)
		}
		if len(out) == 0 {
			b.Fatal("empty gzip output")
		}
	}
}
