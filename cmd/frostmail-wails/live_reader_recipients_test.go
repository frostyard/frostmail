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
	_, ids := seedReader(t,
		readerFixture{subject: "Recipient layout: short names", mime: "text/plain", body: "Made-up mail for the reader.", to: shortNames, cc: many},
		readerFixture{subject: "Recipient layout: bare addresses", mime: "text/plain", body: "Made-up mail for the reader.", to: bareAddresses, cc: bareAddresses},
		readerFixture{subject: "Recipient layout: long names", mime: "text/plain", body: "Made-up mail for the reader.", to: displayNames, cc: displayNames},
	)
	_, wid := prepareReaderWindow(t)
	for _, tc := range []struct {
		name       string
		width      int
		message    int
		shortNames bool
	}{
		{"short names", 1200, 0, true},
		{"bare addresses", 1200, 1, false},
		{"long names", 1000, 2, false},
		{"long names", 800, 2, false},
	} {
		t.Run(fmt.Sprintf("%s at %dpx", tc.name, tc.width), func(t *testing.T) {
			xdotool(t, "windowsize", wid, fmt.Sprint(tc.width), "670")
			waitFor(t, "the selected window width", func() bool {
				return ask(t, fmt.Sprintf(`return Math.abs(innerWidth-%d)<=16;`, tc.width)) == "true"
			})
			subject := "Recipient layout: " + tc.name
			openReaderFixture(t, ids[tc.message], subject)
			waitFor(t, "the selected subject in the reader", func() bool {
				return ask(t, fmt.Sprintf(`return document.querySelector('section[aria-label="Message"] article')?.ariaLabel===%q;`, subject)) == "true"
			})
			for _, label := range []string{"To", "Cc"} {
				hidden := 2
				if tc.shortNames && label == "Cc" {
					hidden = 197
				}
				find := fmt.Sprintf(`const more=document.querySelector('header button[aria-label="Show %d more in %s"][aria-expanded="false"]');`, hidden, label)
				waitFor(t, "the folded "+label+" button", func() bool { return ask(t, find+`return !!more;`) == "true" })
				got := ask(t, `await document.fonts.ready; await new Promise(requestAnimationFrame);`+find+fmt.Sprintf(`
					const line=more.parentElement, addresses=line.querySelectorAll('button[title]'), [first,,last]=addresses;
					const hit=(e,x,y)=>e.contains(document.elementFromPoint(x,y));
					const range=document.createRange();
					range.setStart(first.firstChild,0);
					range.setEnd(first.firstChild,3);
					const prefix=range.getBoundingClientRect(), button=more.getBoundingClientRect();
					const firstVisible=prefix.width>2 && [prefix.left+1,prefix.right-1].every(x=>hit(first,x,prefix.top+prefix.height/2));
					const moreVisible=button.width>2 && [button.left+1,button.right-1].every(x=>hit(more,x,button.top+button.height/2));
					const gap=button.left-last.getBoundingClientRect().right, spare=line.getBoundingClientRect().right-button.right;
					return firstVisible && moreVisible && (!%t || (gap>=0 && gap<=8 && spare>40)) || {firstVisible, moreVisible, gap, spare};`, tc.shortNames))
				if got != "true" {
					t.Errorf("unexpected folded %s layout: %s", label, got)
				}
			}
		})
	}
}
