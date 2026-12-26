package mailsync

import (
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

func TestGuardedDeleteSkipsStaleSourceAndUsesConfirmedTrash(t *testing.T) {
	h := newActionQueue(t)
	h.add("Trash", "Already in Trash", "trash@x.test", "24", "already in trash")
	h.add("INBOX", "In Inbox", "inbox@x.test", "24", "in inbox")
	h.pass()
	ctx := t.Context()
	inbox, trash := h.mbs["INBOX"].ID, h.mbs["Trash"].ID
	stale, current := h.id("Already in Trash"), h.id("In Inbox")

	// The app still sees both in Inbox. A Delete intended to move them
	// may queue the current one, but must not promote the stale one to erase.
	h.check(h.a.m.DeleteGuarded(ctx, []int64{stale, current}, inbox, trash))
	h.pass()
	h.expect("INBOX")
	h.expect("Trash", "Already in Trash", "In Inbox")

	// A subsequent confirmation from Trash can erase just the named ID.
	h.check(h.a.m.DeleteGuarded(ctx, []int64{stale}, trash, trash))
	h.pass()
	h.expect("Trash", "In Inbox")
}

func TestGuardedDeleteDoesNotEraseWhenTrashRoleChanges(t *testing.T) {
	h := newActionQueue(t)
	h.add("INBOX", "Receipt", "receipt@x.test", "24", "receipt")
	h.pass()
	ctx := t.Context()
	inbox, trash := h.mbs["INBOX"].ID, h.mbs["Trash"].ID
	id := h.id("Receipt")

	// The app expects a reversible move. Losing Trash before the request
	// arrives must not turn the exact same request into permanent deletion.
	h.check(h.db.Tx(ctx, func(tx *store.Tx) error {
		return tx.SetMailboxRole(ctx, trash, api.MailboxRoleJunk)
	}))
	h.check(h.a.m.DeleteGuarded(ctx, []int64{id}, inbox, trash))
	h.pass()
	h.expect("INBOX", "Receipt")
	h.expect("Trash")

	// A confirmation that explicitly names the absence of Trash can erase.
	h.check(h.a.m.DeleteGuarded(ctx, []int64{id}, inbox, 0))
	h.pass()
	h.expect("INBOX")
}

func TestQueuedExpungeIsMarkedDeletedInSummary(t *testing.T) {
	h := newActionQueue(t)
	h.add("Trash", "Receipt", "receipt@x.test", "24", "receipt")
	h.add("Trash", "Unchanged", "unchanged@x.test", "24", "unchanged")
	h.pass()
	ctx := t.Context()
	trash, id, other := h.mbs["Trash"].ID, h.id("Receipt"), h.id("Unchanged")
	h.check(h.a.m.DeleteGuarded(ctx, []int64{id}, trash, trash))

	// No replay yet: the wire summaries still hold the message in Trash,
	// but only the queued erasure is hidden from the local mailbox view.
	sums, err := h.db.Summaries(ctx, []int64{id, other})
	h.check(err)
	if len(sums) != 2 {
		t.Fatalf("summaries before replay = %v, want both messages", sums)
	}
	if first := sums[0].API(); first.Deleted == nil || !*first.Deleted || len(first.MailboxIDs) != 1 || first.MailboxIDs[0] != trash {
		t.Fatalf("queued receipt = %+v, want locally deleted in Trash", first)
	}
	if second := sums[1].API(); second.Deleted != nil {
		t.Fatalf("untouched summary = %+v, want no deleted marker", second)
	}
	h.pass()
	h.expect("Trash", "Unchanged")
}
