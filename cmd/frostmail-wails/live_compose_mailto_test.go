//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestComposeManyMailtoRecipients(t *testing.T) {
	ready(t)
	srv := rpctest.Start(t)
	mail := srv.Dial(t)
	account, err := mail.Account().Create(t.Context(), &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: "sender@example.test",
		IMAP: &api.ServerConfig{Host: "imap.example.test", Port: 993, TLS: api.TLSModeTLS, Username: "sender@example.test"},
		SMTP: &api.ServerConfig{Host: "smtp.example.test", Port: 587, TLS: api.TLSModeStartTLS, Username: "sender@example.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	saved := make([]store.Address, 8)
	for i := range saved {
		saved[i].Addr = fmt.Sprintf("saved%d@example.test", i+1)
	}
	if err := srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.RecordAddresses(t.Context(), saved, time.Now())
	}); err != nil {
		t.Fatal(err)
	}

	cc := make([]string, 60)
	for i := range cc {
		cc[i] = fmt.Sprintf("copy-%02d@newsletter.example.test", i+1)
	}
	longAddress := strings.Repeat("x", 64) + "@" + strings.Repeat("d", 63) + ".example.test"
	cc[len(cc)-1] = longAddress
	for _, tc := range []struct{ name, to, focus string }{
		{"Cc only", "", "To"},
		{"To and Cc", "first@example.test", "Message body"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := mailtoDraft("mailto:" + tc.to + "?cc=" + strings.Join(cc, ",") +
				"&bcc=hidden@evil.test&subject=Review%20recipients&body=Message%20from%20the%20link")
			if params == nil {
				t.Fatal("the mail link did not parse")
			}
			params.AccountID = &account.ID
			draft, err := mail.Draft().Create(t.Context(), params)
			if err != nil {
				t.Fatal(err)
			}
			if err := live.host.openCompose(draft.ID, true); err != nil {
				t.Fatal(err)
			}
			name := fmt.Sprintf("compose-%d", draft.ID)
			w, ok := live.host.window(name)
			if !ok {
				t.Fatal("no compose window")
			}
			t.Cleanup(func() {
				w.Close()
				waitFor(t, "the compose window to close", func() bool { _, open := live.host.window(name); return !open })
			})
			const controls = `const byLabel = name => document.querySelector('[aria-label="' + name + '"]');
				const to = byLabel('To'), cc = byLabel('Cc'), body = byLabel('Message body');
				const subject = byLabel('Subject'), toolbar = byLabel('Compose');
				const button = title => document.querySelector('button[title="' + title + '"]');
				const visible = el => {
					const r = el?.getBoundingClientRect();
					return !!r && r.width > 0 && r.height > 0 && el.contains(document.elementFromPoint(
						(r.left + r.right) / 2, (r.top + r.bottom) / 2));
				};
				const controlsVisible = () => visible(byLabel('Send')) && visible(byLabel('Close'));`
			waitFor(t, "the prefilled compose editor to take focus", func() bool {
				return w.IsVisible() && askIn(t, w, controls+fmt.Sprintf(`return subject?.value === 'Review recipients' &&
					body?.textContent === 'Message from the link' && document.activeElement === byLabel(%q);`, tc.focus)) == "true"
			})
			id := xdotool(t, "search", "--onlyvisible", "--name", "^New Message$")
			if got := xdotool(t, "getwindowgeometry", "--shell", id); !strings.Contains(got, "\nWIDTH=720\nHEIGHT=560\n") {
				t.Fatalf("want a 720 x 560 window: %s", got)
			}
			const fixedRows = `controlsVisible() && visible(to) && visible(button('hidden@evil.test')) &&
				visible(subject) && visible(body) && toolbar.textContent.includes('Bcc: 1')`
			if got := askIn(t, w, controls+`return `+fixedRows); got != "true" {
				t.Errorf("on opening: To, Bcc, Subject, the toolbar and the body should be visible: %s", got)
			}
			if got := askIn(t, w, controls+fmt.Sprintf(`const tokens = field => [...field.parentElement.querySelectorAll('button')].map(el => el.textContent.trim()).join(',');
				return tokens(to) === %q && tokens(cc) === %q && tokens(byLabel('Bcc')) === 'hidden@evil.test';`, tc.to, strings.Join(cc, ","))); got != "true" {
				t.Errorf("the editor did not retain all recipients from the link: %s", got)
			}
			xdotool(t, "windowactivate", "--sync", id, "mousemove", "--window", id, "140", "120", "click", "--repeat", "24", "--delay", "10", "5")
			waitFor(t, "the wheel to reveal the last Cc address while Bcc and Subject stay visible", func() bool {
				return askIn(t, w, controls+fmt.Sprintf(`return visible(button(%q)) && `, longAddress)+fixedRows) == "true"
			})
			if got := askIn(t, w, controls+fmt.Sprintf(`const el = button(%q);
				const range = document.createRange(); range.selectNodeContents(el);
				const lines = [...range.getClientRects()];
				return lines.length > 1 && lines.every(r => r.left >= 0 && r.right <= innerWidth);`, longAddress)); got != "true" {
				t.Errorf("the long Cc address does not wrap inside the window: %s", got)
			}
			if tc.to != "" {
				if path := os.Getenv("FROSTMAIL_MANY_PICTURE"); path != "" {
					if out, err := exec.CommandContext(t.Context(), "import", "-window", id, path).CombinedOutput(); err != nil {
						t.Fatalf("compose screenshot: %v: %s", err, out)
					}
				}
				xdotool(t, "key", "ctrl+shift+b")
				waitFor(t, "Ctrl+Shift+B to focus the visible Bcc input", func() bool {
					return askIn(t, w, controls+`return document.activeElement === byLabel('Bcc') && visible(byLabel('Bcc'));`) == "true"
				})
				xdotool(t, "type", "saved")
				waitFor(t, "all eight Bcc suggestions", func() bool {
					return askIn(t, w, `return document.querySelectorAll('[role="option"]').length;`) == "8"
				})
				xdotool(t, "key", "--repeat", "8", "Down")
				if got := askIn(t, w, controls+`const last = document.querySelector('[role="option"][aria-selected="true"]');
					return last?.textContent === 'saved8@example.test' && visible(last);`); got != "true" {
					t.Errorf("the final selected suggestion was clipped: %s", got)
				}
				xdotool(t, "key", "Return")
				waitFor(t, "the selected suggestion as a Bcc token", func() bool {
					return askIn(t, w, controls+`return visible(button('saved8@example.test')) &&
						toolbar.textContent.includes('Bcc: 2');`) == "true"
				})
			}
		})
	}
}
