package mailsync

import (
	"context"
	"slices"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
)

func TestAbsentIMAPDraftCopySettlesQuietly(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cleaned bool
	}{
		{name: "append never landed"},
		{name: "after cleanup", cleaned: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newGmailEnv(t)
			env.a.gmail = false
			hub := activity.New(nil)
			env.a.m.cfg.Activity = hub
			mem := imapxtest.StartMemFull(t)
			s, err := imapx.Open(t.Context(), mem.DialOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var uid uint32
			if tc.cleaned {
				uid = appendRaw(t, s, "Drafts", "draft@x", "tag")
				queueOn(t, env, "Drafts", uid, "draft@x", "tag")
				if n := replayOn(t, env, s); n != 0 {
					t.Fatalf("after first cleanup Drafts holds %d messages, want 0", n)
				}
				assertAbsentCopySettled(t, env, hub)
			}
			queueOn(t, env, "Drafts", uid, "draft@x", "tag")
			if n := replayOn(t, env, s); n != 0 {
				t.Fatalf("after replay Drafts holds %d messages, want 0", n)
			}
			assertAbsentCopySettled(t, env, hub)
		})
	}
}

func TestAbsentGmailDraftCopySettlesQuietly(t *testing.T) {
	const drafts = "[Gmail]/Drafts"
	for _, tc := range []struct {
		name    string
		cleaned bool
	}{
		{name: "append never landed"},
		{name: "after cleanup", cleaned: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newGmailEnv(t)
			hub := activity.New(nil)
			env.a.m.cfg.Activity = hub
			var uid uint32
			if tc.cleaned {
				m := env.g.add(gAll, "draft", 0, `\Draft`)
				m.messageID, m.copyTag = "draft@x", "tag"
				uid = env.g.uidIn(m, drafts)
				queueOn(t, env, drafts, uid, "draft@x", "tag")
				if err := env.a.replay(t.Context(), env.g); err != nil {
					t.Fatal(err)
				}
				if env.g.find("draft") != nil {
					t.Fatal("the first cleanup did not expunge the draft")
				}
				assertAbsentCopySettled(t, env, hub)
			}
			env.g.log = nil
			queueOn(t, env, drafts, uid, "draft@x", "tag")
			if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
				t.Fatal(err)
			}
			if want := []string{"SELECT " + drafts, "SELECT " + gTrash}; !slices.Equal(env.g.log, want) {
				t.Fatalf("commands = %v, want only %v", env.g.log, want)
			}
			if !env.g.tagSearched {
				t.Fatal("replay settled without checking for the tag in Trash")
			}
			assertAbsentCopySettled(t, env, hub)
		})
	}
}

func assertAbsentCopySettled(t *testing.T, env *gmailEnv, hub *activity.Hub) {
	t.Helper()
	if n := env.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
		t.Fatalf("queued operations = %d, want 0", n)
	}
	for _, entry := range hub.Recent(10) {
		if entry.Kind == api.ActivityKindDraftcopykept {
			t.Errorf("absent copy reported as kept: %+v", entry)
		}
	}
}

// Search reports a candidate but FETCH supplies no headers for it. This is
// not the same as a search with no hits.
type unmatchedDraftCopySearch struct{ *copyConn }

func (c unmatchedDraftCopySearch) SearchHeader(context.Context, string, string) ([]uint32, error) {
	return []uint32{7}, nil
}

func TestIMAPDraftCopyCandidateStillWarns(t *testing.T) {
	for _, tc := range []struct {
		name string
		uid  uint32
	}{
		{"recorded UID with different headers", 7},
		{"search hit without fetched headers", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, hub := copyActor(t)
			base := newCopyConn(exact(7, "other@x", "other"))
			var cmd conn = base
			if tc.uid == 0 {
				base = newCopyConn()
				cmd = unmatchedDraftCopySearch{base}
			}
			if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", tc.uid, "draft@x", "tag")); err != nil {
				t.Fatal(err)
			}
			if base.stores != 0 || len(base.expunged) != 0 {
				t.Fatal("replay tried to delete an unproven candidate")
			}
			assertKept(t, hub, "Drafts", api.DraftCopyKeptReasonNotproven)
		})
	}
}

func TestGmailDraftCopySourceCandidateStillWarns(t *testing.T) {
	env := newGmailEnv(t)
	hub := activity.New(nil)
	env.a.m.cfg.Activity = hub
	m := gmailCopyIn(t, env, gAll, "Not the copy", "other@x", "other")
	queueOn(t, env, gAll, env.g.uidIn(m, gAll), "draft@x", "tag")
	if err := env.a.replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	if env.g.find("Not the copy") != m || m.folder != gAll {
		t.Fatal("the unproven source message was removed or moved")
	}
	assertNoDeleteCommand(t, env.g.log)
	assertKept(t, hub, gAll, api.DraftCopyKeptReasonNotproven)
}
