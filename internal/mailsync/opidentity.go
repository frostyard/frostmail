package mailsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
)

var errUnprovenTarget = errors.New("could not identify the queued message unambiguously")

// messageIdentity is the exact envelope Message-ID, RFC822.SIZE and Date
// (or INTERNALDATE when there was no usable Date). Do not use a subject or
// a server's substring SEARCH response as a match.
type messageIdentity struct {
	MessageID  string `json:"messageId"`
	Size       int64  `json:"size"`
	Date       string `json:"date"`
	HeaderDate bool   `json:"headerDate,omitzero"`
	GmailID    uint64 `json:"gmailId,omitzero"` // stable across Gmail folders and labels
}

func readIdentity(ctx context.Context, tx *store.Tx, id int64) (messageIdentity, error) {
	var key messageIdentity
	var header sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT msgid_hdr, size, date_hdr, internal_date FROM messages WHERE id = ?`, id).
		Scan(&key.MessageID, &key.Size, &header, &key.Date)
	if errors.Is(err, sql.ErrNoRows) {
		return key, store.ErrNotFound
	}
	if err != nil {
		return key, err
	}
	if header.Valid {
		key.HeaderDate, key.Date = true, header.String
	}
	return key, nil
}

func captureItem(ctx context.Context, tx *store.Tx, mem store.Membership) (moveItem, error) {
	item := moveItem{Message: mem.MessageID, UID: mem.UID}
	var err error
	if mem.UID != 0 {
		item.Validity, err = tx.MailboxUIDValidity(ctx, mem.MailboxID)
		if err != nil {
			return item, err
		}
	}
	item.Identity, err = readIdentity(ctx, tx, mem.MessageID)
	return item, err
}

func (a *actor) selectTargets(ctx context.Context, cmd conn, mb store.Mailbox, items []moveItem) ([]uint32, imapx.Selected, error) {
	sel, err := cmd.Select(ctx, mb.Path)
	if err != nil {
		return nil, sel, err
	}
	_, uids, err := a.resolveTargets(ctx, cmd, sel, items, 0, false)
	return uids, sel, err
}

// resolveTargets preflights the UID set. With presence checking, missing
// and unproven items (including both sides of a proof collision) are left
// out, even if a previous MOVE succeeded but its reply was lost.
func (a *actor) resolveTargets(ctx context.Context, cmd conn, sel imapx.Selected, items []moveItem, validity uint32, checkPresence bool) ([]moveItem, []uint32, error) {
	uids := make([]uint32, len(items))
	counts := map[uint32]int{}
	for i, it := range items {
		uid, err := a.resolveTarget(ctx, cmd, sel, it, validity)
		if checkPresence && errors.Is(err, errUnprovenTarget) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		uids[i] = uid
		counts[uid]++
		if !checkPresence && counts[uid] > 1 {
			return nil, nil, errUnprovenTarget
		}
	}
	if !checkPresence {
		return items, uids, nil
	}
	var unique []uint32
	for _, uid := range uids {
		if counts[uid] == 1 {
			unique = append(unique, uid)
		}
	}
	if len(unique) == 0 {
		return nil, nil, nil
	}
	flags, err := cmd.FetchFlags(ctx, unique, 0)
	if err != nil {
		return nil, nil, err
	}
	present := map[uint32]bool{}
	for _, f := range flags {
		present[f.UID] = true
	}
	var kept []moveItem
	unique = unique[:0]
	for i, uid := range uids {
		if counts[uid] == 1 && present[uid] {
			kept = append(kept, items[i])
			unique = append(unique, uid)
		}
	}
	return kept, unique, nil
}

func (a *actor) resolveTarget(ctx context.Context, cmd conn, sel imapx.Selected, it moveItem, validity uint32) (uint32, error) {
	if sel.UIDValidity == 0 {
		return 0, errUnprovenTarget
	}
	uid, gen := it.UID, it.Validity
	if gen == 0 {
		gen = validity
	}
	if uid == 0 && it.Identity.GmailID == 0 {
		return 0, errUnprovenTarget // the preceding move has not handed off
	}
	if uid == 0 || gen != sel.UIDValidity {
		key := it.Identity
		if key == (messageIdentity{}) {
			if err := a.m.db.Tx(ctx, func(tx *store.Tx) error {
				var err error
				key, err = readIdentity(ctx, tx, it.Message)
				return err
			}); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return 0, errUnprovenTarget
				}
				return 0, err
			}
		}
		var err error
		uid, err = findIdentity(ctx, cmd, key, 1, a.m.cfg.Chunk)
		if err != nil {
			return 0, err
		}
	}
	return uid, nil
}

func findIdentity(ctx context.Context, cmd conn, key messageIdentity, minUID uint32, chunk int) (uint32, error) {
	if key.MessageID == "" || key.GmailID == 0 && (key.Size <= 0 || key.Date == "") {
		return 0, errUnprovenTarget
	}
	candidates, err := cmd.SearchMessageID(ctx, key.MessageID)
	if err != nil {
		return 0, proofError(err)
	}
	var match uint32
	for batch := range slices.Chunk(candidates, max(chunk, 1)) {
		hs, err := cmd.FetchIdentity(ctx, batch)
		if err != nil {
			return 0, proofError(err)
		}
		for _, h := range hs {
			date := h.InternalDate
			if key.HeaderDate {
				date = h.Date
			}
			matches := h.MessageID == key.MessageID && h.Size == key.Size && !date.IsZero() && store.FormatTime(date) == key.Date
			if key.GmailID != 0 {
				matches = h.GmMsgID == key.GmailID
			}
			if h.UID >= minUID && matches {
				if match != 0 && match != h.UID {
					return 0, errUnprovenTarget
				}
				match = h.UID
			}
		}
	}
	if match == 0 {
		return 0, errUnprovenTarget
	}
	return match, nil
}

func proofError(err error) error {
	if imapx.IsServerError(err) {
		return errors.Join(errUnprovenTarget, err)
	}
	return err
}

// replayStores resolves each mailbox group before sending any of the batch.
// For a legacy operation lacking its original placement, current membership
// may locate the mailbox, but cannot supply a trusted UID.
func (a *actor) replayStores(ctx context.Context, cmd conn, at []flagsAt, messages []int64, op store.Op, send func([]uint32) error) error {
	labels := op.Kind == opLabels
	if len(at) == 0 {
		if err := a.m.db.Tx(ctx, func(tx *store.Tx) error {
			mems, err := tx.Memberships(ctx, messages)
			if err != nil {
				return err
			}
			for _, mem := range mems {
				if mem.UID != 0 && (!labels || mem.Role == api.MailboxRoleAll) {
					at = append(at, flagsAt{Mailbox: mem.MailboxID, moveItem: moveItem{Message: mem.MessageID, UID: mem.UID}})
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if len(at) == 0 && len(messages) > 0 {
		return errUnprovenTarget
	}
	groups := map[int64][]moveItem{}
	for _, it := range at {
		groups[it.Mailbox] = append(groups[it.Mailbox], it.moveItem)
	}
	type resolved struct {
		path string
		gen  uint32
		uids []uint32
	}
	var plans []resolved
	resolvedCount := 0
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		mb, err := a.mailbox(ctx, id)
		if err != nil {
			return err
		}
		sel, err := cmd.Select(ctx, mb.Path)
		if err != nil {
			return err
		}
		_, uids, err := a.resolveTargets(ctx, cmd, sel, groups[id], 0, labels)
		if err != nil {
			return err
		}
		if len(uids) > 0 {
			plans = append(plans, resolved{mb.Path, sel.UIDValidity, uids})
			resolvedCount += len(uids)
		}
	}
	for _, plan := range plans {
		if len(groups) > 1 { // reselect each group in a multi-mailbox batch
			sel, err := cmd.Select(ctx, plan.path)
			if err != nil {
				return err
			}
			if sel.UIDValidity != plan.gen {
				return fmt.Errorf("select for store: %w", errUIDValidityChanged)
			}
		}
		if err := send(plan.uids); err != nil {
			return err
		}
	}
	if labels {
		if resolvedCount == 0 && len(messages) > 0 {
			return errUnprovenTarget
		}
		return a.m.actionTx(ctx, func(tx *store.Tx, refuse func(int64)) error {
			if resolvedCount != len(messages) {
				refuse(a.acct.ID)
			}
			return tx.DeleteOp(ctx, op.ID)
		})
	}
	return nil
}
