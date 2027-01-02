//go:build integration && linux

package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/internal/store"
)

func TestFoldedRecipientButtonLayout(t *testing.T) {
	ready(t)
	var displayNames, bareAddresses, shortNames []store.Address
	for i, name := range []string{"Ari", "Bo", "Cal", "Dee", "Eli"} {
		email := fmt.Sprintf("recipient%d@northwind.test", i+1)
		displayNames = append(displayNames, store.Address{Name: name + " " + strings.Repeat("Verylongfamilyname ", 5) + "North", Addr: email})
		bareAddresses = append(bareAddresses, store.Address{Addr: strings.Repeat("long-address-", 6) + email})
		shortNames = append(shortNames, store.Address{Name: name, Addr: email})
	}
	many := append([]store.Address{}, shortNames...)
	for i := len(many); i < 200; i++ {
		many = append(many, store.Address{Name: "Pat", Addr: fmt.Sprintf("recipient%d@northwind.test", i+1)})
	}
	shortNames[0].Name = "Chris"
	mixedNames := append([]store.Address{}, displayNames...)
	mixedNames[0].Name = "Alice"
	_, ids := seedReader(t,
		readerFixture{subject: "Recipient layout: short names", mime: "text/plain", body: "Made-up mail for the reader.", to: shortNames, cc: many},
		readerFixture{subject: "Recipient layout: bare addresses", mime: "text/plain", body: "Made-up mail for the reader.", to: bareAddresses, cc: bareAddresses},
		readerFixture{subject: "Recipient layout: long names", mime: "text/plain", body: "Made-up mail for the reader.", to: displayNames, cc: displayNames},
		readerFixture{subject: "Recipient layout: mixed names", mime: "text/plain", body: "Made-up mail for the reader.", to: mixedNames, cc: displayNames},
	)
	_, wid := prepareReaderWindow(t)
	for _, tc := range []struct {
		name          string
		width, height int
		message       int
	}{
		{"short names", 1200, 670, 0},
		{"short names", 800, 670, 0},
		{"bare addresses", 1200, 670, 1},
		{"long names", 1000, 670, 2},
		{"long names", 800, 670, 2},
		{"mixed names", 800, 670, 3},
		{"mixed names", mainMinWidth, mainMinHeight, 3},
	} {
		t.Run(fmt.Sprintf("%s at %dx%d", tc.name, tc.width, tc.height), func(t *testing.T) {
			xdotool(t, "windowsize", wid, fmt.Sprint(tc.width), fmt.Sprint(tc.height))
			waitFor(t, "the selected window size", func() bool {
				return ask(t, fmt.Sprintf(`return Math.abs(innerWidth-%d)<=16 && Math.abs(innerHeight-%d)<=16;`, tc.width, tc.height)) == "true"
			})
			subject := "Recipient layout: " + tc.name
			clickPaneControl(t, wid, fmt.Sprintf(`[role="option"][data-message-id="%d"]`, ids[tc.message]))
			waitFor(t, "the selected subject in the reader", func() bool {
				return ask(t, fmt.Sprintf(`return document.querySelector('section[aria-label="Message"] article')?.ariaLabel===%q;`, subject)) == "true"
			})
			for _, label := range []string{"To", "Cc"} {
				hidden := 2
				allShort := tc.message == 0
				wholeFirst := allShort || (tc.message == 3 && label == "To")
				if allShort && label == "Cc" {
					hidden = 197
				}
				find := fmt.Sprintf(`const more=document.querySelector('header button[aria-label="Show %d more in %s"][aria-expanded="false"]');`, hidden, label)
				waitFor(t, "the folded "+label+" button", func() bool { return ask(t, find+`return !!more;`) == "true" })
				got := ask(t, `await document.fonts.ready; await new Promise(requestAnimationFrame);`+find+fmt.Sprintf(`
					const line=more.parentElement, addresses=line.querySelectorAll('button[title]'), [first,,last]=addresses;
					const hit=(e,x,y)=>e.contains(document.elementFromPoint(x,y));
					const range=document.createRange();
					range.setStart(first.firstChild,0);
					range.setEnd(first.firstChild,%t ? first.firstChild.length : 3);
					const text=range.getBoundingClientRect(), preview=first.parentElement.getBoundingClientRect();
					const button=more.getBoundingClientRect(), row=line.getBoundingClientRect();
					const firstVisible=text.width>2 && text.right<=first.getBoundingClientRect().right+0.25 &&
						[text.left+1,text.right-1].every(x=>hit(first,x,text.top+text.height/2));
					const moreVisible=button.width>2 && [button.left+1,button.right-1].every(x=>hit(more,x,button.top+button.height/2));
					const gap=button.left-last.getBoundingClientRect().right, spare=row.right-button.right;
					const inLine=preview.right<=button.left && spare>=0 && button.bottom<=row.bottom;
					return firstVisible && moreVisible && inLine && (!%t || (gap>=0 && gap<=8 && spare>40)) ||
						{name:first.textContent, firstVisible, moreVisible, inLine, gap, spare, textWidth:text.width, firstWidth:first.offsetWidth, previewWidth:preview.width};`, wholeFirst, allShort && tc.width == 1200))
				if got != "true" {
					t.Errorf("unexpected folded %s layout: %s", label, got)
				}
			}
		})
	}
}

func TestFoldedRecipientFocusAndCopy(t *testing.T) {
	ready(t)
	var longNames, shortNames []store.Address
	for _, name := range []string{"Ari", "Bo", "Cal", "Dee", "Eli"} {
		addr := strings.ToLower(name) + "@northwind.test"
		shortNames = append(shortNames, store.Address{Name: name, Addr: addr})
		longNames = append(longNames, store.Address{Name: name + strings.Repeat(" Verylongfamilyname", 2) + " North", Addr: addr})
	}
	const long = "Five long recipients"
	const three = "Three long recipients"
	const short = "Five short recipients"
	_, ids := seedReader(t,
		readerFixture{subject: long, mime: "text/plain", body: "Five long names.", to: longNames},
		readerFixture{subject: three, mime: "text/plain", body: "Three long names.", to: longNames[:3]},
		readerFixture{subject: short, mime: "text/plain", body: "Five short names.", to: shortNames},
	)
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	xdotool(t, "windowsize", wid, "800", "670")
	waitFor(t, "the narrow viewport", func() bool {
		return ask(t, `return Math.abs(innerWidth-800)<=16;`) == "true"
	})
	const pane = `section[aria-label="Message"]`
	open := func(t *testing.T, i int, subject string) {
		t.Helper()
		clickPaneControl(t, wid, fmt.Sprintf(`[role="option"][data-message-id="%d"]`, ids[i]))
		waitFor(t, "the selected recipient fixture", func() bool {
			return ask(t, fmt.Sprintf(`return document.querySelector(%q)?.ariaLabel===%q;`, pane+` article`, subject)) == "true"
		})
		ask(t, `await document.fonts.ready; await new Promise(requestAnimationFrame);`)
	}
	for i, subject := range []string{long, three} {
		t.Run(subject, func(t *testing.T) {
			open(t, i, subject)
			press := func(key string) {
				edge := "0"
				if key == "Right" {
					edge = "pane.scrollWidth"
				}
				// Reader arrows move between controls only at the scroll edge.
				ask(t, fmt.Sprintf(`const pane=document.querySelector(%q);
					pane.scrollLeft=%s; await new Promise(requestAnimationFrame);`, pane, edge))
				xdotool(t, "key", key)
			}
			xdotool(t, "key", "Tab")
			controlFocus(t, pane, false)
			press("Right")
			controlFocus(t, `header button[title="notices@mailtest.test"]`, false)
			for _, step := range []struct{ key, recipient string }{{"Right", "ari"}, {"Right", "bo"}, {"Left", "ari"}} {
				press(step.key)
				selector := fmt.Sprintf(`header button[title="%s@northwind.test"]`, step.recipient)
				controlFocus(t, selector, true)
				got := ask(t, fmt.Sprintf(`const pane=document.querySelector(%q);
					pane.scrollLeft=0; await new Promise(requestAnimationFrame);
					const b=document.activeElement, bound=b.getBoundingClientRect(), range=document.createRange();
					range.selectNodeContents(b);
					const lines=Array.from(range.getClientRects());
					const fits=lines.every(r => r.left>=bound.left-1 && r.right<=bound.right+1 &&
						[r.left+1,r.right-1].every(x=>b.contains(document.elementFromPoint(x,r.top+r.height/2))));
					return lines.length>1 && fits || {name:b.textContent, lines:lines.length, fits, bound:bound.toJSON()};`, pane))
				if got != "true" {
					t.Errorf("%s to %s: want the full focused name wrapped and visible; got %s", step.key, step.recipient, got)
				}
			}
		})
	}
	for _, tc := range []struct {
		fixture int
		subject string
		names   []store.Address
	}{{2, short, shortNames}, {0, long, longNames}} {
		t.Run("copy "+tc.subject, func(t *testing.T) {
			open(t, tc.fixture, tc.subject)
			const more = `header button[aria-label="Show 2 more in To"]`
			xdotool(t, "key", "Tab")
			controlFocus(t, pane, false)
			ask(t, fmt.Sprintf(`const range=document.createRange(), line=document.querySelector(%q).parentElement;
			range.selectNodeContents(line); getSelection().removeAllRanges(); getSelection().addRange(range);
			delete line.dataset.copyRequested;
			line.addEventListener('copy',()=>{line.dataset.copyRequested='true';}, {once:true});`, more))
			xdotool(t, "key", "ctrl+c")
			waitFor(t, "the copy key to arrive", func() bool {
				return ask(t, fmt.Sprintf(`return document.querySelector(%q).parentElement.dataset.copyRequested;`, more)) == `"true"`
			})
			// Read the system clipboard by pasting into a temporary text area.
			// Wait for the browser's input event rather than assuming the key has arrived.
			ask(t, `const target=document.createElement('textarea'); target.id='recipient-copy-probe';
			target.addEventListener('input', ()=>{target.dataset.pasted='true';}, {once:true});
			target.style.cssText='position:fixed;top:0;left:0'; document.body.append(target); target.focus();`)
			const probe = `const target=document.getElementById('recipient-copy-probe');`
			t.Cleanup(func() { ask(t, probe+`target?.remove();`) })
			xdotool(t, "key", "ctrl+v")
			waitFor(t, "the copied text to arrive", func() bool { return ask(t, probe+`return target.dataset.pasted;`) == `"true"` })
			want := fmt.Sprintf(`%q`, fmt.Sprintf("To: %s, %s, %s\n& 2 more", tc.names[0].Name, tc.names[1].Name, tc.names[2].Name))
			if got := ask(t, probe+`return target.value;`); got != want {
				t.Errorf("copied folded To line = %s; want %s", got, want)
			}
		})
	}
}
