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
	_, ids := seedReader(t, readerFixture{
		subject: "Recipient layout", mime: "text/plain", body: "Made-up mail for the reader.",
		to: []store.Address{
			{Addr: strings.Repeat("alexandria-", 5) + "@northwind.test"},
			{Addr: strings.Repeat("bartholomew-", 5) + "@northwind.test"},
			{Addr: strings.Repeat("cassandra-", 5) + "@northwind.test"},
			{Addr: "dee@northwind.test"},
		},
		cc: []store.Address{
			{Name: "Evie", Addr: "evie@northwind.test"},
			{Name: "Fin", Addr: "fin@northwind.test"},
			{Name: "Gail", Addr: "gail@northwind.test"},
			{Name: "Hal", Addr: "hal@northwind.test"},
		},
	})
	prepareReaderWindow(t)
	row := fmt.Sprintf(`document.querySelector('[role="option"][data-message-id="%d"]')`, ids[0])
	waitFor(t, "the recipient fixture's row", func() bool { return ask(t, `return !!`+row) == "true" })
	ask(t, row+`.click();`)

	for _, tc := range []struct {
		label, name, check string
	}{
		{"To", "long addresses leave the entire button visible", `overflow`},
		{"Cc", "short names leave no large gap before the button", `!overflow && gap >= 0 && gap <= 8 && spare > 40`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			find := fmt.Sprintf(`const more=document.querySelector('header button[aria-label="Show 1 more in %s"][aria-expanded="false"]');`, tc.label)
			waitFor(t, "the folded "+tc.label+" button", func() bool { return ask(t, find+`return !!more;`) == "true" })
			got := ask(t, find+`
				const line=more.parentElement, names=line.querySelector('button[title]').parentElement;
				const last=names.lastElementChild.getBoundingClientRect(), button=more.getBoundingClientRect();
				const gap=button.left-last.right, spare=line.getBoundingClientRect().right-button.right;
				const overflow=names.scrollWidth>names.clientWidth;
				const visible=spare>=-1 && button.width>2 && [button.left+1,button.right-1].every(x=>
					more.contains(document.elementFromPoint(x,button.top+button.height/2)));
				return visible && (`+tc.check+`) || {visible, overflow, gap, spare};`)
			if got != "true" {
				t.Errorf("unexpected folded %s layout: %s", tc.label, got)
			}
		})
	}
}
