# 0072 — Choose the sending account in new Compose

- **Status:** Accepted (Brian, 2026-12-08)
- **Date:** 2026-12-08

## Context

A new Compose window starts in the selected mailbox's account when one
applies, or in the first account from All Inboxes. A From identity belongs
to one account, and that account supplies the submission credentials.

## Decision

A new message in shared React Compose offers identities from every writable
account. Keep the initial account choice from #496. Replies, forwards and
drafts opened from storage keep their account's identity choices.

Choosing another account moves the draft, including its current text,
signature edits and attachments. Brian's decision for a draft with text or
attachments was “Move it to Gmail with its text and attachments. Clean up the
old server copy only when Frostmail can prove it owns it; otherwise keep that
copy and report it in Activity.” The same rule applies to every writable
account.

On 2026-12-08 Brian said “Use the new sender’s
signature if the original signature is still untouched. Preserve any
signature I’ve edited.” Compose tracks the generated signature in the
open editor. Body text written elsewhere stays as entered, including text
that happens to match the original signature.

maild replaces the local draft and queues cleanup on the original account
using ADR-0065, including any pending APPEND. If a disconnect leaves the
APPEND outcome uncertain, cleanup deletes a copy it can prove. It preserves
any unproven copy and records it in Activity. An empty search or a server
refusal to verify ownership settles cleanup so folder rename and delete
can proceed. A copy that appears after
cleanup can remain in the original account. The outbox and submission use the
chosen account and its credentials.

## Consequences

A moved draft opens from the destination account. A retained server copy
can still appear in the original account's Drafts mailbox, with the reason
recorded in Activity.

## References

- Shapes [Drafts and sending](../design/send.md) and [Compose](../specs/compose-ui.md).
- Builds on [ADR-0065](0065-delete-a-draft-copy-only-when-its-content-proves-it.md).
- [Issue #495](https://github.com/frostyard/frostmail/issues/495)
