package main

import (
	"errors"
	"net"
	"time"
)

// The web view has no route to the network (ADR-0071). The app's pages
// come from the app itself and maild is reached by the shell, so nothing a
// web view shows needs a connection. Some of what a page can do opens one
// all the same, where no policy of the page's and no handler of the shell's
// is asked first: a link's press, and a hint of the page's such as
// <link rel="preconnect">. So each web view is given a proxy for every
// address, loopback's too, and the proxy is the sink: a listener of the
// app's own that closes every connection and sends nothing on.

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

// sinkArguments are the browser arguments that give a Chromium web view
// the proxy for every address: "<-loopback>" takes away the rule that
// loopback addresses go past a proxy.
func sinkArguments(proxy string) []string {
	return []string{"--proxy-server=" + proxy, "--proxy-bypass-list=<-loopback>"}
}
