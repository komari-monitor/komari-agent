package update

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func BenchmarkDownloadAsset4MB(b *testing.B) {
	oldEnv := ""
	b.Setenv("GITHUB_TOKEN", oldEnv)
	payload := bytes.Repeat([]byte("komari-agent-binary-chunk-"), (4<<20)/26+1)[:4<<20]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	asset := githubReleaseAsset{
		Name:               "komari-agent-linux-amd64",
		Size:               len(payload),
		BrowserDownloadURL: srv.URL,
	}
	client := srv.Client()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := downloadAsset(client, "owner", "repo", asset)
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != len(payload) {
			b.Fatalf("len=%d want=%d", len(got), len(payload))
		}
	}
}

func BenchmarkDownloadAssetToTempFile4MB(b *testing.B) {
	b.Setenv("GITHUB_TOKEN", "")
	payload := bytes.Repeat([]byte("komari-agent-binary-chunk-"), (4<<20)/26+1)[:4<<20]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	asset := githubReleaseAsset{
		Name:               "komari-agent-linux-amd64",
		Size:               len(payload),
		BrowserDownloadURL: srv.URL,
	}
	client := srv.Client()
	dir := b.TempDir()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f, p, _, err := downloadAssetToTempFile(client, "owner", "repo", asset, dir)
		if err != nil {
			b.Fatal(err)
		}
		_ = f.Close()
		_ = os.Remove(p)
	}
}
