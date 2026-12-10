package mailsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
)

// deleteCopyOp is the proven draft-copy deletion's payload (plan 0019 P2-S1,
// ADR-0065). It names the copy by the path it was saved at, its UID, its
// Message-ID and its per-save tag. It has no mailbox ID.
type deleteCopyOp struct {
	Path         string `json:"path"`
	UID          uint32 `json:"uid"`
	MessageID    string `json:"messageId"`
	Tag          string `json:"tag"`
	Moved        bool   `json:"moved,omitzero"`
	ProofRefused bool   `json:"proofRefused,omitzero"`
}

// errDraftCopyDeferred keeps a proven-copy op queued after a refusal in a
// healthy session. The replay loop moves next_try_at and continues with the
// account's other ops; it never reaches the generic undo.
var errDraftCopyDeferred = errors.New("mailsync: draft copy op deferred")

// Distinguish a refused lookup from a refusal of a destructive command.
var errDraftCopyProofRefused = fmt.Errorf("%w: ownership lookup refused", errDraftCopyDeferred)

// QueueRemoveDraftCopy queues, in tx, the proven deletion of copy. The
// dispatcher tells it from the legacy removeCopyOp by the payload's path.
func QueueRemoveDraftCopy(ctx context.Context, tx *store.Tx, accountID int64, copy store.DraftCopy) error {
	return queueDeleteCopy(ctx, tx, accountID, copy, false)
}

func queueDeleteCopy(ctx context.Context, tx *store.Tx, accountID int64, copy store.DraftCopy, moved bool) error {
	_, err := tx.QueueOp(ctx, accountID, opRemoveCopy, deleteCopyOp{
		Path: copy.Path, UID: copy.UID, MessageID: copy.MessageID, Tag: copy.Tag, Moved: moved,
	}, nil)
	return err
}

// QueueDraftDeletions queues, in the caller's transaction, the proven deletion
// of a draft's current copy and of the pending copy a stopped save may have
// left behind (plan 0019 P2-S4, ADR-0065). The pending copy is named by its tag
// alone, with UID 0, because maild never learned whether its APPEND happened.
func QueueDraftDeletions(ctx context.Context, tx *store.Tx, accountID int64, d store.Draft) error {
	return queueDraftDeletions(ctx, tx, accountID, d, false)
}

// QueueMovedDraftDeletions marks copy cleanup from an account move so an
// ownership lookup the original server refuses can settle as unproven.
func QueueMovedDraftDeletions(ctx context.Context, tx *store.Tx, accountID int64, d store.Draft) error {
	// Recovery may already have taken the pending tag out of the draft row.
	// Its queued copy still carries the old draft's Message-ID. Carry the
	// move over to that cleanup and wake it if ownership was already refused.
	if _, err := tx.ExecContext(ctx, `UPDATE pending_ops
		SET payload_json = json_set(payload_json, '$.moved', json('true')),
		    next_try_at = CASE WHEN json_extract(payload_json, '$.proofRefused') THEN ? ELSE next_try_at END
		WHERE account_id = ? AND kind = ? AND state = 'queued'
		AND json_extract(payload_json, '$.messageId') = ?
		AND json_extract(payload_json, '$.uid') = 0
		AND json_extract(payload_json, '$.path') <> '' AND json_extract(payload_json, '$.tag') <> ''`,
		store.FormatTime(tx.Now()), accountID, opRemoveCopy, d.MessageID); err != nil {
		return err
	}
	return queueDraftDeletions(ctx, tx, accountID, d, true)
}

func queueDraftDeletions(ctx context.Context, tx *store.Tx, accountID int64, d store.Draft, moved bool) error {
	if d.ServerPath != "" || d.ServerTag != "" || d.ServerUID != 0 {
		if err := queueDeleteCopy(ctx, tx, accountID, store.DraftCopy{
			Path: d.ServerPath, UID: d.ServerUID, MessageID: d.MessageID, Tag: d.ServerTag,
		}, moved); err != nil {
			return err
		}
	}
	return queuePendingCopyOf(ctx, tx, accountID, d, moved)
}

// queuePendingCopyOf names a pending copy by its recorded path and tag.
func queuePendingCopyOf(ctx context.Context, tx *store.Tx, accountID int64, d store.Draft, moved bool) error {
	if d.PendingTag == "" || d.PendingPath == "" {
		return nil
	}
	return queueDeleteCopy(ctx, tx, accountID, store.DraftCopy{
		Path: d.PendingPath, MessageID: d.MessageID, Tag: d.PendingTag,
	}, moved)
}

// hasDraftCopyPath reports whether a delete op is the proven payload.
func hasDraftCopyPath(payload []byte) bool {
	var p struct {
		Path *string `json:"path"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return false
	}
	return p.Path != nil
}

// copyHeaders is the part of a connection the proof needs.
type copyHeaders interface {
	FetchCopyHeaders(ctx context.Context, uids []uint32) ([]imapx.CopyHeader, error)
}

// replayDeleteCopy proves and deletes a saved Drafts copy (ADR-0065).
// Transport errors end the session. Healthy refusals defer deletion, except
// that a moved draft's refused ownership check settles as kept.
func (a *actor) replayDeleteCopy(ctx context.Context, cmd conn, op store.Op) error {
	var p deleteCopyOp
	if err := json.Unmarshal(op.Payload, &p); err != nil {
		return err
	}
	if p.Tag == "" {
		a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonUntagged)
		return nil
	}
	if p.Moved && p.ProofRefused || !op.CreatedAt.IsZero() && time.Since(op.CreatedAt) >= 7*24*time.Hour {
		a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonNotproven)
		return nil
	}
	if a.gmail {
		return a.replayDeleteCopyGmail(ctx, cmd, p)
	}
	sel, err := cmd.Select(ctx, p.Path)
	if err != nil {
		if !imapx.IsServerError(err) {
			return err
		}
		if imapx.IsNo(err) {
			if code, ok := imapx.ResponseCode(err); ok && strings.EqualFold(code, "NONEXISTENT") {
				a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonNotproven)
				return nil // the mailbox is gone: nothing to delete
			}
		}
		return a.copyProofRefused(ctx, p, p.Path)
	}
	deleteUIDs, err := a.proveCopyIn(ctx, cmd, p)
	if err != nil {
		return a.finishCopyProof(ctx, p, p.Path, err)
	}
	if len(deleteUIDs) == 0 {
		a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonNotproven)
		return nil
	}
	if err := cmd.StoreFlags(ctx, deleteUIDs, []string{`\Deleted`}, nil); err != nil {
		if imapx.IsServerError(err) {
			return errDraftCopyDeferred
		}
		return err
	}
	if cmd.Capabilities().UIDPlus {
		if err := cmd.Expunge(ctx, deleteUIDs); err != nil {
			if imapx.IsServerError(err) {
				return errDraftCopyDeferred
			}
			return err
		}
	}
	return a.forgetProvenCopies(ctx, p.Path, sel.UIDValidity, deleteUIDs)
}

// A refused lookup cannot authorize deletion. For account moves, report
// the uncertain copy and settle instead of holding folder changes.
func (a *actor) copyProofRefused(ctx context.Context, p deleteCopyOp, path string) error {
	if p.Moved {
		a.keptCopy(ctx, path, api.DraftCopyKeptReasonNotproven)
		return nil
	}
	return errDraftCopyProofRefused
}

func (a *actor) finishCopyProof(ctx context.Context, p deleteCopyOp, path string, err error) error {
	if errors.Is(err, errDraftCopyDeferred) {
		return a.copyProofRefused(ctx, p, path)
	}
	return err
}

// proveCopyIn proves the copy in the selection cmd has, and returns every UID
// that is that save's copy: the recorded UID when it proves, and every exact
// match of the tag search. Each is proven on its own, by its single
// Message-ID and its single tag (ADR-0065). A refusal in a healthy session
// is errDraftCopyDeferred; any other error is returned as it came.
func (a *actor) proveCopyIn(ctx context.Context, cmd conn, p deleteCopyOp) ([]uint32, error) {
	fetch, ok := cmd.(copyHeaders)
	if !ok {
		return nil, errors.New("mailsync: the connection cannot fetch copy headers")
	}
	matches := map[uint32]bool{}
	if p.UID != 0 {
		headers, err := fetch.FetchCopyHeaders(ctx, []uint32{p.UID})
		if err != nil {
			if imapx.IsServerError(err) {
				return nil, errDraftCopyDeferred
			}
			return nil, err
		}
		for _, h := range headers {
			if h.UID == p.UID && provenCopy(h, p) {
				matches[h.UID] = true
			}
		}
	}
	uids, err := cmd.SearchHeader(ctx, "X-Frostmail-Copy", p.Tag)
	if err != nil {
		if imapx.IsServerError(err) {
			return nil, errDraftCopyDeferred
		}
		return nil, err
	}
	headers, err := fetch.FetchCopyHeaders(ctx, uids)
	if err != nil {
		if imapx.IsServerError(err) {
			return nil, errDraftCopyDeferred
		}
		return nil, err
	}
	searched := make(map[uint32]bool, len(uids))
	for _, uid := range uids {
		if uid != 0 {
			searched[uid] = true
		}
	}
	for _, h := range headers {
		if h.UID != 0 && searched[h.UID] && provenCopy(h, p) {
			matches[h.UID] = true
		}
	}
	return sortedCopyUIDs(matches), nil
}

// replayDeleteCopyGmail proves the copy in its folder, moves every proven
// match to Trash, and then finishes in Trash (ADR-0065, Gmail). The source
// path may be gone, or hold no copy at all: a lost MOVE reply leaves nothing
// in the op, so the copy is then only in Trash.
func (a *actor) replayDeleteCopyGmail(ctx context.Context, cmd conn, p deleteCopyOp) error {
	trash, err := a.m.db.MailboxByRole(ctx, a.acct.ID, api.MailboxRoleTrash)
	if errors.Is(err, store.ErrNotFound) {
		// The pass has not learned where Trash is yet (ADR-0065). Settling
		// here would discard the op before a listing shows the copy in
		// Trash, so defer it like any other healthy refusal.
		return errDraftCopyDeferred
	}
	if err != nil {
		return err
	}
	sel, err := cmd.Select(ctx, p.Path)
	sourceGone := false
	if err != nil {
		if !imapx.IsServerError(err) {
			return err
		}
		if imapx.IsNo(err) {
			if code, ok := imapx.ResponseCode(err); ok && strings.EqualFold(code, "NONEXISTENT") {
				sourceGone = true
			}
		}
		if !sourceGone {
			return a.copyProofRefused(ctx, p, p.Path)
		}
	}
	var dests []uint32
	if !sourceGone {
		matches, err := a.proveCopyIn(ctx, cmd, p)
		if err != nil {
			return a.finishCopyProof(ctx, p, p.Path, err)
		}
		if len(matches) > 0 {
			moved, err := cmd.Move(ctx, matches, trash.Path)
			if err != nil {
				if imapx.IsServerError(err) {
					return errDraftCopyDeferred
				}
				return err
			}
			for _, uid := range moved {
				if uid != 0 {
					dests = append(dests, uid)
				}
			}
			// The copies left the source folder, so their local memberships
			// go with them. Trash's own selection proves the copies there
			// again before it touches a flag.
			if err := a.forgetProvenCopies(ctx, p.Path, sel.UIDValidity, matches); err != nil {
				return err
			}
		}
	}
	return a.finishGmailTrash(ctx, cmd, p, trash.Path, dests)
}

// finishGmailTrash proves the copies the MOVE put in Trash and deletes them
// there, in one selection: each destination UID the server reported, and
// every exact match of a tag search (ADR-0065). The tag search always runs,
// so a lost MOVE reply, a MOVE without COPYUID and a partial MOVE are all
// finished. A copy that is not proven stays in Trash and is recorded as kept.
func (a *actor) finishGmailTrash(ctx context.Context, cmd conn, p deleteCopyOp, trashPath string, dests []uint32) error {
	sel, err := cmd.Select(ctx, trashPath)
	if err != nil {
		if !imapx.IsServerError(err) {
			return err
		}
		if imapx.IsNo(err) {
			if code, ok := imapx.ResponseCode(err); ok && strings.EqualFold(code, "NONEXISTENT") {
				// No Trash to clean: nothing is left to delete.
				a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonNotproven)
				return nil
			}
		}
		return a.copyProofRefused(ctx, p, trashPath)
	}
	fetch, ok := cmd.(copyHeaders)
	if !ok {
		return errors.New("mailsync: the connection cannot fetch copy headers")
	}
	candidates := map[uint32]bool{}
	for _, uid := range dests {
		if uid != 0 {
			candidates[uid] = true
		}
	}
	proven := map[uint32]bool{}
	if len(candidates) > 0 {
		headers, err := fetch.FetchCopyHeaders(ctx, sortedCopyUIDs(candidates))
		if err != nil {
			if imapx.IsServerError(err) {
				return a.copyProofRefused(ctx, p, trashPath)
			}
			return err
		}
		for _, h := range headers {
			if candidates[h.UID] && provenCopy(h, p) {
				proven[h.UID] = true
			}
		}
	}
	uids, err := cmd.SearchHeader(ctx, "X-Frostmail-Copy", p.Tag)
	if err != nil {
		if imapx.IsServerError(err) {
			return a.copyProofRefused(ctx, p, trashPath)
		}
		return err
	}
	if len(uids) > 0 {
		headers, err := fetch.FetchCopyHeaders(ctx, uids)
		if err != nil {
			if imapx.IsServerError(err) {
				return a.copyProofRefused(ctx, p, trashPath)
			}
			return err
		}
		searched := make(map[uint32]bool, len(uids))
		for _, uid := range uids {
			if uid != 0 {
				searched[uid] = true
				candidates[uid] = true
			}
		}
		for _, h := range headers {
			if h.UID != 0 && searched[h.UID] && provenCopy(h, p) {
				proven[h.UID] = true
			}
		}
	}
	deleteUIDs := sortedCopyUIDs(proven)
	if len(deleteUIDs) == 0 {
		if len(candidates) > 0 {
			// A copy in Trash did not prove: it stays there.
			a.keptCopy(ctx, trashPath, api.DraftCopyKeptReasonNotproven)
		} else {
			a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonNotproven)
		}
		return nil
	}
	if err := cmd.StoreFlags(ctx, deleteUIDs, []string{`\Deleted`}, nil); err != nil {
		if imapx.IsServerError(err) {
			return errDraftCopyDeferred
		}
		return err
	}
	if cmd.Capabilities().UIDPlus {
		if err := cmd.Expunge(ctx, deleteUIDs); err != nil {
			if imapx.IsServerError(err) {
				return errDraftCopyDeferred
			}
			return err
		}
	}
	if err := a.forgetProvenCopies(ctx, trashPath, sel.UIDValidity, deleteUIDs); err != nil {
		return err
	}
	if len(candidates) > len(proven) {
		// A copy in Trash did not prove: it stays there.
		a.keptCopy(ctx, trashPath, api.DraftCopyKeptReasonNotproven)
	}
	return nil
}

// sortedCopyUIDs lists a UID set oldest first, so a command's order is the
// same on every run.
func sortedCopyUIDs(uids map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(uids))
	for uid := range uids {
		if uid != 0 {
			out = append(out, uid)
		}
	}
	slices.Sort(out)
	return out
}

// forgetProvenCopies removes the local copies of the UIDs a proven op just
// deleted, or moved out of path. It removes nothing unless the local mailbox
// still has the UIDVALIDITY the proof selected: after a renumbering, or in a
// mailbox maild never selected, those UIDs may name other messages.
func (a *actor) forgetProvenCopies(ctx context.Context, path string, selected uint32, uids []uint32) error {
	if len(uids) == 0 {
		return nil
	}
	mb, err := a.m.db.MailboxByPath(ctx, a.acct.ID, path)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return a.removeIf(ctx, mb, uids, func(tx *store.Tx) (bool, error) {
		validity, err := tx.MailboxUIDValidity(ctx, mb.ID)
		if err != nil {
			return false, err
		}
		return validity != 0 && validity == selected, nil
	})
}

func provenCopy(h imapx.CopyHeader, p deleteCopyOp) bool {
	return !h.Malformed && len(h.MessageIDs) == 1 && len(h.Tags) == 1 &&
		canonicalMessageID(h.MessageIDs[0]) == p.MessageID &&
		strings.TrimSpace(h.Tags[0]) == p.Tag
}

// keptCopy records the activity entry for a copy left on the server.
func (a *actor) keptCopy(_ context.Context, path string, reason api.DraftCopyKeptReason) {
	a.record(activity.DraftCopyKept(a.acct.ID, path, reason))
}

// replayLegacyRemoveCopy settles a delete op queued before the proven
// deletion (plan 0019 P2-S2). Such an op names only a mailbox ID and a UID,
// so it never proves a copy: it sends no server command, deletes nothing and
// records the copy as kept. Its entry's path is the current path of its
// mailbox ID, or empty when that ID names no mailbox. An older maild decodes
// the proven payload with mailbox 0 and so finds no mailbox either.
func (a *actor) replayLegacyRemoveCopy(ctx context.Context, op store.Op) error {
	var p removeCopyOp
	if err := json.Unmarshal(op.Payload, &p); err != nil {
		return err
	}
	path, err := a.mailboxPath(ctx, p.Mailbox)
	if errors.Is(err, store.ErrNotFound) {
		path = ""
	} else if err != nil {
		return err
	}
	a.keptCopy(ctx, path, api.DraftCopyKeptReasonLegacyop)
	return nil
}

// deferDraftCopy moves a deferred op's next try on a doubling backoff, from
// 1 minute to 1 hour, and counts the attempt.
func (a *actor) deferDraftCopy(ctx context.Context, op store.Op, proofRefused bool) error {
	wait := time.Minute << min(op.Attempts, 6)
	if wait > time.Hour {
		wait = time.Hour
	}
	return a.m.db.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.DeferOp(ctx, op.ID, time.Now().Add(wait)); err != nil {
			return err
		}
		if !proofRefused {
			// A later attempt may have proven ownership and been refused a
			// destructive command. Do not settle it on an earlier refusal.
			_, err := tx.ExecContext(ctx, `UPDATE pending_ops SET payload_json = json_remove(payload_json, '$.proofRefused')
				WHERE id = ? AND json_extract(payload_json, '$.proofRefused')`, op.ID)
			return err
		}
		// A move can commit while the lookup is in flight. Read the move
		// flag from the row, not the payload snapshot this replay used.
		_, err := tx.ExecContext(ctx, `UPDATE pending_ops
			SET payload_json = json_set(payload_json, '$.proofRefused', json('true')),
			    next_try_at = CASE WHEN json_extract(payload_json, '$.moved') THEN ? ELSE next_try_at END
			WHERE id = ? AND json_extract(payload_json, '$.uid') = 0`, store.FormatTime(tx.Now()), op.ID)
		return err
	})
}
