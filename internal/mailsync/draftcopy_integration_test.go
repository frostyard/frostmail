//go:build integration

package mailsync_test

// The Dovecot control of plan 0019 Phase 2 (ADR-0065): a discarded draft
// keeps the unrelated message now at its recorded UID after a server-side
// Drafts role change, and a draft saved twice leaves exactly one copy and
// records no kept entry. Run with make engine-it.
//
// The container is disposable and one test run uses it exclusively. Every
// mailbox and message here is synthetic and carries this run's ID; a cleanup
// that cannot prove an artifact is its own refuses instead of deleting, and
// fails the test under the name of the step that refused.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
)

// The cleanup steps of this file's fixtures, named in a failure so that the
// step which refused is the one the test reports.
const (
	itStepRemoveCopy        = "remove the test's copy from the mailbox that left the Drafts name"
	itStepDeleteReplacement = "delete the replacement Drafts"
	itStepRestoreDrafts     = "restore the Drafts name"
	itStepRemoveGuard       = "remove the guard mailbox"
)

// itRunID makes every synthetic Message-ID of one run unique.
func itRunID(t *testing.T) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", b)
}

func itSyntheticID(run, what string) string {
	return "n1203-12-" + what + "-" + run + "@mailtest.test"
}

// itSyntheticMessage is a synthetic message for the container; nothing
// delivers it outside mailtest.test.
func itSyntheticMessage(msgid string) []byte {
	return []byte("From: Test Four <test4@mailtest.test>\r\n" +
		"To: Test Five <test5@mailtest.test>\r\n" +
		"Subject: Integration: synthetic " + msgid + "\r\n" +
		"Message-ID: <" + msgid + ">\r\n" +
		"Date: Thu, 03 Dec 2026 12:00:00 +0000\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"synthetic message for plan 0019's Dovecot control\r\n")
}

// itDial4 is the container connection of test4, the account the tests drive.
func itDial4(t *testing.T) imapx.DialOptions {
	return imapx.DialOptions{
		Host: itHost(t), Port: 993, TLS: api.TLSModeTLS, Username: "test4@mailtest.test",
		Password: itPassword, InsecureSkipVerify: true,
	}
}

// itRaw4 opens an independent IMAP session as test4. t.Cleanup closes it.
func itRaw4(t *testing.T) *imapx.Session {
	t.Helper()
	s, err := imapx.Open(t.Context(), itDial4(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// itMessageID returns the one Message-ID of raw without its angle brackets,
// or "" when raw does not have exactly one.
func itMessageID(raw []byte) string {
	ids := copyHeaderValues(raw, "Message-ID")
	if len(ids) != 1 {
		return ""
	}
	id := trimAngle(ids[0])
	return id
}

func trimAngle(v string) string {
	for len(v) > 0 && (v[0] == ' ' || v[0] == '\t' || v[0] == '\r' || v[0] == '\n' || v[0] == '<') {
		v = v[1:]
	}
	for len(v) > 0 && (v[len(v)-1] == ' ' || v[len(v)-1] == '\t' || v[len(v)-1] == '\r' || v[len(v)-1] == '\n' || v[len(v)-1] == '>') {
		v = v[:len(v)-1]
	}
	return v
}

// itDraftCopy waits for a draft's recorded server copy whose UID is not
// skip and returns the row.
func itDraftCopy(t *testing.T, h *itHarness, id int64, skip uint32) store.Draft {
	t.Helper()
	var row store.Draft
	waitUntil(t, 30*time.Second, "the draft's recorded copy", func() bool {
		r, err := h.srv.DB.GetDraft(t.Context(), id)
		if err != nil {
			return false
		}
		row = r
		return r.ServerUID != 0 && r.ServerUID != skip && r.ServerTag != ""
	})
	return row
}

// itKeptEntries returns the draftcopykept entries of accountID after seq.
func itKeptEntries(h *itHarness, after, accountID int64) []api.ActivityEntry {
	var out []api.ActivityEntry
	for _, e := range h.srv.Activity.Recent(activity.MaxRecent) {
		if e.Seq > after && e.Kind == api.ActivityKindDraftcopykept &&
			e.AccountID != nil && *e.AccountID == accountID {
			out = append(out, e)
		}
	}
	return out
}

// itExpungeExact deletes only the messages of path whose single Message-ID
// is one of ids. It never deletes another test's or the fixture's mail.
func itExpungeExact(ctx context.Context, s *imapx.Session, path string, ids ...string) error {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	if _, err := s.Select(ctx, path); err != nil {
		return err
	}
	uids, err := s.UIDs(ctx)
	if err != nil {
		return err
	}
	var del []uint32
	for _, uid := range uids {
		raw, err := s.FetchRaw(ctx, uid)
		if errors.Is(err, imapx.ErrNoMessage) {
			continue
		}
		if err != nil {
			return err
		}
		if want[itMessageID(raw)] {
			del = append(del, uid)
		}
	}
	if len(del) == 0 {
		return nil
	}
	if err := s.StoreFlags(ctx, del, []string{`\Deleted`}, nil); err != nil {
		return err
	}
	return s.Expunge(ctx, del)
}

// itCreateOwned creates path only when it does not exist, and returns its
// UIDVALIDITY. imapx.Session.Create treats ALREADYEXISTS as success, so the
// raw client is used: a path this test did not create is an error. onCreate,
// when not nil, is called the moment the CREATE succeeded and before any
// later step can fail, so a cleanup registered beforehand knows the mailbox
// exists even when its UIDVALIDITY was never read. It is not called when the
// create stops before the CREATE, so such a cleanup finds nothing to remove.
func itCreateOwned(ctx context.Context, t *testing.T, path string, onCreate func()) uint32 {
	t.Helper()
	c, err := imapx.Dial(ctx, itDial4(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Create(path, nil).Wait(); err != nil {
		t.Fatalf("exclusive create %q: %v", path, err)
	}
	if onCreate != nil {
		onCreate()
	}
	sel, err := c.Select(path, nil).Wait()
	if err != nil {
		t.Fatalf("select the created %q: %v", path, err)
	}
	if sel.UIDValidity == 0 {
		t.Fatalf("%q has UIDVALIDITY 0", path)
	}
	return sel.UIDValidity
}

// itDeleteOwnedMailbox deletes path only when it is still the created
// instance (validity) and holds nothing but ids. It refuses otherwise, and
// an error says why; nothing is deleted on refusal.
//
// The identity and emptiness checks are not atomic with the delete: IMAP
// DELETE verifies neither UIDVALIDITY nor the mailbox being empty, and both
// checks run client-side just before it. They hold only because the fixture
// is disposable and used exclusively for one run; another client appending
// to path between a check and the DELETE defeats them and leaves its mail in
// the mailbox the delete removes. Keeping the checks as close to the DELETE
// as possible is all this fixture can do about that, so the delete's own
// connection is opened before the final check and the DELETE follows it at
// once.
func itDeleteOwnedMailbox(ctx context.Context, t *testing.T, s *imapx.Session, path string, validity uint32, ids ...string) error {
	t.Helper()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	check := func() ([]uint32, error) {
		sel, err := s.Select(ctx, path)
		if err != nil {
			return nil, err
		}
		if sel.UIDValidity != validity {
			return nil, fmt.Errorf("UIDVALIDITY %d is not the created %d", sel.UIDValidity, validity)
		}
		return s.UIDs(ctx)
	}
	uids, err := check()
	if err != nil {
		return err
	}
	var owned []uint32
	for _, uid := range uids {
		raw, err := s.FetchRaw(ctx, uid)
		if errors.Is(err, imapx.ErrNoMessage) {
			continue
		}
		if err != nil {
			return err
		}
		id := itMessageID(raw)
		if !want[id] {
			return fmt.Errorf("UID %d holds %q, which this test did not seed", uid, id)
		}
		owned = append(owned, uid)
	}
	if len(owned) > 0 {
		if err := s.StoreFlags(ctx, owned, []string{`\Deleted`}, nil); err != nil {
			return err
		}
		if err := s.Expunge(ctx, owned); err != nil {
			return err
		}
	}
	// The delete runs on its own connection, prepared before the final
	// ownership and emptiness check so that nothing but the DELETE follows
	// that check.
	d, err := imapx.Dial(ctx, itDial4(t))
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err := s.Select(ctx, "INBOX"); err != nil {
		return err
	}
	uids, err = check()
	if err != nil {
		return err
	}
	if len(uids) != 0 {
		return fmt.Errorf("%d messages remain before delete", len(uids))
	}
	return d.Delete(path).Wait()
}

// TestDraftCopyKeptAfterRoleChangeOnDovecot is plan 0019 Phase 2's role-change
// control. The Drafts mailbox is renamed away and a fresh Drafts is made;
// the fresh one gets an unrelated message at the copy's exact UID. The
// discard proves the recorded path by content, keeps the unrelated message
// and records draftcopykept/notProven.
func TestDraftCopyKeptAfterRoleChangeOnDovecot(t *testing.T) {
	h := startIT(t, t.TempDir(), true, nil)
	ctx := t.Context()
	run := itRunID(t)

	// A pre-existing message in the Drafts mailbox: the cleanup must put the
	// renamed mailbox back without touching it.
	setup := itRaw4(t)
	preexistingID := itSyntheticID(run, "preexisting")
	preexistingUID, err := setup.Append(ctx, "Drafts", itSyntheticMessage(preexistingID), nil)
	if err != nil {
		t.Fatal(err)
	}
	if preexistingUID == 0 {
		t.Fatal("the pre-existing message got no UID")
	}

	d := h.draftTo("Integration: draft copy after a Drafts role change")
	saved := itDraftCopy(t, h, d.ID, 0)
	if saved.ServerPath != "Drafts" {
		t.Fatalf("the copy was saved at %q, want Drafts", saved.ServerPath)
	}
	if saved.ServerUID == preexistingUID {
		t.Fatalf("the copy reused the pre-existing message's UID %d", preexistingUID)
	}

	// The role change uses its own session: a session that had the mailbox
	// selected sees it renamed, so later commands on it name the old mailbox.
	mover := itRaw4(t)
	oldSel, err := mover.Select(ctx, saved.ServerPath)
	if err != nil {
		t.Fatal(err)
	}
	oldValidity := oldSel.UIDValidity
	copyRaw, err := mover.FetchRaw(ctx, saved.ServerUID)
	if err != nil {
		t.Fatalf("read the copy at UID %d: %v", saved.ServerUID, err)
	}
	if got := itMessageID(copyRaw); got != saved.MessageID {
		t.Fatalf("the copy at UID %d has Message-ID %q, want %q", saved.ServerUID, got, saved.MessageID)
	}
	tags := copyHeaderValues(copyRaw, "X-Frostmail-Copy")
	if len(tags) != 1 || tags[0] != saved.ServerTag {
		t.Fatalf("the copy at UID %d has tags %q, want exactly %q", saved.ServerUID, tags, saved.ServerTag)
	}

	// The role change: the mailbox holding the copy leaves the Drafts name,
	// and a fresh Drafts takes it.
	movedPath := "OldDrafts-n1203-12"
	if err := mover.Rename(ctx, "Drafts", movedPath); err != nil {
		t.Fatal(err)
	}
	created := false
	var newValidity uint32
	var seeded []string
	// Restore the name at once, before any later command can fail. Only the
	// test's own messages are removed; the renamed mailbox keeps all other
	// mail, and the replacement Drafts is deleted only when it is still the
	// instance this test created and holds nothing but its seeded messages.
	// Each step that refuses fails the test under its own name and leaves the
	// server as it is: on an ownership or content mismatch both mailbox
	// instances stay, because neither can be told apart from mail this test
	// did not seed.
	var restoreOnce sync.Once
	restore := func() {
		restoreOnce.Do(func() {
			// t.Context is canceled before cleanups run.
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			c, err := imapx.Open(ctx, itDial4(t))
			if err != nil {
				t.Errorf("cleanup step %q: open a session: %v", itStepRemoveCopy, err)
				return
			}
			defer c.Close()
			// The mailbox that left the name must still be the saved instance
			// before anything is removed from it or renamed onto the Drafts
			// name. On a mismatch neither instance can be told apart from mail
			// this test did not seed, so both are preserved and nothing is
			// deleted or renamed.
			movedSel, err := c.Select(ctx, movedPath)
			if err != nil {
				t.Errorf("cleanup step %q: select %s: %v; both mailbox instances preserved", itStepRestoreDrafts, movedPath, err)
				return
			}
			if movedSel.UIDValidity != oldValidity {
				t.Errorf("cleanup step %q: %s UIDVALIDITY = %d, want the saved %d; both mailbox instances preserved", itStepRestoreDrafts, movedPath, movedSel.UIDValidity, oldValidity)
				return
			}
			if err := itExpungeExact(ctx, c, movedPath, saved.MessageID); err != nil {
				t.Errorf("cleanup step %q in %s: %v", itStepRemoveCopy, movedPath, err)
			}
			if created {
				if newValidity == 0 {
					// The mailbox was created but its identity was never read,
					// so no instance can be proven this test's own: nothing is
					// deleted and both instances are preserved.
					t.Errorf("cleanup step %q: %q exists without a recorded UIDVALIDITY", itStepDeleteReplacement, "Drafts")
					return
				}
				if err := itDeleteOwnedMailbox(ctx, t, c, "Drafts", newValidity, seeded...); err != nil {
					t.Errorf("cleanup step %q refused for %q, both instances preserved: %v", itStepDeleteReplacement, "Drafts", err)
					return
				}
			}
			if err := c.Rename(ctx, movedPath, "Drafts"); err != nil {
				t.Errorf("cleanup step %q from %s: %v", itStepRestoreDrafts, movedPath, err)
				return
			}
			// The name must hold the saved instance again: a rename that left
			// another instance under the name is a failed restore too.
			sel, err := c.Select(ctx, "Drafts")
			if err != nil {
				t.Errorf("cleanup step %q: select %q: %v", itStepRestoreDrafts, "Drafts", err)
				return
			}
			if sel.UIDValidity != oldValidity {
				t.Errorf("cleanup step %q: %q UIDVALIDITY = %d, want the saved %d", itStepRestoreDrafts, "Drafts", sel.UIDValidity, oldValidity)
			}
		})
	}
	t.Cleanup(restore)
	newValidity = itCreateOwned(ctx, t, "Drafts", func() { created = true })
	s := itRaw4(t)
	newSel, err := s.Select(ctx, "Drafts")
	if err != nil {
		t.Fatal(err)
	}
	if newSel.UIDValidity != newValidity {
		t.Fatalf("Drafts UIDVALIDITY = %d, want the created %d", newSel.UIDValidity, newValidity)
	}
	if oldValidity == 0 || newValidity == 0 || oldValidity == newValidity {
		t.Fatalf("the role change kept one mailbox instance: %q UIDVALIDITY %d, %q UIDVALIDITY %d", saved.ServerPath, oldValidity, "Drafts", newValidity)
	}
	// The mailbox that left the name still holds the copy under its old
	// UIDVALIDITY; the fresh Drafts is a distinct mailbox instance.
	movedSel, err := s.Select(ctx, movedPath)
	if err != nil {
		t.Fatal(err)
	}
	if movedSel.UIDValidity != oldValidity {
		t.Fatalf("%s UIDVALIDITY = %d, want the saved mailbox's %d", movedPath, movedSel.UIDValidity, oldValidity)
	}

	// Read the roles from the real setup: the fresh mailbox is Drafts and
	// the mailbox that left the name is not.
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]api.MailboxRole{}
	for _, mb := range list {
		roles[mb.Path] = mb.Role
	}
	if roles["Drafts"] != api.MailboxRoleDrafts {
		t.Fatalf("the fresh Drafts role = %q, want drafts; %v", roles["Drafts"], roles)
	}
	if roles[movedPath] == api.MailboxRoleDrafts {
		t.Fatalf("%s still has the Drafts role: %v", movedPath, roles)
	}

	// Seed an unrelated synthetic message at the copy's exact UID. A fresh
	// mailbox's first message gets UID 1, so earlier UIDs are filled.
	for uid := uint32(1); uid < saved.ServerUID; uid++ {
		filler := itSyntheticID(run, fmt.Sprintf("filler-%d", uid))
		if _, err := s.Append(ctx, "Drafts", itSyntheticMessage(filler), nil); err != nil {
			t.Fatalf("append filler %d: %v", uid, err)
		}
		seeded = append(seeded, filler)
	}
	unrelatedID := itSyntheticID(run, "unrelated")
	unrelatedUID, err := s.Append(ctx, "Drafts", itSyntheticMessage(unrelatedID), nil)
	if err != nil {
		t.Fatal(err)
	}
	seeded = append(seeded, unrelatedID)
	if unrelatedUID != saved.ServerUID {
		t.Fatalf("the unrelated message got UID %d, want the recorded copy's UID %d", unrelatedUID, saved.ServerUID)
	}
	if _, err := s.Select(ctx, "Drafts"); err != nil {
		t.Fatal(err)
	}
	unrelatedRaw, err := s.FetchRaw(ctx, unrelatedUID)
	if err != nil {
		t.Fatal(err)
	}
	if got := itMessageID(unrelatedRaw); got != unrelatedID {
		t.Fatalf("UID %d holds Message-ID %q, want the unrelated %q", unrelatedUID, got, unrelatedID)
	}
	if got := itMessageID(unrelatedRaw); got == saved.MessageID {
		t.Fatalf("UID %d's Message-ID is still the draft's %q", unrelatedUID, got)
	}
	if tags := copyHeaderValues(unrelatedRaw, "X-Frostmail-Copy"); len(tags) != 0 {
		t.Fatalf("the unrelated message carries X-Frostmail-Copy: %q", tags)
	}

	before := h.newestActivity()
	if err := h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID}); err != nil {
		t.Fatal(err)
	}
	h.waitReplayed()

	// Read Dovecot independently, by UID: the unrelated message survives.
	if _, err := s.Select(ctx, "Drafts"); err != nil {
		t.Fatal(err)
	}
	survived, err := s.FetchRaw(ctx, unrelatedUID)
	if err != nil {
		t.Fatalf("the unrelated message at UID %d is gone: %v", unrelatedUID, err)
	}
	if got := itMessageID(survived); got != unrelatedID {
		t.Fatalf("UID %d after the discard holds %q, want %q", unrelatedUID, got, unrelatedID)
	}
	uids, err := s.SearchMessageID(ctx, saved.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(uids, unrelatedUID) {
		t.Fatalf("the draft's Message-ID search still names UID %d", unrelatedUID)
	}

	var kept api.ActivityEntry
	waitUntil(t, 30*time.Second, "the draftcopykept entry", func() bool {
		entries := itKeptEntries(h, before, h.acct)
		if len(entries) == 0 {
			return false
		}
		kept = entries[len(entries)-1]
		return true
	})
	if kept.Path == nil || *kept.Path != saved.ServerPath {
		t.Fatalf("draftcopykept path = %v, want %q; entry %+v", kept.Path, saved.ServerPath, kept)
	}
	if kept.Reason == nil || *kept.Reason != api.DraftCopyKeptReasonNotproven {
		t.Fatalf("draftcopykept reason = %v, want notproven; entry %+v", kept.Reason, kept)
	}

	// Restore the role change here and prove the pre-existing message in the
	// renamed mailbox survived. Only the sentinel itself is removed after.
	restore()
	check := itRaw4(t)
	if _, err := check.Select(ctx, "Drafts"); err != nil {
		t.Fatal(err)
	}
	preexistingRaw, err := check.FetchRaw(ctx, preexistingUID)
	if err != nil {
		t.Fatalf("the pre-existing message at UID %d did not survive the restore: %v", preexistingUID, err)
	}
	if got := itMessageID(preexistingRaw); got != preexistingID {
		t.Fatalf("the pre-existing UID %d holds Message-ID %q, want %q", preexistingUID, got, preexistingID)
	}
	if err := itExpungeExact(ctx, check, "Drafts", preexistingID); err != nil {
		t.Fatalf("remove the test's pre-existing sentinel: %v", err)
	}

	t.Logf("role change: saved Drafts UIDVALIDITY %d, path %q, copy UID %d Message-ID %q tag %q; pre-existing UID %d Message-ID %q survived the restore; moved instance %q UIDVALIDITY %d; fresh instance %q UIDVALIDITY %d; unrelated UID %d Message-ID %q; kept path %q reason %q seq %d",
		oldValidity, saved.ServerPath, saved.ServerUID, saved.MessageID, saved.ServerTag, preexistingUID, preexistingID,
		movedPath, movedSel.UIDValidity, "Drafts", newValidity, unrelatedUID, unrelatedID, *kept.Path, *kept.Reason, kept.Seq)
}

// TestDraftSavedTwiceLeavesOneCopyOnDovecot is plan 0019 Phase 2's control:
// two saves of one draft leave one copy in Drafts, and the replacement
// cleanup records no draftcopykept entry.
func TestDraftSavedTwiceLeavesOneCopyOnDovecot(t *testing.T) {
	h := startIT(t, t.TempDir(), true, nil)
	ctx := t.Context()

	before := h.newestActivity()
	d := h.draftTo("Integration: a draft saved twice")
	first := itDraftCopy(t, h, d.ID, 0)
	if first.ServerPath != "Drafts" {
		t.Fatalf("the first save was recorded at %q, want Drafts", first.ServerPath)
	}

	s := itRaw4(t)
	firstSel, err := s.Select(ctx, first.ServerPath)
	if err != nil {
		t.Fatal(err)
	}
	validity := firstSel.UIDValidity
	firstRaw, err := s.FetchRaw(ctx, first.ServerUID)
	if err != nil {
		t.Fatalf("read the first copy at UID %d: %v", first.ServerUID, err)
	}
	if got := itMessageID(firstRaw); got != first.MessageID {
		t.Fatalf("the first copy at UID %d has Message-ID %q, want %q", first.ServerUID, got, first.MessageID)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID})
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if busy, err := h.srv.DB.HasQueuedOps(ctx, h.acct); err == nil && !busy {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		// Only this draft's own copies may leave Drafts; the fixture's and
		// other tests' mail stays.
		c, err := imapx.Open(ctx, itDial4(t))
		if err != nil {
			t.Logf("cleanup: open a session: %v", err)
			return
		}
		defer c.Close()
		if err := itExpungeExact(ctx, c, first.ServerPath, first.MessageID); err != nil {
			t.Logf("cleanup: remove the test's copies in %s: %v", first.ServerPath, err)
		}
	})

	content := d.Content
	content.Subject = "Integration: a draft saved twice, once more"
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	second := itDraftCopy(t, h, d.ID, first.ServerUID)
	if second.ServerPath != "Drafts" {
		t.Fatalf("the second save was recorded at %q, want Drafts", second.ServerPath)
	}
	if second.ServerTag == first.ServerTag {
		t.Fatalf("both saves carry tag %q", first.ServerTag)
	}
	h.waitReplayed()

	var uids []uint32
	waitUntil(t, 30*time.Second, "one copy after the replacement cleanup", func() bool {
		if _, err := s.Select(ctx, second.ServerPath); err != nil {
			return false
		}
		got, err := s.SearchMessageID(ctx, second.MessageID)
		if err != nil {
			return false
		}
		uids = got
		return len(got) == 1 && got[0] == second.ServerUID
	})
	// The surviving second UID is the draft's copy by its exact Message-ID.
	survivor, err := s.FetchRaw(ctx, second.ServerUID)
	if err != nil {
		t.Fatalf("read the surviving second copy at UID %d: %v", second.ServerUID, err)
	}
	if got := itMessageID(survivor); got != second.MessageID {
		t.Fatalf("the surviving second UID %d holds Message-ID %q, want %q", second.ServerUID, got, second.MessageID)
	}
	if first.ServerUID == second.ServerUID {
		t.Fatalf("both saves recorded UID %d", first.ServerUID)
	}
	if _, err := s.FetchRaw(ctx, first.ServerUID); !errors.Is(err, imapx.ErrNoMessage) {
		t.Fatalf("the replacement left the first copy at UID %d: %v", first.ServerUID, err)
	}

	kept := itKeptEntries(h, before, h.acct)
	entries := h.srv.Activity.Recent(activity.MaxRecent)
	if len(kept) != 0 {
		for _, e := range kept {
			path := ""
			if e.Path != nil {
				path = *e.Path
			}
			reason := ""
			if e.Reason != nil {
				reason = string(*e.Reason)
			}
			t.Logf("#483 evidence: draftcopykept path %q reason %q seq %d at %s", path, reason, e.Seq, e.At.Format(time.RFC3339Nano))
		}
		t.Fatalf("the control recorded %d draftcopykept entries of %d in its window; #483 is a prerequisite, not this change: %+v",
			len(kept), len(entries), kept)
	}

	t.Logf("double save: Drafts UIDVALIDITY %d; first UID %d tag %q, second UID %d tag %q, Message-ID %q; both saves recorded at %q; surviving copies %v (count %d); window entries %d, kept 0",
		validity, first.ServerUID, first.ServerTag, second.ServerUID, second.ServerTag, second.MessageID,
		second.ServerPath, uids, len(uids), len(entries))
}

// itGuardMailbox is one refusal-case fixture mailbox: the instance this test
// created at path, and the messages this test seeded into it. Its cleanup is
// registered as soon as the mailbox exists, so a subtest that stops after
// creation still removes exactly these artifacts and never another mailbox.
// A recreated mailbox is recorded and guarded again. When the recorded
// instance or its content can no longer be proven the test's own, the cleanup
// deletes nothing and fails the test under the step's name.
type itGuardMailbox struct {
	mu       sync.Mutex
	path     string
	validity uint32
	seeded   []string
	removed  bool
}

// create creates path, registering its guarded cleanup first and again for
// every recreation, and records the instance this test created. The path is
// recorded only once the CREATE succeeded: a create that skips or fails
// before it leaves the record empty, so the cleanup removes nothing, while a
// created mailbox whose UIDVALIDITY was never read is known to exist and its
// cleanup fails closed instead of guessing at an instance.
func (g *itGuardMailbox) create(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	g.mu.Lock()
	g.path, g.validity, g.seeded, g.removed = "", 0, nil, false
	g.mu.Unlock()
	g.registerCleanup(t)
	validity := itCreateOwned(ctx, t, path, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.path = path
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	g.validity = validity
}

// registerCleanup registers the guarded removal of whatever instance the
// mailbox record holds when the cleanup runs. The last registration runs
// first and removes the current instance; the earlier ones then find it
// already removed.
func (g *itGuardMailbox) registerCleanup(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := g.remove(ctx, t); err != nil {
			t.Errorf("cleanup step %q refused or failed: %v", itStepRemoveGuard, err)
		}
	})
}

// seed records a Message-ID this test appended to the mailbox.
func (g *itGuardMailbox) seed(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seeded = append(g.seeded, id)
}

// instance returns the UIDVALIDITY of the recorded instance.
func (g *itGuardMailbox) instance() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.validity
}

// remove takes the recorded instance and deletes it under the ownership and
// emptiness guard. It is idempotent: only the first caller removes anything.
func (g *itGuardMailbox) remove(ctx context.Context, t *testing.T) error {
	t.Helper()
	g.mu.Lock()
	path, validity, seeded, done := g.path, g.validity, slices.Clone(g.seeded), g.removed
	g.removed = true
	g.mu.Unlock()
	if done || path == "" {
		return nil
	}
	if validity == 0 {
		return fmt.Errorf("%q exists without a recorded UIDVALIDITY", path)
	}
	c, err := imapx.Open(ctx, itDial4(t))
	if err != nil {
		return fmt.Errorf("open a session: %w", err)
	}
	defer c.Close()
	return itDeleteOwnedMailbox(ctx, t, c, path, validity, seeded...)
}

// TestRoleCleanupRefusesForeignDraftsOnDovecot is the negative of the
// ownership guard: a replacement holding mail this test did not seed, or a
// mailbox whose UIDVALIDITY is no longer the created instance's, is not
// deleted, and the synthetic message stays on the server.
func TestRoleCleanupRefusesForeignDraftsOnDovecot(t *testing.T) {
	ctx := t.Context()
	run := itRunID(t)
	for _, tc := range []struct {
		name       string
		replace    bool
		wantReason string
	}{
		{"nonempty", false, "which this test did not seed"},
		{"unowned", true, "is not the created"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "DraftsGuard-" + tc.name + "-n1203-12"
			var guard itGuardMailbox
			guard.create(ctx, t, path)
			s := itRaw4(t)
			foreignID := itSyntheticID(run, "foreign-"+tc.name)
			if _, err := s.Append(ctx, path, itSyntheticMessage(foreignID), nil); err != nil {
				t.Fatal(err)
			}
			guard.seed(foreignID)

			ownedValidity := guard.instance()
			expected := ownedValidity
			if tc.replace {
				// Delete and recreate the path: the guard still expects the
				// original instance, so this is an unowned replacement. The
				// recreated mailbox is guarded in turn, at once.
				if _, err := s.Select(ctx, "INBOX"); err != nil {
					t.Fatal(err)
				}
				if err := s.Delete(ctx, path); err != nil {
					t.Fatal(err)
				}
				guard.create(ctx, t, path)
				ownedValidity = guard.instance()
				if ownedValidity == expected {
					t.Fatalf("the replacement kept UIDVALIDITY %d", expected)
				}
				if _, err := s.Append(ctx, path, itSyntheticMessage(foreignID), nil); err != nil {
					t.Fatal(err)
				}
				guard.seed(foreignID)
			}

			err := itDeleteOwnedMailbox(ctx, t, s, path, expected)
			if err == nil {
				t.Fatalf("the cleanup deleted %s", path)
			}
			if !strings.Contains(err.Error(), tc.wantReason) {
				t.Fatalf("refusal = %v, want it to name %q", err, tc.wantReason)
			}
			t.Logf("cleanup refused %s: %v", path, err)

			if _, err := s.Select(ctx, path); err != nil {
				t.Fatal(err)
			}
			uids, err := s.UIDs(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(uids) != 1 {
				t.Fatalf("%s holds %d messages after the refusal, want the synthetic one", path, len(uids))
			}
			raw, err := s.FetchRaw(ctx, uids[0])
			if err != nil {
				t.Fatal(err)
			}
			if got := itMessageID(raw); got != foreignID {
				t.Fatalf("%s holds Message-ID %q, want the synthetic %q", path, got, foreignID)
			}

			// The mailbox is this test's own (its message is the seeded
			// foreign one), so the guarded cleanup removes it and only it.
			if err := guard.remove(ctx, t); err != nil {
				t.Fatalf("cleanup step %q refused or failed for %s: %v", itStepRemoveGuard, path, err)
			}
		})
	}
}
