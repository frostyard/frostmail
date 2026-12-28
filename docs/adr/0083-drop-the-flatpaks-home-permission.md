# 0083 — Drop the Flatpak's home permission

- **Status:** Accepted (Brian, 2026-12-28)
- **Date:** 2026-12-28

## Context

On Snow Linux on 2026-12-28, a test of main (`afb10c47`) with home access
removed by a Flatpak override still synced and read mail, opened and saved
attachments, attached a file and inserted an image through the chooser,
sent mail, saved a message, and printed to PDF. Dragging from Files into a
message failed both with and without home access. The CLI's file arguments
and the welcome's automatic detection of a host install did depend on
that access. Review of `fd7395ab` found that without the grant a writable
sandbox home can make `mailctl export` report success without leaving a
copy in the host's home directory.

## Decision

Drop `--filesystem=home:ro` from the release and development Flatpaks.
The desktop uses the file chooser rather than a standing permission to
read the user's files. In the release Flatpak the welcome offers the
move steps without looking for a host database. The import command in
those steps grants read-only access to just the export directory. Import
never starts maild: the Flatpak portal would pass the grant on to a spawned
daemon. Start maild from the host terminal in a separate `flatpak run`
without the grant, even if a refused import stopped the old daemon.

For exports from the Flatpak to the host, grant write access to an
existing parent directory on persistent storage for that invocation
only. Refuse exports on memory-backed storage and in the sandbox's
temporary and runtime directories before writing mail or secrets. Give
both `import` and `export --check` a read-only grant hint when they
cannot open `MANIFEST`.

## Consequences

Scripts that assume the Flatpak can read arbitrary files in the home
directory must change. `mailctl rules import -` accepts input redirected
by the host shell. `mailctl send --attach` still names a file maild must
read; giving only mailctl access does not work. The desktop attachment
chooser is the alternative for files the daemon cannot read.

An already running instance keeps its old sandbox until it exits. This
change does not remove a user's own Flatpak overrides or fix drag and drop.

## Alternatives considered

- **Restart maild inside the import:** ordinary `flatpak-spawn` inherits
  the import's filesystem grant. `flatpak-spawn --sandbox` drops the
  grant but also drops the scoped Secret Service and notification
  permissions maild needs. Do not trade those for broader bus access.
- **Keep read-only home access:** it exposes more than the graphical app
  needs and is not needed for the documented move and rules import.

## References

- Shapes: [desktop design](../design/desktop.md#flatpak-command-line),
  [first run](../specs/ui.md#first-run-m6),
  [plan 0013](../plans/0013-m6-the-standalone-desktop-flatpak.md#later--ideas)
- Supersedes the home access decisions in
  [ADR-0013](0013-app-as-a-local-flatpak.md),
  [ADR-0045](0045-the-desktop-app-builds-as-a-flatpak-in-ci.md) and
  [ADR-0046](0046-the-desktop-flatpak-carries-its-own-maild.md).
