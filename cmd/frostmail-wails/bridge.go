package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/conn"
)

// bridgeStream is the Wails stream a window opens for its connection to
// maild (frontend/src/rpc/transport/wails.ts).
const bridgeStream = "maild"

// dialTimeout bounds one dial of maild or lodge.
const dialTimeout = 15 * time.Second

// greeting is the stream's first frame: the maild the window reached, or
// why it reached none. Every later frame is one line of maild's.
type greeting struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitzero"`
	// Remote says maild is behind lodge, which closes a connection that
	// sends nothing for 90 s, so the page keeps it alive.
	Remote bool `json:"remote"`
	// Lodge is the lodge address this connection reaches maild at, as
	// app.json holds it; null for maild's local socket. Two connections
	// with different values reach different mailds, whose ids are not each
	// other's.
	Lodge *string `json:"lodge"`
	// Flatpak says the app runs in its Flatpak, whose maild cannot read
	// the paths the window sees (ADR-0046, Files in the sandbox).
	Flatpak bool `json:"flatpak"`
}

// errChanged refuses a connection that followed a choice of maild which a
// change of mode has since replaced: the window connects again.
var errChanged = errors.New("the app changed its maild; connect again")

// handleMaild is one window's connection: a line bridge between the page
// and maild's socket, or lodge's /app/mail/api for a maild behind lodge
// (docs/design/desktop.md, On a maild behind lodge). It never parses a
// line: JSON-RPC lives in the page, so the bridge cannot drift from the
// API. The stream's end is the connection's, and either side's end ends the
// other.
func (h *host) handleMaild(c *application.StreamConn) {
	defer func() { _ = c.Close() }()
	nc, target, id, err := h.connect(c.Context())
	if err != nil {
		_ = c.SendJSON(greeting{Error: err.Error()})
		return
	}
	defer h.forget(id)
	g := greeting{OK: true, Remote: target.Remote(), Flatpak: config.InFlatpak(h.getenv)}
	if target.Lodge != nil {
		origin := target.Lodge.String()
		g.Lodge = &origin
	}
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
	// or a read failed. The app's own ends (a closed window, a change of
	// maild) are no problem, and lodge's losses are the network's.
	if err != nil && !target.Remote() && c.Context().Err() == nil && !h.ended(id) && h.socketLost != nil {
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

// connect dials the maild the app is set to reach and keeps the connection
// until forget, unless a change of mode has passed the choice it followed.
func (h *host) connect(ctx context.Context) (net.Conn, conn.Target, uint64, error) {
	h.mode.RLock()
	target, err := conn.TargetFrom(h.getenv)
	generation := h.generation.Load()
	h.mode.RUnlock()
	if err != nil {
		return nil, conn.Target{}, 0, err
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	nc, err := conn.DialLines(dctx, target)
	if err != nil {
		return nil, conn.Target{}, 0, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.generation.Load() != generation {
		_ = nc.Close()
		return nil, conn.Target{}, 0, errChanged
	}
	h.nextID++
	id := h.nextID
	h.conns[id] = func() { _ = nc.Close() }
	return nc, target, id, nil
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
// session then reconnects: the app switched maild, or is quitting.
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

// connection says which maild the app is set to reach, without connecting.
func (h *host) connection() (greeting, error) {
	h.mode.RLock()
	target, err := conn.TargetFrom(h.getenv)
	h.mode.RUnlock()
	if err != nil {
		return greeting{}, err
	}
	g := greeting{OK: true, Remote: target.Remote(), Flatpak: config.InFlatpak(h.getenv)}
	if target.Lodge != nil {
		origin := target.Lodge.String()
		g.Lodge = &origin
	}
	return g, nil
}
