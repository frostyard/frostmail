//go:build integration && linux

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestComposeRecipientRows(t *testing.T) {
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

	if err := srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.RecordAddresses(t.Context(), []store.Address{{Addr: "saved@example.test"}}, time.Now())
	}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name             string
		toCount, ccCount int
		pictureEnv       string
	}{
		{"Many", 60, 24, "FROSTMAIL_MANY_TO_PICTURE"},
		{"Few", 2, 1, "FROSTMAIL_FEW_TO_PICTURE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addresses := func(prefix string, count int) string {
				list := make([]string, count)
				for i := range list {
					list[i] = fmt.Sprintf("%s-%02d@newsletter.example.test", prefix, i+1)
				}
				return strings.Join(list, ",")
			}
			params := mailtoDraft("mailto:" + addresses("reader", tc.toCount) + "?cc=" + addresses("copy", tc.ccCount) +
				"&subject=Review%20recipients&body=Draft%20body")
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
				live.app.Event.EmitEvent(&application.CustomEvent{Name: eventComposeCloseState, Sender: name, Data: "finish"})
				waitFor(t, "the compose window to close", func() bool { _, open := live.host.window(name); return !open })
			})
			const controls = `const byLabel = name => document.querySelector('[aria-label="' + name + '"]');
				const to = byLabel('To'), cc = byLabel('Cc'), subject = byLabel('Subject'), body = byLabel('Message body');
				const visible = el => {
					const r = el?.getBoundingClientRect();
					return !!r && r.width > 0 && r.height > 0 && el.contains(document.elementFromPoint(
						(r.left + r.right) / 2, (r.top + r.bottom) / 2));
				};
				const label = text => [...document.querySelectorAll('[data-header-label]')].find(el => el.textContent === text + ':');
				const tokens = field => [...field.parentElement.querySelectorAll('button')];
				const selected = field => tokens(field).find(el => el.getAttribute('aria-pressed') === 'true');
				const rowsVisible = () => visible(label('To')) && visible(label('Cc')) && visible(subject) && visible(body);`
			observe := func(js string) string { return askIn(t, w, controls+js) }
			check := func(desc, js string) {
				t.Helper()
				if got := observe(js); got != "true" {
					t.Fatalf("%s: %s", desc, got)
				}
			}
			waitFor(t, "compose body to take focus", func() bool {
				return w.IsVisible() && askIn(t, w, controls+`return subject?.value === 'Review recipients' &&
					body?.textContent === 'Draft body' && document.activeElement === body;`) == "true"
			})
			id := xdotool(t, "search", "--onlyvisible", "--name", "^New Message$")
			xdotool(t, "windowactivate", "--sync", id)
			pointAt := func(element string) {
				t.Helper()
				point := observe(`const r = (` + element + `).getBoundingClientRect();
					return [Math.round((r.left + r.right) / 2), Math.round((r.top + r.bottom) / 2)];`)
				var x, y int
				if _, err := fmt.Sscanf(point, "[%d,%d]", &x, &y); err != nil {
					t.Fatalf("point at %s: %s", element, point)
				}
				xdotool(t, "mousemove", "--window", id, strconv.Itoa(x), strconv.Itoa(y))
			}
			if path := os.Getenv(tc.pictureEnv); path != "" {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if out, err := exec.CommandContext(ctx, "import", "-window", id, path).CombinedOutput(); err != nil {
					t.Fatalf("compose screenshot: %v: %s", err, out)
				}
			}
			if got := observe(`return [visible(label('To')), visible(label('Cc')), visible(subject), visible(body)];`); got != `[true,true,true,true]` {
				t.Fatalf("on opening: [To label, Cc label, Subject, body] visible = %s", got)
			}
			check("all addresses retained", fmt.Sprintf(`return tokens(to).length === %d && tokens(cc).length === %d;`, tc.toCount, tc.ccCount))
			if tc.name == "Few" {
				check("no scroll needed for short lists", `return [to, cc].every(input => visible(input) &&
					input.parentElement.scrollHeight === input.parentElement.clientHeight && tokens(input).every(visible));`)
				return
			}

			xdotool(t, "type", "Writing with a long recipient list.")
			check("rows still visible while writing", `return rowsVisible() && body.textContent.includes('Writing with a long recipient list.');`)

			pointAt("to.parentElement")
			xdotool(t, "click", "--repeat", "14", "--delay", "15", "5")
			waitFor(t, "the wheel to reach the last To token and its input without scrolling the header", func() bool {
				return observe(`return visible(tokens(to).at(-1)) && visible(to) && rowsVisible();`) == "true"
			})
			pointAt("tokens(to).at(-1)")
			xdotool(t, "click", "1")
			check("the last To token is selected by mouse", `return selected(to) === tokens(to).at(-1) && visible(selected(to));`)
			xdotool(t, "key", "--repeat", "30", "Left")
			check("the keyboard reaches a middle token", `return selected(to) === tokens(to)[29] && visible(selected(to)) && rowsVisible();`)
			xdotool(t, "key", "--repeat", "29", "Left")
			check("the keyboard reaches the first token", `return selected(to) === tokens(to)[0] && visible(selected(to)) && rowsVisible();`)
			xdotool(t, "key", "--repeat", "60", "Right")
			check("the arrows return to the caret", `return !selected(to) && visible(to) && document.activeElement === to;`)
			xdotool(t, "key", "BackSpace")
			check("Backspace selects the last token", `return selected(to) === tokens(to).at(-1) && visible(selected(to));`)
			xdotool(t, "key", "--repeat", "59", "Left", "type", "saved")
			waitFor(t, "the caret and suggestion to show when typing after selecting the first token", func() bool {
				return observe(`const option = byLabel('To suggestions')?.querySelector('[role=option]');
					return !selected(to) && visible(to) && to.value === 'saved' &&
						option?.textContent === 'saved@example.test' && visible(option) &&
						option.getBoundingClientRect().top >= to.parentElement.getBoundingClientRect().bottom - 4;`) == "true"
			})
			pointAt(`byLabel('To suggestions').querySelector('[role=option]')`)
			xdotool(t, "click", "1")
			check("clicking the suggestion keeps the caret in view", `return tokens(to).at(-1).textContent === 'saved@example.test' &&
				to.value === '' && visible(to) && document.activeElement === to && rowsVisible();`)
			xdotool(t, "key", "Tab")
			waitFor(t, "Tab to reach the visible Cc caret", func() bool {
				return observe(`return document.activeElement === cc && visible(cc) && rowsVisible();`) == "true"
			})

			xdotool(t, "key", "ctrl+shift+b")
			waitFor(t, "the Bcc row to open", func() bool { return observe(`return document.activeElement === byLabel('Bcc');`) == "true" })
			xdotool(t, "windowsize", "--sync", id, "480", "360")
			waitFor(t, "Subject to leave view in the smaller window", func() bool {
				return observe(`const header = document.querySelector('[data-compose-header]');
					return innerWidth < 500 && innerHeight < 380 && header.scrollHeight > header.clientHeight && !visible(subject);`) == "true"
			})
			pointAt("label('Cc')")
			xdotool(t, "click", "--repeat", "5", "--delay", "15", "5")
			waitFor(t, "the outer header's wheel to reveal Subject in the smaller window", func() bool {
				return observe(`return visible(subject) && visible(body) && visible(byLabel('Close'));`) == "true"
			})
		})
	}
}
