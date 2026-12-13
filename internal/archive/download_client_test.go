package archive

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDownloadHTTPClientUsesStallTimeoutNotTotalTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow": // keeps moving, total time well over the timeout
			for i := 0; i < 8; i++ {
				_, _ = w.Write([]byte("x"))
				w.(http.Flusher).Flush()
				time.Sleep(60 * time.Millisecond)
			}
		case "/stall":
			_, _ = w.Write([]byte("x"))
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		case "/headers":
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}
	}))
	defer srv.Close()
	c, err := DownloadHTTPClient("", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()

	resp, err := c.Get(srv.URL + "/slow")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != strings.Repeat("x", 8) {
		t.Fatalf("slow but moving download failed: %q %v", body, err)
	}

	resp, err = c.Get(srv.URL + "/stall")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err == nil || time.Since(start) > time.Second || NetworkError(err).Error() != "请求超时，请检查网络或代理" {
		t.Fatalf("stalled download not reported as timeout: %v after %v", err, time.Since(start))
	}

	start = time.Now()
	if _, err = c.Get(srv.URL + "/headers"); err == nil || time.Since(start) > time.Second || NetworkError(err).Error() != "请求超时，请检查网络或代理" {
		t.Fatalf("missing response headers not bounded: %v after %v", err, time.Since(start))
	}
}
