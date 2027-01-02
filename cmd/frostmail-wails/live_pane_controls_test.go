//go:build integration && linux

package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

func controlFocus(t *testing.T, selector string, ring bool) {
	t.Helper()
	got := ask(t, fmt.Sprintf(`await new Promise(requestAnimationFrame);
		const e=document.activeElement, r=e.getBoundingClientRect(), s=getComputedStyle(e);
		const hit=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);
		const visible=e.matches(':focus-visible') && s.outlineStyle!=='none' && parseFloat(s.outlineWidth)>=2 && e.contains(hit);
		return e.matches(%q) && (!%t || visible) || [e.tagName,e.ariaLabel,e.title,s.outlineStyle,s.outlineWidth,hit?.outerHTML.slice(0,200),r.toJSON(),e.closest('section')?.scrollTop];`, selector, ring))
	if got != "true" {
		t.Fatalf("want focus on %s (ring required: %t), got %s", selector, ring, got)
	}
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
}

func TestEventPaneLinkKeys(t *testing.T) {
	fixture := serveLiveContact(t)
	calendar := addLiveCalendar(t, fixture.db, fixture.accountID)
	const location = "https://calendar.example.test/meet"
	const notes = "https://calendar.example.test/agenda"
	start := time.Now().UTC().Format(time.DateOnly)
	end := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	_, err := fixture.client.Calendar().Create(t.Context(), &api.CalendarCreateParams{CalendarID: &calendar, Fields: api.EventFields{
		Summary: new("Meeting links"), AllDay: new(true), StartDate: &start, EndDate: &end,
		Location: new(location), Description: new(notes),
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	press := func(keys ...string) { xdotool(t, append([]string{"key", "--delay", "60"}, keys...)...) }
	press("ctrl+2", "ctrl+t", "ctrl+alt+3")
	t.Cleanup(func() { ask(t, `document.querySelector('button[aria-label="Mail"]')?.click();`) })
	// Wait for the month view, not the same occurrence in the grid it replaces.
	clickPaneControl(t, wid, `table[role="grid"] button[aria-label="Meeting links, all day"]`)
	const pane = `section[aria-label="Event details"]`
	const view = `section[aria-label="Calendar view"]`
	waitFor(t, "the selected event's links", func() bool {
		return ask(t, `return document.querySelectorAll('section[aria-label="Event details"] a').length===2;`) == "true"
	})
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
	press("Right")
	for _, target := range []string{location, notes} {
		controlFocus(t, fmt.Sprintf(`a[href=%q]`, target), true)
		press("Return")
		waitFor(t, "Enter to send "+target+" to the system opener", func() bool {
			return slices.Contains(opened(t), target)
		})
		t.Logf("%s had a visible ring and Enter handed it to the system opener", target)
		press("Right")
	}
	controlFocus(t, pane, false)
	press("Left")
	controlFocus(t, fmt.Sprintf(`a[href=%q]`, notes), true)
	press("Left")
	controlFocus(t, fmt.Sprintf(`a[href=%q]`, location), true)
	press("Tab")
	controlFocus(t, `fieldset[aria-label="Calendars"]`, false)
	press("Tab", "Tab")
	controlFocus(t, pane, false)
}
