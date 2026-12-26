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

// SetFlags changes flags locally and queues the change for each account the
// messages belong to.
func (m *Manager) SetFlags(ctx context.Context, ids []int64, c store.FlagChange) error {
	var accounts []int64
	err := m.db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		accounts, err = m.setFlagsTx(ctx, tx, ids, c)
		return err
	})
	if err != nil {
		return err
	}
	for _, acct := range accounts {
		m.kick(acct)
	}
	return nil
}

// setFlagsTx is SetFlags inside tx; it returns the accounts it queued ops for.
func (m *Manager) setFlagsTx(ctx context.Context, tx *store.Tx, ids []int64, c store.FlagChange) ([]int64, error) {
	add, remove := imapFlagChange(c)
	accounts := map[int64]bool{}
	err := func() error {
		changed, err := tx.ChangeFlags(ctx, ids, c)
		if err != nil {
			return err
		}
		mems, err := tx.Memberships(ctx, ids)
		if err != nil {
			return err
		}
		byAccount := map[int64][]int64{}
		at := map[int64][]flagsAt{}
		for _, mem := range mems {
			if err := refuseReadOnly(ctx, tx, mem.AccountID); err != nil {
				return err
			}
			if len(byAccount[mem.AccountID]) == 0 || byAccount[mem.AccountID][len(byAccount[mem.AccountID])-1] != mem.MessageID {
				byAccount[mem.AccountID] = append(byAccount[mem.AccountID], mem.MessageID)
			}
			if mem.UID != 0 || mem.Pending {
				item, err := captureItem(ctx, tx, mem)
				if err != nil {
					return err
				}
				at[mem.AccountID] = append(at[mem.AccountID], flagsAt{Mailbox: mem.MailboxID, moveItem: item})
			}
		}
		for acct, msgs := range byAccount {
			op := flagsOp{Messages: msgs, Add: add, Remove: remove, At: at[acct]}
			if _, err := tx.QueueOp(ctx, acct, opFlags, op, msgs); err != nil {
				return err
			}
			accounts[acct] = true
			if err := emitChanged(ctx, tx, acct, intersect(changed, msgs)); err != nil {
				return err
			}
			if starred, ok := flaggedChange(c); ok {
				var own []store.Membership
				for _, mem := range mems {
					if mem.AccountID == acct {
						own = append(own, mem)
					}
				}
				star, err := followStar(ctx, tx, acct, own, starred)
				if err != nil {
					return err
				}
				if star != 0 {
					if err := tx.Emit(ctx, api.MailboxChanged{ID: star, AccountID: acct}); err != nil {
						return err
					}
				}
			}
		}
		// Changed flags move the counts of every mailbox holding the messages.
		touched := map[int64]bool{}
		for _, mem := range mems {
			if !touched[mem.MailboxID] && slices.Contains(changed, mem.MessageID) {
				touched[mem.MailboxID] = true
				if err := tx.Emit(ctx, api.MailboxChanged{ID: mem.MailboxID, AccountID: mem.AccountID}); err != nil {
					return err
				}
			}
		}
		return refreshThreadsOf(ctx, tx, changed)
	}()
	return slices.Sorted(maps.Keys(accounts)), err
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
// elsewhere a message is in one mailbox and a nonzero from must still hold it.
func (m *Manager) Move(ctx context.Context, ids []int64, from, to int64) error {
	var acct, refusedAccount int64
	var refused error
	err := m.db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		acct, err = m.moveTx(ctx, tx, ids, from, to)
		if !errors.Is(err, errMoveSourceUnavailable) {
			return err
		}
		// Source checks precede all optimistic changes. Commit a visible
		// refusal even when the old message ID has already been removed.
		refused = err
		mb, err := tx.GetMailbox(ctx, to)
		if err != nil {
			return err
		}
		refusedAccount = mb.AccountID
		return tx.Emit(ctx, api.MessageRefused{AccountID: refusedAccount})
	})
	if err == nil && refused != nil {
		m.cfg.Activity.Record(activity.OfflineChangeDropped(refusedAccount))
		return refused
	}
	if err == nil && acct != 0 {
		m.kick(acct)
	}
	return err
}

var errMoveSourceUnavailable = fmt.Errorf("the messages are no longer available in the source mailbox: %w", store.ErrNotFound)

// moveTx is Move inside tx; it returns the messages' account (0 for none).
func (m *Manager) moveTx(ctx context.Context, tx *store.Tx, ids []int64, from, to int64) (int64, error) {
	var acct int64
	err := func() error {
		mems, err := tx.Memberships(ctx, ids)
		if err != nil {
			return err
		}
		for _, mem := range mems {
			if acct == 0 {
				acct = mem.AccountID
			}
			if mem.AccountID != acct {
				return fmt.Errorf("messages from more than one account: %w", ErrInvalid)
			}
		}
		for _, id := range ids {
			if _, found := slices.BinarySearchFunc(mems, id, func(mem store.Membership, id int64) int {
				return cmp.Compare(mem.MessageID, id)
			}); !found {
				return errMoveSourceUnavailable
			}
		}
		if acct == 0 {
			return nil
		}
		if err := refuseReadOnly(ctx, tx, acct); err != nil {
			return err
		}
		owns, err := ownsMailbox(ctx, tx, acct, to)
		if err != nil {
			return err
		}
		if !owns {
			return fmt.Errorf("mailbox %d is not in account %d: %w", to, acct, ErrInvalid)
		}
		if from != 0 {
			owns, err := ownsMailbox(ctx, tx, acct, from)
			if err != nil {
				return err
			}
			if !owns {
				return fmt.Errorf("mailbox %d is not in account %d: %w", from, acct, ErrInvalid)
			}
		}
		gmail, err := tx.GmailAccount(ctx, acct)
		if err != nil {
			return err
		}
		if gmail {
			return m.gmailMove(ctx, tx, acct, mems, from, to)
		}
		for _, mem := range mems {
			if from != 0 && from != mem.MailboxID || mem.UID == 0 && !mem.Pending {
				return errMoveSourceUnavailable
			}
		}
		return moveFolders(ctx, tx, acct, mems, to)
	}()
	return acct, err
}

// moveFolders is Move where each message is in one mailbox.
func moveFolders(ctx context.Context, tx *store.Tx, acct int64, mems []store.Membership, to int64) error {
	ops := map[int64]*moveOp{} // by source mailbox
	var moved []int64
	for _, mem := range mems {
		if mem.MailboxID == to || mem.UID == 0 && !mem.Pending {
			continue // already there, or no server copy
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
		if err := tx.MoveMembership(ctx, mem.MessageID, mem.MailboxID, to); err != nil {
			return err
		}
		moved = append(moved, mem.MessageID)
	}
	for _, op := range ops {
		if _, err := tx.QueueOp(ctx, acct, opMove, op, op.messages()); err != nil {
			return err
		}
		if err := tx.Emit(ctx, api.MailboxChanged{ID: op.From, AccountID: acct}); err != nil {
			return err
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
	var acct int64
	err := m.db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		acct, err = m.copyTx(ctx, tx, ids, to)
		return err
	})
	if err == nil && acct != 0 {
		m.kick(acct)
	}
	return err
}

// copyTx is Copy inside tx; it returns the messages' account (0 for none).
func (m *Manager) copyTx(ctx context.Context, tx *store.Tx, ids []int64, to int64) (int64, error) {
	var acct int64
	err := func() error {
		mems, err := tx.Memberships(ctx, ids)
		if err != nil {
			return err
		}
		for _, mem := range mems {
			if acct == 0 {
				acct = mem.AccountID
			}
			if mem.AccountID != acct {
				return fmt.Errorf("messages from more than one account: %w", ErrInvalid)
			}
		}
		if acct == 0 {
			return nil
		}
		if err := refuseReadOnly(ctx, tx, acct); err != nil {
			return err
		}
		owns, err := ownsMailbox(ctx, tx, acct, to)
		if err != nil {
			return err
		}
		if !owns {
			return fmt.Errorf("mailbox %d is not in account %d: %w", to, acct, ErrInvalid)
		}
		gmail, err := tx.GmailAccount(ctx, acct)
		if err != nil {
			return err
		}
		if gmail {
			return m.gmailCopy(ctx, tx, acct, mems, to)
		}
		return copyFolders(ctx, tx, acct, mems, to)
	}()
	return acct, err
}

// copyFolders is Copy where each message is in one mailbox: one COPY per
// source mailbox.
func copyFolders(ctx context.Context, tx *store.Tx, acct int64, mems []store.Membership, to int64) error {
	ops := map[int64]*moveOp{} // by source mailbox
	for _, mem := range mems {
		if mem.MailboxID == to || mem.UID == 0 && !mem.Pending {
			continue // already there, or no server copy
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
	}
	for _, op := range ops {
		if _, err := tx.QueueOp(ctx, acct, opCopy, op, op.messages()); err != nil {
			return err
		}
	}
	return nil
}

// Delete moves messages to their account's Trash, or expunges those already
// there (and everything, on an account without a Trash mailbox).
func (m *Manager) Delete(ctx context.Context, ids []int64) error {
	var accounts []int64
	err := m.db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		accounts, err = m.deleteTx(ctx, tx, ids)
		return err
	})
	if err != nil {
		return err
	}
	for _, acct := range accounts {
		m.kick(acct)
	}
	return nil
}

// deleteTx is Delete inside tx; it returns the accounts it queued ops for.
func (m *Manager) deleteTx(ctx context.Context, tx *store.Tx, ids []int64) ([]int64, error) {
	accountOf := map[int64]int64{} // mailbox → account
	expunges := map[int64]*expungeOp{}
	moves := map[[2]int64]*moveOp{} // [from, trash]
	changed := map[int64][]int64{}  // account → messages
	err := func() error {
		mems, err := tx.Memberships(ctx, ids)
		if err != nil {
			return err
		}
		// Deleting a message drops its Remind Me reminder (ADR-0025).
		if _, err := tx.ClearMessageReminders(ctx, ids); err != nil {
			return err
		}
		var hidden []int64
		// What the loop needs to know of an account, asked once for each
		// account and not once for each message (issue 290).
		writable := map[int64]bool{}
		trashes := map[int64]int64{}
		gmails := map[int64]bool{}
		for _, mem := range mems {
			if !writable[mem.AccountID] {
				if err := refuseReadOnly(ctx, tx, mem.AccountID); err != nil {
					return err
				}
				writable[mem.AccountID] = true
			}
			if mem.UID == 0 && !mem.Pending {
				continue // e.g. a Gmail label (not the server copy)
			}
			trash, ok := trashes[mem.AccountID]
			if !ok {
				var err error
				if trash, err = trashOf(ctx, tx, mem.AccountID); err != nil {
					return err
				}
				trashes[mem.AccountID] = trash
			}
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
			// On Gmail the message leaves its labels for Trash. Label
			// memberships have no UID, so the loop skips them.
			gmail, ok := gmails[mem.AccountID]
			if !ok {
				var err error
				if gmail, err = tx.GmailAccount(ctx, mem.AccountID); err != nil {
					return err
				}
				gmails[mem.AccountID] = gmail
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

func intersect(a, b []int64) []int64 {
	in := map[int64]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []int64
	for _, x := range a {
		if in[x] {
			out = append(out, x)
		}
	}
	return out
}

// replay sends queued ops to the server, oldest first. A refused op (a NO
// or BAD from the server) is marked failed and its local change undone by
// the next pass; any other error ends the session and the op is retried.
// A read-only account keeps its ops queued.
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
		err = a.replayOne(ctx, cmd, op)
		switch {
		case errors.Is(err, errAfterListing):
			continue // stays queued for the replay after the first full pass
		case errors.Is(err, errDraftCopyDeferred):
			if err := a.deferDraftCopy(ctx, op); err != nil {
				return err
			}
			continue // healthy refusal: keep it and go on to the next op
		case err == nil:
			if op.Kind != opMove && op.Kind != opExpunge { // these settle with their membership changes
				if err := a.m.db.Tx(ctx, func(tx *store.Tx) error { return tx.DeleteOp(ctx, op.ID) }); err != nil {
					return err
				}
			}
			pushed++
		case imapx.IsServerError(err) || errors.Is(err, store.ErrNotFound) || errors.Is(err, errUIDValidityChanged) || errors.Is(err, errUnprovenTarget):
			a.m.log.Warn("could not replay an offline action", "account", a.acct.ID, "op", op.Kind, "err", err)
			noticed, undoErr := a.undo(ctx, op, err)
			if undoErr != nil {
				return undoErr
			}
			if noticed {
				a.record(activity.OfflineChangeDropped(a.acct.ID))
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
				return nil
			}
		}
		return a.replayStores(ctx, cmd, p.At, p.Messages, false, func(uids []uint32) error {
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
		from, err := a.mailbox(ctx, p.From)
		if err != nil {
			return err
		}
		to, err := a.mailbox(ctx, p.To)
		if err != nil {
			return err
		}
		uids, _, err := a.selectTargets(ctx, cmd, from, p.Items)
		if err != nil {
			return err
		}
		if _, err := cmd.Copy(ctx, uids, to.Path); err != nil {
			return err
		}
		// The copies are new messages; the destination's sync fetches them.
		if a.copiedTo == nil {
			a.copiedTo = map[int64]bool{}
		}
		a.copiedTo[to.ID] = true
		return nil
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
		uids, err := a.resolveTargets(ctx, cmd, sel, p.Items, p.UIDValidity)
		if err != nil {
			return err
		}
		if err := cmd.StoreFlags(ctx, uids, []string{`\Deleted`}, nil); err != nil {
			return err
		}
		if cmd.Capabilities().UIDPlus {
			if err := cmd.Expunge(ctx, uids); err != nil {
				return err
			}
		}
		return a.settleExpunge(ctx, op, mb, p.Items)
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
func (a *actor) undo(ctx context.Context, op store.Op, reason error) (bool, error) {
	notice := errors.Is(reason, errUnprovenTarget) || errors.Is(reason, errUIDValidityChanged)
	err := a.m.db.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.FailOp(ctx, op.ID, reason.Error()); err != nil {
			return err
		}
		if op.Kind == opMove {
			var p moveOp
			if err := json.Unmarshal(op.Payload, &p); err != nil {
				return err
			}
			dropped, err := a.rollbackMove(ctx, tx, op, p)
			if err != nil {
				return err
			}
			notice = notice || dropped
		}
		if notice {
			if err := tx.Emit(ctx, api.MessageRefused{AccountID: a.acct.ID}); err != nil {
				return err
			}
		}
		switch op.Kind {
		case opMove:
			return nil // already rolled back above so dropped dependents are reported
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
	return notice, err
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
