//go:build integration && linux

package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// dnsQuestion reads the single, uncompressed question sent by the stub
// resolver. Return NXDOMAIN for every name; nothing is forwarded.
func dnsQuestion(packet []byte) (name string, reply []byte) {
	if len(packet) < 12 || packet[2]&0xf8 != 0 || binary.BigEndian.Uint16(packet[4:6]) != 1 {
		return "", nil
	}
	var labels []string
	i := 12
	for i < len(packet) {
		n := int(packet[i])
		i++
		if n == 0 {
			if len(labels) == 0 || i+4 > len(packet) {
				break
			}
			reply = make([]byte, i+4)
			copy(reply, packet[:6])
			reply[2] |= 0x80 // response
			reply[3] = 0x83  // recursion available, NXDOMAIN
			copy(reply[12:], packet[12:i+4])
			return strings.ToLower(strings.Join(labels, ".")), reply
		}
		if n > 63 || i+n > len(packet) {
			break
		}
		labels = append(labels, string(packet[i:i+n]))
		i += n
	}
	return "", nil
}

// observeLiveDNS listens on the namespace's resolver address, not at the
// web view's proxy. That includes UDP and TCP questions from child processes.
func observeLiveDNS(t *testing.T, control string) (count func(string) int, seenControl <-chan struct{}) {
	t.Helper()
	const resolver = "127.0.0.1:53"
	udp, err := net.ListenPacket("udp4", resolver)
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp4", resolver)
	if err != nil {
		_ = udp.Close()
		t.Fatal(err)
	}
	var mu sync.Mutex
	counts := map[string]int{}
	observed := make(chan struct{})
	answer := func(packet []byte) []byte {
		name, reply := dnsQuestion(packet)
		if reply != nil {
			mu.Lock()
			counts[name]++
			if name == control && counts[name] == 1 {
				close(observed)
			}
			mu.Unlock()
		}
		return reply
	}
	var serve sync.WaitGroup
	serve.Go(func() {
		buf := make([]byte, 65535)
		for {
			n, peer, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			if reply := answer(buf[:n]); reply != nil {
				_, _ = udp.WriteTo(reply, peer)
			}
		}
	})
	serve.Go(func() {
		for {
			conn, err := tcp.Accept()
			if err != nil {
				return
			}
			answerLiveDNSTCP(conn, answer)
		}
	})
	t.Cleanup(func() {
		_ = udp.Close()
		_ = tcp.Close()
		serve.Wait()
	})
	return func(name string) int {
		mu.Lock()
		defer mu.Unlock()
		return counts[name]
	}, observed
}

func answerLiveDNSTCP(conn net.Conn, answer func([]byte) []byte) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	for {
		var size [2]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			return
		}
		packet := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(conn, packet); err != nil {
			return
		}
		if reply := answer(packet); reply != nil {
			binary.BigEndian.PutUint16(size[:], uint16(len(reply)))
			if _, err := conn.Write(append(size[:], reply...)); err != nil {
				return
			}
		}
	}
}

func TestWebKitDNS(t *testing.T) {
	if os.Getenv("FROSTMAIL_LIVE_DNS") != "1" {
		t.Fatal("run with make wails-live (the private resolver is required)")
	}
	if skip := os.Getenv("FROSTMAIL_LIVE_SKIP"); strings.Contains(skip, "proxy") || strings.Contains(skip, "csp") {
		t.Skip("the DNS test requires the app's normal policy and sink")
	}
	ready(t)
	var nonce [8]byte
	rand.Read(nonce[:])
	suffix := "." + hex.EncodeToString(nonce[:]) + ".test"
	frameHint, frameLink := "reader-hint"+suffix, "reader-link"+suffix
	appHint, appLink := "app-hint"+suffix, "app-link"+suffix
	control := "control" + suffix
	count, seenControl := observeLiveDNS(t, control)
	t.Cleanup(liveDNSControl(control))
	select {
	case <-seenControl:
	case <-time.After(20 * time.Second):
		t.Fatal("the resolver did not see WebKit's control lookup")
	}

	markup := func(hint, link string) string {
		return fmt.Sprintf(`<link rel="dns-prefetch" href="https://%s/"><a href="https://%s/">link</a>`, hint, link)
	}
	t.Cleanup(func() {
		ask(t, `document.querySelectorAll('iframe[data-live],#live-dns').forEach(n=>n.remove()); return true;`)
	})
	// Use the reader's sandbox and inherited CSP but not maild's sanitizer,
	// which would remove the hint before it could exercise WebKit.
	const probe = `Array.from(d.querySelectorAll('link[rel="dns-prefetch"],a'), n => n.href)`
	wantURLs := func(hint, link string) string { return fmt.Sprintf(`["https://%s/","https://%s/"]`, hint, link) }
	if got := frame(t, markup(frameHint, frameLink), probe, true); got != wantURLs(frameHint, frameLink) {
		t.Fatalf("the reader's frame did not show the DNS probes: %s", got)
	}

	page, err := json.Marshal(markup(appHint, appLink))
	if err != nil {
		t.Fatal(err)
	}
	got := ask(t, fmt.Sprintf(`
		const d = document.createElement('div'); d.id = 'live-dns';
		d.style.cssText = 'position:fixed;bottom:0;left:0;z-index:2147483647';
		d.innerHTML = %s; document.body.append(d);
		return %s;`, page, probe))
	if got != wantURLs(appHint, appLink) {
		t.Fatalf("the app's page did not show the DNS probes: %s", got)
	}

	// There is no completion event for a speculative lookup. Leave both
	// pages in place for this observation window; do not activate the links.
	const observation = 3 * time.Second
	<-time.After(observation)
	readerHintCount, readerLinkCount := count(frameHint), count(frameLink)
	appHintCount, appLinkCount := count(appHint), count(appLink)
	t.Logf("DNS questions: WebKit control %d; reader hint %d, reader link %d; app hint %d, app link %d (observed for %s)",
		count(control), readerHintCount, readerLinkCount, appHintCount, appLinkCount, observation)
	if readerHintCount+readerLinkCount+appLinkCount != 0 {
		t.Error("the resolver saw a question for a reader probe or an unactivated app link")
	}
	// WebKitGTK can send DNS for the app document's hint despite the sink.
	// Record that case without requiring a leak or changing the view's policy.
	if appHintCount > 0 {
		t.Log("app document DNS hint reached the resolver despite the sink (known observation)")
	}
}
