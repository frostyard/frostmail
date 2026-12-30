package mailsync

import (
	"context"
	"encoding/json/v2"
	"errors"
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
	Path      string `json:"path"`
	UID       uint32 `json:"uid"`
	MessageID string `json:"messageId"`
	Tag       string `json:"tag"`
}

// errDraftCopyDeferred keeps a proven-copy op queued after a refusal in a
// healthy session. The replay loop moves next_try_at and continues with the
// account's other ops; it never reaches the generic undo.
var errDraftCopyDeferred = errors.New("mailsync: draft copy op deferred")

// QueueRemoveDraftCopy queues, in tx, the proven deletion of copy. The
// dispatcher tells it from the legacy removeCopyOp by the payload's path.
func QueueRemoveDraftCopy(ctx context.Context, tx *store.Tx, accountID int64, copy store.DraftCopy) error {
	_, err := tx.QueueOp(ctx, accountID, opRemoveCopy, deleteCopyOp{
		Path: copy.Path, UID: copy.UID, MessageID: copy.MessageID, Tag: copy.Tag,
	}, nil)
	return err
}

// QueueDraftDeletions queues, in the caller's transaction, the proven deletion
// of a draft's current copy and of the pending copy a stopped save may have
// left behind (plan 0019 P2-S4, ADR-0065). The pending copy is named by its tag
// alone, with UID 0, because maild never learned whether its APPEND happened.
func QueueDraftDeletions(ctx context.Context, tx *store.Tx, accountID int64, d store.Draft) error {
	if d.ServerPath != "" || d.ServerTag != "" || d.ServerUID != 0 {
		if err := QueueRemoveDraftCopy(ctx, tx, accountID, store.DraftCopy{
			Path: d.ServerPath, UID: d.ServerUID, MessageID: d.MessageID, Tag: d.ServerTag,
		}); err != nil {
			return err
		}
	}
	return queuePendingCopyOf(ctx, tx, accountID, d)
}

// queuePendingCopyOf queues the deletion of the pending copy a draft's row
// holds, when it holds one. The recorded path and tag find it, so it needs no
// UID.
func queuePendingCopyOf(ctx context.Context, tx *store.Tx, accountID int64, d store.Draft) error {
	if d.PendingTag == "" || d.PendingPath == "" {
		return nil
	}
	return QueueRemoveDraftCopy(ctx, tx, accountID, store.DraftCopy{
		Path: d.PendingPath, MessageID: d.MessageID, Tag: d.PendingTag,
	})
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

// replayDeleteCopy proves and deletes a saved Drafts copy (ADR-0065). A NO or
// BAD in a healthy session returns errDraftCopyDeferred; a transport error
// returns as any op's does and ends the session. Untagged and unproven copies
// are kept.
func (a *actor) replayDeleteCopy(ctx context.Context, cmd conn, op store.Op) error {
	var p deleteCopyOp
	if err := json.Unmarshal(op.Payload, &p); err != nil {
		return err
	}
	if p.Tag == "" {
		a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonUntagged)
		return nil
	}
	if !op.CreatedAt.IsZero() && time.Since(op.CreatedAt) >= 7*24*time.Hour {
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
		return errDraftCopyDeferred
	}
	deleteUIDs, sawCandidate, err := a.proveCopyIn(ctx, cmd, p)
	if err != nil {
		return err
	}
	if len(deleteUIDs) == 0 {
		if sawCandidate {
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
	return a.forgetProvenCopies(ctx, p.Path, sel.UIDValidity, deleteUIDs)
}

// proveCopyIn proves the copy in the selection cmd has, and returns every UID
// that is that save's copy: the recorded UID when it proves, and every exact
// match of the tag search. Each is proven on its own, by its single
// Message-ID and its single tag (ADR-0065). The bool reports whether FETCH
// or SEARCH returned any results, even if ambiguous: only empty results
// confirm absence. A refusal in a healthy session is errDraftCopyDeferred;
// any other error is returned as it came.
func (a *actor) proveCopyIn(ctx context.Context, cmd conn, p deleteCopyOp) ([]uint32, bool, error) {
	fetch, ok := cmd.(copyHeaders)
	if !ok {
		return nil, false, errors.New("mailsync: the connection cannot fetch copy headers")
	}
	matches := map[uint32]bool{}
	sawCandidate := false
	if p.UID != 0 {
		headers, err := fetch.FetchCopyHeaders(ctx, []uint32{p.UID})
		if err != nil {
			if imapx.IsServerError(err) {
				return nil, false, errDraftCopyDeferred
			}
			return nil, false, err
		}
		sawCandidate = len(headers) > 0
		for _, h := range headers {
			if h.UID == p.UID && provenCopy(h, p) {
				matches[h.UID] = true
			}
		}
	}
	uids, err := cmd.SearchHeader(ctx, "X-Frostmail-Copy", p.Tag)
	if err != nil {
		if imapx.IsServerError(err) {
			return nil, false, errDraftCopyDeferred
		}
		return nil, false, err
	}
	headers, err := fetch.FetchCopyHeaders(ctx, uids)
	if err != nil {
		if imapx.IsServerError(err) {
			return nil, false, errDraftCopyDeferred
		}
		return nil, false, err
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
	return sortedCopyUIDs(matches), sawCandidate || len(uids) > 0 || len(headers) > 0, nil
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
			return errDraftCopyDeferred
		}
	}
	var dests []uint32
	// A missing source path might have been renamed. Keep the existing
	// fallback warning unless the source selection found nothing at all.
	warnSource := sourceGone
	if !sourceGone {
		matches, sawCandidate, err := a.proveCopyIn(ctx, cmd, p)
		if err != nil {
			return err
		}
		warnSource = sawCandidate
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
			// Trash proof now follows a completed MOVE: keep its old
			// deadlines rather than introduce a new reason to replay.
			ctx = imapx.WithReadSilence(ctx, 0)
			// The copies left the source folder, so their local memberships
			// go with them. Trash's own selection proves the copies there
			// again before it touches a flag.
			if err := a.forgetProvenCopies(ctx, p.Path, sel.UIDValidity, matches); err != nil {
				return err
			}
		}
	}
	return a.finishGmailTrash(ctx, cmd, p, trash.Path, dests, warnSource)
}

// finishGmailTrash proves the copies the MOVE put in Trash and deletes them
// there, in one selection: each destination UID the server reported, and
// every exact match of a tag search (ADR-0065). The tag search always runs,
// so a lost MOVE reply, a MOVE without COPYUID and a partial MOVE are all
// finished. A copy that is not proven stays in Trash and is recorded as kept.
// With no Trash candidates, warn only if the source did not confirm absence
// (including when this attempt moved a copy but did not find it in Trash).
func (a *actor) finishGmailTrash(ctx context.Context, cmd conn, p deleteCopyOp, trashPath string, dests []uint32, warnSource bool) error {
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
		return errDraftCopyDeferred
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
				return errDraftCopyDeferred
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
			return errDraftCopyDeferred
		}
		return err
	}
	if len(uids) > 0 {
		headers, err := fetch.FetchCopyHeaders(ctx, uids)
		if err != nil {
			if imapx.IsServerError(err) {
				return errDraftCopyDeferred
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
		} else if warnSource || len(uids) > 0 {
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
func (a *actor) deferDraftCopy(ctx context.Context, op store.Op) error {
	wait := time.Minute << min(op.Attempts, 6)
	if wait > time.Hour {
		wait = time.Hour
	}
	return a.m.db.Tx(ctx, func(tx *store.Tx) error {
		return tx.DeferOp(ctx, op.ID, time.Now().Add(wait))
	})
}
