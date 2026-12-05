// Browser side of che-webapp: the Hello World page and its terminal.
//
// Protocol (see internal/terminal/pty.go): binary WebSocket messages carry
// raw terminal bytes in both directions, text messages carry JSON control
// messages such as {"type":"resize","cols":120,"rows":40}.
(function () {
  'use strict';

  const hello = document.getElementById('hello');
  const view = document.getElementById('terminal-view');
  const container = document.getElementById('terminal');
  const statusEl = document.getElementById('status');
  const openButton = document.getElementById('open-terminal');
  const closeButton = document.getElementById('close-terminal');
  const reconnectButton = document.getElementById('reconnect');

  const encoder = new TextEncoder();
  let term = null;
  let fitAddon = null;
  let socket = null;

  function setStatus(state) {
    statusEl.dataset.state = state;
    statusEl.textContent = state;
    reconnectButton.hidden = state !== 'disconnected';
  }

  function connected() {
    return socket !== null && socket.readyState === WebSocket.OPEN;
  }

  // Resolved against the page URL so it keeps working behind the path
  // prefix the Che gateway serves the page from.
  function socketUrl() {
    const url = new URL('terminal/ws', document.baseURI);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    url.searchParams.set('cols', term.cols);
    url.searchParams.set('rows', term.rows);
    return url;
  }

  function createTerminal() {
    term = new Terminal({
      cursorBlink: true,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
      fontSize: 14,
      scrollback: 5000,
      theme: { background: '#11151c', foreground: '#d7dce5' },
    });
    fitAddon = new FitAddon.FitAddon();
    term.loadAddon(fitAddon);
    term.open(container);
    fitAddon.fit();

    term.onData(function (data) {
      if (connected()) {
        socket.send(encoder.encode(data));
      } else if (socket === null && data === '\r') {
        connect(); // Enter restarts an ended session.
      }
    });
    // Non-UTF-8 input (certain mouse reports): one byte per character.
    term.onBinary(function (data) {
      if (connected()) {
        socket.send(Uint8Array.from(data, function (c) { return c.charCodeAt(0); }));
      }
    });
    term.onResize(function (size) {
      if (connected()) {
        socket.send(JSON.stringify({ type: 'resize', cols: size.cols, rows: size.rows }));
      }
    });

    // Keep the terminal grid in sync with the size of its container.
    let pending = false;
    new ResizeObserver(function () {
      if (pending || view.hidden) {
        return;
      }
      pending = true;
      requestAnimationFrame(function () {
        pending = false;
        if (!view.hidden) {
          fitAddon.fit();
        }
      });
    }).observe(container);
  }

  function connect() {
    term.reset();
    setStatus('connecting');

    const ws = new WebSocket(socketUrl());
    ws.binaryType = 'arraybuffer';
    socket = ws;

    ws.onopen = function () {
      setStatus('connected');
      term.focus();
    };
    ws.onmessage = function (event) {
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data));
      }
    };
    ws.onclose = function (event) {
      if (socket !== ws) {
        return; // Superseded by a newer session or closed by the user.
      }
      socket = null;
      setStatus('disconnected');
      const reason = event.reason || (event.wasClean ? 'session ended' : 'connection lost');
      term.write('\r\n\x1b[2m[' + reason + ' – press Enter to reconnect]\x1b[0m\r\n');
    };
  }

  function disconnect() {
    if (socket !== null) {
      const ws = socket;
      socket = null;
      ws.close(1000);
    }
  }

  openButton.addEventListener('click', function () {
    hello.hidden = true;
    view.hidden = false;
    if (term === null) {
      createTerminal();
    } else {
      fitAddon.fit();
    }
    connect();
  });

  closeButton.addEventListener('click', function () {
    disconnect(); // Ends the shell on the server.
    view.hidden = true;
    hello.hidden = false;
    openButton.focus();
  });

  reconnectButton.addEventListener('click', function () {
    connect();
    term.focus();
  });
}());
