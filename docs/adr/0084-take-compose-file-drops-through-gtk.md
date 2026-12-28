# 0084 — Take compose file drops through GTK

- **Status:** Proposed
- **Date:** 2026-12-28

## Context

WebKitGTK does not give the page dropped files in the Flatpak ([WebKit bug
323277](https://bugs.webkit.org/show_bug.cgi?id=323277)). The Flatpak used
that page path for compose drops. The non-Flatpak window enabled Wails'
GTK drop handler, but Wails' runtime sends no drop event back to Go unless
it finds `data-file-drop-target` at the drop point or on an ancestor.
Compose had no such target. The file chooser is a separate path.

Wails' GTK target accepts every drag that offers `text/uri-list`, in the
capture phase, before WebKit's own target. Browsers offer that type for a
web link too. Wails finds no local path for the link, so nothing would be
attached and the page would never see the drop.

## Decision

Enable Wails' GTK file drops on compose windows in both installations and
mark the editor's root as the drop target. Deliver each drop to the window
it landed on. On the host the editor attaches the paths with `draft.attach`.
In the Flatpak the shell reads the document portal's files in chunks and the
editor sends those bytes to maild on its existing connection with
`draft.attachData`. Attach Files keeps its existing chooser in both cases.

Leave every other drag to the page. When a drag that offers a file list
enters the window, the shell reads the list and sets the propagation phase
of Wails' target: capture when every entry has a local path, none
otherwise, so the drop reaches WebKit. Until the list is read, a drag that offers the file
transfer portal's types counts as files and any other as the page's.

## Consequences

- A Flatpak drop does not require home filesystem access or rely on maild
  being able to open the portal path from its own sandbox.
- Wails passes paths through the page, so the shell does not treat a drop
  event as proof of a file's origin. Its Flatpak read call accepts only
  compose windows and confines reads to regular files granted to Frostmail
  in the document portal mount. Paths outside that mount are refused; the
  chooser remains available when a drag source does not supply a portal path.
- A web link or text dragged into the body is inserted, in both installs.
- The shell depends on Wails adding a `GtkDropTarget` to the web view. A
  live test drags a link, text and a file with the pointer and fails if an
  update of Wails changes that.
- A file dragged from an app that offers no portal type, and dropped before
  its list is read, goes to the page and is not attached.
- The window keeps an attachment pending while the shell reads and maild
  stores it; a failed read is reported as an attachment error.

## Alternatives considered

- **Keep DOM drops in the Flatpak:** WebKitGTK blocks access to their files.
- **Tell a link by the types it offers:** apps differ in what they offer
  with a link and with a file, and both offer `text/uri-list`.
- **Patch Wails' target:** the shell can reach it through GTK, so the app
  does not need a fork.
- **Send portal paths to maild:** this would depend on file access from the
  daemon's separate sandbox rather than the sandbox that received the drop.

## References

- Shapes: [desktop design](../design/desktop.md#the-flatpaks-own-maild),
  [compose UI](../specs/compose-ui.md#attachments)
- Builds on: [ADR-0046](0046-the-desktop-flatpak-carries-its-own-maild.md),
  [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
  [ADR-0083](0083-drop-the-flatpaks-home-permission.md)
