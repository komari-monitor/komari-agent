package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestGzipBytesRoundTripConcurrent(t *testing.T) {
	const workers = 16
	const iters = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers*iters)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				want := []byte(`{"worker":` + string(rune('A'+id)) + `,"msg":"hello komari agent gzip pool roundtrip"}`)
				gz, err := gzipBytes(want)
				if err != nil {
					errs <- err
					return
				}
				zr, err := gzip.NewReader(bytes.NewReader(gz))
				if err != nil {
					errs <- err
					return
				}
				got, err := io.ReadAll(zr)
				_ = zr.Close()
				if err != nil {
					errs <- err
					return
				}
				if !bytes.Equal(got, want) {
					t.Errorf("gzip round-trip mismatch: got %q, want %q", got, want)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestHTTPPingLocalServer(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	if lat, err := httpPing(okSrv.URL, time.Second); err != nil || lat < 0 {
		t.Fatalf("httpPing(200) = (%d, %v), want >=0 and nil", lat, err)
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	if _, err := httpPing(errSrv.URL, time.Second); err == nil {
		t.Fatal("httpPing(500) expected error, got nil")
	}

	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	if lat, err := httpPing(slowSrv.URL, 40*time.Millisecond); err == nil || lat != -1 {
		t.Fatalf("httpPing(timeout) = (%d, %v), want (-1, error)", lat, err)
	}
}
