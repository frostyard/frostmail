package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/conn"
)

// bridgeStream is the Wails stream a window opens for its connection to
// maild (frontend/src/rpc/transport/wails.ts).
const bridgeStream = "maild"

// dialTimeout bounds one dial of maild.
const dialTimeout = 15 * time.Second

var errStoreTooNew = errors.New("mail store was written by a newer Frostmail")

// greeting is the stream's first frame: the maild the window reached, or
// why it reached none. Every later frame is one line of maild's.
type greeting struct {
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitzero"`
	StoreTooNew bool   `json:"storeTooNew,omitzero"`
	// ServerMode says app.json still selects a server (ADR-0085).
	ServerMode bool `json:"serverMode,omitzero"`
	// Flatpak says the app runs in its Flatpak, whose maild cannot read
	// the paths the window sees (ADR-0046, Files in the sandbox).
	Flatpak bool `json:"flatpak"`
}

// handleMaild bridges one window's stream to the local Unix socket. It
// never parses a line: JSON-RPC lives in the page. Either side's end
// ends the other.
func (h *host) handleMaild(c *application.StreamConn) {
	defer func() { _ = c.Close() }()
	nc, id, err := h.connect(c.Context())
	if err != nil {
		_ = c.SendJSON(greeting{
			Error: err.Error(), StoreTooNew: errors.Is(err, errStoreTooNew), ServerMode: errors.Is(err, config.ErrServerMode),
		})
		return
	}
	defer h.forget(id)
	g := greeting{OK: true, Flatpak: config.InFlatpak(h.getenv)}
	if err := c.SendJSON(g); err != nil {
		return
	}
	go func() { // the page's lines to maild
		for {
			line, err := c.Receive()
			if err != nil {
				_ = nc.Close()
				return
			}
			if _, err := nc.Write(append(line, '\n')); err != nil {
				return
			}
		}
	}()
	err = pump(nc, c.Send)
	// The shell lost maild's local socket under a window: maild closed it,
	// or a read failed. A window closing or the app quitting is expected.
	if err != nil && c.Context().Err() == nil && !h.ended(id) && h.socketLost != nil {
		h.socketLost(err)
	}
}

// pump hands each line maild writes to send, without its newline, until the
// connection ends. It returns nil when the page stopped listening, and
// otherwise why reading maild ended: io.EOF when maild closed the socket.
func pump(r io.Reader, send func([]byte) error) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadBytes('\n')
		if line = bytes.TrimRight(line, "\r\n"); len(line) > 0 {
			if serr := send(line); serr != nil {
				return nil
			}
		}
		if err != nil {
			return err
		}
	}
}

// connect dials the local socket and keeps the connection until forget.
func (h *host) connect(ctx context.Context) (net.Conn, uint64, error) {
	socket, err := conn.Socket(h.getenv)
	if err != nil {
		return nil, 0, err
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	nc, err := api.DialConn(dctx, socket)
	if err != nil {
		if (errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)) && storeTooNew(socket) {
			return nil, 0, errStoreTooNew
		}
		return nil, 0, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped.Load() {
		_ = nc.Close()
		return nil, 0, net.ErrClosed
	}
	h.nextID++
	id := h.nextID
	h.conns[id] = func() { _ = nc.Close() }
	return nc, id, nil
}

// storeTooNew reports a startup refusal without opening the mail database.
func storeTooNew(socket string) bool {
	info, err := os.Lstat(config.StoreTooNewMarker(socket))
	return err == nil && info.Mode().IsRegular() && info.Size() == 0
}

// forget drops a connection that ended, and closes it.
func (h *host) forget(id uint64) {
	h.mu.Lock()
	end := h.conns[id]
	delete(h.conns, id)
	h.mu.Unlock()
	if end != nil {
		end()
	}
}

// ended reports whether the app itself ended the connection (closeConnections).
func (h *host) ended(id uint64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, open := h.conns[id]
	return !open
}

// closeConnections ends every window's connection, which each window's
// session will no longer use: the app is quitting.
func (h *host) closeConnections() {
	h.mu.Lock()
	ends := make([]func(), 0, len(h.conns))
	for id, end := range h.conns {
		ends = append(ends, end)
		delete(h.conns, id)
	}
	h.mu.Unlock()
	for _, end := range ends {
		end()
	}
}
