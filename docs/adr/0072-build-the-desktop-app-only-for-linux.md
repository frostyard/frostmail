# 0072 — Build the desktop app only for Linux

- **Status:** Accepted
- **Date:** 2026-12-24

## Context

Frostmail ships on Linux. The Windows desktop app had build and test
infrastructure but no published installer. There was no macOS distribution.

## Decision

Build and test the desktop app only on Linux. Remove the Windows daemon and
client adapters, installer, notifier, and CI jobs. Remove the unused non-Linux
native desktop fallback. Keep the GTK/WebKitGTK reader protections and tests,
including the no-forward proxy in [ADR-0071](0071-give-every-web-view-a-proxy-that-sends-nothing-on.md).

## Consequences

Frostmail no longer promises a Windows or macOS app. Existing installs and
published artifacts are not changed. Outlook and Exchange protocols and data,
including Microsoft calendar time-zone IDs, are not platform support and stay.
The Lodge web app and the Linux release process are unchanged.

## Alternatives considered

- **Keep Windows as a CI-only target:** this would retain an installer, native
  policy code, and test jobs for an app that is not distributed.

## References

- Supersedes [ADR-0038](0038-windows-as-a-second-platform.md),
  [ADR-0064](0064-attach-the-candidates-windows-installer-to-each-release.md),
  [ADR-0069](0069-make-the-wails-client-the-windows-desktop-app.md), and
  [ADR-0070](0070-read-the-web-view-out-of-wails-window-on-windows.md).
- Shapes [desktop design](../design/desktop.md), [testing](../design/testing.md),
  and [UI spec](../specs/ui.md). Closes the Windows work in
  [plan 0018](../plans/0018-the-windows-installer-on-each-release.md) and
  [plan 0022](../plans/0022-the-wails-client-on-windows.md).
