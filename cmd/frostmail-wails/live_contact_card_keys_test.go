//go:build integration && linux

package main

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

func TestHiddenContactCardTab(t *testing.T) {
	ready(t)
	_, ids := seedReader(t, readerFixture{subject: "Narrow notice", mime: "text/plain", body: "Notice"})
	w, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	w.SetMinSize(540, mainMinHeight)
	t.Cleanup(func() { w.SetMinSize(mainMinWidth, mainMinHeight) })
	// Restore the viewport before restoring its minimum; later cases reuse the window.
	defer func() {
		xdotool(t, "windowsize", wid, "1200", "780")
		waitFor(t, "the wide window again", func() bool { return ask(t, `return innerWidth>1150;`) == "true" })
	}()
	xdotool(t, "windowsize", wid, "540", "780")
	xdotool(t, "key", "ctrl+1")
	waitFor(t, "the narrow message list", func() bool {
		return ask(t, `return !!document.querySelector('[data-narrow-pane="list"]');`) == "true"
	})
	clickPaneControl(t, wid, fmt.Sprintf(`[role="option"][data-message-id="%d"]`, ids[0]))
	clickPaneControl(t, wid, `header button[title="notices@mailtest.test"]`)
	const card = `const card = document.querySelector('section[aria-label="Message"] [role="dialog"]');`
	waitFor(t, "the visible contact card", func() bool {
		return ask(t, card+`return !!card?.getClientRects().length;`) == "true"
	})
	xdotool(t, "key", "ctrl+1")
	waitFor(t, "the hidden contact card and focus on the body", func() bool {
		return ask(t, card+`return card?.getClientRects().length === 0 && document.activeElement === document.body;`) == "true"
	})
	xdotool(t, "key", "Tab", "Tab")
	controlFocus(t, `[role="listbox"][aria-label="Messages"]`, false)
}

// holdCardWriter keeps writes pending until the window has been checked.
func holdCardWriter(t *testing.T, db *store.DB) func() {
	t.Helper()
	locked, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	var err error
	unlock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(func() {
		unlock()
		<-done
	})
	go func() {
		defer close(done)
		err = db.Tx(t.Context(), func(*store.Tx) error {
			close(locked)
			<-release
			return nil
		})
	}()
	select {
	case <-locked:
	case <-done:
		t.Fatalf("could not hold the card writer: %v", err)
	case <-time.After(8 * time.Second):
		t.Fatal("the card writer was not held")
	}
	return func() {
		unlock()
		<-done
		if err != nil {
			t.Fatalf("release the card writer: %v", err)
		}
	}
}

func TestContactCardKeys(t *testing.T) {
	ready(t)
	const address = "notices@mailtest.test"
	const earlier = "Earlier notice"
	const current = "Current notice"
	const meeting = "Fixture meeting"
	var cardDB *store.DB
	mail, ids := seedReaderWith(t, func(db *store.DB, account int64, ids []int64) {
		cardDB = db
		calendar := addLiveCalendar(t, db, account)
		ctx := t.Context()
		start := time.Now().UTC().Truncate(24 * time.Hour).Add(48 * time.Hour)
		end := start.Add(24 * time.Hour)
		if err := db.Tx(ctx, func(tx *store.Tx) error {
			for _, id := range ids {
				if err := tx.IndexMessage(ctx, id, store.SearchDocFor(store.MessageHeader{From: store.Address{Addr: address}})); err != nil {
					return err
				}
			}
			if err := tx.SetService(ctx, account, api.ServiceKindContacts, true, "https://dav.test/"); err != nil {
				return err
			}
			if _, err := tx.ReplaceCollections(ctx, account, api.CollectionKindAddressbook, []store.RemoteCollection{{Href: "/ab/", Name: "Contacts"}}); err != nil {
				return err
			}
			raw := fmt.Sprintf("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:meeting\r\nSUMMARY:%s\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nORGANIZER:mailto:%s\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n", meeting, start.Format("20060102"), end.Format("20060102"), address)
			object, err := tx.PutObject(ctx, store.Object{CollectionID: calendar, Href: "/calendar/meeting.ics", Kind: store.ObjectVEvent, UID: "meeting", Raw: []byte(raw)})
			if err != nil {
				return err
			}
			events, err := tx.IndexEvents(ctx, object, []store.EventRow{{UID: "meeting", Summary: meeting, Start: start, End: end, AllDay: true, Status: "confirmed", Organizer: address}})
			if err != nil {
				return err
			}
			return tx.ReplaceInstances(ctx, object, []store.InstanceRow{{EventID: events[0], RecurrenceID: start.Format(time.DateOnly), Start: start, End: end, AllDay: true}})
		}); err != nil {
			t.Fatal(err)
		}
	}, readerFixture{subject: earlier, mime: "text/plain", body: "Earlier message"}, readerFixture{subject: current, mime: "text/plain", body: "Current message"})
	w, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	const sender = `header button[title="notices@mailtest.test"]`
	const card = `section[aria-label="Message"] [role="dialog"]`
	const row = `[role="option"][data-message-id="%d"]`
	const dismiss = `button[aria-label="Dismiss compose error"]`
	if ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, dismiss)) == "true" {
		clickPaneControl(t, wid, dismiss)
	}
	press := func(keys ...string) { xdotool(t, append([]string{"key", "--delay", "60"}, keys...)...) }
	buttons := fmt.Sprintf(`const box=document.querySelector(%q);
		const label=b=>(b?.ariaLabel?.split(", ")[0]||b?.firstElementChild?.textContent||b?.textContent||'').trim();`, card)
	isOpen := func() bool { return ask(t, buttons+`return !!box;`) == "true" }
	waitClosed := func() { waitFor(t, "contact card to close", func() bool { return !isOpen() }) }
	focused := func(names ...string) {
		t.Helper()
		got := ask(t, buttons+`await new Promise(requestAnimationFrame);
			const b=document.activeElement, r=b.getBoundingClientRect();
			const hit=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);
			return [label(b),box?.contains(b),b.matches(':focus-visible'),b.contains(hit)];`)
		for _, name := range names {
			if got == fmt.Sprintf(`[%q,true,true,true]`, name) {
				return
			}
		}
		t.Fatalf("want visible keyboard focus on %q, got %s", names, got)
	}
	waitButton := func(name string) {
		t.Helper()
		waitFor(t, name+" in the card", func() bool {
			return ask(t, buttons+fmt.Sprintf(`return [...(box?.querySelectorAll('button')??[])].some(b=>label(b).startsWith(%q) && !b.disabled && b.ariaDisabled!=='true');`, name)) == "true"
		})
	}
	goTo := func(name string) {
		t.Helper()
		waitButton(name)
		for range 9 {
			if ask(t, buttons+fmt.Sprintf(`return box?.contains(document.activeElement) && label(document.activeElement).startsWith(%q);`, name)) == "true" {
				focused(name)
				return
			}
			press("Tab")
		}
		t.Fatalf("Tab did not reach %s", name)
	}
	open := func(key string) {
		t.Helper()
		clickPaneControl(t, wid, fmt.Sprintf(row, ids[1]))
		waitFor(t, "current notice in the reader", func() bool {
			return ask(t, fmt.Sprintf(`return document.querySelector('section[aria-label="Message"] article')?.ariaLabel===%q;`, current)) == "true"
		})
		press("Tab", "Right")
		controlFocus(t, sender, true)
		press(key)
		focused("Message")
	}

	open("Return")
	waitButton(meeting)
	// Exercise the viewport edge without needing five extra fixture events.
	w.SetMinSize(mainMinWidth, 300)
	t.Cleanup(func() { w.SetMinSize(mainMinWidth, mainMinHeight) })
	xdotool(t, "windowsize", wid, "1200", "310")
	waitFor(t, "short main window", func() bool { return ask(t, `return innerHeight<330;`) == "true" })
	press("shift+Tab")
	focused(meeting)
	press("Tab")
	focused("Message")
	for _, name := range []string{"Add to Contacts", "Add to VIPs", "Block Contact", current, earlier, meeting} {
		press("Tab")
		focused(name)
	}
	press("Right")
	focused("Message")
	press("Up")
	focused(meeting)
	press("Left")
	focused(earlier)
	press("Down")
	focused(meeting)
	press("Escape")
	waitClosed()
	controlFocus(t, sender, true)
	xdotool(t, "windowsize", wid, "1200", "780")
	waitFor(t, "tall main window", func() bool { return ask(t, `return innerHeight>740;`) == "true" })

	// Keeping Enter held after it opens the card must not also press Message.
	xdotool(t, "keydown", "Return", "sleep", "0.9", "keyup", "Return")
	focused("Message")
	press("Escape")
	waitClosed()
	if drafts, err := mail.Draft().List(t.Context(), &api.DraftListParams{}); err != nil || len(drafts) != 0 {
		t.Fatalf("holding Enter on the sender created a draft: %v, %v", drafts, err)
	}
	clickPaneControl(t, wid, sender)
	waitFor(t, "pointer-opened contact card", isOpen)
	controlFocus(t, sender, false)
	clickPaneControl(t, wid, fmt.Sprintf(row, ids[0]))
	waitClosed()
	controlFocus(t, fmt.Sprintf(row, ids[0]), false)
	clickPaneControl(t, wid, sender)
	press("Tab")
	focused("Message")
	press("Escape")
	waitClosed()
	controlFocus(t, sender, true)

	open("space")
	for _, slow := range []bool{true, false} {
		for _, action := range []struct{ from, to, next string }{
			{"Add to VIPs", "Remove from VIPs", "Block Contact"},
			{"Remove from VIPs", "Add to VIPs", "Block Contact"},
			{"Block Contact", "Unblock Contact", current},
			{"Unblock Contact", "Block Contact", current},
		} {
			goTo(action.from)
			if slow {
				unlock := holdCardWriter(t, cardDB)
				press("Return")
				focused(action.from) // Before maild can commit or answer.
				if got := ask(t, `return document.activeElement.ariaDisabled;`); got != `"true"` {
					t.Fatalf("%s did not stay busy with the writer held: %s", action.from, got)
				}
				press("Return") // Another activation while busy must not move focus.
				focused(action.from)
				press("Down")
				focused(action.next)
				press("Up")
				focused(action.from)
				unlock()
			} else {
				press("Return")
				focused(action.from, action.to) // The event may already have updated the label.
			}
			waitButton(action.to)
			focused(action.to)
			press("Down")
			focused(action.next)
		}
	}
	goTo("Add to Contacts")
	press("Return")
	waitButton("Open in People")
	focused("Message") // Add to Contacts was replaced by its status.
	goTo(earlier)
	press("Return")
	waitClosed()
	waitFor(t, "Earlier notice to open", func() bool {
		return ask(t, fmt.Sprintf(`return document.querySelector('section[aria-label="Message"] article')?.ariaLabel===%q;`, earlier)) == "true"
	})

	controlFocus(t, `section[aria-label="Message"]`, false)

	open("Return")
	goTo(meeting)
	press("space")
	waitClosed()
	waitFor(t, "Upcoming event to open in Calendar", func() bool {
		return ask(t, fmt.Sprintf(`return document.querySelector('section[aria-label="Event details"] h2')?.textContent===%q;`, meeting)) == "true"
	})
	const organizer = `section[aria-label="Event details"] ul[aria-label="Organizer"] button`
	// Activate the organizer by key once it has focus. This is not a test
	// of how the Calendar pane reaches its own controls.
	ask(t, fmt.Sprintf(`document.querySelector(%q).focus();`, organizer))
	press("Return")
	controlFocus(t, `[role="dialog"] button:first-child`, true)
	press("Escape")
	controlFocus(t, organizer, true)
	press("ctrl+1")
	open("space")
	goTo("Open in People")
	press("Return")
	waitClosed()
	waitFor(t, "Notices to open in People", func() bool {
		return ask(t, `return document.querySelector('section[aria-label="Contact details"]')?.textContent.includes('notices@mailtest.test');`) == "true"
	})
	press("ctrl+1")

	// The binary's binding name differs from the Go test's. Forward the
	// Compose call to the real shell under its name in this live build.
	ask(t, fmt.Sprintf(`const fetch=window.fetch;
		window.restoreCardFetch=()=>{ window.fetch=fetch; };
		window.fetch=(url, options)=>{
			if(new URL(url, location.href).pathname==='/wails/runtime' && typeof options?.body==='string') {
				options={...options,body:options.body.replace('"main.Shell.OpenCompose"',JSON.stringify(%q))};
			}
			return fetch(url, options);
		};`, reflect.TypeFor[Shell]().PkgPath()+".Shell.OpenCompose"))
	t.Cleanup(func() { ask(t, `window.restoreCardFetch(); delete window.restoreCardFetch;`) })
	open("Return")
	press("space")
	waitClosed()
	var compose string
	waitFor(t, "Compose window for a draft to "+address, func() bool {
		drafts, err := mail.Draft().List(t.Context(), &api.DraftListParams{})
		if err != nil || len(drafts) != 1 || len(drafts[0].Content.To) != 1 || drafts[0].Content.To[0].Address != address {
			return false
		}
		compose = fmt.Sprintf("compose-%d", drafts[0].ID)
		w, ok := live.host.window(compose)
		return ok && w.IsVisible()
	})
	live.app.Event.EmitEvent(&application.CustomEvent{Name: eventComposeCloseState, Sender: compose, Data: "finish"})
	waitFor(t, "contact draft window to close", func() bool { _, ok := live.host.window(compose); return !ok })
	xdotool(t, "windowactivate", "--sync", wid)
	controlFocus(t, sender, true)
}
