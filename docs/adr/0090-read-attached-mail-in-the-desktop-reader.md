# 0090 — Read attached mail in the desktop reader

- **Status:** Proposed
- **Date:** 2026-12-31

## Context

Forward as Attachment sends the original message as a file. Opening that
file currently depends on another program, even though Frostmail can render
mail itself.

## Decision

Open cached `message/rfc822` and `.eml` attachments in a read-only reader
sheet, not through the system's file handler. The shell reads one message
per open, checks the attachment file and decoded MIME sizes, runs the
normal renderer without a remote fetcher and uses the same sandboxed
frame for the result. Nested attachments open on request, with a limit on
nesting. Save still copies the original part.

## Consequences

Attached messages have no mailbox identity or mail actions. Their files use
the existing save dialog and the existing allowlist for external opens.
Frostmail needs neither a new permission nor a desktop file association.

## Alternatives considered

- **Import into a mailbox first:** reading an attachment should not create
  mail in the user's account or depend on a writable mailbox.

## References

- Shapes: [rendering design](../design/rendering.md), [reader spec](../specs/ui.md)
- Builds on: [ADR-0005](0005-html-mail-rendering.md), [ADR-0071](0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)
