# 0083 — Take compose file drops through GTK

- **Status:** Proposed
- **Date:** 2026-12-28

## Context

WebKitGTK does not give the page dropped files in the Flatpak ([WebKit bug
323277](https://bugs.webkit.org/show_bug.cgi?id=323277)). The Flatpak used
that page path for compose drops. The non-Flatpak window enabled Wails'
GTK drop handler, but Wails' runtime sends no drop event back to Go unless
it finds `data-file-drop-target` at the drop point or on an ancestor.
Compose had no such target. The file chooser is a separate path.

## Decision

Enable Wails' GTK file drops on compose windows in both installations and
mark the editor's root as the drop target. Deliver each drop to the window
it landed on. On the host the editor attaches the paths with `draft.attach`.
In the Flatpak the shell reads the document portal's files in chunks and the
editor sends those bytes to maild on its existing connection with
`draft.attachData`. Attach Files keeps its existing chooser in both cases.

## Consequences

- A Flatpak drop does not require home filesystem access or rely on maild
  being able to open the portal path from its own sandbox.
- Wails passes paths through the page, so the shell does not treat a drop
  event as proof of a file's origin. Its Flatpak read call accepts only
  compose windows and confines reads to regular files granted to Frostmail
  in the document portal mount. Paths outside that mount are refused; the
  chooser remains available when a drag source does not supply a portal path.
- The window keeps an attachment pending while the shell reads and maild
  stores it; a failed read is reported as an attachment error.

## Alternatives considered

- **Keep DOM drops in the Flatpak:** WebKitGTK blocks access to their files.
- **Send portal paths to maild:** this would depend on file access from the
  daemon's separate sandbox rather than the sandbox that received the drop.

## References

- Shapes: [desktop design](../design/desktop.md#the-flatpaks-own-maild),
  [compose UI](../specs/compose-ui.md#attachments)
- Builds on: [ADR-0046](0046-the-desktop-flatpak-carries-its-own-maild.md),
  [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md)
