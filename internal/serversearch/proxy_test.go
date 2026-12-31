package serversearch_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
)

type commandHold struct {
	reached chan struct{}
	release func()
}

type imapProxy struct {
	mu      sync.Mutex
	holds   map[string]func(context.Context)
	archive []string
}

func (p *imapProxy) hold(t *testing.T, command string) commandHold {
	t.Helper()
	reached, resume := make(chan struct{}), make(chan struct{})
	h := commandHold{reached: reached, release: sync.OnceFunc(func() { close(resume) })}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.holds[command] = func(ctx context.Context) {
		close(reached)
		select {
		case <-resume:
		case <-ctx.Done():
		}
	}
	t.Cleanup(h.release)
	return h
}

func (p *imapProxy) commands() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.archive...)
}

// proxyTo forwards the traffic to a real server without delaying the sync
// connection when an archive command is held (or vice versa).
func proxyTo(t *testing.T, upstream imapx.DialOptions) (*imapProxy, imapx.DialOptions) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	p := &imapProxy{holds: make(map[string]func(context.Context))}
	var wg sync.WaitGroup
	wg.Go(func() {
		var workers sync.WaitGroup
		defer workers.Wait()
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			workers.Go(func() { p.forward(ctx, client, upstream) })
		}
	})
	t.Cleanup(func() {
		cancel()
		_ = ln.Close()
		wg.Wait()
	})
	opts := upstream
	opts.Host = "127.0.0.1"
	opts.Port = ln.Addr().(*net.TCPAddr).Port
	opts.TLS = api.TLSModeInsecure
	return p, opts
}

func (p *imapProxy) forward(ctx context.Context, client net.Conn, upstream imapx.DialOptions) {
	defer client.Close()
	addr := net.JoinHostPort(upstream.Host, strconv.Itoa(upstream.Port))
	var server net.Conn
	var err error
	if upstream.TLS == api.TLSModeTLS {
		d := &tls.Dialer{Config: &tls.Config{ServerName: upstream.Host, InsecureSkipVerify: upstream.InsecureSkipVerify}}
		server, err = d.DialContext(ctx, "tcp", addr)
	} else {
		server, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { _ = server.Close(); _ = client.Close() })
	defer stop()
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(client, server)
		_ = client.Close()
	}()
	defer func() { _ = server.Close(); <-copied }()
	reader := bufio.NewReader(client)
	archive := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fields := strings.Fields(line)
		if len(fields) > 1 {
			cmd := fields[1]
			archive = archive || cmd == "EXAMINE"
			if cmd == "UID" && len(fields) > 2 {
				cmd += " " + fields[2]
			}
			p.mu.Lock()
			if archive {
				p.archive = append(p.archive, strings.TrimSpace(line))
			}
			hold := p.holds[cmd]
			delete(p.holds, cmd)
			p.mu.Unlock()
			if hold != nil {
				hold(ctx)
			}
		}
		if _, err := io.WriteString(server, line); err != nil {
			return
		}
	}
}
