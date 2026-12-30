//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
)

func TestComposeStarterFollowsFromInWindow(t *testing.T) {
	ready(t)
	srv := rpctest.Start(t)
	ctx := t.Context()
	mail := srv.Dial(t)
	account := func(email, signature string) (accountID, identityID int64) {
		t.Helper()
		a, err := mail.Account().Create(ctx, &api.AccountCreateParams{
			Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: email,
			IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: email},
			SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeStartTLS, Username: email},
		})
		if err != nil {
			t.Fatal(err)
		}
		i, err := srv.DB.DefaultIdentity(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mail.Identity().Update(ctx, &api.IdentityUpdateParams{ID: i.ID, SignatureHTML: &signature}); err != nil {
			t.Fatal(err)
		}
		return a.ID, i.ID
	}
	personalAccount, personal := account("personal@mailtest.test", "<p>Personal</p>")
	workAccount, work := account("work@mailtest.test", "<p>Work</p>")
	draft, err := mail.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &personalAccount})
	if err != nil {
		t.Fatal(err)
	}

	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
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

	const controls = `const from = document.querySelector('select[aria-label="From"]');
		const body = document.querySelector('[aria-label="Message body"]');`
	waitFor(t, "the original signature and both From choices", func() bool {
		return w.IsVisible() && askIn(t, w, controls+fmt.Sprintf(`return from?.value === %q &&
			[...from.options].some(o => o.value === %q) && body?.textContent === 'Personal'`, fmt.Sprint(personal), fmt.Sprint(work))) == "true"
	})
	// Go test gives the real Wails bindings their package-qualified names;
	// translate those names the executable would resolve as main.Shell.
	askIn(t, w, fmt.Sprintf(`const fetch = window.fetch;
		window.fetch = (url, options) => {
			if (new URL(url, location.href).pathname === '/wails/runtime' && typeof options?.body === 'string') {
				options = {...options, body: options.body.replace(/"main\.Shell\.(RebindCompose|ReleaseCompose)"/g, %q)};
			}
			return fetch(url, options);
		};`, `"`+reflect.TypeFor[Shell]().PkgPath()+`.Shell.$1"`))

	choose := func(identity int64, edit string) {
		t.Helper()
		if got := askIn(t, w, controls+edit+fmt.Sprintf(`
			from.value = %q;
			from.dispatchEvent(new Event('change', { bubbles: true }));
			return true;`, fmt.Sprint(identity))); got != "true" {
			t.Fatalf("could not change From to %d: %s", identity, got)
		}
	}
	check := func(identity, accountID int64, text, html string) {
		t.Helper()
		waitFor(t, "the new From and exact editor text", func() bool {
			return askIn(t, w, controls+fmt.Sprintf(`return from?.value === %q && body?.textContent === %q`, fmt.Sprint(identity), text)) == "true"
		})
		waitFor(t, "the only stored draft to have the expected body", func() bool {
			drafts, err := mail.Draft().List(ctx, &api.DraftListParams{})
			return err == nil && len(drafts) == 1 && drafts[0].AccountID == accountID && drafts[0].Content.HTML == html
		})
	}
	choose(work, "")
	check(work, workAccount, "Work", "<p><br></p><p><br></p><p>Work</p>")

	// Hand WebKit a letter in the same task as the From change: the body's
	// DOM and the editor's document need not update at the same instant.
	choose(personal, `body.focus();
		const selection = getSelection();
		selection.collapse(body.firstElementChild, 0);
		if (!document.execCommand('insertText', false, 'x')) return false;`)
	check(personal, personalAccount, "xWork", "<p>x</p><p><br></p><p>Work</p>")
}
