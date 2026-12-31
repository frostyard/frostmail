# 0086 — Budget attachments for the SMTP account

- **Status:** Proposed
- **Date:** 2026-12-31

## Context

A fixed 25 MB attachment allowance rejects files some accounts can send and
admits files that smaller SMTP servers cannot take. SMTP `SIZE` describes the
encoded message, not the original files, and is not always known in advance.

## Decision

maild derives a total raw attachment budget from the sending account's last
known `SIZE`: reserve 1 MB for the body and MIME overhead, then divide what
is left by 1.37 for base64 and line wrapping. Round down, floor at zero,
and keep the result below 50 MB. Use 25 MB if `SIZE` is unknown. Return the
budget with a loaded or copied draft and enforce it when committing a new
attachment. Do not remove files when opening, forwarding or copying a draft.
At Send, check the built message against known `SIZE` as well as enforcing
the attachment budget.

## Consequences

The window can warn about existing files without knowing the SMTP policy.
The budget is an estimate, not a promise: a large body or enough MIME parts
can still make the built message too large. A change in the last known `SIZE`
can change the budget without a draft change or a database migration.

## Alternatives considered

- **Keep the fixed limit:** it neither uses larger servers' capacity nor
  tells users early when the sending account accepts less.
- **Build the whole message on each attach:** the body and recipients are
  still being edited, so that check may not reflect what will be sent.

## References

- Shapes: [Drafts and sending](../design/send.md#attachments), [Compose UI](../specs/compose-ui.md#attachments)
- Builds on: [ADR-0010](0010-compose-and-send.md)
