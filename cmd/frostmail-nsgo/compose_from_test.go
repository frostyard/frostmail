//go:build linux && integration

package main

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// fromFixture is a maild with 3 accounts, in this order: ann@work.test,
// ann@archive.test (read-only) and ann@second.test, and the app with a
// compose window open on a new draft of the first account.
type fromFixture struct {
	t       *testing.T
	srv     *rpctest.Server
	c       *api.Client
	a       *nsgotest.App
	work    api.Account
	second  api.Account
	secondI api.Identity
	opened  api.Draft // the window's draft when it opened
}

func (f *fromFixture) account(email string, readOnly bool) api.Account {
	f.t.Helper()
	a, err := f.c.Account().Create(f.t.Context(), &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: email, DisplayName: "Ann", Auth: api.AuthKindPassword, ReadOnly: &readOnly,
		IMAP: &api.ServerConfig{Host: "imap.example.test", Port: 993, TLS: api.TLSModeTLS, Username: email},
		SMTP: &api.ServerConfig{Host: "smtp.example.test", Port: 587, TLS: api.TLSModeStartTLS, Username: email},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return *a
}

func (f *fromFixture) identities(acct int64) []api.Identity {
	f.t.Helper()
	ids, err := f.c.Identity().List(f.t.Context(), &api.IdentityListParams{AccountID: &acct})
	if err != nil || len(ids) == 0 {
		f.t.Fatalf("identities of account %d = %v, %v", acct, ids, err)
	}
	return ids
}

// drafts waits until maild's drafts satisfy ok, and returns them.
func (f *fromFixture) drafts(ok func([]api.Draft) bool) []api.Draft {
	f.t.Helper()
	var list []api.Draft
	f.a.WaitUntil(5*time.Second, func() bool {
		var err error
		list, err = f.c.Draft().List(f.t.Context(), &api.DraftListParams{})
		return err == nil && ok(list)
	})
	return list
}

func startFrom(t *testing.T) *fromFixture {
	t.Helper()
	srv := rpctest.Start(t)
	f := &fromFixture{t: t, srv: srv, c: srv.Dial(t)}
	f.work = f.account("ann@work.test", false)
	f.account("ann@archive.test", true)
	f.second = f.account("ann@second.test", false)
	f.secondI = f.identities(f.second.ID)[0]

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("FROSTMAIL_SOCKET", srv.Socket)
	f.a = nsgotest.Start(t, root, nsgotest.Size(1280, 820),
		nsgotest.Environment(core.Environment{OS: "linux", Idiom: core.IdiomDesktop, PixelRatio: 1}))
	f.a.WaitFor("id:connection >> text:Local", 20*time.Second)
	f.a.Press("label:Compose")
	f.a.WaitFor("label:Subject", 5*time.Second)
	f.a.WaitFor("label:From >> text:ann@work.test", 5*time.Second)
	f.opened = f.drafts(func(list []api.Draft) bool { return len(list) == 1 })[0]
	if f.opened.AccountID != f.work.ID {
		t.Fatalf("the new draft's account = %d, want %d", f.opened.AccountID, f.work.ID)
	}
	return f
}

// chooseSecond chooses ann@second.test in From.
func (f *fromFixture) chooseSecond() {
	f.t.Helper()
	f.a.Press("label:From")
	f.a.WaitFor("role:option ann@second.test", 5*time.Second)
	f.a.Press("role:option ann@second.test")
}

// TestFromListsEveryAccountAndMovesTheDraft checks the compose window's
// From menu (ADR-0065): a new message from All Inboxes starts in the first
// account, From lists the identities of every account that is not
// read-only, and choosing another account's identity, with no other edit,
// moves the draft to that account. The window then edits the new draft.
func TestFromListsEveryAccountAndMovesTheDraft(t *testing.T) {
	f := startFrom(t)
	a := f.a
	a.Press("label:From")
	a.WaitFor("role:option ann@second.test", 5*time.Second)
	a.Find("role:option ann@work.test")
	if a.Exists("role:option ann@archive.test") {
		t.Error("From lists the identity of a read-only account")
	}
	a.Press("role:option ann@second.test")
	a.Advance(time.Second) // the window's quiet time before a save
	moved := f.drafts(func(list []api.Draft) bool {
		return len(list) == 1 && list[0].AccountID == f.second.ID
	})[0]
	if moved.Content.IdentityID != f.secondI.ID || moved.ID == f.opened.ID {
		t.Errorf("the moved draft = %+v; want a new draft with identity %d", moved, f.secondI.ID)
	}

	a.Type("label:To", "bob@example.test")
	a.Type("label:Subject", "From the second account")
	a.Press("label:Save and close")
	a.WaitUntil(5*time.Second, func() bool { return !a.Exists("label:Subject") })
	saved := f.drafts(func(list []api.Draft) bool {
		return len(list) == 1 && list[0].Content.Subject == "From the second account"
	})[0]
	if saved.ID != moved.ID || saved.AccountID != f.second.ID || len(saved.Content.To) != 1 {
		t.Errorf("the saved draft = %+v; want draft %d in account %d (not %d) with its recipient", saved, moved.ID, f.second.ID, f.work.ID)
	}
}

// TestFromMovesAgainAfterALostReply: maild moved the draft, but the window
// did not get the reply (here the test moves it). The window's next save
// calls draft.move again with the old ID and the same account, which
// returns the moved draft unchanged; the window goes on with it and saves
// its own content into it with draft.update.
func TestFromMovesAgainAfterALostReply(t *testing.T) {
	f := startFrom(t)
	content := f.opened.Content
	content.IdentityID = f.secondI.ID
	moved, err := f.c.Draft().Move(f.t.Context(), &api.DraftMoveParams{ID: f.opened.ID, AccountID: f.second.ID, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	f.chooseSecond()
	f.a.Type("label:Subject", "After the lost reply")
	f.a.Press("label:Save and close")
	f.a.WaitUntil(5*time.Second, func() bool { return !f.a.Exists("label:Subject") })
	saved := f.drafts(func(list []api.Draft) bool {
		return len(list) == 1 && list[0].Content.Subject == "After the lost reply"
	})[0]
	if saved.ID != moved.ID || saved.AccountID != f.second.ID {
		t.Errorf("the saved draft = %+v; want draft %d in account %d", saved, moved.ID, f.second.ID)
	}
}

// TestFromRefusesAStaleAccount: the window read the identities when it
// opened. When the identity it shows for ann@second.test is of another
// account now (its account was removed, and the ID was given to a new
// account's identity), the move is refused and the draft stays.
func TestFromRefusesAStaleAccount(t *testing.T) {
	f := startFrom(t)
	ctx := f.t.Context()
	f.chooseSecond() // the save waits for the quiet time
	if err := f.c.Account().Delete(ctx, &api.AccountDeleteParams{ID: f.second.ID}); err != nil {
		t.Fatal(err)
	}
	third := f.account("ann@third.test", false)
	if ids := f.identities(third.ID); ids[0].ID != f.secondI.ID {
		t.Fatalf("the new account's identity = %d; the test needs ID %d again", ids[0].ID, f.secondI.ID)
	}
	f.a.Advance(time.Second)
	f.a.WaitFor("text:is not of account", 5*time.Second)
	list := f.drafts(func([]api.Draft) bool { return true })
	if len(list) != 1 || list[0].ID != f.opened.ID || list[0].AccountID != f.work.ID {
		t.Errorf("drafts = %+v; want draft %d in account %d only", list, f.opened.ID, f.work.ID)
	}
}

// heldFile is a file of size bytes whose reader stops after its first
// chunk (1 MiB, the window's chunk) until release is closed.
func heldFile(size int, release <-chan struct{}, held chan<- struct{}) core.File {
	data := bytes.Repeat([]byte("x"), size)
	return core.File{Name: "big.bin", MIME: "application/octet-stream", Size: int64(size), Opener: func() (io.ReadCloser, error) {
		return &heldReader{data: data, release: release, held: held}, nil
	}}
}

type heldReader struct {
	data    []byte
	off     int
	release <-chan struct{}
	held    chan<- struct{}
}

func (r *heldReader) Read(p []byte) (int, error) {
	if r.off >= len(r.data) {
		return 0, io.EOF
	}
	if r.off >= 1<<20 && r.held != nil {
		close(r.held)
		r.held = nil
		<-r.release
	}
	end := min(len(r.data), r.off+len(p))
	if r.off < 1<<20 {
		end = min(end, 1<<20)
	}
	n := copy(p, r.data[r.off:end])
	r.off += n
	return n, nil
}

func (r *heldReader) Close() error { return nil }

// TestFromMoveWaitsForAnUpload: an upload that runs when the window's move
// is due goes on with the draft it started on, and the move waits for it:
// the moved draft has the whole attachment.
func TestFromMoveWaitsForAnUpload(t *testing.T) {
	if nsgotest.Target() != "" {
		// A target's app reads a picked file in its own process: the held
		// reader, which stops the upload between chunks, is the test's.
		t.Skip("headless only: the held file's reader runs in the test's process")
	}
	release, held := make(chan struct{}), make(chan struct{})
	const size = 5<<19 + 7 // 3 chunks
	f := startFrom(t)
	f.a.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{heldFile(size, release, held)} }
	f.chooseSecond()
	f.a.Press("label:Attach file")
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("the upload did not reach its second chunk")
	}
	f.a.Advance(time.Second) // the move is due while the upload holds
	if list := f.drafts(func([]api.Draft) bool { return true }); len(list) != 1 || list[0].AccountID != f.work.ID {
		t.Errorf("drafts while the upload holds = %+v; want the draft still in account %d", list, f.work.ID)
	}
	close(release)
	moved := f.drafts(func(list []api.Draft) bool {
		return len(list) == 1 && list[0].AccountID == f.second.ID && len(list[0].Attachments) == 1
	})[0]
	if moved.Attachments[0].Size != size {
		t.Errorf("the moved draft's attachment = %+v; want %d bytes", moved.Attachments[0], size)
	}
}
