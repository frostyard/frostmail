//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
	"github.com/frostyard/frostmail/internal/store"
)

func controlFocus(t *testing.T, selector string, ring bool) {
	t.Helper()
	// xdotool queues X11 input; even a WebKit animation frame can run
	// before WebKit receives the key. Wait for its effect without resending it.
	probe := fmt.Sprintf(`await new Promise(requestAnimationFrame);
		const e=document.activeElement, r=e.getBoundingClientRect(), s=getComputedStyle(e);
		const hit=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);
		const visible=e.matches(':focus-visible') && s.outlineStyle!=='none' && parseFloat(s.outlineWidth)>=2 && e.contains(hit);
		return e.matches(%q) && (!%t || visible) || [e.tagName,e.ariaLabel,e.title,s.outlineStyle,s.outlineWidth,hit?.outerHTML.slice(0,200),r.toJSON(),e.closest('section')?.scrollTop];`, selector, ring)
	var got string
	defer func() {
		if got != "true" {
			t.Logf("last focus observation: %s", got)
		}
	}()
	waitFor(t, fmt.Sprintf("focus on %s (ring required: %t)", selector, ring), func() bool {
		got = ask(t, probe)
		return got == "true"
	})
}

func clickPaneControl(t *testing.T, wid, selector string) {
	t.Helper()
	waitFor(t, "the pointer over "+selector, func() bool {
		point := ask(t, fmt.Sprintf(`const e=document.querySelector(%q), r=e?.getBoundingClientRect();
			return r?.height ? [Math.round(r.x+r.width/2),Math.round(r.y+r.height/2)] : null;`, selector))
		var x, y int
		if _, err := fmt.Sscanf(point, "[%d,%d]", &x, &y); err != nil {
			return false
		}
		xdotool(t, "mousemove", "--window", wid, fmt.Sprint(x), fmt.Sprint(y))
		return ask(t, fmt.Sprintf(`return !!document.querySelector(%q)?.matches(':hover');`, selector)) == "true"
	})
	xdotool(t, "click", "1")
	xdotool(t, "mousemove", "--window", wid, "5", "460")
}

func TestReaderAddressKeys(t *testing.T) {
	ready(t)
	long := strings.Repeat("long-address-", 5) + "@mailtest.test"
	_, ids := seedReader(t, readerFixture{subject: "Previous message", mime: "text/plain", body: "Previous"}, readerFixture{
		subject: "Keyboard addresses", mime: "text/plain", body: strings.Repeat("Message for keyboard navigation.\r\n", 100),
		to: []store.Address{{Name: "Ari", Addr: "ari@mailtest.test"}, {Addr: long}, {Name: "Cal", Addr: "cal@mailtest.test"}, {Name: "Dee", Addr: "dee@mailtest.test"}},
		cc: []store.Address{{Name: "Evie", Addr: "evie@mailtest.test"}, {Name: "Fin", Addr: "fin@mailtest.test"}, {Name: "Gail", Addr: "gail@mailtest.test"}, {Name: "Hal", Addr: "hal@mailtest.test"}},
	})
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	// The keyboard menu test can leave its Compose error over the header.
	const dismiss = `button[aria-label="Dismiss compose error"]`
	if ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, dismiss)) == "true" {
		clickPaneControl(t, wid, dismiss)
	}
	press := func(keys ...string) { xdotool(t, append([]string{"key", "--delay", "60"}, keys...)...) }
	const list = `[role="listbox"][aria-label="Messages"]`
	const reader = `section[aria-label="Message"]`
	const moreTo = `button[aria-label="Show 1 more in To"]`
	const moreCc = `button[aria-label="Show 1 more in Cc"]`
	const lessTo = `button[aria-label="Show less in To"]`
	const lessCc = `button[aria-label="Show less in Cc"]`
	const row = `[role="option"][data-message-id="%d"]`
	clickPaneControl(t, wid, fmt.Sprintf(row, ids[1]))
	controlFocus(t, list+" [role=option]", false)
	press("Down")
	waitFor(t, "Down to select the next message", func() bool {
		return ask(t, fmt.Sprintf(`return document.querySelector(%q)?.ariaSelected==='true';`, fmt.Sprintf(row, ids[0]))) == "true"
	})
	press("Up", "Tab")
	controlFocus(t, reader, false)
	waitFor(t, "both recipient controls and the long body", func() bool {
		return ask(t, `const p=document.querySelector('section[aria-label="Message"]');
			return !!p?.querySelector('button[aria-label="Show 1 more in Cc"]') && p.scrollHeight>p.clientHeight+100;`) == "true"
	})
	press("space")
	waitFor(t, "Space to page through the message", func() bool {
		return ask(t, `return document.querySelector('section[aria-label="Message"]').scrollTop>100;`) == "true"
	})
	press("shift+space")
	waitFor(t, "Shift+Space to page back", func() bool {
		return ask(t, `return document.querySelector('section[aria-label="Message"]').scrollTop===0;`) == "true"
	})
	press("Tab")
	controlFocus(t, `[data-message-actions] button[aria-label="Delete"]`, true)
	press("Tab")
	controlFocus(t, `[data-message-actions] button[aria-label="Reply"]`, true)
	press("shift+Tab")
	controlFocus(t, `[data-message-actions] button[aria-label="Delete"]`, true)
	press("Escape")
	controlFocus(t, reader, false)
	press("shift+Tab")
	// On WebKit versions that use native reverse Tab, the splitter is the
	// previous stop. Either route must leave the reader for the list side.
	controlFocus(t, list+`, [aria-label="Resize message list"]`, false)
	clickPaneControl(t, wid, fmt.Sprintf(row, ids[1]))
	press("Tab", "Right")

	card := func(address, key string) {
		t.Helper()
		selector := fmt.Sprintf(`header button[title=%q]`, address)
		controlFocus(t, selector, true)
		press(key)
		waitFor(t, "contact card for "+address, func() bool {
			return ask(t, fmt.Sprintf(`return document.querySelector('[role="dialog"]')?.textContent.includes(%q);`, address)) == "true"
		})
		controlFocus(t, `[role="dialog"] button:first-child`, true)
		press("Escape")
		waitFor(t, "the card to close", func() bool { return ask(t, `return !document.querySelector('[role="dialog"]');`) == "true" })
		controlFocus(t, selector, true)
		t.Logf("%s opened %s; Escape closed it with the ring on its button", key, address)
	}
	card("notices@mailtest.test", "Return")
	card("notices@mailtest.test", "space")
	press("Right")
	card("ari@mailtest.test", "space")
	press("Right")
	card(long, "Return")
	press("Right")
	card("cal@mailtest.test", "space")
	press("Right")
	controlFocus(t, moreTo, true)
	press("Return")
	controlFocus(t, lessTo, true)
	press("Left")
	card("dee@mailtest.test", "space")
	press("Escape")
	controlFocus(t, moreTo, true)
	press("space")
	controlFocus(t, lessTo, true)
	press("Escape")
	controlFocus(t, moreTo, true)
	press("Right")
	card("evie@mailtest.test", "Return")
	press("Right")
	card("fin@mailtest.test", "space")
	press("Right")
	card("gail@mailtest.test", "Return")
	press("Right")
	controlFocus(t, moreCc, true)
	press("space")
	controlFocus(t, lessCc, true)
	press("Left")
	card("hal@mailtest.test", "Return")
	press("Escape")
	controlFocus(t, moreCc, true)
	press("Tab")
	controlFocus(t, `[data-message-actions] button[aria-label="Delete"]`, true)
	press("Escape", "Left")
	controlFocus(t, moreCc, true)
	press("ctrl+shift+p")
	controlFocus(t, `input[aria-label="Command"]`, false)
	press("Escape")
	controlFocus(t, moreCc, true)
	press("ctrl+alt+f")
	controlFocus(t, `input[aria-label="Search"]`, false)
	xdotool(t, "type", "abc")
	press("Left")
	const caret = `const e=document.activeElement; return e.matches('input[aria-label="Search"]') && [e.value,e.selectionStart,e.selectionEnd];`
	if got := ask(t, caret); got != `["abc",2,2]` {
		t.Fatalf("Left in Search: %s", got)
	}
	press("Right")
	if got := ask(t, caret); got != `["abc",3,3]` {
		t.Fatalf("Right in Search: %s", got)
	}
	press("Escape")
}

func TestEventPaneLinkKeys(t *testing.T) {
	fixture := serveLiveContact(t)
	calendar := addLiveCalendar(t, fixture.db, fixture.accountID)
	const location = "https://calendar.example.test/meet"
	const notes = "https://calendar.example.test/agenda"
	const organizer = "me@mailtest.test"
	const ada = "ada@example.com"
	const bea = "bea@mailtest.test"
	start := time.Now().UTC().Truncate(24 * time.Hour)
	end := start.AddDate(0, 0, 1)
	ctx := t.Context()
	if err := fixture.db.Tx(ctx, func(tx *store.Tx) error {
		const uid = "meeting-links"
		raw := fmt.Sprintf("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:%s\r\nSUMMARY:Meeting links\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nLOCATION:%s\r\nDESCRIPTION:%s\r\nORGANIZER;CN=Morgan:mailto:%s\r\nATTENDEE;CN=Ada:mailto:%s\r\nATTENDEE;CN=Bea:mailto:%s\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n", uid, start.Format("20060102"), end.Format("20060102"), location, notes, organizer, ada, bea)
		object, err := tx.PutObject(ctx, store.Object{CollectionID: calendar, Href: "/calendar/" + uid + ".ics", Kind: store.ObjectVEvent, UID: uid, Raw: []byte(raw)})
		if err != nil {
			return err
		}
		events, err := tx.IndexEvents(ctx, object, []store.EventRow{{
			UID: uid, Summary: "Meeting links", AllDay: true, Start: start, End: end, Status: "confirmed",
			Location: location, Description: notes, Organizer: organizer, OrganizerName: "Morgan",
			Attendees: []store.AttendeeRow{
				{Email: ada, Name: "Ada", Role: "required", PartStat: "needsaction"},
				{Email: bea, Name: "Bea", Role: "required", PartStat: "needsaction"},
			},
		}})
		if err != nil {
			return err
		}
		return tx.ReplaceInstances(ctx, object, []store.InstanceRow{{EventID: events[0], RecurrenceID: start.Format(time.DateOnly), Start: start, End: end, AllDay: true}})
	}); err != nil {
		t.Fatal(err)
	}
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	press := func(key string) { xdotool(t, "key", "--delay", "60", key) }
	press("ctrl+2")
	const view = `section[aria-label="Calendar view"]`
	const sidebar = `fieldset[aria-label="Calendars"]`
	waitFor(t, "the Calendar view", func() bool {
		return ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, view)) == "true"
	})
	t.Cleanup(func() { ask(t, `document.querySelector('button[aria-label="Mail"]')?.click();`) })
	if ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, sidebar)) == "false" {
		press("ctrl+alt+s")
		waitFor(t, "the calendar sidebar", func() bool {
			return ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, sidebar)) == "true"
		})
	}
	press("ctrl+t")
	press("ctrl+alt+3")
	// Wait for the month view, not the same occurrence in the grid it replaces.
	const occurrence = `table[role="grid"] button[aria-label="Meeting links, all day"]`
	clickPaneControl(t, wid, occurrence)
	const pane = `section[aria-label="Event details"]`
	const dialog = `[role="dialog"]`
	waitFor(t, "the selected event's organizer, invitees and links", func() bool {
		return ask(t, `const p=document.querySelector('section[aria-label="Event details"]');
			return p.querySelector('ul[aria-label="Organizer"] button')?.textContent==='Morgan' &&
			Array.from(p.querySelectorAll('ul[aria-label="Invitees"] button'), b=>b.textContent).join(',')==='Ada,Bea' &&
			p.querySelectorAll('a').length===2;`) == "true"
	})
	type stop struct{ selector, link, email string }
	stops := []stop{
		{pane + ` a[href="` + location + `"]`, location, ""},
		{pane + ` ul[aria-label="Organizer"] button`, "", organizer},
		{pane + ` ul[aria-label="Invitees"] li:nth-child(1) button`, "", ada},
		{pane + ` ul[aria-label="Invitees"] li:nth-child(2) button`, "", bea},
		{pane + ` a[href="` + notes + `"]`, notes, ""},
	}
	waitCard := func(email string) {
		t.Helper()
		waitFor(t, "the card for "+email, func() bool {
			return ask(t, fmt.Sprintf(`return document.querySelector('%s header')?.textContent.includes(%q);`, dialog, email)) == "true"
		})
	}
	waitClosed := func() {
		t.Helper()
		waitFor(t, "the card to close", func() bool {
			return ask(t, `return !document.querySelector('[role="dialog"]');`) == "true"
		})
	}
	for _, stop := range stops {
		if stop.email == "" {
			continue
		}
		clickPaneControl(t, wid, stop.selector)
		waitCard(stop.email)
		if ask(t, `return document.activeElement.closest('[role="dialog"]') !== null;`) != "false" {
			t.Fatalf("click on %s moved focus inside the card", stop.email)
		}
		clickPaneControl(t, wid, pane+` h2`)
		waitClosed()
		t.Logf("click opened %s without moving focus into the card; outside click dismissed it", stop.email)
	}
	clickPaneControl(t, wid, occurrence)
	press("Tab")
	controlFocus(t, pane, false)
	press("shift+Tab")
	controlFocus(t, view+", "+view+" *", false)
	press("Tab")
	controlFocus(t, pane, false)
	// Wails gives test binaries a different binding prefix than the executable.
	// Call the real shell method under its test name, like bindLiveToolbarMenu.
	ask(t, fmt.Sprintf(`const fetch=window.fetch;
		window.restorePaneLinkFetch=()=>{ window.fetch=fetch; };
		window.fetch=(url, options)=>{
			if(new URL(url, location.href).pathname==='/wails/runtime' && typeof options?.body==='string') {
				options={...options,body:options.body.replace('"main.Shell.OpenLink"',JSON.stringify(%q))};
			}
			return fetch(url, options);
		};`, reflect.TypeFor[Shell]().PkgPath()+".Shell.OpenLink"))
	t.Cleanup(func() { ask(t, `window.restorePaneLinkFetch(); delete window.restorePaneLinkFetch;`) })
	for _, stop := range stops {
		press("Right")
		controlFocus(t, stop.selector, true)
		if stop.link != "" {
			before := len(opened(t))
			press("Return")
			waitFor(t, "Enter to send "+stop.link+" to the system opener", func() bool {
				return slices.Contains(opened(t)[before:], stop.link)
			})
			t.Logf("%s had a visible ring and Enter handed it to the system opener", stop.link)
			continue
		}
		for _, key := range []string{"Return", "space"} {
			press(key)
			waitCard(stop.email)
			controlFocus(t, dialog+` button:first-child`, true)
			press("Escape")
			waitClosed()
			controlFocus(t, stop.selector, true)
			t.Logf("%s opened %s and Escape returned focus to its name", key, stop.email)
		}
	}
	press("Right")
	controlFocus(t, pane, false)
	for _, stop := range slices.Backward(stops) {
		press("Left")
		controlFocus(t, stop.selector, true)
	}
	press("Tab")
	controlFocus(t, sidebar, false)
	press("Tab")
	controlFocus(t, view+", "+view+" *", false)
	press("Tab")
	controlFocus(t, pane, false)
	press("shift+Tab")
	controlFocus(t, view+", "+view+" *", false)
	const selectedDate = `return document.querySelector('[role="gridcell"][aria-selected="true"] .sr-only')?.textContent;`
	before := ask(t, selectedDate)
	if before == "null" {
		t.Fatal("Calendar month view has no selected date")
	}
	press("Right")
	waitFor(t, "Right to change the selected date", func() bool {
		return ask(t, selectedDate) != before
	})
	press("Left")
	waitFor(t, "Left to move back to the original date", func() bool { return ask(t, selectedDate) == before })
	t.Logf("Right then Left moved the date and returned to %s", before)
}

func TestReaderFindDone(t *testing.T) {
	ready(t)
	_, ids := seedReader(t, readerFixture{subject: "Find focus", mime: "text/plain", body: "Find this"})
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	clickPaneControl(t, wid, fmt.Sprintf(`[role="option"][data-message-id="%d"]`, ids[0]))
	const reader = `section[aria-label="Message"]`
	const sender = `header button[title="notices@mailtest.test"]`
	const field = `input[aria-label="Find in Message"]`
	waitFor(t, "the selected message's header", func() bool {
		return ask(t, fmt.Sprintf(`return !!document.querySelector(%q)`, reader+" "+sender)) == "true"
	})
	xdotool(t, "key", "ctrl+f")
	controlFocus(t, field, false)
	clickPaneControl(t, wid, `[data-find-skip] > button:last-child`)
	waitFor(t, "Done to dismiss Find in Message", func() bool {
		return ask(t, fmt.Sprintf(`return !document.querySelector(%q)`, field)) == "true"
	})
	controlFocus(t, reader, false)
	xdotool(t, "key", "Right")
	controlFocus(t, reader+" "+sender, true)
}

func TestReaderHorizontalArrowKeys(t *testing.T) {
	ready(t)
	const sender = `header button[title="notices@mailtest.test"]`
	const reader = `section[aria-label="Message"]`
	const pane = `const p=document.querySelector('section[aria-label="Message"]');`
	_, ids := seedReader(t, readerFixture{
		subject: "https://example.test/" + strings.Repeat("unbroken", 12), mime: "text/plain", body: "Sideways reader scroll",
	})
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	const sidebar = `[role="tree"][aria-label="Mailboxes"]`
	if ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, sidebar)) == "true" {
		xdotool(t, "key", "ctrl+alt+s")
		defer xdotool(t, "key", "ctrl+alt+s")
	}
	xdotool(t, "windowsize", wid, "900", "780")
	clickPaneControl(t, wid, fmt.Sprintf(`[role="option"][data-message-id="%d"]`, ids[0]))
	xdotool(t, "key", "Tab")
	controlFocus(t, reader, false)
	waitFor(t, "the unbroken subject wider than the 900px window's reader", func() bool {
		return ask(t, pane+`return Math.abs(innerWidth-900)<16 && !!p.querySelector('header') && p.scrollWidth>p.clientWidth+100;`) == "true"
	})
	scrollToEdge := func(key, focus, moved, atEdge string) {
		t.Helper()
		xdotool(t, "key", key)
		waitFor(t, key+" to scroll the pane without moving focus", func() bool {
			return ask(t, pane+`return (`+focus+`) && `+moved+`;`) == "true"
		})
		t.Logf("%s kept focus (scrollLeft, maximum): %s", key, ask(t, pane+`return [p.scrollLeft,p.scrollWidth-p.clientWidth];`))
		// Let each native scroll finish before deciding whether another key is
		// needed, so the last key is sent at the edge, not during the animation.
		edge := false
		for range 30 {
			status := ask(t, pane+`await new Promise(resolve => {
				let last=p.scrollLeft, stable=0;
				const check=()=>{ stable=p.scrollLeft===last ? stable+1 : 0; last=p.scrollLeft;
					if (stable>=4) resolve(); else requestAnimationFrame(check); };
				requestAnimationFrame(check);
			}); return (`+focus+`) && `+atEdge+`;`)
			if status == "true" {
				edge = true
				break
			}
			xdotool(t, "key", key)
		}
		if !edge {
			t.Fatalf("%s did not reach the edge on the pane", key)
		}
	}
	const focused = `document.activeElement===p`
	const rightEdge = `p.scrollLeft>=p.scrollWidth-p.clientWidth-1`
	scrollToEdge("Right", focused, "p.scrollLeft>0", rightEdge)
	scrollToEdge("Left", focused, "p.scrollLeft<p.scrollWidth-p.clientWidth-1", "p.scrollLeft===0")
	xdotool(t, "key", "Left")
	controlFocus(t, sender, true)
	t.Log("Left at the left edge reached the sender")
	scrollToEdge("Right", fmt.Sprintf(`document.activeElement.matches(%q)`, sender), "p.scrollLeft>0", rightEdge)
	xdotool(t, "key", "Right")
	controlFocus(t, reader, false)
	t.Log("Right scrolled from the focused sender, then returned to the pane at the right edge")
}

func TestReaderHeaderScrollKeys(t *testing.T) {
	ready(t)
	addresses := []store.Address{{Name: "Ari", Addr: "ari@mailtest.test"}, {Name: "Bea", Addr: "bea@mailtest.test"}, {Name: "Cal", Addr: "cal@mailtest.test"}, {Name: "Dee", Addr: "dee@mailtest.test"}}
	_, ids := seedReader(t, readerFixture{
		subject: "https://example.test/" + strings.Repeat("unbroken", 20), mime: "text/plain",
		body: strings.Repeat("Message for reader scrolling.\r\n", 200), to: addresses, cc: addresses,
	})
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	const reader = `section[aria-label="Message"]`
	const sender = `header button[title="notices@mailtest.test"]`
	const card = reader + ` [role="dialog"]`
	const pane = `const p=document.querySelector('section[aria-label="Message"]');`
	if ask(t, `return !!document.querySelector('button[aria-label="Dismiss compose error"]');`) == "true" {
		clickPaneControl(t, wid, `button[aria-label="Dismiss compose error"]`)
	}
	clickPaneControl(t, wid, fmt.Sprintf(`[role="option"][data-message-id="%d"]`, ids[0]))
	waitFor(t, "a reader that can scroll in both axes", func() bool {
		return ask(t, pane+`return p.scrollHeight-p.clientHeight>1500 && p.scrollWidth-p.clientWidth>300;`) == "true"
	})

	for _, tc := range []struct {
		name, opener, open string
		keyboard           bool
	}{
		{"To click", `button[aria-label="Show 1 more in To"]`, `button[aria-label="Show less in To"]`, false},
		{"To Enter", `button[aria-label="Show 1 more in To"]`, `button[aria-label="Show less in To"]`, true},
		{"Cc click", `button[aria-label="Show 1 more in Cc"]`, `button[aria-label="Show less in Cc"]`, false},
		{"Cc Enter", `button[aria-label="Show 1 more in Cc"]`, `button[aria-label="Show less in Cc"]`, true},
		{"card click", sender, card, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ask(t, pane+`p.scrollTo(0,0);`)
			if tc.keyboard {
				// Isolate scroll behavior after activation. TestReaderAddressKeys
				// covers reaching the button from the pane with real arrows.
				ask(t, fmt.Sprintf(`document.querySelector(%q).focus();`, tc.opener))
				xdotool(t, "key", "Return")
			} else {
				clickPaneControl(t, wid, tc.opener)
			}
			isOpen := fmt.Sprintf(`return !!document.querySelector(%q);`, tc.open)
			waitFor(t, "the header control to open", func() bool { return ask(t, isOpen) == "true" })
			focused := tc.open
			if tc.open == card {
				focused = sender
			}
			for _, key := range []struct{ name, x, y, moved string }{
				{"Down", "0", "0", "p.scrollTop>0"},
				{"Up", "0", "300", "p.scrollTop<300"},
				{"Next", "0", "0", "p.scrollTop>100"},
				{"Prior", "0", "1000", "p.scrollTop<900"},
				{"End", "0", "0", "p.scrollTop===p.scrollHeight-p.clientHeight"},
				{"Home", "0", "1000", "p.scrollTop===0"},
				{"Right", "150", "0", "p.scrollLeft>150"},
				{"Left", "150", "0", "p.scrollLeft<150"},
			} {
				ask(t, pane+`p.scrollTo(`+key.x+`,`+key.y+`);`)
				xdotool(t, "key", key.name)
				want := fmt.Sprintf(`(%s) && document.activeElement.matches(%q) && !!document.querySelector(%q)`, key.moved, focused, tc.open)
				got := ask(t, pane+`await new Promise(resolve => {
					let x=p.scrollLeft,y=p.scrollTop,stable=0;
					const poll=()=>{ stable=x===p.scrollLeft && y===p.scrollTop ? stable+1 : 0;
						x=p.scrollLeft; y=p.scrollTop;
						if (stable>=10) resolve(); else requestAnimationFrame(poll);
					}; requestAnimationFrame(poll);
				}); return [`+want+`,p.scrollLeft,p.scrollTop];`)
				t.Logf("%s from (%s,%s): %s (pass, x, y)", key.name, key.x, key.y, got)
				if !strings.HasPrefix(got, "[true,") {
					t.Errorf("%s must scroll without leaving the open header control", key.name)
				}
			}
			ask(t, pane+`p.scrollTo(0,0);`)
			if tc.open == card {
				// Space pages the reader if no button has the key.
				ask(t, pane+`p.focus();`)
				xdotool(t, "key", "space")
				got := ask(t, pane+`return [p.scrollTop, document.activeElement===p, !!p.querySelector('[role="dialog"]')];`)
				t.Logf("Space on reader with card open (y, focus, open): %s", got)
				if !strings.HasSuffix(got, ",true,true]") || got == "[0,true,true]" {
					t.Error("Space must page the reader without closing the card")
				}
				xdotool(t, "key", "Escape")
			} else {
				xdotool(t, "key", "space")
			}
			waitFor(t, "the header control to close", func() bool { return ask(t, isOpen) == "false" })
			t.Logf("closed after Space on the recipient button or Escape on the reader (x, y): %s", ask(t, pane+`return [p.scrollLeft,p.scrollTop];`))
		})
	}
}

func TestReaderHeaderSuppressesMailShortcuts(t *testing.T) {
	ready(t)
	srv := rpctest.StartWith(t, rpctest.Options{
		Sync: &mailsync.Config{PollInterval: time.Hour, IdleMax: time.Hour, NoPrefetch: true},
	})
	mem := imapxtest.StartMemFull(t)
	smtp := smtpxtest.Start(t, imapxtest.Password)
	mail := srv.Dial(t)
	ctx := t.Context()
	const address = "header-keys@mailtest.test"
	const count = 7
	for i := range count {
		date := time.Date(2026, 12, 20, 12, i, 0, 0, time.UTC)
		raw := fmt.Sprintf("From: Ann <ann@mailtest.test>\r\nTo: %s, a@mailtest.test, b@mailtest.test, c@mailtest.test\r\nDate: %s\r\nSubject: Header keys %d\r\nMessage-ID: <header-keys-%d@%s>\r\n\r\nTest message.\r\n",
			address, date.Format(time.RFC1123Z), i, i, address)
		if _, err := mem.User.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: date, Flags: []imap.Flag{imap.FlagSeen}}); err != nil {
			t.Fatal(err)
		}
	}
	o := mem.DialOptions()
	account, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: address,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username},
		SMTP: smtp.Config(o.Username),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mail.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: account.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	ids := func(role string) []int64 {
		t.Helper()
		got, err := srv.DB.ViewIDs(ctx, store.ViewFilter{AccountID: account.ID, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	waitFor(t, "the header fixture in the Inbox", func() bool { return len(ids("inbox")) == count })
	inbox := ids("inbox")
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	press := func(keys ...string) { xdotool(t, append([]string{"key", "--delay", "60"}, keys...)...) }
	const reader = `section[aria-label="Message"]`
	const sender = `header button[title="ann@mailtest.test"]`
	const more = `button[aria-label="Show 1 more in To"]`
	const less = `button[aria-label="Show less in To"]`
	const card = `section[aria-label="Message"] [role="dialog"]`
	const dismiss = `button[aria-label="Dismiss compose error"]`
	const row = `[role="option"][data-message-id="%d"]`
	// A previous window test can leave its compose error over a target.
	dismissError := func(t *testing.T) {
		t.Helper()
		if ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, dismiss)) == "true" {
			clickPaneControl(t, wid, dismiss)
		}
	}
	summary := func(id int64) api.MessageSummary {
		t.Helper()
		rows, err := mail.Message().Summaries(ctx, &api.MessageSummariesParams{IDs: []int64{id}})
		if err != nil || len(rows) != 1 {
			t.Fatalf("summary of %d: %v, %v", id, rows, err)
		}
		return rows[0]
	}
	drafts := func() []api.Draft {
		t.Helper()
		got, err := mail.Draft().List(ctx, &api.DraftListParams{})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for i, tc := range []struct {
		name, control, open, closed string
		keys                        []string
	}{
		{"keyboard card", sender, card, sender, []string{"Tab", "Right", "Return"}},
		{"pointer card", sender, card, sender, nil},
		{"keyboard recipients", more, less, more, []string{"Tab", "Right", "Right", "Right", "Right", "Right", "space"}},
		{"pointer recipients", more, less, more, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dismissError(t)
			id := inbox[i]
			clickPaneControl(t, wid, fmt.Sprintf(row, id))
			before := summary(id)
			waitFor(t, "the header for the selected message", func() bool {
				return ask(t, fmt.Sprintf(`return document.querySelector('section[aria-label="Message"] article')?.ariaLabel===%q && !!document.querySelector(%q);`, before.Subject, more)) == "true"
			})
			beforeDrafts := len(drafts())
			if tc.keys == nil {
				clickPaneControl(t, wid, tc.control)
			} else {
				press(tc.keys...)
			}
			waitFor(t, tc.name+" to open", func() bool {
				return ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, tc.open)) == "true"
			})
			if tc.name == "keyboard card" {
				controlFocus(t, card+` button:first-child`, true)
				press("a", "j", "n", "r", "f", "u", "l", "ctrl+a")
			}
			press("ctrl+alt+a", "ctrl+shift+j", "ctrl+n", "ctrl+r", "ctrl+shift+r", "ctrl+shift+f", "ctrl+shift+l", "ctrl+shift+u", "Delete", "BackSpace")
			after := summary(id)
			if !slices.Contains(ids("inbox"), id) || !slices.Equal(before.MailboxIDs, after.MailboxIDs) ||
				before.Flags.Seen != after.Flags.Seen || before.Flags.Flagged != after.Flags.Flagged || beforeDrafts != len(drafts()) {
				t.Errorf("Mail shortcuts escaped %s: inbox %v, mailboxes %v -> %v, flags %+v -> %+v, drafts %d -> %d", tc.name,
					ids("inbox"), before.MailboxIDs, after.MailboxIDs, before.Flags, after.Flags, beforeDrafts, len(drafts()))
			}
			press("Escape")
			controlFocus(t, tc.closed, tc.keys != nil)
			if got := ask(t, fmt.Sprintf(`return !document.querySelector(%q);`, tc.open)); got != "true" {
				t.Fatalf("Escape left %s open", tc.name)
			}
		})
	}
	if t.Failed() {
		return
	}

	// Positive controls send the same real chords from ordinary panes.
	id := inbox[4]
	clickPaneControl(t, wid, fmt.Sprintf(row, id))
	press("Tab")
	controlFocus(t, reader, false)
	press("ctrl+shift+l", "ctrl+shift+u")
	waitFor(t, "reader shortcuts to flag and mark unread", func() bool {
		flags := summary(id).Flags
		return flags.Flagged && !flags.Seen
	})
	for _, tc := range []struct {
		key  string
		kind api.DraftKind
	}{{"ctrl+n", api.DraftKindNew}, {"ctrl+r", api.DraftKindReply}, {"ctrl+shift+r", api.DraftKindReplyall}, {"ctrl+shift+f", api.DraftKindForward}} {
		press(tc.key)
		waitFor(t, "reader shortcut to create a "+string(tc.kind)+" draft", func() bool {
			return slices.ContainsFunc(drafts(), func(d api.Draft) bool {
				return d.Kind == tc.kind && (tc.kind == api.DraftKindNew || (d.SourceID != nil && *d.SourceID == id))
			})
		})
	}
	press("ctrl+alt+a")
	waitFor(t, "the reader shortcut to archive the message", func() bool {
		return !slices.Contains(ids("inbox"), id) && len(ids("archive")) == 1
	})
	dismissError(t)
	clickPaneControl(t, wid, fmt.Sprintf(row, inbox[5]))
	waitFor(t, "the next message's header", func() bool {
		return ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, sender)) == "true"
	})
	clickPaneControl(t, wid, sender)
	waitFor(t, "the contact card to open before Undo", func() bool {
		return ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, card)) == "true"
	})
	press("ctrl+z")
	if slices.Contains(ids("inbox"), id) {
		t.Error("Undo restored the archived message from the open card")
	}
	press("Escape", "ctrl+z")
	waitFor(t, "Undo outside the card to restore the archived message", func() bool {
		return slices.Contains(ids("inbox"), id)
	})
	clickPaneControl(t, wid, fmt.Sprintf(row, inbox[5]))
	press("ctrl+shift+j")
	waitFor(t, "the list shortcut to move the message to Junk", func() bool { return len(ids("junk")) == 1 })
	clickPaneControl(t, wid, fmt.Sprintf(row, inbox[6]))
	press("Delete")
	waitFor(t, "the list shortcut to move the message to Trash", func() bool { return len(ids("trash")) == 1 })
	t.Log("Reader shortcuts flagged, marked unread, created new/reply/reply-all/forward drafts, archived and undid Archive; list shortcuts moved mail to Junk and Trash")
}
