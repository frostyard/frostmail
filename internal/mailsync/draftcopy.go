package mailsync

import (
	"context"
	"encoding/json/v2"
	"errors"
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
	fetch, ok := cmd.(copyHeaders)
	if !ok {
		return errors.New("mailsync: the connection cannot fetch copy headers")
	}
	matches := map[uint32]bool{}
	if p.UID != 0 {
		headers, err := fetch.FetchCopyHeaders(ctx, []uint32{p.UID})
		if err != nil {
			if imapx.IsServerError(err) {
				return errDraftCopyDeferred
			}
			return err
		}
		for _, h := range headers {
			if p.UID != 0 && h.UID == p.UID && provenCopy(h, p) {
				matches[h.UID] = true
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
		}
	}
	for _, h := range headers {
		if h.UID != 0 && searched[h.UID] && provenCopy(h, p) {
			matches[h.UID] = true
		}
	}
	if len(matches) == 0 {
		a.keptCopy(ctx, p.Path, api.DraftCopyKeptReasonNotproven)
		return nil
	}
	deleteUIDs := make([]uint32, 0, len(matches))
	for uid := range matches {
		deleteUIDs = append(deleteUIDs, uid)
	}
	if a.gmail {
		trash, err := a.m.db.MailboxByRole(ctx, a.acct.ID, api.MailboxRoleTrash)
		if err != nil {
			return err
		}
		if _, err := cmd.Move(ctx, deleteUIDs, trash.Path); err != nil {
			if imapx.IsServerError(err) {
				return errDraftCopyDeferred
			}
			return err
		}
		// The copies left the source folder, so their local memberships go
		// with them. Nothing is stored or expunged in Trash (P2-S3).
		return a.forgetProvenCopies(ctx, p.Path, sel.UIDValidity, deleteUIDs)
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
