package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, srv *httptest.Server, path string) (int, string) {
	t.Helper()
	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("GET %s: reading body: %v", path, err)
	}
	return resp.StatusCode, string(body)
}

func TestRoutes(t *testing.T) {
	terminal := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("terminal"))
	})
	srv := httptest.NewServer(newHandler(terminal))
	defer srv.Close()

	tests := []struct {
		path     string
		status   int
		contains string
	}{
		{"/healthz", http.StatusOK, "ok"},
		{"/", http.StatusOK, "Hello World"},
		{"/terminal/ws", http.StatusOK, "terminal"},
		{"/static/app.js", http.StatusOK, "terminal/ws"},
		{"/static/style.css", http.StatusOK, "#terminal"},
		{"/static/vendor/xterm/xterm.js", http.StatusOK, "Terminal"},
		{"/static/vendor/xterm/xterm.css", http.StatusOK, ".xterm"},
		{"/static/vendor/xterm/addon-fit.js", http.StatusOK, "FitAddon"},
		{"/nope", http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		status, body := get(t, srv, tt.path)
		if status != tt.status {
			t.Errorf("GET %s: status %d, want %d", tt.path, status, tt.status)
		}
		if !strings.Contains(body, tt.contains) {
			t.Errorf("GET %s: body does not contain %q", tt.path, tt.contains)
		}
	}
}

// Behind the Che gateway the page lives under a path prefix, so it must not
// reference anything by absolute path.
func TestIndexUsesRelativeURLs(t *testing.T) {
	srv := httptest.NewServer(newHandler(http.NotFoundHandler()))
	defer srv.Close()

	_, body := get(t, srv, "/")
	for _, attr := range []string{`href="/`, `src="/`} {
		if strings.Contains(body, attr) {
			t.Errorf("index.html contains an absolute URL (%s...)", attr)
		}
	}
}
