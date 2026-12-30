package mailsync

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
)

var errUnprovenTarget = errors.New("could not identify the queued message unambiguously")

// refusedByServer reports an error that a retry cannot mend.
func refusedByServer(err error) bool {
	return imapx.IsServerError(err) || errors.Is(err, store.ErrNotFound) || errors.Is(err, errUIDValidityChanged) || errors.Is(err, errUnprovenTarget)
}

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

// captureGmail names a message's All Mail copy by its Gmail ID alone, for a
// message restored from Spam or Trash whose All Mail UID has not synced.
func captureGmail(ctx context.Context, tx *store.Tx, id int64) (moveItem, error) {
	item, err := captureItem(ctx, tx, store.Membership{MessageID: id})
	if err != nil {
		return item, err
	}
	var gmailID int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(gm_msgid, 0) FROM messages WHERE id = ?`, id).Scan(&gmailID)
	item.Identity.GmailID = uint64(gmailID)
	return item, err
}

// flagTargets returns the server copies that hold a message's flags, given
// all its memberships; none means that no copy can be named. A Gmail label
// is not a copy, even while a restore into it is pending.
func flagTargets(ctx context.Context, tx *store.Tx, gmail bool, mems []store.Membership) ([]flagsAt, error) {
	var at []flagsAt
	labelOnly := gmail
	for _, mem := range mems {
		if gmail && !isSynced(mem.Role) {
			continue
		}
		labelOnly = false
		if mem.UID == 0 && !mem.Pending {
			continue
		}
		item, err := captureItem(ctx, tx, mem)
		if err != nil {
			return nil, err
		}
		at = append(at, flagsAt{Mailbox: mem.MailboxID, moveItem: item})
	}
	if !labelOnly {
		return at, nil
	}
	all, err := tx.MailboxByRole(ctx, mems[0].AccountID, api.MailboxRoleAll)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item, err := captureGmail(ctx, tx, mems[0].MessageID)
	if err != nil || item.Identity.GmailID == 0 {
		return nil, err
	}
	return []flagsAt{{Mailbox: all.ID, moveItem: item}}, nil
}

// resolveTargets proves each item on its own in the selected mailbox and
// returns the ones that are there, with their UIDs. Every action type goes
// through it: a missing or unproven item, or both sides of a proof
// collision, is left out for the caller to report, and stops no other item.
func (a *actor) resolveTargets(ctx context.Context, cmd conn, sel imapx.Selected, items []moveItem, validity uint32) ([]moveItem, []uint32, error) {
	uids := make([]uint32, len(items))
	counts := map[uint32]int{}
	for i, it := range items {
		uid, err := a.resolveTarget(ctx, cmd, sel, it, validity)
		if errors.Is(err, errUnprovenTarget) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		uids[i] = uid
		counts[uid]++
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
	var candidates []uint32
	var err error
	if key.GmailID != 0 {
		if !cmd.Capabilities().Gmail {
			return 0, errUnprovenTarget
		}
		candidates, err = cmd.SearchGmailMessageID(ctx, key.GmailID)
	} else {
		if key.MessageID == "" || key.Size <= 0 || key.Date == "" {
			return 0, errUnprovenTarget
		}
		candidates, err = cmd.SearchMessageID(ctx, key.MessageID)
	}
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

// replayStores sends a flag change, label edit or copy to the messages it
// can prove, one mailbox at a time, and reports the others. A message of a
// legacy operation without its placement is looked up: its membership may
// name the mailbox, but cannot supply a trusted UID.
func (a *actor) replayStores(ctx context.Context, cmd conn, at []flagsAt, messages []int64, op store.Op, send func([]uint32) error) error {
	groups := map[int64][]moveItem{}
	placed := map[int64]bool{}
	for _, it := range at {
		groups[it.Mailbox] = append(groups[it.Mailbox], it.moveItem)
		placed[it.Message] = true
	}
	legacy := slices.DeleteFunc(slices.Clone(messages), func(id int64) bool { return placed[id] })
	if err := a.m.db.Tx(ctx, func(tx *store.Tx) error {
		mems, err := tx.Memberships(ctx, legacy)
		for _, mem := range mems {
			if mem.UID != 0 && (op.Kind != opLabels || mem.Role == api.MailboxRoleAll) {
				groups[mem.MailboxID] = append(groups[mem.MailboxID], moveItem{Message: mem.MessageID, UID: mem.UID})
			}
		}
		return err
	}); err != nil {
		return err
	}
	done := map[int64]bool{}
	var missed []int64 // mailboxes whose optimistic change must be refetched
	reason := errUnprovenTarget
	readCtx := ctx
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		sent, err := a.sendTo(readCtx, cmd, id, groups[id], func(uids []uint32) error {
			// A later mailbox's proof must not time out and repeat a
			// write already attempted for this op, even after a refusal.
			readCtx = imapx.WithReadSilence(ctx, 0)
			return send(uids)
		})
		if err != nil && !refusedByServer(err) {
			return err
		}
		if err != nil {
			reason = err
			a.m.log.Warn("could not replay part of an offline action", "account", a.acct.ID, "op", op.Kind, "mailbox", id, "err", err)
		}
		if len(sent) < len(groups[id]) {
			missed = append(missed, id)
		}
		for _, it := range sent {
			done[it.Message] = true
		}
	}
	if len(done) == 0 && len(messages) > 0 {
		return reason
	}
	return a.settleStores(ctx, op, len(done) < len(messages), missed)
}

// sendTo sends to the items it can prove in one mailbox, and returns them.
func (a *actor) sendTo(ctx context.Context, cmd conn, mailbox int64, items []moveItem, send func([]uint32) error) ([]moveItem, error) {
	path, err := a.mailboxPath(ctx, mailbox)
	if err != nil {
		return nil, err
	}
	sel, err := cmd.Select(ctx, path)
	if err != nil {
		return nil, err
	}
	kept, uids, err := a.resolveTargets(ctx, cmd, sel, items, 0)
	if err != nil || len(kept) == 0 {
		return nil, err
	}
	if err := send(uids); err != nil {
		return nil, err
	}
	return kept, nil
}

// settleStores completes an op, reporting whether it left messages out.
func (a *actor) settleStores(ctx context.Context, op store.Op, refused bool, missed []int64) error {
	return a.m.actionTx(ctx, func(tx *store.Tx, refuse func(int64)) error {
		if refused {
			refuse(a.acct.ID)
		}
		for _, id := range missed {
			if err := tx.ForgetFlagState(ctx, id); err != nil {
				return err
			}
		}
		return tx.DeleteOp(ctx, op.ID)
	})
}
