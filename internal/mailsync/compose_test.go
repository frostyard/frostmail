package mailsync_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/store"
)

const plansMessage = "From: Bob <bob@x.test>\r\n" +
	"To: Ann Example <ann@x.test>, Carol <carol@x.test>\r\n" +
	"Cc: dan@x.test\r\n" +
	"Subject: Plans\r\n" +
	"Date: Wed, 07 Oct 2026 09:30:00 +0000\r\n" +
	"Message-ID: <src@x.test>\r\n" +
	"References: <root@x.test>\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=b\r\n\r\n" +
	"--b\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Let's meet <b>Friday</b>.</p>\r\n" +
	"--b\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=plan.pdf\r\n" +
	"Content-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQK\r\n" +
	"--b--\r\n"

// deliver puts a raw message in a server mailbox, syncs, and returns its ID
// once the message is stored (waiting for a sync phase could match an
// earlier pass).
func (h *sendHarness) deliver(mailbox, raw, subject string, flags ...imap.Flag) int64 {
	h.t.Helper()
	ctx := h.t.Context()
	if _, err := h.mem.User.Append(mailbox, strings.NewReader(raw), &imap.AppendOptions{Flags: flags}); err != nil {
		h.t.Fatal(err)
	}
	if err := h.c.Sync().Now(ctx, &api.SyncNowParams{AccountID: h.acct}); err != nil {
		h.t.Fatal(err)
	}
	var id int64
	find := func() bool {
		id = h.find(mailbox, subject)
		return id != 0
	}
	if !find() {
		h.waitFor(10*time.Second, subject+" in "+mailbox, func(api.EventEnvelope, api.Event) bool { return find() })
	}
	return id
}

// find returns the ID of the message with subject in a mailbox, or 0.
func (h *sendHarness) find(mailbox, subject string) int64 {
	h.t.Helper()
	ctx := h.t.Context()
	list, err := h.c.Mailbox().List(ctx, &api.MailboxListParams{AccountID: &h.acct})
	if err != nil {
		h.t.Fatal(err)
	}
	for _, mb := range list {
		if mb.Path != mailbox {
			continue
		}
		v, err := h.c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{MailboxID: &mb.ID}})
		if err != nil {
			h.t.Fatal(err)
		}
		defer func() { _ = h.c.View().Close(ctx, &api.ViewCloseParams{ID: v.ID}) }()
		rows, err := h.c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, Start: 0, End: v.Count})
		if err != nil {
			h.t.Fatal(err)
		}
		for _, r := range rows {
			if r.Subject == subject {
				return r.ID
			}
		}
	}
	return 0
}

func addresses(list []api.Address) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.Name+" <"+a.Address+">")
	}
	return out
}

func TestRepliesAndForwardsStartFromTheSource(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	src := h.deliver("INBOX", plansMessage, "Plans")

	reply, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindReply, SourceID: &src})
	if err != nil {
		t.Fatal(err)
	}
	if reply.Kind != api.DraftKindReply || reply.SourceID == nil || *reply.SourceID != src || reply.AccountID != h.acct {
		t.Errorf("reply = %+v", reply)
	}
	if got := addresses(reply.Content.To); !slices.Equal(got, []string{"Bob <bob@x.test>"}) || len(reply.Content.Cc) != 0 {
		t.Errorf("reply goes to %v, cc %v", got, reply.Content.Cc)
	}
	html := reply.Content.HTML
	if reply.Content.Subject != "Re: Plans" || !strings.Contains(html, "Bob wrote:") ||
		!strings.Contains(html, `<blockquote type="cite">`) || !strings.Contains(html, "Friday") {
		t.Errorf("reply subject %q, html %s", reply.Content.Subject, html)
	}

	all, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindReplyall, SourceID: &src})
	if err != nil {
		t.Fatal(err)
	}
	if got := addresses(all.Content.Cc); !slices.Equal(got, []string{"Carol <carol@x.test>", " <dan@x.test>"}) {
		t.Errorf("reply all copies %v (Ann is the account and stays out)", got)
	}

	fwd, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindForward, SourceID: &src})
	if err != nil {
		t.Fatal(err)
	}
	if fwd.Content.Subject != "Fwd: Plans" || len(fwd.Content.To) != 0 || !strings.Contains(fwd.Content.HTML, "Begin forwarded message:") {
		t.Errorf("forward = %+v", fwd.Content)
	}
	if len(fwd.Attachments) != 1 || fwd.Attachments[0].Filename != "plan.pdf" || fwd.Attachments[0].Size != 9 {
		t.Errorf("forward attachments = %+v", fwd.Attachments)
	}

	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: reply.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	head, _, _ := bytes.Cut(h.smtp.Messages()[0].Data, []byte("\r\n\r\n"))
	for _, want := range []string{"In-Reply-To: <src@x.test>", "References: <root@x.test> <src@x.test>", "Subject: Re: Plans"} {
		if !bytes.Contains(head, []byte(want)) {
			t.Errorf("reply header lacks %q:\n%s", want, head)
		}
	}
}

func TestRepliesUseReplyToAndExcludeOwnAddresses(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	if _, err := h.c.Identity().Create(ctx, &api.IdentityCreateParams{AccountID: h.acct, Email: "ann-work@x.test"}); err != nil {
		t.Fatal(err)
	}
	raw := "From: Bob <bob@x.test>\r\nReply-To: Bob's inbox <replies@x.test>\r\n" +
		"To: ann@x.test, Carol <carol@x.test>\r\nCc: ANN-WORK@x.test, Dan <dan@x.test>\r\n" +
		"Subject: Plans\r\n\r\nLet's meet Friday.\r\n"
	src := h.deliver("INBOX", raw, "Plans")
	for _, tc := range []struct {
		kind api.DraftKind
		cc   []string
	}{
		{api.DraftKindReply, nil},
		{api.DraftKindReplyall, []string{"Carol <carol@x.test>", "Dan <dan@x.test>"}},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			d, err := h.c.Draft().Create(t.Context(), &api.DraftCreateParams{Kind: tc.kind, SourceID: &src})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := addresses(d.Content.To), []string{"Bob's inbox <replies@x.test>"}; !slices.Equal(got, want) {
				t.Errorf("To = %q, want %q", got, want)
			}
			if got := addresses(d.Content.Cc); !slices.Equal(got, tc.cc) {
				t.Errorf("Cc = %q, want %q", got, tc.cc)
			}
		})
	}
}

func TestForwardKeepsAttachmentsAfterRendering(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	id := h.deliver("INBOX", withPDF("Report"), "Report")
	if r, err := h.c.Message().Render(ctx, &api.MessageRenderParams{ID: id}); err != nil || !strings.Contains(r.Text, "The report is attached.") {
		t.Fatalf("render = %+v, %v", r, err)
	}
	if h.bodyFetched(id) {
		t.Fatal("the reader fetched the whole message; expected only the display copy")
	}
	fwd, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindForward, SourceID: &id})
	if err != nil {
		t.Fatal(err)
	}
	if len(fwd.Attachments) != 1 || fwd.Attachments[0].Filename != "report.pdf" || fwd.Attachments[0].Size != 12000*25 {
		t.Errorf("forward attachments = %+v, want report.pdf with 300000 bytes", fwd.Attachments)
	}
}

func TestReplyQuotesTheSelectedText(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	src := h.deliver("INBOX", plansMessage, "Plans")
	for _, kind := range []api.DraftKind{api.DraftKindReply, api.DraftKindReplyall} {
		dr, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: kind, SourceID: &src, Quote: ptr("Friday < &\r\nselected")})
		if err != nil {
			t.Fatal(err)
		}
		if got := dr.Content.HTML; !strings.Contains(got, `<blockquote type="cite"><p>Friday &lt; &amp;<br>selected</p></blockquote>`) || strings.Contains(got, "meet") {
			t.Errorf("%s selected quote = %s", kind, got)
		}
		for _, blank := range []string{"", " \t\r\n "} {
			dr, err = h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: kind, SourceID: &src, Quote: &blank})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(dr.Content.HTML, "meet") || !strings.Contains(dr.Content.HTML, "Friday") {
				t.Errorf("%s blank quote = %s", kind, dr.Content.HTML)
			}
		}
	}
	for _, kind := range []api.DraftKind{api.DraftKindNew, api.DraftKindForward, api.DraftKindAttached} {
		for _, quote := range []string{"selection", "", " \t"} {
			_, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: kind, SourceID: &src, Quote: &quote})
			if !isCode(err, api.CodeInvalidParams) {
				t.Errorf("%s with quote %q = %v, want invalidParams", kind, quote, err)
			}
		}
	}
}

func TestOpenADraftFromTheDraftsMailbox(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	raw := "From: Ann Example <ann@x.test>\r\nTo: Bob <bob@x.test>\r\nBcc: dan@x.test\r\n" +
		"Subject: Saved elsewhere\r\nMessage-ID: <elsewhere@x.test>\r\nContent-Type: text/plain\r\n\r\nHalf done\r\n"
	id := h.deliver("Drafts", raw, "Saved elsewhere", imap.FlagDraft)

	d, err := h.c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: id})
	if err != nil {
		t.Fatal(err)
	}
	c := d.Content
	if c.Subject != "Saved elsewhere" || !slices.Equal(addresses(c.To), []string{"Bob <bob@x.test>"}) ||
		!slices.Equal(addresses(c.Bcc), []string{" <dan@x.test>"}) || !strings.Contains(c.HTML, "Half done") {
		t.Errorf("opened draft = %+v", c)
	}
	again, err := h.c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: id})
	if err != nil || again.ID != d.ID {
		t.Errorf("opening again = %+v, %v; want draft %d", again, err, d.ID)
	}

	c.Subject = "Finished"
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: c}); err != nil {
		t.Fatal(err)
	}
	// The adopted copy is untagged, so ADR-0065 keeps it: the new tagged copy
	// is saved beside it, and no deletion can take the untagged one.
	h.waitServer("Drafts", "the new copy saved beside the adopted untagged one", func(raws [][]byte) bool {
		if len(raws) != 2 {
			return false
		}
		var kept, fresh bool
		for _, raw := range raws {
			switch {
			case bytes.Contains(raw, []byte("Subject: Saved elsewhere")):
				kept = true
			case bytes.Contains(raw, []byte("Subject: Finished")):
				fresh = true
			}
		}
		return kept && fresh
	})
}

func TestIdentitySignatureAndReplyTo(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	ids, err := h.c.Identity().List(ctx, &api.IdentityListParams{AccountID: &h.acct})
	if err != nil || len(ids) != 1 || ids[0].Email != "ann@x.test" || ids[0].Name != "Ann Example" || !ids[0].IsDefault {
		t.Fatalf("identities = %+v, %v", ids, err)
	}
	sig := "<p>-- Ann</p>"
	up, err := h.c.Identity().Update(ctx, &api.IdentityUpdateParams{ID: ids[0].ID, ReplyTo: ptr("team@x.test"), SignatureHTML: &sig})
	if err != nil || up.ReplyTo != "team@x.test" || up.SignatureHTML != sig {
		t.Fatalf("update = %+v, %v", up, err)
	}
	if _, err := h.c.Identity().Update(ctx, &api.IdentityUpdateParams{ID: ids[0].ID, ReplyTo: ptr("not an address")}); !isCode(err, api.CodeInvalidParams) {
		t.Errorf("a bad Reply-To = %v, want invalidParams", err)
	}
	d, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew})
	if err != nil || !strings.HasSuffix(d.Content.HTML, sig) {
		t.Fatalf("new draft html = %q, %v", d.Content.HTML, err)
	}
	c := d.Content
	c.To = []api.Address{bob}
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: c}); err != nil {
		t.Fatal(err)
	}
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	if data := h.smtp.Messages()[0].Data; !bytes.Contains(data, []byte("Reply-To: <team@x.test>")) {
		t.Errorf("no Reply-To in:\n%s", data)
	}
}

func TestDraftRequestsAreChecked(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	if _, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindReply}); !isCode(err, api.CodeInvalidParams) {
		t.Errorf("a reply without a source = %v", err)
	}
	missing := int64(999)
	if _, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindForward, SourceID: &missing}); !isCode(err, api.CodeNotFound) {
		t.Errorf("a forward of a missing message = %v", err)
	}
	d, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew})
	if err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(*api.DraftContent){
		"another identity": func(c *api.DraftContent) { c.IdentityID = 999 },
		"subject newline":  func(c *api.DraftContent) { c.Subject = "a\r\nBcc: x@y.test" },
		"address newline":  func(c *api.DraftContent) { c.To = []api.Address{{Address: "a@x.test\nBcc: x@y.test"}} },
	}
	for name, mutate := range bad {
		c := d.Content
		mutate(&c)
		if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: c}); !isCode(err, api.CodeInvalidParams) {
			t.Errorf("update with %s = %v, want invalidParams", name, err)
		}
	}
	if _, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID}); !isCode(err, api.CodeInvalidParams) {
		t.Errorf("sending without recipients = %v", err)
	}
	c := d.Content
	c.To = []api.Address{bob, {Address: "half-typed"}}
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: c}); err != nil {
		t.Fatalf("a draft may hold a half-typed address: %v", err)
	}
	if _, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID}); !isCode(err, api.CodeInvalidParams) {
		t.Errorf("sending to a half-typed address = %v", err)
	}
	for _, path := range []string{"relative.txt", t.TempDir()} {
		if _, err := h.c.Draft().Attach(ctx, &api.DraftAttachParams{ID: d.ID, Path: path}); !isCode(err, api.CodeInvalidParams) {
			t.Errorf("attach %q = %v", path, err)
		}
	}
	if n := len(h.smtp.Messages()); n != 0 {
		t.Errorf("SMTP server got %d messages", n)
	}
}

// TestOlderCopiesFromAnotherClient: a copy another client stored is marked
// from the edit on. One without a Message-ID is found by the place it was
// opened from, so only until the first save. One with it stays marked beside
// the saved copy, which the date maild gave that copy tells apart.
func TestOlderCopiesFromAnotherClient(t *testing.T) {
	for _, tc := range []struct{ name, header string }{
		{"with a Message-ID", "Message-ID: <elsewhere@x.test>\r\n"},
		{"without a Message-ID", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newSendHarness(t, 0)
			ctx := t.Context()
			raw := func(subject, header string) string {
				return "From: Ann <ann@x.test>\r\nTo: bob@x.test\r\nDate: Wed, 07 Oct 2026 09:30:00 +0000\r\n" +
					"Subject: " + subject + "\r\n" + header + "Content-Type: text/plain\r\n\r\nHalf done\r\n"
			}
			id := h.deliver("Drafts", raw("Edited here", tc.header), "Edited here", imap.FlagDraft)
			h.deliver("Drafts", raw("Left alone", ""), "Left alone", imap.FlagDraft)
			older := func() []int64 {
				t.Helper()
				ids, err := h.c.Draft().OlderCopies(ctx, &api.DraftOlderCopiesParams{})
				if err != nil {
					t.Fatal(err)
				}
				return ids
			}
			readOnly := func(on bool) {
				t.Helper()
				if _, err := h.c.Account().Update(ctx, &api.AccountUpdateParams{ID: h.acct, ReadOnly: ptr(on)}); err != nil {
					t.Fatal(err)
				}
			}
			d, err := h.c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: id})
			if err != nil {
				t.Fatal(err)
			}
			if got := older(); len(got) != 0 {
				t.Fatalf("older copies of a draft only opened = %v", got)
			}
			readOnly(true) // the edit stays on this computer, as offline
			d.Content.HTML = "<p>All done</p>"
			if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: d.Content}); err != nil {
				t.Fatal(err)
			}
			if got := older(); !slices.Equal(got, []int64{id}) {
				t.Fatalf("older copies after the edit = %v, want [%d]", got, id)
			}
			readOnly(false)
			waitUntil(t, 10*time.Second, "the saved copy in the store", func() bool {
				ids, err := h.srv.DB.ViewIDs(ctx, store.ViewFilter{Role: "drafts"})
				return err == nil && len(ids) == 3
			})
			want := []int64{id}
			if tc.header == "" {
				want = []int64{} // the save replaced the place that found it
			}
			if got := older(); !slices.Equal(got, want) {
				t.Fatalf("older copies beside the saved one = %v, want %v", got, want)
			}
		})
	}
}

// TestDraftOpenDuringResyncCannotDeleteOtherMail is case 6 of #449: a resync
// writes a new UIDVALIDITY while draft.open adopts a copy. The adopted UID is
// then stale, and a later discard must still delete nothing but that copy.
func TestDraftOpenDuringResyncCannotDeleteOtherMail(t *testing.T) {
	mem, gates := imapxtest.StartMemFullGated(t)
	h := newSendHarnessMem(t, 0, mem)
	ctx := t.Context()
	raw := "From: Ann <ann@x.test>\r\nTo: bob@x.test\r\nSubject: Saved elsewhere\r\n" +
		"Message-ID: <opened@x.test>\r\nX-Frostmail-Copy: adopted-tag\r\nContent-Type: text/plain\r\n\r\nHalf done\r\n"
	id := h.deliver("Drafts", raw, "Saved elsewhere", imap.FlagDraft)

	hold := gates.HoldFetch()
	type opened struct {
		d   *api.Draft
		err error
	}
	done := make(chan opened, 1)
	go func() {
		d, err := h.c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: id})
		done <- opened{d, err}
	}()
	select {
	case <-hold.Reached:
	case <-time.After(10 * time.Second):
		t.Fatal("draft.open never fetched the copy")
	}

	// The resync renumbers Drafts and puts unrelated mail at the adopted UID.
	if err := mem.User.Delete("Drafts"); err != nil {
		t.Fatal(err)
	}
	if err := mem.User.Create("Drafts", &imap.CreateOptions{SpecialUse: []imap.MailboxAttr{imap.MailboxAttrDrafts}}); err != nil {
		t.Fatal(err)
	}
	other := "From: Other <other@x.test>\r\nSubject: Unrelated\r\nMessage-ID: <other@x.test>\r\n\r\nother\r\n"
	appended, err := mem.User.Append("Drafts", strings.NewReader(other), &imap.AppendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	otherUID := uint32(appended.UID)
	hold.Release()

	var open opened
	select {
	case open = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("draft.open did not finish")
	}
	if open.err != nil {
		t.Fatal(open.err)
	}
	uid, path, tag, _, _ := draftCopyFields(t, h, open.d.ID)
	if path != "Drafts" || uid == 0 || tag != "adopted-tag" {
		t.Fatalf("adopted copy = uid %d path %q tag %q", uid, path, tag)
	}
	// The recreated Drafts holds the unrelated message at the adopted UID:
	// the proof must keep exactly that message.
	if uid != otherUID {
		t.Fatalf("adopted uid %d; the recreated Drafts gave the unrelated mail uid %d", uid, otherUID)
	}

	if err := h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: open.d.ID}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "the copy-deletion op to settle", func() bool {
		ops, err := h.srv.DB.QueuedOps(ctx, h.acct, "delete")
		return err == nil && len(ops) == 0
	})
	raws := h.serverMessages("Drafts")
	if len(raws) != 1 || !bytes.Contains(raws[0], []byte("<other@x.test>")) {
		t.Fatalf("Drafts after the discard holds %d messages; want only the unrelated one", len(raws))
	}
	s, err := imapx.Open(ctx, mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Select(ctx, "Drafts"); err != nil {
		t.Fatal(err)
	}
	uids, err := s.UIDs(ctx)
	if err != nil || len(uids) != 1 || uids[0] != otherUID {
		t.Fatalf("Drafts after the discard holds uids %v (%v); want the unrelated one at %d", uids, err, otherUID)
	}
}
