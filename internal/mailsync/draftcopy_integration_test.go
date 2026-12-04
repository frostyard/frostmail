//go:build integration

package mailsync_test

// The Dovecot control of plan 0019 Phase 2 (ADR-0065): a discarded draft
// keeps the unrelated message now at its recorded UID after a server-side
// Drafts role change, and a draft saved twice leaves exactly one copy and
// records no kept entry. Run with make engine-it.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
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

// itDeleteAll removes every message of a mailbox through s.
func itDeleteAll(ctx context.Context, s *imapx.Session, path string) error {
	if _, err := s.Select(ctx, path); err != nil {
		return err
	}
	uids, err := s.UIDs(ctx)
	if err != nil || len(uids) == 0 {
		return err
	}
	if err := s.StoreFlags(ctx, uids, []string{`\Deleted`}, nil); err != nil {
		return err
	}
	return s.Expunge(ctx, uids)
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

	d := h.draftTo("Integration: draft copy after a Drafts role change")
	saved := itDraftCopy(t, h, d.ID, 0)
	if saved.ServerPath != "Drafts" {
		t.Fatalf("the copy was saved at %q, want Drafts", saved.ServerPath)
	}

	// The role change uses its own session: a session that had the mailbox
	// selected sees it renamed, so later commands on it name the old mailbox.
	mover := itRaw4(t)
	if _, err := mover.Select(ctx, saved.ServerPath); err != nil {
		t.Fatal(err)
	}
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
	s := itRaw4(t)
	created := false
	t.Cleanup(func() {
		// t.Context is canceled before cleanups run, and the test's own
		// session may have seen the mailbox it worked in deleted.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		c, err := imapx.Open(ctx, itDial4(t))
		if err != nil {
			t.Logf("cleanup: open a session: %v", err)
			return
		}
		defer c.Close()
		if created {
			// Deleting the mailbox also deletes the seeded messages.
			if err := c.Delete(ctx, "Drafts"); err != nil {
				t.Logf("cleanup: delete the fresh Drafts: %v", err)
			}
		}
		if err := itDeleteAll(ctx, c, movedPath); err != nil {
			t.Logf("cleanup: empty %s: %v", movedPath, err)
		}
		if _, err := c.Select(ctx, "INBOX"); err != nil {
			t.Logf("cleanup: select INBOX: %v", err)
		}
		if err := c.Rename(ctx, movedPath, "Drafts"); err != nil {
			t.Logf("cleanup: restore Drafts from %s: %v", movedPath, err)
		}
	})
	if err := s.Create(ctx, "Drafts"); err != nil {
		t.Fatal(err)
	}
	created = true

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
	}
	unrelatedID := itSyntheticID(run, "unrelated")
	unrelatedUID, err := s.Append(ctx, "Drafts", itSyntheticMessage(unrelatedID), nil)
	if err != nil {
		t.Fatal(err)
	}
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

	t.Logf("role change: copy path %q UID %d Message-ID %q tag %q; moved to %q; fresh Drafts path %q; unrelated UID %d Message-ID %q; kept path %q reason %q seq %d",
		saved.ServerPath, saved.ServerUID, saved.MessageID, saved.ServerTag, movedPath, "Drafts",
		unrelatedUID, unrelatedID, *kept.Path, *kept.Reason, kept.Seq)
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

	s := itRaw4(t)
	if _, err := s.Select(ctx, first.ServerPath); err != nil {
		t.Fatal(err)
	}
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
		if err := itDeleteAll(ctx, s, first.ServerPath); err != nil {
			t.Logf("cleanup: empty %s: %v", first.ServerPath, err)
		}
	})

	content := d.Content
	content.Subject = "Integration: a draft saved twice, once more"
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	second := itDraftCopy(t, h, d.ID, first.ServerUID)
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

	t.Logf("double save: first UID %d tag %q, second UID %d tag %q, Message-ID %q; Drafts copies %v (count %d); window entries %d, kept 0",
		first.ServerUID, first.ServerTag, second.ServerUID, second.ServerTag, second.MessageID, uids, len(uids), len(entries))
}
