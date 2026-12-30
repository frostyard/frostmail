package mailsync

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/providers"
	"github.com/frostyard/frostmail/internal/store"
)

// Offline actions (docs/design/sync.md): each call changes the store at once
// and queues an op in the same transaction; the account's actor replays
// queued ops against the server before every pass.

const (
	opFlags   = "flags"
	opMove    = "move"
	opCopy    = "copy" // a moveOp whose messages stay where they are
	opExpunge = "expunge"
)

// flagsOp sets and clears IMAP flags at the memberships the user acted on.
type flagsOp struct {
	Messages []int64   `json:"messages"`
	Add      []string  `json:"add"`
	Remove   []string  `json:"remove"`
	At       []flagsAt `json:"at,omitzero"`
}

// flagsAt is one mailbox copy affected by a flag or Gmail label change.
type flagsAt struct {
	Mailbox int64 `json:"mailbox"`
	moveItem
}

// moveItem records both a UID in its own generation and the evidence needed
// to find the same message if that generation is no longer selected. UID 0
// means a preceding queued move has yet to hand off the server placement,
// except for a Gmail restore whose All Mail UID is found by Gmail ID.
type moveItem struct {
	Message  int64           `json:"message"`
	UID      uint32          `json:"uid"`
	Validity uint32          `json:"validity,omitzero"`
	Identity messageIdentity `json:"identity,omitzero"`
}

// moveOp moves messages between two mailboxes of an account.
type moveOp struct {
	From  int64      `json:"from"`
	To    int64      `json:"to"`
	Items []moveItem `json:"items"`
}

func (o *moveOp) messages() []int64 { return itemIDs(o.Items) }

// expungeOp permanently deletes messages from a mailbox. Bulk erase keeps
// the stricter generation check of ADR-0051: a new generation must age in
// Trash again before an erase can act on it.
type expungeOp struct {
	Mailbox     int64      `json:"mailbox"`
	Items       []moveItem `json:"items"`
	UIDValidity uint32     `json:"uidValidity,omitzero"` // legacy expunge and bulk erase
}

// submit runs a user's action and kicks the accounts it queued ops for. A
// request that is refused as a whole returns its error, and still commits
// the refusal notices.
func (m *Manager) submit(ctx context.Context, run func(*store.Tx, func(int64)) ([]int64, error)) error {
	var accounts []int64
	var rejected error
	err := m.actionTx(ctx, func(tx *store.Tx, refuse func(int64)) error {
		var err error
		accounts, err = run(tx, refuse)
		if errors.Is(err, errMessagesUnavailable) || errors.Is(err, ErrInvalid) || errors.Is(err, ErrReadOnly) {
			rejected = err
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	for _, acct := range accounts {
		m.kick(acct)
	}
	return rejected
}

// SetFlags changes flags locally and queues the change for each account the
// messages belong to.
func (m *Manager) SetFlags(ctx context.Context, ids []int64, c store.FlagChange) error {
	return m.submit(ctx, func(tx *store.Tx, refuse func(int64)) ([]int64, error) {
		accounts, err := m.setFlagsTx(ctx, tx, ids, c, refuse)
		if err == nil && len(ids) > 0 && len(accounts) == 0 {
			return nil, errMessagesUnavailable
		}
		return accounts, err
	})
}

// setFlagsTx returns the accounts it queued ops for. A message with no
// usable server copy is reported through refuse, not an error: mailbox
// batches and rules can still commit changes to other messages.
func (m *Manager) setFlagsTx(ctx context.Context, tx *store.Tx, ids []int64, c store.FlagChange, refuse func(int64)) ([]int64, error) {
	add, remove := imapFlagChange(c)
	mems, err := tx.Memberships(ctx, ids)
	if err != nil {
		return nil, err
	}
	ops := map[int64]*flagsOp{}
	own := map[int64][]store.Membership{}
	writable, gmails := map[int64]bool{}, map[int64]bool{}
	skipped := map[int64]bool{} // accounts
	var reason error
	known := map[int64]bool{}
	for _, ms := range byMessage(mems) {
		id, acct := ms[0].MessageID, ms[0].AccountID
		known[id] = true
		if _, asked := writable[acct]; !asked {
			err := refuseReadOnly(ctx, tx, acct)
			if err != nil && !errors.Is(err, ErrReadOnly) {
				return nil, err
			}
			if err != nil {
				reason = err
			}
			writable[acct] = err == nil
			if gmails[acct], err = tx.GmailAccount(ctx, acct); err != nil {
				return nil, err
			}
		}
		if !writable[acct] {
			skipped[acct] = true
			continue
		}
		at, err := flagTargets(ctx, tx, gmails[acct], ms)
		if err != nil {
			return nil, err
		}
		if len(at) == 0 {
			refuse(acct)
			continue
		}
		if ops[acct] == nil {
			ops[acct] = &flagsOp{Add: add, Remove: remove}
		}
		ops[acct].Messages = append(ops[acct].Messages, id)
		ops[acct].At = append(ops[acct].At, at...)
		own[acct] = append(own[acct], ms...)
	}
	for _, id := range ids {
		if !known[id] {
			skipped[0] = true
			reason = cmp.Or(reason, error(errMessagesUnavailable))
		}
	}
	if len(ops) == 0 {
		return nil, reason
	}
	for acct := range skipped {
		refuse(acct)
	}
	for acct, op := range ops {
		if err := applyFlagChange(ctx, tx, acct, op, own[acct], c); err != nil {
			return nil, err
		}
	}
	return slices.Sorted(maps.Keys(ops)), nil
}

// applyFlagChange changes the flags of one account's messages and queues op.
func applyFlagChange(ctx context.Context, tx *store.Tx, acct int64, op *flagsOp, mems []store.Membership, c store.FlagChange) error {
	changed, err := tx.ChangeFlags(ctx, op.Messages, c)
	if err != nil {
		return err
	}
	if _, err := tx.QueueOp(ctx, acct, opFlags, op, op.Messages); err != nil {
		return err
	}
	if err := emitChanged(ctx, tx, acct, changed); err != nil {
		return err
	}
	if starred, ok := flaggedChange(c); ok {
		star, err := followStar(ctx, tx, acct, mems, starred)
		if err != nil {
			return err
		}
		if star != 0 {
			if err := tx.Emit(ctx, api.MailboxChanged{ID: star, AccountID: acct}); err != nil {
				return err
			}
		}
	}
	// Changed flags move the counts of every mailbox holding the messages.
	touched := map[int64]bool{}
	for _, mem := range mems {
		if !touched[mem.MailboxID] && slices.Contains(changed, mem.MessageID) {
			touched[mem.MailboxID] = true
			if err := tx.Emit(ctx, api.MailboxChanged{ID: mem.MailboxID, AccountID: acct}); err != nil {
				return err
			}
		}
	}
	return refreshThreadsOf(ctx, tx, changed)
}

// flaggedChange reports the \Flagged a FlagChange sets, if it sets one.
func flaggedChange(c store.FlagChange) (flagged, ok bool) {
	switch {
	case c.Color != nil:
		return *c.Color > 0, true
	case c.Flagged != nil:
		return *c.Flagged, true
	}
	return false, false
}

// systemFlags are the flags of names a server without keywords keeps
// (providers.Quirks.NoKeywords): system flags, $Forwarded and $MDNSent.
func systemFlags(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return !strings.HasPrefix(name, `\`) && !strings.EqualFold(name, "$Forwarded") && !strings.EqualFold(name, "$MDNSent")
	})
}

// imapFlagChange maps a FlagChange to IMAP flags to add and remove,
// including Mail.app's color bits.
func imapFlagChange(c store.FlagChange) (add, remove []string) {
	set := func(on bool, flag string) {
		if on {
			add = append(add, flag)
		} else {
			remove = append(remove, flag)
		}
	}
	if c.Seen != nil {
		set(*c.Seen, `\Seen`)
	}
	if c.Answered != nil {
		set(*c.Answered, `\Answered`)
	}
	if c.Flagged != nil && c.Color == nil {
		set(*c.Flagged, `\Flagged`)
	}
	if c.Color != nil {
		set(*c.Color > 0, `\Flagged`)
		bits := 0
		if *c.Color > 1 {
			bits = *c.Color - 1
		}
		for i, kw := range []string{"$MailFlagBit0", "$MailFlagBit1", "$MailFlagBit2"} {
			set(bits&(1<<i) != 0, kw)
		}
	}
	return add, remove
}

// Move moves messages to mailbox to, which must belong to their account.
// from is the mailbox they leave on a Gmail account (0 for the default);
// elsewhere a message is in one mailbox and a nonzero from must still hold
// it. Messages already in to are skipped.
func (m *Manager) Move(ctx context.Context, ids []int64, from, to int64) error {
	return m.submit(ctx, func(tx *store.Tx, refuse func(int64)) ([]int64, error) {
		return transferred(refuse)(m.moveTx(ctx, tx, ids, from, to, refuse))
	})
}

// transferred adapts moveTx and copyTx to submit: a request they reject is
// a refusal too, since Undo sends them without the user watching.
func transferred(refuse func(int64)) func(int64, error) ([]int64, error) {
	return func(acct int64, err error) ([]int64, error) {
		if err != nil {
			refuse(acct)
		}
		return []int64{acct}, err
	}
}

var errMessagesUnavailable = fmt.Errorf("the messages are no longer available: %w", store.ErrNotFound)

// moveTx is Move inside tx; it returns the messages' account (0 for none).
func (m *Manager) moveTx(ctx context.Context, tx *store.Tx, ids []int64, from, to int64, refuse func(int64)) (int64, error) {
	return m.transferTx(ctx, tx, opMove, ids, from, to, refuse)
}

// transferTx checks the common Move and Copy constraints before any edits.
func (m *Manager) transferTx(ctx context.Context, tx *store.Tx, kind string, ids []int64, from, to int64, refuse func(int64)) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	mems, err := tx.Memberships(ctx, ids)
	if err != nil {
		return 0, err
	}
	if len(mems) == 0 {
		mb, err := tx.GetMailbox(ctx, to)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
		return mb.AccountID, errMessagesUnavailable
	}
	acct := mems[0].AccountID
	for _, mem := range mems {
		if mem.AccountID != acct {
			return acct, fmt.Errorf("messages from more than one account: %w", ErrInvalid)
		}
	}
	if err := refuseReadOnly(ctx, tx, acct); err != nil {
		return acct, err
	}
	targets := []int64{to}
	if from != 0 {
		targets = append(targets, from)
	}
	for _, target := range targets {
		owns, err := ownsMailbox(ctx, tx, acct, target)
		if err != nil {
			return acct, err
		}
		if !owns {
			return acct, fmt.Errorf("mailbox %d is not in account %d: %w", target, acct, ErrInvalid)
		}
	}
	gmail, err := tx.GmailAccount(ctx, acct)
	if err != nil {
		return acct, err
	}
	if !gmail {
		mems = slices.DeleteFunc(mems, func(mem store.Membership) bool {
			if kind == opMove && mem.MailboxID == to && mem.Pending {
				return false // the same Move again, already queued
			}
			return from != 0 && from != mem.MailboxID || mem.UID == 0 && !mem.Pending
		})
	}
	if len(mems) == 0 {
		return acct, errMessagesUnavailable
	}
	for _, id := range ids {
		if _, found := slices.BinarySearchFunc(mems, id, func(mem store.Membership, id int64) int {
			return cmp.Compare(mem.MessageID, id)
		}); !found {
			refuse(acct)
			break
		}
	}
	if gmail {
		if kind == opCopy {
			return acct, m.gmailCopy(ctx, tx, acct, mems, to, refuse)
		}
		return acct, m.gmailMove(ctx, tx, acct, mems, from, to, refuse)
	}
	return acct, transferFolders(ctx, tx, kind, acct, mems, to)
}

// transferFolders queues a Move or Copy per source mailbox. Copy leaves
// local placement unchanged: sync fetches the new copies at the destination.
func transferFolders(ctx context.Context, tx *store.Tx, kind string, acct int64, mems []store.Membership, to int64) error {
	ops := map[int64]*moveOp{}
	var moved []int64
	for _, mem := range mems {
		if mem.MailboxID == to {
			continue // already there
		}
		op := ops[mem.MailboxID]
		if op == nil {
			op = &moveOp{From: mem.MailboxID, To: to}
			ops[mem.MailboxID] = op
		}
		item, err := captureItem(ctx, tx, mem)
		if err != nil {
			return err
		}
		op.Items = append(op.Items, item)
		if kind == opMove {
			if err := tx.MoveMembership(ctx, mem.MessageID, mem.MailboxID, to); err != nil {
				return err
			}
			moved = append(moved, mem.MessageID)
		}
	}
	for _, op := range ops {
		if _, err := tx.QueueOp(ctx, acct, kind, op, op.messages()); err != nil {
			return err
		}
		if kind == opMove {
			if err := tx.Emit(ctx, api.MailboxChanged{ID: op.From, AccountID: acct}); err != nil {
				return err
			}
		}
	}
	if len(moved) > 0 {
		if err := tx.Emit(ctx, api.MailboxChanged{ID: to, AccountID: acct}); err != nil {
			return err
		}
	}
	return emitChanged(ctx, tx, acct, moved)
}

// Copy copies messages to mailbox to, which must belong to their account.
// On Gmail it adds the label to messages in All Mail at once (only labels
// can be copied into); elsewhere it queues a COPY and changes nothing
// locally: the copies are new messages the destination's sync fetches
// after the replay. Messages already in to are skipped.
func (m *Manager) Copy(ctx context.Context, ids []int64, to int64) error {
	return m.submit(ctx, func(tx *store.Tx, refuse func(int64)) ([]int64, error) {
		return transferred(refuse)(m.copyTx(ctx, tx, ids, to, refuse))
	})
}

// copyTx is Copy inside tx; it returns the messages' account (0 for none).
func (m *Manager) copyTx(ctx context.Context, tx *store.Tx, ids []int64, to int64, refuse func(int64)) (int64, error) {
	return m.transferTx(ctx, tx, opCopy, ids, 0, to, refuse)
}

// Delete moves messages to their account's Trash, or expunges those already
// there (and everything, on an account without a Trash mailbox). A message
// whose move to Trash is still queued stays: this may be the same Delete
// again, which must not erase it.
func (m *Manager) Delete(ctx context.Context, ids []int64) error {
	return m.submit(ctx, func(tx *store.Tx, refuse func(int64)) ([]int64, error) {
		return m.deleteTx(ctx, tx, ids, refuse)
	})
}

// DeleteGuarded deletes only the messages still in from, with trash as the
// account's current Trash (0 means no Trash). The check and queue are atomic.
func (m *Manager) DeleteGuarded(ctx context.Context, ids []int64, from, trash int64) error {
	if from <= 0 || trash < 0 {
		return fmt.Errorf("invalid source or trash mailbox: %w", ErrInvalid)
	}
	return m.submit(ctx, func(tx *store.Tx, refuse func(int64)) ([]int64, error) {
		return m.deleteGuardedTx(ctx, tx, ids, &deleteGuard{from: from, trash: trash}, refuse)
	})
}

// deleteTx is Delete inside tx; it returns the accounts it queued ops for.
func (m *Manager) deleteTx(ctx context.Context, tx *store.Tx, ids []int64, refuse func(int64)) ([]int64, error) {
	return m.deleteGuardedTx(ctx, tx, ids, nil, refuse)
}

type deleteGuard struct{ from, trash int64 }

func (m *Manager) deleteGuardedTx(ctx context.Context, tx *store.Tx, ids []int64, guard *deleteGuard, refuse func(int64)) ([]int64, error) {
	accountOf := map[int64]int64{} // mailbox → account
	expunges := map[int64]*expungeOp{}
	moves := map[[2]int64]*moveOp{} // [from, trash]
	changed := map[int64][]int64{}  // account → messages
	err := func() error {
		mems, err := tx.Memberships(ctx, ids)
		if err != nil {
			return err
		}
		var deleted, hidden []int64
		var readOnly error
		unavailable := map[int64]int64{} // requested ID → known account, until handled
		for _, id := range ids {
			unavailable[id] = 0
		}
		inSource := map[int64]bool{}
		if guard != nil {
			for _, mem := range mems {
				if mem.MailboxID == guard.from {
					inSource[mem.MessageID] = true
				}
			}
		}
		// What the loop needs to know of an account, asked once for each
		// account and not once for each message (issue 290).
		writable := map[int64]bool{}
		trashes := map[int64]int64{}
		gmails := map[int64]bool{}
		for _, mem := range mems {
			if _, known := writable[mem.AccountID]; !known {
				err := refuseReadOnly(ctx, tx, mem.AccountID)
				if err != nil && !errors.Is(err, ErrReadOnly) {
					return err
				}
				writable[mem.AccountID] = err == nil
				if err != nil {
					readOnly = err
					refuse(mem.AccountID)
				}
			}
			if !writable[mem.AccountID] {
				delete(unavailable, mem.MessageID) // already reported above
				continue
			}
			// On Gmail the message leaves its labels for Trash. Label
			// memberships are not a server copy, even when pending.
			gmail, ok := gmails[mem.AccountID]
			if !ok {
				var err error
				if gmail, err = tx.GmailAccount(ctx, mem.AccountID); err != nil {
					return err
				}
				gmails[mem.AccountID] = gmail
			}
			if (gmail && !isSynced(mem.Role)) || (mem.UID == 0 && !mem.Pending) {
				if _, pending := unavailable[mem.MessageID]; pending {
					unavailable[mem.MessageID] = mem.AccountID
				}
				continue
			}
			delete(unavailable, mem.MessageID)
			trash, ok := trashes[mem.AccountID]
			if !ok {
				var err error
				if trash, err = trashOf(ctx, tx, mem.AccountID); err != nil {
					return err
				}
				trashes[mem.AccountID] = trash
			}
			if guard != nil && (!inSource[mem.MessageID] || trash != guard.trash ||
				(trash != 0 && (mem.MailboxID == trash) != (guard.from == trash))) {
				refuse(mem.AccountID)
				continue
			}
			if trash == 0 || mem.MailboxID == trash {
				erasing, err := tx.HasQueuedOp(ctx, mem.MessageID, opExpunge)
				if err != nil {
					return err
				}
				if erasing {
					continue // the same Delete again
				}
				if trash != 0 && mem.Pending {
					refuse(mem.AccountID)
					continue
				}
			}
			deleted = append(deleted, mem.MessageID)
			accountOf[mem.MailboxID] = mem.AccountID
			changed[mem.AccountID] = append(changed[mem.AccountID], mem.MessageID)
			item, err := captureItem(ctx, tx, mem)
			if err != nil {
				return err
			}
			if trash == 0 || mem.MailboxID == trash {
				if expunges[mem.MailboxID] == nil {
					expunges[mem.MailboxID] = &expungeOp{Mailbox: mem.MailboxID}
				}
				expunges[mem.MailboxID].Items = append(expunges[mem.MailboxID].Items, item)
				hidden = append(hidden, mem.MessageID)
				continue
			}
			accountOf[trash] = mem.AccountID
			key := [2]int64{mem.MailboxID, trash}
			if moves[key] == nil {
				moves[key] = &moveOp{From: mem.MailboxID, To: trash}
			}
			moves[key].Items = append(moves[key].Items, item)
			if err := tx.MoveMembership(ctx, mem.MessageID, mem.MailboxID, trash); err != nil {
				return err
			}
			if gmail {
				dropped, err := tx.DropGmailLabels(ctx, mem.MessageID)
				if err != nil {
					return err
				}
				for _, mb := range dropped {
					accountOf[mb] = mem.AccountID
				}
			}
		}
		for _, account := range unavailable {
			refuse(account)
		}
		if len(deleted) == 0 && readOnly != nil {
			return readOnly
		}
		// Only a queued delete clears the message's Remind Me reminder.
		if _, err := tx.ClearMessageReminders(ctx, deleted); err != nil {
			return err
		}
		if err := tx.MarkDeleted(ctx, hidden); err != nil {
			return err
		}
		for mailbox, op := range expunges {
			if _, err := tx.QueueOp(ctx, accountOf[mailbox], opExpunge, op, itemIDs(op.Items)); err != nil {
				return err
			}
		}
		for key, op := range moves {
			if _, err := tx.QueueOp(ctx, accountOf[key[0]], opMove, op, op.messages()); err != nil {
				return err
			}
		}
		for mailbox, acct := range accountOf {
			if err := tx.Emit(ctx, api.MailboxChanged{ID: mailbox, AccountID: acct}); err != nil {
				return err
			}
		}
		for acct, msgs := range changed {
			if err := emitChanged(ctx, tx, acct, msgs); err != nil {
				return err
			}
		}
		return nil
	}()
	return slices.Sorted(maps.Keys(changed)), err
}

// ErrInvalid marks a request the caller must change.
var ErrInvalid = errors.New("mailsync: invalid request")

// ErrReadOnly refuses a change to a read-only account's mail.
var ErrReadOnly = errors.New("account is read-only")

// errUIDValidityChanged refuses an expunge op whose mailbox the server has
// renumbered: its UIDs are other messages now (ADR-0051).
var errUIDValidityChanged = errors.New("mailbox uidvalidity changed")

// refuseReadOnly fails with ErrReadOnly when an account is read-only.
func refuseReadOnly(ctx context.Context, tx *store.Tx, accountID int64) error {
	ro, err := tx.AccountReadOnly(ctx, accountID)
	if err != nil {
		return err
	}
	if ro {
		return fmt.Errorf("account %d: %w", accountID, ErrReadOnly)
	}
	return nil
}

// kick tells an account's actor that ops are queued.
func (m *Manager) kick(accountID int64) {
	if a := m.actor(accountID); a != nil {
		select {
		case a.ops <- struct{}{}:
		default:
		}
	}
}

// ownsMailbox reports whether mailboxID is a mailbox of accountID.
func ownsMailbox(ctx context.Context, tx *store.Tx, accountID, mailboxID int64) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mailboxes WHERE id = ? AND account_id = ?`, mailboxID, accountID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("mailbox %d: %w", mailboxID, err)
	}
	return n == 1, nil
}

func trashOf(ctx context.Context, tx *store.Tx, accountID int64) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM mailboxes WHERE account_id = ? AND role = 'trash' LIMIT 1`, accountID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func emitChanged(ctx context.Context, tx *store.Tx, accountID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	return tx.Emit(ctx, api.MessageChanged{AccountID: accountID, IDs: ids})
}

func refreshThreadsOf(ctx context.Context, tx *store.Tx, ids []int64) error {
	threads, err := tx.ThreadsOf(ctx, ids)
	if err != nil {
		return err
	}
	return tx.RefreshThreads(ctx, threads)
}

// replay sends queued ops to the server, oldest first. A permanently refused
// op is marked failed and its local change undone without ending the session.
// Connection failures and read-only accounts leave ops queued.
func (a *actor) replay(ctx context.Context, cmd conn) error {
	if a.acct.ReadOnly {
		return nil
	}
	ops, err := a.m.db.DueOps(ctx, a.acct.ID, time.Now())
	if err != nil {
		return err
	}
	pushed := 0
	defer func() {
		if pushed > 0 {
			a.record(activity.Pushed(a.acct.ID, pushed))
		}
	}()
	for _, op := range ops {
		// A preceding move can have changed this op's server placement or
		// removed its dependent items in the same transaction that settled it.
		op, err := a.m.db.QueuedOp(ctx, op.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		// Bound each op's reads until its first attempted server write.
		// A timeout before that point leaves the op intact for retry.
		err = a.replayOne(imapx.WithReadSilence(ctx, a.m.cfg.ReadSilence), cmd, op)
		switch {
		case errors.Is(err, errAfterListing):
			continue // stays queued for the replay after the first full pass
		case errors.Is(err, errDraftCopyDeferred):
			if err := a.deferDraftCopy(ctx, op); err != nil {
				return err
			}
			continue // healthy refusal: keep it and go on to the next op
		case err == nil:
			switch op.Kind {
			case opMove, opExpunge, opLabels, opFlags, opCopy: // settled in the action's transaction
			default:
				if err := a.m.db.Tx(ctx, func(tx *store.Tx) error { return tx.DeleteOp(ctx, op.ID) }); err != nil {
					return err
				}
			}
			pushed++
		case refusedByServer(err), errors.Is(err, imapx.ErrMoveUnsupported):
			a.m.log.Warn("could not replay an offline action", "account", a.acct.ID, "op", op.Kind, "err", err)
			if err := a.undo(ctx, op, err); err != nil {
				return err
			}
		default:
			return fmt.Errorf("replay %s op %d: %w", op.Kind, op.ID, err)
		}
	}
	return nil
}

func (a *actor) replayOne(ctx context.Context, cmd conn, op store.Op) error {
	switch op.Kind {
	case opFlags:
		var p flagsOp
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			return err
		}
		add, remove := p.Add, p.Remove
		if providers.ForKind(a.acct.Kind).Quirks.NoKeywords {
			add, remove = systemFlags(add), systemFlags(remove)
			if len(add) == 0 && len(remove) == 0 {
				return a.settleStores(ctx, op, false, nil)
			}
		}
		return a.replayStores(ctx, cmd, p.At, p.Messages, op, func(uids []uint32) error {
			return cmd.StoreFlags(ctx, uids, add, remove)
		})
	case opMove:
		return a.replayMove(ctx, cmd, op)
	case opMbCreate, opMbRename, opMbDelete:
		return a.replayMailbox(ctx, cmd, op)
	case opCopy:
		var p moveOp
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			return err
		}
		to, err := a.mailbox(ctx, p.To)
		if err != nil {
			return err
		}
		at := make([]flagsAt, len(p.Items))
		for i, it := range p.Items {
			at[i] = flagsAt{Mailbox: p.From, moveItem: it}
		}
		return a.replayStores(ctx, cmd, at, p.messages(), op, func(uids []uint32) error {
			if _, err := cmd.Copy(ctx, uids, to.Path); err != nil {
				return err
			}
			// The copies are new messages; the destination's sync fetches them.
			if a.copiedTo == nil {
				a.copiedTo = map[int64]bool{}
			}
			a.copiedTo[to.ID] = true
			return nil
		})
	case opExpunge:
		var p expungeOp
		if err := json.Unmarshal(op.Payload, &p); err != nil {
			return err
		}
		mb, err := a.mailbox(ctx, p.Mailbox)
		if err != nil {
			return err
		}
		sel, err := cmd.Select(ctx, mb.Path)
		if err != nil {
			return err
		}
		// Bulk erase is bound to the original generation (ADR-0051).
		if p.UIDValidity != 0 && sel.UIDValidity != p.UIDValidity {
			return fmt.Errorf("mailbox %d: %w", p.Mailbox, errUIDValidityChanged)
		}
		items, uids, err := a.resolveTargets(ctx, cmd, sel, p.Items, p.UIDValidity)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return errUnprovenTarget
		}
		if err := cmd.StoreFlags(ctx, uids, []string{`\Deleted`}, nil); err != nil {
			return err
		}
		if cmd.Capabilities().UIDPlus {
			if err := cmd.Expunge(ctx, uids); err != nil {
				return err
			}
		}
		return a.settleExpunge(ctx, op, mb, p.Items, items)
	case opLabels:
		return a.replayLabels(ctx, cmd, op)
	case opAppendSent:
		return a.replayAppendSent(ctx, cmd, op)
	case opRemoveCopy:
		if hasDraftCopyPath(op.Payload) {
			return a.replayDeleteCopy(ctx, cmd, op)
		}
		return a.replayLegacyRemoveCopy(ctx, op)
	}
	return fmt.Errorf("unknown op kind %q", op.Kind)
}

// undo marks a refused op failed and restores the server's state locally.
func (a *actor) undo(ctx context.Context, op store.Op, reason error) error {
	return a.m.actionTx(ctx, func(tx *store.Tx, refuse func(int64)) error {
		if err := tx.FailOp(ctx, op.ID, reason.Error()); err != nil {
			return err
		}
		if op.Kind == opMove || op.Kind == opExpunge || op.Kind == opLabels || op.Kind == opCopy || op.Kind == opFlags ||
			errors.Is(reason, errUnprovenTarget) || errors.Is(reason, errUIDValidityChanged) {
			refuse(a.acct.ID)
		}
		switch op.Kind {
		case opMove:
			var p moveOp
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return err
			}
			return a.rollbackMove(ctx, tx, op, p)
		case opExpunge:
			var p expungeOp
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return err
			}
			if err := unhide(ctx, tx, itemIDs(p.Items)); err != nil {
				return err
			}
			if err := tx.ForgetFlagState(ctx, p.Mailbox); err != nil {
				return err
			}
			if err := tx.Emit(ctx, api.MailboxChanged{ID: p.Mailbox, AccountID: a.acct.ID}); err != nil {
				return err
			}
			return emitChanged(ctx, tx, a.acct.ID, itemIDs(p.Items))
		case opAppendSent:
			// The message went out; only its copy failed. Settle the row.
			var p appendSentOp
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return err
			}
			err := tx.MoveOutbox(ctx, p.Outbox, "accepted", "sent")
			if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) {
				return nil
			}
			if err != nil {
				return err
			}
			return tx.Emit(ctx, api.OutboxChanged{ID: p.Outbox, AccountID: a.acct.ID, State: api.OutboxStateSent})
		case opRemoveCopy:
			return nil // the copy stays; the next pass shows it
		case opMbCreate, opMbRename, opMbDelete:
			// A full pass lists the server's mailboxes again.
			select {
			case a.wake <- struct{}{}:
			default:
			}
			return nil
		case opCopy:
			return nil // nothing changed locally
		default: // flags: the next pass refetches every flag
			rows, err := tx.QueryContext(ctx, `SELECT id FROM mailboxes WHERE account_id = ?`, a.acct.ID)
			if err != nil {
				return err
			}
			var ids []int64
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, id)
			}
			rows.Close()
			for _, id := range ids {
				if err := tx.ForgetFlagState(ctx, id); err != nil {
					return err
				}
			}
			return nil
		}
	})
}

func itemIDs(items []moveItem) []int64 {
	out := make([]int64, len(items))
	for i, it := range items {
		out[i] = it.Message
	}
	return out
}

func (a *actor) mailboxPath(ctx context.Context, id int64) (string, error) {
	mb, err := a.mailbox(ctx, id)
	return mb.Path, err
}

// mailbox returns 1 mailbox of the actor's account, without its counts.
func (a *actor) mailbox(ctx context.Context, id int64) (store.Mailbox, error) {
	return a.m.db.MailboxByID(ctx, a.acct.ID, id)
}
