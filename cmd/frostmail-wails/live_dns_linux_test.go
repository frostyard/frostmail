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

	"github.com/frostyard/frostmail/internal/render"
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
	warmup := "warmup-hint" + suffix
	rawHint, rawLink := "reader-hint"+suffix, "reader-link"+suffix
	mailHint, mailLink := "mail-hint"+suffix, "mail-link"+suffix
	appHint, appLink := "app-hint"+suffix, "app-link"+suffix
	control := "control" + suffix
	count, seenControl := observeLiveDNS(t, control)
	t.Cleanup(liveDNSControl(control))
	select {
	case <-seenControl:
	case <-time.After(20 * time.Second):
		t.Fatal("the resolver did not see WebKit's control lookup")
	}

	hintMarkup := func(host string) string {
		return fmt.Sprintf(`<link rel="dns-prefetch" href="https://%s/">`, host)
	}
	markup := func(hint, link string) string {
		return hintMarkup(hint) + fmt.Sprintf(`<a href="https://%s/">link</a>`, link)
	}
	t.Cleanup(func() {
		ask(t, `document.querySelectorAll('iframe[data-live],#live-dns').forEach(n=>n.remove()); return true;`)
	})
	const probe = `Array.from(d.querySelectorAll('link[rel="dns-prefetch"],a'), n => n.href)`
	wantURLs := func(hint, link string) string { return fmt.Sprintf(`["https://%s/","https://%s/"]`, hint, link) }
	// A cold run can miss the first hint. Give a throwaway hint its own
	// interval in the reader frame before measuring any of the probes.
	if got := frame(t, hintMarkup(warmup), probe, true); got != fmt.Sprintf(`["https://%s/"]`, warmup) {
		t.Fatalf("the reader's frame did not show the warm-up hint: %s", got)
	}
	<-time.After(time.Second)

	// Use the same MIME renderer as maild's message.render. The anchor must
	// survive so an empty rendering cannot pass as a sanitized message.
	const observation = 3 * time.Second
	message := "From: sender@example.test\r\nTo: reader@example.test\r\nSubject: DNS probe\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + markup(mailHint, mailLink)
	renderer := &render.Renderer{Parts: &render.PartsCache{Root: t.TempDir()}}
	out, err := renderer.Render(t.Context(), 1, []byte(message), false)
	if err != nil {
		t.Fatalf("rendering the DNS probe mail: %v", err)
	}
	const anchors = `Array.from(d.querySelectorAll('a'), n => n.href)`
	if got := frame(t, out.HTML, anchors, true); got != fmt.Sprintf(`["https://%s/"]`, mailLink) {
		t.Fatalf("the reader's frame did not show the rendered mail link: %s", got)
	}
	// No speculative lookup completion event: observe the loaded frame
	// for the full interval before replacing it. Do not activate the link.
	<-time.After(observation)
	mailHintCount, mailLinkCount := count(mailHint), count(mailLink)

	// Bypass the sanitizer for the raw reader probes, not the sandbox or
	// inherited CSP. This shows what the engine sees if a hint survives.
	if got := frame(t, markup(rawHint, rawLink), probe, true); got != wantURLs(rawHint, rawLink) {
		t.Fatalf("the raw reader frame did not show the DNS probes: %s", got)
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

	// Leave both documents in place for the observation window.
	<-time.After(observation)
	rawHintCount, rawLinkCount := count(rawHint), count(rawLink)
	appHintCount, appLinkCount := count(appHint), count(appLink)
	t.Logf("DNS questions: WebKit control %d; sanitized mail hint %d, link %d; raw reader hint %d, link %d; app hint %d, link %d (%s observation windows)",
		count(control), mailHintCount, mailLinkCount, rawHintCount, rawLinkCount, appHintCount, appLinkCount, observation)
	if mailHintCount != 0 {
		t.Errorf("the resolver saw %d questions for the sanitized mail hint, want 0", mailHintCount)
	}
	if mailLinkCount+rawLinkCount+appLinkCount != 0 {
		t.Error("the resolver saw a question for an unactivated link")
	}
	// WebKitGTK can look up raw hints despite the sink. Do not require
	// those lookups or change the view's policy.
	if rawHintCount > 0 {
		t.Log("raw reader frame DNS hint reached the resolver despite the sink (known observation)")
	}
	if appHintCount > 0 {
		t.Log("app document DNS hint reached the resolver despite the sink (known observation)")
	}
}
