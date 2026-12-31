# 0087 — Show full width on request

- **Status:** Proposed
- **Date:** 2026-12-30

## Context

At enlarged text sizes, HTML mail can use a fixed-width table inside a
wrapper that clips it at the reader's edge. Scrolling the default view
cannot reveal what the wrapper cut off. Automatically repairing mail's
layout changed the appearance of messages that were already readable.

## Decision

At Larger and Largest, the reader offers a per-message Full width toggle
when it detects text cut off by an overflow clip at the page edge. The
reader does not offer it at Default or Smaller. Turning it on gives the
existing sandboxed frame a wider viewport, in a sideways-scrolling
container. It does not change the text size, the mail's CSS or the frame's
permissions. Turning it off returns to the reader's width, as does
a change in the width of the reader pane.

## Consequences

The message's initial layout does not change, and the print sheet does not
use the expanded width. Detection is limited to measurable horizontal text
clipping at the edge of the page; it is not a general check of what arbitrary
mail CSS hides. The choice is not saved and does not apply to other bodies
in a conversation.

## Alternatives considered

- **Automatically widen wrappers or undo overflow:** both change the layout
  without the reader's consent, including in messages that need no repair.
- **Reduce the text size:** this can make already enlarged text harder to read.

## References

- Shapes: [Desktop design](../design/desktop.md#text-size), [Reader UI](../specs/ui.md#reader)
- Builds on: [ADR-0005](0005-html-mail-rendering.md), [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md)
