package server

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	ping "github.com/prometheus-community/pro-bing"
)

func TestICMPPingerDefaultTrafficClass(t *testing.T) {
	pinger, err := ping.NewPinger("::1")
	if err != nil {
		t.Fatalf("NewPinger(::1) error: %v", err)
	}
	if tc := pinger.TrafficClass(); tc != 0 {
		t.Fatalf("default IPv6 ICMP TrafficClass = %d, want 0 (CS0)", tc)
	}
}

func TestICMPPing(t *testing.T) {
	for _, target := range []string{"127.0.0.1", "127.0.0.1:80", "::1", "[::1]", "[::1]:80"} {
		t.Run(target, func(t *testing.T) {
			if target[0] != '1' {
				l := loopbackListener(t, "tcp6")
				l.Close()
			}
			latency, err := icmpPing(target, 3*time.Second)
			if errors.Is(err, os.ErrPermission) {
				t.Skip("ICMP requires raw socket permissions")
			}
			if err != nil || latency < 0 {
				t.Fatalf("latency=%d err=%v", latency, err)
			}
		})
	}
}

func loopbackListener(t *testing.T, network string) net.Listener {
	t.Helper()
	addr := "127.0.0.1:0"
	if network == "tcp6" {
		addr = "[::1]:0"
	}
	ln, err := net.Listen(network, addr)
	if err != nil {
		if network == "tcp6" {
			t.Skipf("IPv6 loopback unavailable: %v", err)
		}
		t.Fatal(err)
	}
	return ln
}

func TestTCPPing(t *testing.T) {
	for _, network := range []string{"tcp4", "tcp6"} {
		t.Run(network, func(t *testing.T) {
			l := loopbackListener(t, network)
			defer l.Close()
			latency, err := tcpPing(l.Addr().String(), 3*time.Second)
			if err != nil || latency < 0 {
				t.Fatalf("latency=%d err=%v", latency, err)
			}
		})
	}
}

func TestHTTPPing(t *testing.T) {
	for _, network := range []string{"tcp4", "tcp6"} {
		t.Run(network, func(t *testing.T) {
			l := loopbackListener(t, network)
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/failed" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			srv.Listener.Close()
			srv.Listener = l
			srv.Start()
			defer srv.Close()
			for _, target := range []string{srv.URL, l.Addr().String()} {
				if latency, err := httpPing(target, 3*time.Second); err != nil || latency < 0 {
					t.Fatalf("latency=%d err=%v", latency, err)
				}
			}
			if _, err := httpPing(srv.URL+"/failed", 3*time.Second); err == nil {
				t.Fatal("503 should fail")
			}
		})
	}
}
