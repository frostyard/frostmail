package mailsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
)

func (a *actor) replayMove(ctx context.Context, cmd conn, op store.Op) error {
	var p moveOp
	if err := json.Unmarshal(op.Payload, &p); err != nil {
		return err
	}
	from, err := a.mailbox(ctx, p.From)
	if err != nil {
		return err
	}
	to, err := a.mailbox(ctx, p.To)
	if err != nil {
		return err
	}
	// A MOVE-only server need not return COPYUID. Its destination frontier
	// keeps an already present identical copy from becoming the Undo target.
	var before imapx.Selected
	if caps := cmd.Capabilities(); caps.Move && !caps.UIDPlus && !to.Label {
		if before, err = cmd.Status(ctx, to.Path); err != nil {
			return err
		}
	}
	sel, err := cmd.Select(ctx, from.Path)
	if err != nil {
		return err
	}
	items, uids, err := a.resolveTargets(ctx, cmd, sel, p.Items, 0)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return errUnprovenTarget
	}
	mapped, gen, err := cmd.MoveWithValidity(ctx, uids, to.Path)
	if err != nil {
		return err
	}
	// The destination proof follows a successful MOVE. Do not introduce
	// a timeout here that could leave the move queued to run again.
	readCtx := imapx.WithReadSilence(ctx, 0)
	landed := make(map[int64]moveItem, len(p.Items))
	lost := map[int64]bool{}
	var selected imapx.Selected
	for i, it := range items {
		it.UID, it.Validity = mapped[uids[i]], gen
		if to.Label {
			// COPYUID refers to the label, not to Gmail's All Mail copy.
			it.UID, it.Validity = 0, 0
		}
		if !to.Label && (it.UID == 0 || it.Validity == 0) {
			if before.UIDValidity != 0 && before.UIDNext != 0 {
				if selected.UIDValidity == 0 {
					selected, err = cmd.Select(readCtx, to.Path)
					if err != nil && !imapx.IsServerError(err) {
						return err
					}
				}
				if selected.UIDValidity == before.UIDValidity {
					uid, err := findIdentity(readCtx, cmd, it.Identity, before.UIDNext, a.m.cfg.Chunk)
					if err != nil && !errors.Is(err, errUnprovenTarget) && !imapx.IsServerError(err) {
						return err
					}
					it.UID, it.Validity = uid, selected.UIDValidity
				}
			}
			if it.UID == 0 || it.Validity == 0 {
				lost[it.Message] = true
			}
		}
		landed[it.Message] = it
	}
	// In the absence of COPYUID two source messages could match the same
	// new destination UID. Neither is a safe handoff.
	used := map[uint32]int64{}
	for id, it := range landed {
		if it.UID == 0 {
			continue
		}
		if other, ok := used[it.UID]; ok {
			lost[id], lost[other] = true, true
		}
		used[it.UID] = id
	}
	return a.finishMove(ctx, op, p, to, landed, lost)
}

func (a *actor) finishMove(ctx context.Context, op store.Op, p moveOp, to store.Mailbox, landed map[int64]moveItem, lost map[int64]bool) error {
	return a.m.actionTx(ctx, func(tx *store.Tx, refuse func(int64)) error {
		for _, it := range p.Items {
			if _, moved := landed[it.Message]; !moved {
				lost[it.Message] = true
				refuse(a.acct.ID)
			}
		}
		serverTo := p.To
		if to.Label {
			all, err := tx.MailboxByRole(ctx, a.acct.ID, api.MailboxRoleAll)
			if err != nil {
				return err
			}
			serverTo = all.ID
		}
		waiting, err := updateMoveDependents(ctx, tx, op, serverTo, landed, lost)
		if err != nil {
			return err
		}
		localGen, err := tx.MailboxUIDValidity(ctx, p.To)
		if err != nil {
			return err
		}
		var removed, changed []int64
		for _, item := range p.Items {
			id := item.Message
			if waiting[id] && !lost[id] {
				continue
			} // keep the latest optimistic placement
			it, moved := landed[id]
			switch {
			case to.Label && moved:
				// Gmail MOVE into a label comes back in All Mail with that label.
				if err := tx.SetMembership(ctx, id, p.To, 0); err != nil {
					return err
				}
			case !lost[id] && (localGen == 0 || localGen == it.Validity):
				if localGen == 0 {
					// A membership never outlives the generation that proves its UID.
					if err := tx.SetMailboxSyncState(ctx, p.To, store.SyncState{UIDValidity: it.Validity}); err != nil {
						return err
					}
					localGen = it.Validity
				}
				if err := tx.SetMembership(ctx, id, p.To, it.UID); err != nil {
					return err
				}
			default:
				// No usable destination UID in the cached generation. The
				// next pass refetches; don't bind to this generation by guess.
				removed = append(removed, id)
				if waiting[id] {
					refuse(a.acct.ID)
				}
				continue
			}
			changed = append(changed, id)
		}
		if err := a.removeMessages(ctx, tx, removed); err != nil {
			return err
		}
		if err := emitChanged(ctx, tx, a.acct.ID, changed); err != nil {
			return err
		}
		// Commit placement, handoff and completion together. An Undo
		// transaction sees either the queued move or its landed UID.
		return tx.DeleteOp(ctx, op.ID)
	})
}

// updateMoveDependents binds UID-less actions to the proven server result
// before the next physical move for each message. If a move fails, its
// dependent items (not the unrelated items in their batches) are cancelled.
// Returns the messages whose optimistic placement was changed again.
func updateMoveDependents(ctx context.Context, tx *store.Tx, op store.Op, to int64, landed map[int64]moveItem, failed map[int64]bool) (map[int64]bool, error) {
	ops, err := tx.OpsAfter(ctx, op.AccountID, op.ID)
	if err != nil {
		return nil, err
	}
	waiting := map[int64]bool{}
	for _, next := range ops {
		changed := false
		apply := func(it *moveItem, mailbox int64, moved bool) bool {
			if it.UID != 0 || it.Validity != 0 {
				return false
			}
			if failed[it.Message] {
				changed, waiting[it.Message] = true, true
				return true
			}
			known, ok := landed[it.Message]
			if !ok || waiting[it.Message] || to != mailbox {
				return false
			}
			if known.UID != 0 {
				it.UID, it.Validity = known.UID, known.Validity
				changed = true
			}
			if moved {
				waiting[it.Message] = true
			}
			return false
		}
		var payload any
		var messages []int64
		switch next.Kind {
		case opMove, opCopy:
			var p moveOp
			if err := json.Unmarshal(next.Payload, &p); err != nil {
				return nil, err
			}
			p.Items = editItems(p.Items, func(it *moveItem) bool { return apply(it, p.From, next.Kind == opMove) })
			payload, messages = &p, itemIDs(p.Items)
		case opExpunge:
			var p expungeOp
			if err := json.Unmarshal(next.Payload, &p); err != nil {
				return nil, err
			}
			p.Items = editItems(p.Items, func(it *moveItem) bool { return apply(it, p.Mailbox, false) })
			payload, messages = &p, itemIDs(p.Items)
		case opFlags:
			var p flagsOp
			if err := json.Unmarshal(next.Payload, &p); err != nil {
				return nil, err
			}
			p.At, p.Messages = editStores(p.At, p.Messages, apply)
			payload, messages = &p, p.Messages
		case opLabels:
			var p labelsOp
			if err := json.Unmarshal(next.Payload, &p); err != nil {
				return nil, err
			}
			p.At, p.Messages = editStores(p.At, p.Messages, apply)
			payload, messages = &p, p.Messages
		}
		if changed {
			if err := tx.RewriteOp(ctx, next.ID, payload, messages); err != nil {
				return nil, err
			}
		}
	}
	return waiting, nil
}

func editItems(items []moveItem, remove func(*moveItem) bool) []moveItem {
	out := items[:0]
	for _, it := range items {
		if !remove(&it) {
			out = append(out, it)
		}
	}
	return out
}

func editStores(at []flagsAt, messages []int64, apply func(*moveItem, int64, bool) bool) ([]flagsAt, []int64) {
	out := at[:0]
	keep, drop := map[int64]bool{}, map[int64]bool{}
	for _, place := range at {
		if apply(&place.moveItem, place.Mailbox, false) {
			drop[place.Message] = true
		} else {
			keep[place.Message] = true
			out = append(out, place)
		}
	}
	return out, slices.DeleteFunc(messages, func(id int64) bool { return drop[id] && !keep[id] })
}

func (a *actor) rollbackMove(ctx context.Context, tx *store.Tx, op store.Op, p moveOp) error {
	failed := map[int64]bool{}
	for _, it := range p.Items {
		failed[it.Message] = true
	}
	if _, err := updateMoveDependents(ctx, tx, op, p.To, nil, failed); err != nil {
		return err
	}
	ids := itemIDs(p.Items)
	if err := unhide(ctx, tx, ids); err != nil {
		return err
	}
	validity, err := tx.MailboxUIDValidity(ctx, p.From)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	mems, err := tx.Memberships(ctx, ids)
	if err != nil {
		return err
	}
	touched := map[int64]bool{p.From: true, p.To: true}
	for _, mem := range mems {
		touched[mem.MailboxID] = true
	}
	var removed, restored []int64
	for _, it := range p.Items {
		if it.UID == 0 || it.Validity == 0 || it.Validity != validity {
			removed = append(removed, it.Message)
			continue
		}
		if err := tx.SetMembership(ctx, it.Message, p.From, it.UID); err != nil {
			return err
		}
		restored = append(restored, it.Message)
	}
	if err := a.removeMessages(ctx, tx, removed); err != nil {
		return err
	}
	if err := tx.ForgetFlagState(ctx, p.From); err != nil {
		return err
	}
	for _, mb := range slices.Sorted(maps.Keys(touched)) {
		if err := tx.Emit(ctx, api.MailboxChanged{ID: mb, AccountID: a.acct.ID}); err != nil {
			return err
		}
	}
	return emitChanged(ctx, tx, a.acct.ID, restored)
}

func unhide(ctx context.Context, tx *store.Tx, ids []int64) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET deleted = 0 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

func (a *actor) removeMessages(ctx context.Context, tx *store.Tx, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	threads, err := tx.ThreadsOf(ctx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, id); err != nil {
			return err
		}
	}
	if err := tx.RemoveFromIndex(ctx, ids); err != nil {
		return err
	}
	if err := tx.RefreshThreads(ctx, threads); err != nil {
		return err
	}
	return tx.Emit(ctx, api.MessageRemoved{AccountID: a.acct.ID, IDs: ids})
}

func (a *actor) settleExpunge(ctx context.Context, op store.Op, mb store.Mailbox, items, targets []moveItem) error {
	return a.m.actionTx(ctx, func(tx *store.Tx, refuse func(int64)) error {
		if len(targets) != len(items) {
			refuse(a.acct.ID)
			if err := unhide(ctx, tx, itemIDs(items)); err != nil {
				return err
			}
			if err := tx.ForgetFlagState(ctx, mb.ID); err != nil {
				return err
			}
			if err := emitChanged(ctx, tx, a.acct.ID, itemIDs(items)); err != nil {
				return err
			}
		}
		// The wire UIDs may now belong to a newer generation than the local
		// mailbox. Settle the local identities, not the wire UID numbers.
		if err := a.removeMessages(ctx, tx, itemIDs(targets)); err != nil {
			return err
		}
		if err := tx.Emit(ctx, api.MailboxChanged{ID: mb.ID, AccountID: a.acct.ID}); err != nil {
			return err
		}
		return tx.DeleteOp(ctx, op.ID)
	})
}
