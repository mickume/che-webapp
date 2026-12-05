package terminal

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func newTestServer(t *testing.T) string {
	t.Helper()
	// A plain sh keeps the test independent of the developer's shell setup.
	t.Setenv("SHELL", "/bin/sh")
	srv := httptest.NewServer(NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dial(t *testing.T, url string, header http.Header) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		t.Fatalf("dial %s: %v", url, err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func send(t *testing.T, conn *websocket.Conn, msgType int, data string) {
	t.Helper()
	if err := conn.WriteMessage(msgType, []byte(data)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// readUntil collects terminal output until it contains want.
func readUntil(t *testing.T, conn *websocket.Conn, want string) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var output strings.Builder
	for !strings.Contains(output.String(), want) {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("waiting for %q: %v\noutput so far: %q", want, err, output.String())
		}
		output.Write(data)
	}
}

func TestShellRoundTrip(t *testing.T) {
	conn := dial(t, newTestServer(t), nil)

	// The arithmetic makes sure we match the command's output, not the
	// terminal echoing back what we typed.
	send(t, conn, websocket.BinaryMessage, "echo che-$((40+2))\n")
	readUntil(t, conn, "che-42")
}

func TestInitialSizeAndResize(t *testing.T) {
	conn := dial(t, newTestServer(t)+"/?cols=100&rows=30", nil)

	send(t, conn, websocket.BinaryMessage, "stty size\n")
	readUntil(t, conn, "30 100")

	send(t, conn, websocket.TextMessage, `{"type":"resize","cols":132,"rows":43}`)
	send(t, conn, websocket.BinaryMessage, "stty size\n")
	readUntil(t, conn, "43 132")
}

func TestConnectionClosesWhenShellExits(t *testing.T) {
	conn := dial(t, newTestServer(t), nil)

	send(t, conn, websocket.BinaryMessage, "exit\n")
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		_, _, err := conn.ReadMessage()
		if err == nil {
			continue
		}
		if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
			t.Fatalf("want normal closure, got %v", err)
		}
		if !strings.Contains(err.Error(), "shell exited") {
			t.Fatalf("want close reason %q, got %v", "shell exited", err)
		}
		return
	}
}

func TestCrossOriginHandshakeIsRejected(t *testing.T) {
	url := newTestServer(t)

	_, resp, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {"https://evil.example"}})
	if err == nil {
		t.Fatal("cross-origin handshake succeeded")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %v (err: %v)", resp, err)
	}
}

func TestSameOrigin(t *testing.T) {
	tests := []struct {
		name      string
		host      string
		origin    string
		forwarded []string
		want      bool
	}{
		{name: "no origin (not a browser)", host: "localhost:3100", want: true},
		{name: "same host", host: "localhost:3100", origin: "http://localhost:3100", want: true},
		{name: "same host, different case", host: "che.example.com", origin: "https://Che.Example.com", want: true},
		{name: "other host", host: "che.example.com", origin: "https://evil.example", want: false},
		{name: "other port", host: "localhost:3100", origin: "http://localhost:8080", want: false},
		{name: "opaque origin", host: "localhost:3100", origin: "null", want: false},
		{name: "forwarded host", host: "127.0.0.1:3100", origin: "https://che.example.com",
			forwarded: []string{"che.example.com"}, want: true},
		{name: "forwarded host list", host: "127.0.0.1:3100", origin: "https://che.example.com",
			forwarded: []string{"che.example.com, gateway.internal"}, want: true},
		{name: "forwarded host mismatch", host: "127.0.0.1:3100", origin: "https://evil.example",
			forwarded: []string{"che.example.com"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/terminal/ws", nil)
			r.Host = tt.host
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			for _, f := range tt.forwarded {
				r.Header.Add("X-Forwarded-Host", f)
			}
			if got := sameOrigin(r); got != tt.want {
				t.Errorf("sameOrigin() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestShellPathSkipsUnusableShells(t *testing.T) {
	for _, shell := range []string{"", "/sbin/nologin", "/bin/false", "/does/not/exist"} {
		t.Setenv("SHELL", shell)
		if got := shellPath(); got == shell {
			t.Errorf("SHELL=%q: shellPath() returned the unusable shell", shell)
		}
	}
	t.Setenv("SHELL", "/bin/sh")
	if got := shellPath(); got != "/bin/sh" {
		t.Errorf("SHELL=/bin/sh: shellPath() = %q", got)
	}
}

func TestWorkDirPrefersProject(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	t.Setenv("PROJECT_SOURCE", project)
	t.Setenv("PROJECTS_ROOT", "")
	t.Setenv("HOME", home)
	if got := workDir(); got != project {
		t.Errorf("workDir() = %q, want %q", got, project)
	}

	t.Setenv("PROJECT_SOURCE", "/does/not/exist")
	if got := workDir(); got != home {
		t.Errorf("workDir() = %q, want %q", got, home)
	}
}

// Closing the connection must end the shell promptly (by SIGHUP), without
// having to fall back to killing it after killGrace.
func TestShellEndsWhenConnectionCloses(t *testing.T) {
	url := newTestServer(t)
	pidFile := t.TempDir() + "/pid"

	conn := dial(t, url, nil)
	send(t, conn, websocket.BinaryMessage, "echo $$ > "+pidFile+"; echo re''ady\n")
	readUntil(t, conn, "ready")
	pid, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	proc := "/proc/" + strings.TrimSpace(string(pid))
	if _, err := os.Stat(proc); err != nil {
		t.Skipf("cannot observe the shell process: %v", err)
	}

	conn.Close()
	deadline := time.Now().Add(killGrace / 2)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(proc); os.IsNotExist(err) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("shell %s still running %v after the connection was closed", proc, killGrace/2)
}
