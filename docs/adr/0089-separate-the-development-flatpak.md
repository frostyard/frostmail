# 0089 — Install Frostmail Dev beside Frostmail

- **Status:** Proposed
- **Date:** 2026-12-31

## Context

The locally built Flatpak and the release used the same app ID. Installing
one could replace the other and both used the same Flatpak state. Opening a
store with 0.15.0 can leave it unreadable by 0.14.0.

## Decision

Install the local bundle as `org.frostyard.FrostmailDev` (Frostmail Dev),
with its own desktop entry, GTK and single-instance identity, Flatpak
state and `frostmail-dev` host command. Keep the release ID, manifest,
launcher and store unchanged.

Run a separate host maild for the development bundle. Give it its own
host data and decoded-parts directories, a file secrets store, and a
socket under `xdg-run/frostmail-flatpak-dev`. Grant the window that socket
directory and read-only access to the matching decoded-parts directory,
not the development database or the release's data or socket. The
released Flatpak still starts its own maild, as in ADR-0046.

## Consequences

Both bundles can be installed together. The new bundle starts with fresh
state. It neither migrates old development state nor restores a release
that the old bundle replaced. The developer starts the separate host
maild before opening the window. That daemon uses Frostmail Dev’s name,
desktop entry and icon for notifications and runs `frostmail-dev` for Open
and Reply. The standalone service installed by `make install` has no
matching app and omits Open, Reply and the `desktop-entry` hint. Users
must retire the old host service and wrapper before launching the
replacement (see the desktop guide); installing the new bundle does not
change either of them.

## Alternatives considered

- **Change only the app ID:** the installer would still replace the host
  command, and the development window would still use the default host
  maild and cache.

## References

- Shapes: [design/desktop.md](../design/desktop.md#installing-frostmail-dev),
  [specs/ui.md](../specs/ui.md#first-run-m6)
- Amends the development path in [ADR-0013](0013-app-as-a-local-flatpak.md)
  and [ADR-0046](0046-the-desktop-flatpak-carries-its-own-maild.md)
