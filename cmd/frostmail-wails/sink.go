package main

import (
	"errors"
	"net"
	"time"
)

// The app's pages come from the app itself and maild is reached by the
// shell, so nothing a web view shows needs a remote connection. A link's
// press or a hint such as <link rel="preconnect"> can still open a connection
// where no policy of the page's or handler of the shell's is asked first.
// Each web view gets a proxy for every address, including loopback: the
// sink closes connections it receives and forwards nothing. That does
// not prevent DNS questions an engine sends outside the proxy (ADR-0071).

// sink is that listener.
type sink struct {
	ln net.Listener
}

// openSink listens at a loopback port the system picks, and gives each
// connection to take, which closes it. A nil take closes the connection at
// once; the live tests' observer is a take that reads what was asked first.
func openSink(take func(net.Conn)) (*sink, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	if take == nil {
		take = func(c net.Conn) { _ = c.Close() }
	}
	go func() {
		for {
			c, err := ln.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err != nil {
				// A failure that lasts (no descriptor left) must not spin.
				time.Sleep(50 * time.Millisecond)
				continue
			}
			go take(c)
		}
	}()
	return &sink{ln: ln}, nil
}

// proxy is the sink as a proxy's address.
func (s *sink) proxy() string { return "http://" + s.ln.Addr().String() }
