//go:build integration && linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

func TestMessageListArrowsKeepTheOutlineOnTheOpenMessage(t *testing.T) {
	ready(t)
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &mailsync.Config{
		PollInterval: time.Hour, IdleMax: time.Hour, NoPrefetch: true,
	}})
	mem := imapxtest.StartMemFull(t)
	smtp := smtpxtest.Start(t, imapxtest.Password)
	ctx := t.Context()
	mail := srv.Dial(t)
	const address = "arrows@mailtest.test"
	day := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	appendMail := func(subject string, hours int) {
		date := day.Add(time.Duration(hours) * time.Hour)
		raw := fmt.Sprintf("From: Ann <ann@mailtest.test>\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nMessage-ID: <%s@mailtest.test>\r\n\r\nBody of %s.\r\n",
			address, date.Format(time.RFC1123Z), subject, subject, subject)
		if _, err := mem.User.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: date, Flags: []imap.Flag{imap.FlagSeen}}); err != nil {
			t.Fatal(err)
		}
	}
	appendMail("Cedar", 3)
	appendMail("Alder", 2)
	appendMail("Birch", 1)
	appendMail("Dune", 0)
	o := mem.DialOptions()
	account, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: address, Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username},
		SMTP: smtp.Config(o.Username),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mail.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: account.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	const list = `document.querySelector('[role="listbox"][aria-label="Messages"]')`
	const options = `const rows=[...(` + list + `?.querySelectorAll('[data-message-id]') ?? [])];
		const subject = (row) => row.querySelector('.text-list-subject').textContent;`
	wantRows := func(subjects ...string) {
		t.Helper()
		want, _ := json.Marshal(subjects)
		waitFor(t, "list order "+string(want), func() bool {
			return ask(t, options+`return rows.map(subject)`) == string(want)
		})
	}
	wantRows("Cedar", "Alder", "Birch", "Dune")

	// Use actual pointer and key events: element.click() doesn't focus the
	// clicked option in WebKit and a synthetic key doesn't reveal its outline.
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^Frostmail$"))[0]
	xdotool(t, "windowactivate", "--sync", wid)
	clickCedar := ask(t, options+`const box=rows[0].getBoundingClientRect(); return [Math.round(box.left + 48),Math.round(box.top + 20)]`)
	var xy [2]int
	if err := json.Unmarshal([]byte(clickCedar), &xy); err != nil {
		t.Fatalf("coordinates for Cedar: %s", clickCedar)
	}
	xdotool(t, "mousemove", "--window", wid, strconv.Itoa(xy[0]), strconv.Itoa(xy[1]), "click", "1")
	wantOpen := func(subject string) {
		t.Helper()
		waitFor(t, subject+" selected and open in the reader", func() bool {
			return ask(t, options+`return [rows.filter(r=>r.getAttribute('aria-selected')==='true').map(subject),
				[...document.querySelectorAll('section[aria-label="Message"] article')].map(a=>a.getAttribute('aria-label'))]`) ==
				fmt.Sprintf(`[[%q],[%q]]`, subject, subject)
		})
	}
	wantOutline := func(name string) {
		t.Helper()
		wantOpen(name)
		// Read the rendered outline, not just aria-selected or the new focus
		// mechanism. On main this sees the outline on the clicked row.
		got := ask(t, options+`return rows.filter(row=>{
			const css=getComputedStyle(row); return css.outlineStyle!=='none' && parseFloat(css.outlineWidth)>0;
		}).map(subject)`)
		if want := fmt.Sprintf(`[%q]`, name); got != want {
			t.Fatalf("outlined rows %s, want %s (selected and open)", got, want)
		}
		t.Logf("outlined, selected and open: %s", name)
	}
	wantOpen("Cedar")
	xdotool(t, "key", "Down")
	wantOutline("Alder")

	appendMail("Elm", 4)
	if err := mail.Sync().Now(ctx, &api.SyncNowParams{AccountID: account.ID}); err != nil {
		t.Fatal(err)
	}
	wantRows("Elm", "Cedar", "Alder", "Birch", "Dune")
	wantOutline("Alder")
	xdotool(t, "key", "Up")
	wantOutline("Cedar")

	rowID := func(name string) int64 {
		t.Helper()
		got := ask(t, options+`return Number(rows.find(r=>subject(r)===`+strconv.Quote(name)+`)?.dataset.messageId)`)
		id, err := strconv.ParseInt(got, 10, 64)
		if err != nil || id <= 0 {
			t.Fatalf("%s ID: %s", name, got)
		}
		return id
	}
	// A second client deletes the row below the selection. The next arrow
	// must step in the updated order, not to a deleted row or a stale index.
	birch, dune := rowID("Birch"), rowID("Dune")
	if err := mail.Message().Delete(ctx, &api.MessageDeleteParams{IDs: []int64{birch}}); err != nil {
		t.Fatal(err)
	}
	wantRows("Elm", "Cedar", "Alder", "Dune")
	wantOutline("Cedar")

	// Let X repeat a held Down until it reaches the bottom. Hold Delete,
	// too, and observe the repeat input without asking for another deletion.
	defer xdotool(t, "keyup", "Down", "Delete")
	xdotool(t, "keydown", "Down")
	wantOutline("Dune")
	xdotool(t, "keyup", "Down")
	ask(t, `window.repeatDeleteSeen = false;
		window.addEventListener('keydown', function repeat(e) {
			if(e.key !== 'Delete' || !e.repeat) return;
			window.repeatDeleteSeen = true;
			window.removeEventListener('keydown', repeat, true);
		},true);`)
	xdotool(t, "keydown", "Delete")
	wantRows("Elm", "Cedar", "Alder")
	waitFor(t, "a repeated Delete event", func() bool { return ask(t, `return window.repeatDeleteSeen`) == "true" })
	xdotool(t, "keyup", "Delete")
	wantRows("Elm", "Cedar", "Alder")

	role := api.MailboxRoleTrash
	trash, err := mail.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{Role: &role}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := mail.View().Range(ctx, &api.ViewRangeParams{ID: trash.ID, End: 5})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	slices.Sort(ids)
	want := []int64{birch, dune}
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Fatalf("Trash IDs = %v; want Birch (%d) and Dune (%d) only", ids, birch, dune)
	}
	t.Log("held Delete moved Dune only; Birch was already in Trash")
}
