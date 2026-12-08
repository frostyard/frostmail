package mailsync

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/compose"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
)

// Draft copies (docs/design/send.md, Drafts): drafts live in the store; the
// IMAP actor writes each one's copy into the Drafts mailbox once it has
// been quiet for Config.DraftQuiet, then deletes the copy it replaces.

// nextDraftSave returns when to look for quiet drafts again, or nil when
// every copy is current. It waits at least the quiet period after a save
// attempt so a draft that cannot be saved does not spin the loop.
func (a *actor) nextDraftSave(ctx context.Context, attempted bool) <-chan time.Time {
	if a.acct.ReadOnly {
		return nil // drafts stay local
	}
	at, ok, err := a.m.db.NextDraftSave(ctx, a.acct.ID)
	if err != nil || !ok {
		return nil
	}
	wait := time.Until(at.Add(a.m.cfg.DraftQuiet))
	if attempted {
		wait = max(wait, a.m.cfg.DraftQuiet)
	}
	return time.After(max(wait, 0))
}

// saveDrafts writes the server copy of every quiet draft whose copy is
// missing or out of date. Drafts stay local on an account without a Drafts
// mailbox or a read-only account. A draft the server refuses is skipped
// until it changes again.
func (a *actor) saveDrafts(ctx context.Context, cmd *imapx.Session) error {
	if a.acct.ReadOnly {
		return nil
	}
	list, err := a.m.db.DraftsToSave(ctx, a.acct.ID, time.Now().Add(-a.m.cfg.DraftQuiet))
	if err != nil || len(list) == 0 {
		return err
	}
	mb, err := a.m.db.MailboxByRole(ctx, a.acct.ID, api.MailboxRoleDrafts)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	saved := 0
	defer func() {
		if saved > 0 {
			a.record(activity.DraftSaved(a.acct.ID, saved))
		}
	}()
	for _, d := range list {
		if a.unsaved[d.ID].Equal(d.UpdatedAt) {
			continue // refused before, unchanged since
		}
		tag, err := newDraftCopyTag()
		if err != nil {
			return err
		}
		raw, err := a.draftCopy(ctx, d, tag)
		if err != nil {
			a.m.log.Warn("draft copy", "account", a.acct.ID, "draft", d.ID, "err", err)
			a.unsaved[d.ID] = d.UpdatedAt
			continue
		}
		var prevPending store.Draft
		if err := a.m.db.Tx(ctx, func(tx *store.Tx) error {
			var err error
			prevPending, err = tx.SetDraftPendingCopy(ctx, d.ID, mb.Path, tag)
			if err != nil {
				return err
			}
			// A pending copy an earlier save left is replaced by this one's,
			// so its deletion is queued in the same transaction (ADR-0065).
			return queuePendingCopyOf(ctx, tx, a.acct.ID, prevPending, false)
		}); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue // discarded while saving
			}
			return err
		}
		uid, err := cmd.Append(ctx, mb.Path, raw, []string{`\Draft`, `\Seen`})
		if imapx.IsServerError(err) {
			a.m.log.Warn("server refused a draft copy", "account", a.acct.ID, "draft", d.ID, "err", err)
			a.unsaved[d.ID] = d.UpdatedAt
			if err := a.recordRefusedDraftAppend(ctx, d, mb.Path, tag); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if uid == 0 || !cmd.Capabilities().UIDPlus { // bind only a copy this save proved
			if _, err := cmd.Select(ctx, mb.Path); err != nil {
				return err
			}
			uids, err := cmd.SearchHeader(ctx, "X-Frostmail-Copy", tag)
			if err != nil {
				return err
			}
			headers, err := cmd.FetchCopyHeaders(ctx, uids)
			if err != nil {
				return err
			}
			uid = provenCopyUID(d.MessageID, tag, headers)
		}
		delete(a.unsaved, d.ID)
		saved++
		err = a.m.db.Tx(ctx, func(tx *store.Tx) error {
			prev, err := tx.RecordDraftServerCopy(ctx, d.ID, mb.Path, uid, tag, d.UpdatedAt)
			if errors.Is(err, store.ErrNotFound) { // discarded or moved while saving
				// The move/discard may have queued the pending tag. Record
				// the APPEND result on that op before it can replay.
				queued, err := a.resolveQueuedDraftAppend(ctx, tx, mb.Path, d.MessageID, tag, uid)
				if err != nil || queued {
					return err
				}
				return QueueRemoveDraftCopy(ctx, tx, a.acct.ID, store.DraftCopy{
					Path: mb.Path, UID: uid, MessageID: d.MessageID, Tag: tag,
				})
			}
			if err != nil {
				return err
			}
			if copy, ok := copyToReplace(prev, d.MessageID, uid, tag); ok {
				return QueueRemoveDraftCopy(ctx, tx, a.acct.ID, copy)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if saved == 0 {
		return nil
	}
	if err := a.replay(ctx, cmd); err != nil { // the replaced copies
		return err
	}
	return a.refresh(ctx, cmd, mb)
}

// resolveQueuedDraftAppend records a definitive APPEND result on cleanup
// queued while the command was in flight. Any UID remains subject to proof.
func (a *actor) resolveQueuedDraftAppend(ctx context.Context, tx *store.Tx, path, messageID, tag string, uid uint32) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE pending_ops
		SET payload_json = json_set(json_remove(payload_json, '$.awaitAppend'), '$.uid', ?)
		WHERE account_id = ? AND kind = ? AND state = 'queued'
		AND json_extract(payload_json, '$.path') = ?
		AND json_extract(payload_json, '$.messageId') = ?
		AND json_extract(payload_json, '$.tag') = ?`,
		uid, a.acct.ID, opRemoveCopy, path, messageID, tag)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count > 0, err
}

// recordRefusedDraftAppend clears evidence of an APPEND that the server
// definitively refused, so a later move cannot queue a wait for it.
func (a *actor) recordRefusedDraftAppend(ctx context.Context, d store.Draft, path, tag string) error {
	var queued bool
	err := a.m.db.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE drafts SET pending_path = '', pending_tag = ''
			WHERE id = ? AND pending_path = ? AND pending_tag = ?`, d.ID, path, tag); err != nil {
			return err
		}
		var err error
		queued, err = a.resolveQueuedDraftAppend(ctx, tx, path, d.MessageID, tag, 0)
		return err
	})
	if err == nil && !queued {
		a.keptCopy(ctx, path, api.DraftCopyKeptReasonNotproven)
	}
	return err
}

// queuePendingCopies queues, before any save of a session, the deletion of
// every copy a stopped save may have APPENDed without recording: the row's
// pending path and tag name it, so the proof finds it by tag alone (plan 0019
// P2-S4, ADR-0065). The pair is cleared in the same transaction that queues
// the op, so a retry queues it once and a later save never loses the evidence.
func (a *actor) queuePendingCopies(ctx context.Context) error {
	if a.acct.ReadOnly {
		return nil // drafts stay local; no copy was ever APPENDed
	}
	return a.m.db.Tx(ctx, func(tx *store.Tx) error {
		drafts, err := tx.TakePendingDraftCopies(ctx, a.acct.ID)
		if err != nil {
			return err
		}
		for _, d := range drafts {
			if err := queuePendingCopyOf(ctx, tx, a.acct.ID, d, false); err != nil {
				return err
			}
		}
		return nil
	})
}

// draftCopy builds a draft's server copy: Bcc kept, and recipients the
// builder would refuse (half-typed addresses) left out.
func (a *actor) draftCopy(ctx context.Context, d store.Draft, tag string) ([]byte, error) {
	ident, err := a.m.db.GetIdentity(ctx, d.Content.IdentityID)
	if err != nil || ident.AccountID != d.AccountID {
		if ident, err = a.m.db.DefaultIdentity(ctx, d.AccountID); err != nil {
			return nil, err
		}
	}
	m := DraftMessage(d, ident, a.m.blobs, a.m.cfg.Parts, d.UpdatedAt)
	m.WriteBcc = true
	m.CopyTag = tag
	m.To, m.Cc, m.Bcc = validOnly(m.To), validOnly(m.Cc), validOnly(m.Bcc)
	var buf bytes.Buffer
	if err := compose.Build(&buf, m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func validOnly(list []compose.Address) []compose.Address {
	var out []compose.Address
	for _, a := range list {
		if compose.ValidAddress(a) {
			out = append(out, a)
		}
	}
	return out
}

// provenCopyUID returns the only UID whose single Message-ID and single tag
// both match exactly; otherwise 0. A malformed fetched identity is never a
// match.
func provenCopyUID(messageID, tag string, headers []imapx.CopyHeader) uint32 {
	var matched []uint32
	for _, h := range headers {
		if h.Malformed {
			continue
		}
		if len(h.MessageIDs) == 1 && len(h.Tags) == 1 &&
			canonicalMessageID(h.MessageIDs[0]) == messageID &&
			strings.TrimSpace(h.Tags[0]) == tag {
			matched = append(matched, h.UID)
		}
	}
	if len(matched) == 1 {
		return matched[0]
	}
	return 0
}

// copyToReplace returns the copy a save replaces, and whether its deletion
// should be queued. A draft with no recorded copy (the first save), or the
// same copy recorded again, replaces nothing. A copy recorded with UID 0 is
// still replaced: the tag finds it, so the new save does not wait for a UID.
func copyToReplace(prev store.Draft, messageID string, newUID uint32, newTag string) (store.DraftCopy, bool) {
	if prev.ServerPath == "" && prev.ServerTag == "" && prev.ServerUID == 0 {
		return store.DraftCopy{}, false // no copy recorded before this save
	}
	if prev.ServerUID == newUID && prev.ServerTag == newTag {
		return store.DraftCopy{}, false // the same copy, recorded again
	}
	return store.DraftCopy{Path: prev.ServerPath, UID: prev.ServerUID, MessageID: messageID, Tag: prev.ServerTag}, true
}

// newDraftCopyTag returns a new 128-bit random, base32 draft copy tag.
func newDraftCopyTag() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("draft copy tag: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]), nil
}

// canonicalMessageID trims white space and the angle brackets around a
// Message-ID value, keeping its case.
func canonicalMessageID(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "<")
	v = strings.TrimSuffix(v, ">")
	return strings.TrimSpace(v)
}
