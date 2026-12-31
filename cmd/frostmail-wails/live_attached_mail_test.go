//go:build integration && linux

package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/compose"
	"github.com/frostyard/frostmail/internal/mimex"
	"github.com/frostyard/frostmail/internal/render"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestAttachedMailInWindow(t *testing.T) {
	ready(t)
	// The test binary's WindowReady binding is not named main.Shell, so
	// show the window explicitly and wait for its native size and focus.
	// Otherwise the fallback show can change the reader layout mid-test.
	live.host.show(mainWindow)
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^Frostmail$"))[0]
	xdotool(t, "windowactivate", "--sync", wid)
	trap := newCanary(t)
	before := len(opened(t))
	const plain = "From: Leena <leena@mailtest.test>\r\nTo: Sam <sam@mailtest.test>\r\nSubject: Ferry schedule\r\n\r\nMeet at the north pier.\r\n"
	// The inner file is a native RFC 822 part without a filename, as another
	// client may send it. The outer file takes Frostmail's own compose path.
	inner := "From: Mira <mira@mailtest.test>\r\nTo: Jonas <jonas@mailtest.test>\r\nSubject: Weekend on the coast\r\n" +
		"Date: Sat, 12 Dec 2026 10:30:00 +0000\r\nContent-Type: multipart/mixed; boundary=coast\r\n\r\n" +
		"--coast\r\nContent-Type: text/html\r\n\r\n" +
		`<p>Here are the plans for Saturday. The ferry leaves at noon.</p>` +
		`<img src="` + trap.origin + `/photo.png"><a href="` + trap.origin + `/ferry">Ferry information</a>` +
		`<link rel="dns-prefetch" href="//attached-mail-lookup.example.test">` +
		"\r\n--coast\r\nContent-Type: message/rfc822\r\n\r\n" + plain +
		"\r\n--coast\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=packing-list.txt\r\n\r\nPack a coat.\r\n--coast--\r\n"
	id, mail := attachedMailFixture(t, inner)
	// go test binds Shell under its import path; change only this method's
	// binding name in transport, so the real parser and wire args are used.
	fqn := reflect.TypeFor[Shell]().PkgPath() + ".Shell.OpenPart"
	ask(t, fmt.Sprintf(`
		const original = window.fetch;
		window.liveRestoreAttachedFetch = () => { window.fetch = original; };
		window.fetch = (url, init) => {
			if (typeof init?.body === 'string' && init.body.includes('"main.Shell.OpenPart"')) {
				init = {...init, body: init.body.replace('main.Shell.OpenPart', %q)};
			}
			return original(url, init);
		};`, fqn))
	t.Cleanup(func() {
		ask(t, `document.querySelector('dialog[open] [aria-label="Close attached message"]')?.click(); window.liveRestoreAttachedFetch()`)
	})
	row := fmt.Sprintf(`document.querySelector('[role="option"][data-message-id="%d"]')`, id)
	waitFor(t, "the carrying mail's list row", func() bool { return ask(t, `return !!`+row) == "true" })
	ask(t, row+`.click()`)
	chip := func(parent, label string) string {
		return fmt.Sprintf(`%s?.querySelector('button[title="%s"]')`, parent, label)
	}
	const carrier = `document.querySelector('section[aria-label="Message"]')`
	const dialog = `document.querySelector('dialog[open][aria-label="Attached message"]')`
	outer := chip(carrier, "coast.eml")
	waitFor(t, "the carrying mail's body and its .eml attachment chip", func() bool {
		return strings.Contains(ask(t, `const f=(`+carrier+`)?.querySelector('iframe');
			return `+outer+` && f?.clientHeight > 0 && f.contentDocument?.body?.textContent`), "Here is Mira’s note.")
	})
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("last reader state: %s", ask(t, `const d=`+dialog+`; return [(`+carrier+`)?.innerText, d?.innerText, d?.querySelector('iframe')?.contentDocument?.body?.textContent]`))
		}
	})
	ask(t, outer+`.focus();`+outer+`.click()`)
	waitFor(t, "the attached HTML document", func() bool {
		return strings.Contains(ask(t, `const f=`+dialog+`?.querySelector('iframe');
			return f?.clientHeight > 0 && f.contentDocument?.body?.textContent`), "The ferry leaves at noon.")
	})
	if got := ask(t, `return `+dialog+`.innerText`); !strings.Contains(got, "Weekend on the coast") || !strings.Contains(got, "Mira") ||
		!strings.Contains(got, "Jonas") || !strings.Contains(got, "2026") || !strings.Contains(got, "packing-list.txt") || !strings.Contains(got, "This message contains remote content.") {
		t.Errorf("unexpected attached reader text: %s", got)
	}
	if got := ask(t, `const d=`+dialog+`; const f=d.querySelector('iframe'); const page=f.contentDocument;
		return [f.getAttribute('sandbox'), page.querySelectorAll('img[src], link').length,
		page.querySelector('a').getAttribute('href'), !!d.querySelector('[aria-label="Save packing-list.txt"]'),
		!d.querySelector('[aria-label="More Actions"]') && !d.innerText.includes('Load Remote Content')];`); got != fmt.Sprintf(`["allow-same-origin allow-popups",0,%q,true,true]`, trap.origin+"/ferry") {
		t.Errorf("unexpected attachment controls or frame: %s", got)
	}
	attachedMailShots(t)
	serif := api.ReadingFontSerif
	if _, err := mail.Settings().Set(t.Context(), &api.SettingsSetParams{ReadingFont: &serif}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "Serif in the attached HTML document", func() bool {
		return ask(t, `const body=`+dialog+`?.querySelector('iframe')?.contentDocument?.body;
			return !!body?.textContent.includes('The ferry leaves at noon.') && getComputedStyle(body).fontFamily.includes('Georgia');`) == "true"
	})
	ask(t, chip(dialog, "part-2.eml")+`.click()`)
	waitFor(t, "the nested message", func() bool {
		return ask(t, `const body=`+dialog+`?.querySelector('.text-reader-body');
			return !!body?.textContent.includes('Meet at the north pier.') && getComputedStyle(body).fontFamily.includes('Georgia');`) == "true"
	})
	ask(t, dialog+`.querySelector('[aria-label="Back to previous attached message"]').click()`)
	waitFor(t, "the parent attachment after Back", func() bool { return ask(t, `return !!`+chip(dialog, "packing-list.txt")) == "true" })
	ask(t, dialog+`.querySelector('[aria-label="Close attached message"]').click()`)
	if got := ask(t, `return !`+dialog+` && document.activeElement === `+outer); got != "true" {
		t.Errorf("close did not restore the attachment chip's focus: %s", got)
	}
	for _, tc := range []struct{ filename, want string }{
		{"broken.eml", "This attached message is damaged or is not an email."},
		{"huge.eml", "This attached message is too large to open."},
	} {
		ask(t, chip(carrier, tc.filename)+`.click()`)
		waitFor(t, tc.want, func() bool {
			return strings.Contains(ask(t, `return `+carrier+`?.querySelector('[role="alert"]')?.textContent`), tc.want)
		})
	}
	if len(opened(t)) != before || len(trap.asked()) != 0 || len(trap.reached()) != 0 {
		t.Fatalf("opening mail called the handler or tried the network: opened=%v; proxy=%v; direct=%v", opened(t)[before:], trap.asked(), trap.reached())
	}
	t.Log("opening attached HTML made no handler calls, proxy requests or direct connections to the canary")
}

func attachedMailFixture(t *testing.T, inner string) (int64, *api.Client) {
	t.Helper()
	const address = "sam@mailtest.test"
	const subject = "Forwarded: Weekend on the coast"
	day := time.Date(2026, 12, 12, 11, 0, 0, 0, time.UTC)
	attachment := func(name, data string) compose.Attachment {
		return compose.Attachment{Filename: name, ContentType: "message/rfc822", Open: func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(data)), nil
		}}
	}
	var raw bytes.Buffer
	if err := compose.Build(&raw, compose.Message{
		From: compose.Address{Addr: "jonas@mailtest.test", Name: "Jonas"}, To: []compose.Address{{Addr: address}},
		Subject: subject, HTML: "<p>Here is Mira’s note.</p>", Date: day, MessageID: "coast-forward@mailtest.test",
		Attachments: []compose.Attachment{
			attachment("coast.eml", inner), attachment("broken.eml", "not an email"),
			attachment("huge.eml", "Subject: Huge\r\n\r\nBody\r\n"),
		},
	}); err != nil {
		t.Fatal(err)
	}
	var parts []store.Part
	if err := mimex.WalkParts(raw.Bytes(), func(p mimex.PartInfo, _ io.Reader) error {
		parts = append(parts, store.Part{Path: p.Path, ContentType: p.ContentType, Disposition: p.Disposition, Filename: p.Filename})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if parts[2].ContentType != "application/octet-stream" {
		t.Fatalf("expected the compose path's binary .eml, got %+v", parts[2])
	}
	srv := rpctest.Start(t)
	ctx := t.Context()
	client := srv.Dial(t)
	account, err := client.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: address,
		IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: address},
		SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeStartTLS, Username: address},
	})
	if err != nil {
		t.Fatal(err)
	}
	blob, err := srv.Blobs.Put(ctx, &raw)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		mbs, err := tx.ReplaceMailboxes(ctx, account.ID, []store.ServerMailbox{{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true}})
		if err != nil {
			return err
		}
		ids, err := tx.InsertHeaders(ctx, account.ID, mbs[0].ID, []store.MessageHeader{{
			UID: 1, Subject: subject, InternalDate: day, MessageID: "coast-forward@mailtest.test", Flags: store.Flags{Seen: true},
			From: store.Address{Name: "Jonas", Addr: "jonas@mailtest.test"}, Parts: parts, HasAttachments: true,
		}})
		if err != nil {
			return err
		}
		id = ids[0]
		return tx.SetBody(ctx, id, blob)
	}); err != nil {
		t.Fatal(err)
	}
	// Keep the carrying mail small. Extend the real cached .eml with a
	// sparse tail so OpenPart receives a file a byte over its limit.
	huge, err := client.Message().Part(ctx, &api.MessagePartParams{ID: id, Path: parts[len(parts)-1].Path})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(srv.Parts.Root, huge.Path), render.MaxAttachedBytes+1); err != nil {
		t.Fatal(err)
	}
	cache := live.host.getenv("FROSTMAIL_CACHE_DIR")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(srv.Parts.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{filepath.Join(cache, "parts"), srv.Parts.Root}, {live.host.getenv("FROSTMAIL_SOCKET"), srv.Socket},
	} {
		link, target := pair[0], pair[1]
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(link) })
	}
	return id, client
}

func attachedMailShots(t *testing.T) {
	t.Helper()
	dir := os.Getenv("FROSTMAIL_ATTACHED_MAIL_SHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, scheme := range []string{"light", "dark"} {
		ask(t, fmt.Sprintf(`document.documentElement.dataset.theme=%q;
			await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));`, scheme))
		cmd := exec.CommandContext(t.Context(), "import", "-window", "root", filepath.Join(dir, scheme+".png"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("screenshot: %v: %s", err, out)
		}
	}
	ask(t, `delete document.documentElement.dataset.theme`)
}
