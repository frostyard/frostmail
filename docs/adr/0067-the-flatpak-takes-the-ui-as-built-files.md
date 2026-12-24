# 0067 — The Flatpak takes the Wails client's UI as built files

- **Status:** Accepted (Brian, 2026-12-03)
- **Date:** 2026-12-02

## Context

[ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md) makes the Wails
client the Linux desktop's app, and
[plan 0020](../plans/0020-the-wails-client.md)'s Phase 4 puts it in the
Flatpak, which holds the NSGo client today. Brian asked for Phase 4 on
2026-12-02. The plan asks for an ADR that says how the UI's npm packages
reach an offline build.

The Flatpak builds inside the GNOME 51 SDK with no network
([ADR-0045](0045-the-desktop-app-builds-as-a-flatpak-in-ci.md)): every
input is a source of the manifest, pinned by a checksum. The Go modules
come as `packaging/flatpak/go-sources.json`, which `tools/flatpakgo`
writes from `go.mod` and `go.sum`.

The Wails client has 2 halves, and they need different things:

- **The Go program** (`cmd/frostmail-wails`) needs cgo, with GTK 4 and
  WebKitGTK 6.0 and their headers. The SDK has them, and its Go modules
  fit the same offline proxy as the others: 5 modules more than maild and
  the NSGo client need.
- **The UI** (`cmd/frostmail-wails/frontend`) is built by Vite from the
  packages of `pnpm-lock.yaml`: 222 resolutions on this date, each with
  its integrity hash. 2 of them, `@frostyard/lodge-client` and
  `@frostyard/lodge-ui`, are tarballs of a commit of `frostyard/lodge`,
  not registry packages. The SDK has no Node and no pnpm. No tool in this
  repository writes npm packages as flatpak-builder sources.

The Go program embeds the built UI (`frontend/dist`), which git does not
hold. A program compiled before the UI was built embeds an empty
directory and shows an empty window.

The `.deb` already takes a UI built with the network: `release.yml` runs
`make web-build`, which installs npm packages and runs Vite, before `make
deb`. Its build job has no write token for that reason.

Frostyard's own remote serves the Flatpak
([flatpak-index](https://github.com/frostyard/flatpak-index)); it accepts
a digest that `flatpak.yml` attested on a `v*` tag. It is not on Flathub.

## Decision

**The UI is built before the Flatpak's build, by the same workflow run,
and the Flatpak's build takes the built files.**

1. `flatpak.yml` has a job, `ui`, that runs `make wails-ui`: `pnpm install
   --frozen-lockfile`, with pnpm pinned by its hash in `package.json`,
   then Vite. It uploads `frontend/dist`, kept for the 30 days in which a
   failed job of the run can be run again. The job has the workflow's
   read-only token and no other secret.
2. The `flatpak` job needs `ui`, and puts those files at
   `cmd/frostmail-wails/frontend/dist` before the build. The manifest's
   directory source carries them into the build with the checkout. The
   Flatpak's build itself still has no network, no Node and no npm
   package.
3. The manifest builds the Go program with cgo in the SDK
   (`scripts/build-wails-native.sh`), from the offline module proxy, which
   `make flatpak-sources` now also fills from `cmd/frostmail-wails/go.mod`.
4. A build without the UI fails, in 2 places: the build script refuses a
   checkout whose `frontend/dist` has no page, and the installed
   program's `-version`, which the manifest's tests run, fails when the
   program embeds no page, or a page that names a script or a stylesheet
   the build does not hold: a stale or a partly copied build.
5. The launcher starts the Wails client. **The Flatpak holds the NSGo
   client for 1 release after the switch,** as it held the MyGo client
   ([plan 0017](../plans/0017-nsgo-as-the-only-client.md), Phase 2):
   `FROSTMAIL_UI=nsgo` starts it. The release after that one removes it
   from the Flatpak.

The release steps do not change (plan 0013): a candidate, the
clean-install gate, `make bump`, Promote. Nothing new is published. The
UI is inside the image: the candidate's run builds it, the gate installs
that image's digest, and Promote copies that digest. So the release finds
the candidate as before (`make bump`'s tag names it), and ships the bytes
the gate installed as before.

## Consequences

- The manifest no longer builds the app from a bare checkout. A local
  build runs `make wails-ui` first; without it flatpak-builder stops at
  the build script's message.
- The UI's build runs npm packages' code on a runner with the network,
  outside flatpak-builder's sandbox, as the `.deb`'s web build and CI's UI
  checks do. The lockfile's hashes say which packages; nothing proves
  that 2 runs give the same files. The image's attestation names the
  workflow run that built it, and that run built the UI.
- A build service that allows no step before the manifest, as Flathub's
  does, cannot build this manifest. The alternative below is what such a
  service needs.
- A UI dependency bump changes `pnpm-lock.yaml` alone: there is no second
  generated file to regenerate, as `go-sources.json` is for Go.
- The Flatpak holds 2 clients for 1 release. In the local build of
  2026-12-02 the Wails client's program is 13.7 MiB and the NSGo
  client's 27.5 MiB, of 75 MiB of installed files.
- The first release with this client changes what every installed copy
  starts. `FROSTMAIL_UI=nsgo`, set with `flatpak override --user
  --env=FROSTMAIL_UI=nsgo org.frostyard.Frostmail`, is the way back for
  that release.
- `packaging/flatpak/install.sh`, the development bundle with a host
  maild, still wraps the NSGo client. This ADR does not change it.

## Alternatives considered

- **npm packages as sources of the manifest, and the UI built inside the
  Flatpak's build:** it needs a generator that reads `pnpm-lock.yaml`,
  with its 2 tarballs of a git commit, a Node and a pnpm pinned as
  sources, an install from files alone, and a check that the generated
  file is fresh on every bump. It is what Flathub would need. Rejected
  for now: the work buys an offline UI build that no place Frostmail
  ships to asks for, and the `.deb` would still build its UI with the
  network.
- **The built UI in git:** every UI change would carry a rebuilt bundle in
  its diff, and a check would have to prove the bundle is the sources'.
  Rejected.
- **Node installed in the `flatpak` job's container:** the same trust as
  the `ui` job, with a download added to a privileged container.
  Rejected.
- **Remove the NSGo client from the Flatpak at once:** the first release
  on a new shell would have no way back but the previous release.
  Rejected, as plan 0017 rejected it for the MyGo client.

## References

- Current frontend sources: [ADR-0073](0073-own-the-web-ui-primitives.md)
- Shapes: [design/desktop.md](../design/desktop.md#the-flatpak-in-ci),
  [plan 0020](../plans/0020-the-wails-client.md) (Phase 4)
- Builds on: [ADR-0045](0045-the-desktop-app-builds-as-a-flatpak-in-ci.md),
  [ADR-0046](0046-the-desktop-flatpak-carries-its-own-maild.md),
  [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
  [ADR-0063](0063-make-the-nsgo-client-the-only-client.md)
