# 0073 — Own the web UI primitives

- **Status:** Accepted
- **Date:** 2026-12-24

## Context

The [toolkit decision](https://github.com/frostyard/frostui/blob/c75716c4c14495c95d668b844ec879a65e16a459/docs/adr/0024-keep-native-tools-on-mygo-and-frostmail-on-wails.md)
keeps Frostmail on Wails and sets the FrostUI suite on a retirement path.
Frostmail's React UI uses the suite's web primitives and theme in both the
Linux desktop and Lodge builds. Other suite consumers still have pins;
this decision does not migrate them or retire the suite.

## Decision

Frostmail owns the buttons, sheets, menus, splitters, and theme it uses.
Bring those sources and their relevant tests in from `suite/v0.8.0`, with
their license, notices, and provenance. Both React builds use the same
local code; keep the layout and behavior. Do not move or redesign the
Wails shell, change the reader's policy, or remove Lodge support.

## Consequences

The frozen frontend install no longer fetches FrostUI, and Frostmail can
change and test its UI without releasing a suite package. Frostmail must
maintain the copied code. The Flatpak still takes the prebuilt UI.

## Alternatives considered

- **Keep the suite pin:** leaves Frostmail's UI upkeep tied to a kit that
  is no longer being developed for it.

## References

- Shapes: [the desktop design](../design/desktop.md#the-wails-client),
  [the app in Lodge](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md#the-build),
  [UI tokens](../specs/ui.md#tokens), and
  [the Lodge web build](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/specs/lodge-app.md#the-web-build).
- Builds on: [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
  [ADR-0068](0068-serve-the-react-ui-as-lodges-mail-app.md).
