# 0085 — Leave a retired server from the window

- **Status:** Proposed
- **Date:** 2026-12-28

## Context

The owner decided that Lodge mode goes. ADR-0076 removed the server, the
Lodge client and the dependency on Lodge's kit. An `app.json` that still
selects a server blocks the desktop, so that no other mailbox opens
silently (ADR-0075). The window then showed one line of text: move
`app.json` aside by hand and reopen Frostmail. It offered no way to add an
account, and the owner asked for one.

## Decision

While `app.json` selects a server, the window says that Frostmail keeps mail
on this computer now, and offers the button Use This Computer. Nothing
changes before the user presses it. The press renames `app.json` to
`app.json.server` beside it (`app.json.server-2` when that exists), with its
bytes unchanged, and replaces no file. In the release Flatpak the shell then
runs the launcher's `--start-maild`; elsewhere maild is the host's service,
and the button does not start it. The window connects once maild answers: a
store with no account opens on the welcome and Settings, and a store with
accounts opens on its mail.

The launcher, `mailctl import` and, in the release Flatpak, maild still refuse such a file and never change it. A maild on the host does not check it. A file that cannot be read as JSON still shows its error
and no button.

## Consequences

In the release Flatpak the user needs no terminal and no file manager. A
host install whose maild is stopped still needs that service started. The
choice stays explicit, so mail that is already on this computer does not
open unasked. The page can cause one rename of one file, after a check that the file selects a server. A file that another program puts there between the check and the rename is set aside instead. A file system that cannot refuse to replace a file in
a rename gives an error, and the file stays. If maild does not start after
the rename, the window shows the usual reconnecting text; in the release Flatpak, the next start of Frostmail tries to start maild again.

## Alternatives considered

- **Ignore the setting:** a store that this computer already holds, with
  its queued mail and rules, would start without a choice (ADR-0075).
- **Delete the setting:** the user could not look up the old address.

## References

- Shapes: [desktop design](../design/desktop.md),
  [first run](../specs/ui.md#first-run-m6),
  [settings](../specs/settings-ui.md).
- Supersedes in part [ADR-0075](0075-use-only-the-local-mail-daemon.md) and
  [ADR-0076](0076-remove-the-server-build.md): how the user leaves the old
  selection.
