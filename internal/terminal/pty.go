// Package terminal bridges a WebSocket connection to a shell running on a
// pseudo-terminal (PTY).
//
// Wire protocol, kept deliberately small:
//
//   - binary messages, client -> server: raw bytes typed by the user
//   - binary messages, server -> client: raw bytes written by the shell
//   - text messages, client -> server: JSON control messages, currently only
//     {"type":"resize","cols":120,"rows":40}
//
// The initial terminal size can be passed as ?cols=&rows= query parameters so
// the shell starts with the right dimensions.
//
// Every connection gets its own shell. The shell is terminated when the
// connection goes away, and the connection is closed when the shell exits.
package terminal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
)

const (
	defaultCols  = 80
	defaultRows  = 24
	maxDimension = 1000

	// Pings keep idle connections alive through proxies and let us notice
	// (and clean up after) clients that vanished without closing.
	pingPeriod = 30 * time.Second
	pongWait   = 75 * time.Second
	writeWait  = 10 * time.Second

	// How long to wait for the peer to acknowledge our close frame, and for
	// the shell to exit after SIGHUP before it is killed.
	closeGrace = 2 * time.Second
	killGrace  = 3 * time.Second

	// Upper bound for a single client message (e.g. a large paste).
	maxMessageSize = 8 << 20
)

// Handler upgrades HTTP requests to WebSocket connections and attaches each
// of them to a new shell.
type Handler struct {
	logger   *slog.Logger
	upgrader websocket.Upgrader
}

// NewHandler returns a ready to use terminal handler.
func NewHandler(logger *slog.Logger) *Handler {
	return &Handler{
		logger: logger,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 32 * 1024,
			CheckOrigin:     sameOrigin,
		},
	}
}

type controlMessage struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		// Upgrade has already written an HTTP error response.
		h.logger.Warn("terminal: websocket upgrade failed", "err", err, "origin", r.Header.Get("Origin"))
		return
	}
	defer conn.Close()

	shell := shellPath()
	cmd := exec.Command(shell)
	cmd.Dir = workDir()
	cmd.Env = shellEnv(shell)

	query := r.URL.Query()
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Cols: dimension(query.Get("cols"), defaultCols),
		Rows: dimension(query.Get("rows"), defaultRows),
	})
	if err != nil {
		h.logger.Error("terminal: failed to start shell", "shell", shell, "err", err)
		closeConn(conn, websocket.CloseInternalServerErr, "failed to start shell")
		return
	}
	log := h.logger.With("pid", cmd.Process.Pid)
	log.Info("terminal: session started", "shell", shell, "dir", cmd.Dir)

	// gorilla/websocket allows a single concurrent writer for data messages.
	var writeMu sync.Mutex
	writeBinary := func(p []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
		return conn.WriteMessage(websocket.BinaryMessage, p)
	}

	readerDone := make(chan struct{}) // closed when the client -> PTY loop ends

	// PTY -> client. Ends when the shell exits (the read fails) or when the
	// client can no longer be written to.
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if werr := writeBinary(buf[:n]); werr != nil {
					conn.Close()
					return
				}
			}
			if err != nil {
				break
			}
		}
		// The shell is gone: tell the client, give it a moment to
		// acknowledge, then drop the connection.
		closeConn(conn, websocket.CloseNormalClosure, "shell exited")
		select {
		case <-readerDone:
		case <-time.After(closeGrace):
			conn.Close()
		}
	}()

	// Keep-alive pings.
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-readerDone:
				return
			case <-ticker.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
					return
				}
			}
		}
	}()

	// Client -> PTY.
	conn.SetReadLimit(maxMessageSize)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		switch msgType {
		case websocket.BinaryMessage:
			if _, err := ptmx.Write(data); err != nil {
				log.Debug("terminal: write to pty failed", "err", err)
			}
		case websocket.TextMessage:
			var msg controlMessage
			if err := json.Unmarshal(data, &msg); err != nil {
				log.Debug("terminal: ignoring malformed control message", "err", err)
				continue
			}
			if msg.Type == "resize" && validDimension(msg.Cols) && validDimension(msg.Rows) {
				_ = pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(msg.Cols), Rows: uint16(msg.Rows)})
			}
		}
	}
	close(readerDone)

	// The client is gone (or the shell exited): hang up the terminal, like a
	// terminal emulator does when its window is closed. SIGHUP makes the
	// shell exit and pass the signal on to its jobs. Closing the PTY master
	// alone is not enough: the descriptor stays open for as long as the
	// reader goroutine above is blocked on it.
	_ = cmd.Process.Signal(syscall.SIGHUP)
	_ = ptmx.Close()
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	select {
	case <-exited:
	case <-time.After(killGrace):
		_ = cmd.Process.Kill()
		<-exited
	}
	log.Info("terminal: session ended")
}

// closeConn sends a close frame; errors are irrelevant as the connection is
// being torn down anyway.
func closeConn(conn *websocket.Conn, code int, reason string) {
	_ = conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(code, reason), time.Now().Add(writeWait))
}

// sameOrigin rejects WebSocket handshakes initiated by pages from another
// origin. Browsers attach the user's Che session cookie to cross-site
// WebSocket handshakes as well, so without this check any website the user
// visits could open a shell in their workspace.
//
// Requests without an Origin header do not come from a browser and are
// allowed. X-Forwarded-Host is honoured because the server normally runs
// behind the Che gateway; a cross-site page cannot set that header.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, value := range r.Header.Values("X-Forwarded-Host") {
		for _, host := range strings.Split(value, ",") {
			if strings.EqualFold(u.Host, strings.TrimSpace(host)) {
				return true
			}
		}
	}
	return false
}

// shellPath picks the shell to run: $SHELL if it is usable, otherwise bash,
// otherwise sh. Containers running with an arbitrary user ID (the default on
// OpenShift) often have no $SHELL at all, or one that points to nologin.
func shellPath() string {
	if shell := os.Getenv("SHELL"); usableShell(shell) {
		return shell
	}
	for _, shell := range []string{"/bin/bash", "/usr/bin/bash"} {
		if usableShell(shell) {
			return shell
		}
	}
	return "/bin/sh"
}

func usableShell(shell string) bool {
	if shell == "" {
		return false
	}
	switch filepath.Base(shell) {
	case "nologin", "false":
		return false
	}
	_, err := exec.LookPath(shell)
	return err == nil
}

// workDir returns the directory the shell starts in: the project of the
// workspace if Che told us where it is, the home directory otherwise.
func workDir() string {
	for _, key := range []string{"PROJECT_SOURCE", "PROJECTS_ROOT", "HOME"} {
		dir := os.Getenv(key)
		if dir == "" {
			continue
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return "" // inherit the server's working directory
}

// shellEnv is the server's environment, adjusted for the terminal emulator
// on the other end (xterm.js).
func shellEnv(shell string) []string {
	overrides := map[string]string{
		"TERM":      "xterm-256color",
		"COLORTERM": "truecolor",
		"SHELL":     shell,
	}
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if _, overridden := overrides[key]; !overridden {
			env = append(env, kv)
		}
	}
	for key, value := range overrides {
		env = append(env, key+"="+value)
	}
	return env
}

func validDimension(n int) bool {
	return n >= 1 && n <= maxDimension
}

// dimension parses a terminal dimension, falling back to a default for
// missing or nonsensical values.
func dimension(s string, fallback uint16) uint16 {
	n, err := strconv.Atoi(s)
	if err != nil || !validDimension(n) {
		return fallback
	}
	return uint16(n)
}
