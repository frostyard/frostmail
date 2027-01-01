//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// liveContactFixture is one writable address book and one contact, served
// over the real socket to the main window.
type liveContactFixture struct {
	client    *api.Client
	db        *store.DB
	accountID int64
	personID  int64
}

func serveLiveContact(t *testing.T) liveContactFixture {
	t.Helper()
	ready(t)
	srv := rpctest.Start(t)
	client := srv.Dial(t)
	ctx := t.Context()
	account, err := client.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: "me@mailtest.test",
		IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: "me@mailtest.test"},
		SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeStartTLS, Username: "me@mailtest.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var contactID int64
	err = srv.DB.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.SetService(ctx, account.ID, api.ServiceKindContacts, true, "https://dav.test/"); err != nil {
			return err
		}
		books, err := tx.ReplaceCollections(ctx, account.ID, api.CollectionKindAddressbook, []store.RemoteCollection{
			{Href: "/ab/", Name: "Contacts"},
		})
		if err != nil {
			return err
		}
		raw := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:ada\r\nFN:Ada Lovelace\r\nN:Lovelace;Ada;;;\r\n" +
			"ORG:Engines\r\nEMAIL;TYPE=INTERNET;TYPE=HOME:ada@example.com\r\nEND:VCARD\r\n"
		contactID, err = tx.PutObject(ctx, store.Object{CollectionID: books[0].ID, Href: "/ab/ada.vcf", ETag: `"1"`,
			Kind: store.ObjectVCard, Raw: []byte(raw)})
		if err != nil {
			return err
		}
		if err := tx.IndexContact(ctx, contactID, store.ContactIndex{
			DisplayName: "Ada Lovelace", SortKey: "lovelace ada", GivenName: "Ada", FamilyName: "Lovelace",
			Organization: "Engines", Emails: []store.ContactEmail{{Email: "ada@example.com", Label: "home"}},
		}); err != nil {
			return err
		}
		return tx.RelinkPeople(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	people, err := client.People().List(ctx, &api.PeopleListParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 {
		t.Fatalf("the fixture has %d people, want 1", len(people))
	}
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	return liveContactFixture{client: client, db: srv.DB, accountID: account.ID, personID: people[0].ID}
}

// keepLiveMainAlive holds a second window open while the test closes main,
// and restores main before removing that window, so the shared live app does
// not quit between tests.
func keepLiveMainAlive(t *testing.T) {
	t.Helper()
	if err := live.host.openReminders(); err != nil {
		t.Fatal(err)
	}
	reminders, ok := live.host.window(remindersWindow)
	if !ok {
		t.Fatal("no reminders window")
	}
	t.Cleanup(func() {
		if _, open := live.host.window(mainWindow); !open {
			live.host.openMain()
			ready(t)
		}
		if _, open := live.host.window(reminders.Name()); open {
			reminders.Close()
			waitFor(t, "the reminders window to close", func() bool {
				_, open := live.host.window(reminders.Name())
				return !open
			})
		}
	})
}

func reopenLiveMain(t *testing.T) {
	t.Helper()
	live.host.openMain()
	ready(t)
	waitFor(t, "the reopened main window to connect", func() bool {
		return ask(t, `return !!document.querySelector('[role="tree"][aria-label="Mailboxes"]')`) == "true"
	})
}

func openLiveContactEditor(t *testing.T, fixture liveContactFixture) {
	t.Helper()
	waitFor(t, "the main window to connect", func() bool {
		return ask(t, `return !!document.querySelector('[role="tree"][aria-label="Mailboxes"]')`) == "true"
	})
	ask(t, `document.querySelector('button[aria-label="People"]')?.click(); return true`)
	waitFor(t, "the People module", func() bool {
		return ask(t, `return !!document.querySelector('[role="tree"][aria-label="Address Books"]')`) == "true"
	})
	waitFor(t, "Ada's row in the People list", func() bool {
		return ask(t, fmt.Sprintf(`return !!document.querySelector('[data-person-id="%d"]')`, fixture.personID)) == "true"
	})
	if got := ask(t, fmt.Sprintf(`const row = document.querySelector('[data-person-id="%d"]');
		if (!row) return false; row.click(); return true`, fixture.personID)); got != "true" {
		t.Fatalf("could not select Ada: %s", got)
	}
	waitFor(t, "Ada's row to be selected", func() bool {
		return ask(t, fmt.Sprintf(`return document.querySelector('[data-person-id="%d"]')?.getAttribute('aria-selected') === 'true'`, fixture.personID)) == "true"
	})
	waitFor(t, "Ada's contact card", func() bool {
		return ask(t, `return [...document.querySelectorAll('[aria-label="Contact details"] h2')].some(h => h.textContent === 'Ada Lovelace')`) == "true"
	})
	ask(t, `document.querySelector('button[aria-label="Edit Contact"]')?.click(); return true`)
	waitFor(t, "the contact editor", func() bool {
		return ask(t, `return !!document.querySelector('form[aria-label="Contact editor"]')`) == "true"
	})
}

func editLiveContactCompany(t *testing.T, value string) {
	t.Helper()
	got := ask(t, fmt.Sprintf(`const input = [...document.querySelectorAll('form[aria-label="Contact editor"] input')]
		.find(input => input.labels?.[0]?.textContent === 'Company');
		if (!input) return false;
		input.focus(); input.select();
		return document.execCommand('insertText', false, %q)`, value))
	if got != "true" {
		t.Fatalf("could not edit the contact's company: %s", got)
	}
	waitFor(t, "the edited company in the page", func() bool {
		return ask(t, fmt.Sprintf(`const input = [...document.querySelectorAll('form[aria-label="Contact editor"] input')]
			.find(input => input.labels?.[0]?.textContent === 'Company'); return input?.value === %q`, value)) == "true"
	})
}

func answerLiveContactDialog(t *testing.T, answer string) {
	t.Helper()
	got := ask(t, fmt.Sprintf(`const original = window.fetch;
		if (!window.restoreLiveContactDialog) {
			window.liveContactDialogs = [];
			window.restoreLiveContactDialog = () => {
				window.fetch = original;
				delete window.restoreLiveContactDialog;
			};
			window.fetch = (url, init) => {
				const body = typeof init?.body === 'string' ? JSON.parse(init.body) : null;
				if (body?.object === 5 && body?.method === 1) {
					window.liveContactDialogs.push(body.args);
					return Promise.resolve(Response.json(window.liveContactAnswer));
				}
				return original(url, init);
			};
		}
		window.liveContactAnswer = %q;
		return true`, answer))
	if got != "true" {
		t.Fatalf("could not answer the contact dialog: %s", got)
	}
}

func TestNativeCloseOfContactEditor(t *testing.T) {
	fixture := serveLiveContact(t)
	keepLiveMainAlive(t)
	openLiveContactEditor(t, fixture)
	editLiveContactCompany(t, "Draft company")
	answerLiveContactDialog(t, "Keep editing")
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}

	kept := make(chan struct{}, 1)
	offKept := live.app.Event.On(eventMainCloseState, func(e *application.CustomEvent) {
		if e.Sender == mainWindow && e.Data == "keep" {
			select {
			case kept <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(offKept)
	w.Close()
	select {
	case <-kept:
	case <-time.After(8 * time.Second):
		t.Fatal("Keep editing did not answer the native close")
	}
	if _, open := live.host.window(mainWindow); !open {
		t.Fatal("Keep editing closed the main window")
	}
	if got := ask(t, `return window.liveContactDialogs.map(dialog => ({
		title: dialog.Title, buttons: dialog.Buttons.map(button => button.Label)
	}))`); got != `[{"title":"Discard Contact Changes?","buttons":["Keep editing","Discard"]}]` {
		t.Errorf("the contact close question = %s", got)
	}
	if got := ask(t, `const input = [...document.querySelectorAll('form[aria-label="Contact editor"] input')]
		.find(input => input.labels?.[0]?.textContent === 'Company'); return input?.value`); got != `"Draft company"` {
		t.Errorf("Keep editing lost the company: %s", got)
	}

	// A second close asks again; Discard closes without writing the contact.
	answerLiveContactDialog(t, "Discard")
	closed := liveNativeClosing(t, w)
	w.Close()
	select {
	case <-closed:
	case <-time.After(8 * time.Second):
		t.Fatal("Discard did not close the main window")
	}
	waitFor(t, "the main window to leave Wails", func() bool {
		_, open := live.host.window(mainWindow)
		return !open
	})
	person, err := fixture.client.People().Get(t.Context(), &api.PeopleGetParams{ID: fixture.personID})
	if err != nil {
		t.Fatal(err)
	}
	if len(person.Contacts) != 1 || person.Contacts[0].Organization != "Engines" {
		t.Errorf("Discard wrote the contact: %+v", person.Contacts)
	}

	// A page that does not answer can still be closed from the desktop.
	reopenLiveMain(t)
	openLiveContactEditor(t, fixture)
	editLiveContactCompany(t, "No response")
	w, ok = live.host.window(mainWindow)
	if !ok {
		t.Fatal("no reopened main window")
	}
	if got := askIn(t, w, `const dispatch = window._wails.dispatchWailsEvent;
		window._wails.dispatchWailsEvent = (event) => {
			if (event.name !== 'frostmail:main-close') dispatch(event);
		};
		return typeof dispatch === 'function'`); got != "true" {
		t.Fatalf("could not mute the main page's Close response: %s", got)
	}
	requested := make(chan struct{}, 1)
	offRequest := live.app.Event.On(eventMainClose, func(e *application.CustomEvent) {
		if e.Sender == mainWindow {
			select {
			case requested <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(offRequest)
	closed = liveNativeClosing(t, w)
	w.Close()
	select {
	case <-requested:
	case <-time.After(8 * time.Second):
		t.Fatal("did not see the native close request sent to the main page")
	}
	select {
	case <-closed:
	case <-time.After(mainCloseTimeout + 8*time.Second):
		t.Fatal("the main window stayed open without a response")
	}
	reopenLiveMain(t)
}

func TestNativeCloseRestartsDeadlineAfterAcknowledgement(t *testing.T) {
	fixture := serveLiveContact(t)
	keepLiveMainAlive(t)
	openLiveContactEditor(t, fixture)
	editLiveContactCompany(t, "Question left open")
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}

	// The first Close reaches the page and is acknowledged. Its question stays
	// open, and later Close events are dropped as if the page then froze.
	if got := askIn(t, w, `const dispatch = window._wails.dispatchWailsEvent;
		const fetchRuntime = window.fetch;
		window.liveMainCloseRequests = 0;
		window.liveContactQuestion = false;
		window._wails.dispatchWailsEvent = (event) => {
			if (event.name === 'frostmail:main-close') {
				window.liveMainCloseRequests++;
				if (window.liveMainCloseRequests > 1) return;
			}
			dispatch(event);
		};
		window.fetch = (url, init) => {
			const body = typeof init?.body === 'string' ? JSON.parse(init.body) : null;
			if (body?.object === 5 && body?.method === 1) {
				window.liveContactQuestion = true;
				return new Promise(resolve => { window.liveContactResolve = resolve; });
			}
			return fetchRuntime(url, init);
		};
		window.restoreLiveFrozenMain = () => {
			window._wails.dispatchWailsEvent = dispatch;
			window.fetch = fetchRuntime;
		};
		return typeof dispatch === 'function' && typeof fetchRuntime === 'function'`); got != "true" {
		t.Fatalf("could not hold the main page's question: %s", got)
	}
	t.Cleanup(func() {
		current, open := live.host.window(mainWindow)
		if !open {
			return
		}
		// Let the first question finish Discard even when the guarded second
		// Close failed, so no muted page or pending dialog leaks into another test.
		askIn(t, current, `window.restoreLiveFrozenMain?.();
			window.liveContactResolve?.(Response.json('Discard'));
			return true`)
		current.Close()
	})

	acknowledged := make(chan struct{}, 1)
	offAcknowledged := live.app.Event.On(eventMainCloseState, func(e *application.CustomEvent) {
		if e.Sender != mainWindow {
			return
		}
		if _, ok := e.Data.(float64); ok {
			select {
			case acknowledged <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(offAcknowledged)
	closed := liveNativeClosing(t, w)
	w.Close()
	select {
	case <-acknowledged:
	case <-time.After(8 * time.Second):
		t.Fatal("the first Close was not acknowledged")
	}
	waitFor(t, "the contact question to stay open", func() bool {
		return askIn(t, w, `return window.liveContactQuestion === true`) == "true"
	})

	// This Close gets no acknowledgement. It must arm a fresh deadline rather
	// than treating the first request's pending flag as a permanent answer wait.
	w.Close()
	select {
	case <-closed:
	case <-time.After(mainCloseTimeout + 8*time.Second):
		t.Fatal("a later Close did not restart the acknowledgement deadline")
	}
	waitFor(t, "the main window to leave Wails", func() bool {
		_, open := live.host.window(mainWindow)
		return !open
	})
}
