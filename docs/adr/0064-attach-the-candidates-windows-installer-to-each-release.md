# 0064 — Attach the candidate's Windows installer to each release

- **Status:** Proposed
- **Date:** 2026-11-29

## Context

Frostmail supports Windows 10 and 11 on x64
([ADR-0038](0038-windows-as-a-second-platform.md)). Its installer is NSGo's
per-user NSIS installer, whose program is the NSGo client
([ADR-0063](0063-make-the-nsgo-client-the-only-client.md),
[design/desktop.md](../design/desktop.md#windows)). The facts below were
read at `origin/main` on 2026-11-29.

- **Where the installer is built today.** `ci.yml`'s job "Windows app
  (installer, native e2e)" (`windows-2025`) builds the notifier
  (`app/notify`, Rust) with `cargo build --release --locked`, runs
  `scripts/windows-installer.sh` on it, uploads the installer as the
  artifact `frostmail-windows-installer` for 14 days, and then installs,
  opens and uninstalls it. `ci.yml` runs on pull requests, pushes to main,
  the merge queue, a nightly schedule and by hand, never on a tag. It sets
  no `FROSTMAIL_VERSION`, so its installer carries `nsgo.yaml`'s version
  (`0.9.0` today), not the release's.
  - **Changed 2026-12-01:** Brian stopped the trial installer builds
    until plan 0018 is built. The job builds no installer and uploads no
    artifact; it is now "Windows app (native window)" and opens the
    client's window alone ([testing.md](../design/testing.md#windows),
    plan 0018's status). The facts above stay as they were read.
- **The version.** `scripts/windows-installer.sh` takes
  `FROSTMAIL_VERSION` (`MAJOR.MINOR.PATCH`) as the installer's version and
  the client's. It stamps `maild.exe` and `mailctl.exe` with `git describe
  --tags --always --dirty` instead, which names a tag of the checkout
  (`vX.Y.Z-rc.N` on a candidate's commit with no other tag). The Flatpak
  stamps its maild and mailctl with `X.Y.Z`
  (`packaging/flatpak/stamp-version.sh`), so the app, maild and mailctl of
  a release record their problems under 1 version. `maild -version`
  prints `maild <version> (<commit>)`. NSGo's script names the file
  `frostmail-<version>-windows-x64-setup.exe` and writes the version as
  `DisplayVersion` under
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail`,
  which Windows' Settings > Apps shows.
- **What a release holds.** `release.yml` runs on `vX.Y.Z` tags only
  (`!v*-*`). Its candidate job takes the first `vX.Y.Z-rc.N` tag that it
  finds on the release tag's commit, and refuses a release tag with none.
  It builds `frostyard-maild_X.Y.Z_amd64.deb` from that commit, attests
  it, and makes the GitHub release with `gh release create
  --generate-notes`. The release `v0.11.0` lists only the `.deb`.
- **Which candidate passed.** `make bump CANDIDATE=vX.Y.Z-rc.N` makes an
  annotated tag whose message is `Version vX.Y.Z (candidate
  vX.Y.Z-rc.N)`: the tag names the candidate that Brian gated.
  `release.yml` does not read it today.
- **Candidates.** `flatpak.yml` publishes and attests a Flatpak image only
  on a `vX.Y.Z-rc.N` tag, stamped `X.Y.Z`. The clean-install gate tests
  that image, and Promote copies the same digest to `vX.Y.Z`: the release
  serves the bytes that were gated, and builds nothing
  ([ADR-0048](0048-tag-each-release-on-its-tested-candidates-commit.md)).
  `release.yml` ignores candidate tags.
- **The reader on WebView2.** ADR-0038 requires that the zero-network
  hostile-mail suite and the link checks pass on WebView2 before a
  release. The NSGo client's reader pages are WebView2 pages with no
  script (ADR-0063). CI's Windows job checks that the installed client
  opens a window; no test shows a reader page on WebView2. The hostile
  files are `internal/render/testdata/hostile` (53 on 2026-11-29).
- **Signing.** ADR-0038 (Accepted) says releases are unsigned at first,
  SmartScreen warns once per release, and signing comes later. Its
  consequences say that an unsigned installer is acceptable for one
  friend, not for a public release. No release of Frostmail has a signed
  installer. Frostmail is pre-release: its versions are `v0.x`
  (`.svu.yml`, `v0: true`).
- **Who needs it.** The M7 trial
  ([#320](https://github.com/frostyard/frostmail/issues/320)) puts the
  Windows build on a friend's machine for a week. A CI artifact expires
  after 14 days, needs a GitHub sign-in to download, and carries the wrong
  version. Issue [#360](https://github.com/frostyard/frostmail/issues/360)
  asks for the installer on each release and leaves 3 questions open:
  signing now or later; whether the release job builds the notifier or
  takes it from CI; and whether a candidate publishes a pre-release
  installer for the gate.

## Decision

Each release `vX.Y.Z` carries the Windows installer
`frostmail-X.Y.Z-windows-x64-setup.exe`, unsigned and attested. The
installer is built once, at the candidate, the gate installs it, and the
release attaches those same bytes, as Promote does for the Flatpak.

- **A candidate publishes a pre-release installer.** A new workflow,
  `.github/workflows/windows-candidate.yml`, runs on `vX.Y.Z-rc.N` tags
  only. It refuses any other tag name.
  - Its build job (`windows-2025`, `contents: read`, no `id-token`) checks
    out the tag, builds and tests the notifier with `cargo --locked` on the
    Rust toolchain that `ci.yml` pins, and builds the installer with
    `FROSTMAIL_VERSION=X.Y.Z` (the tag without `v` and `-rc.N`). It runs
    the reader's checks on WebView2 (below) and the same install, open and
    uninstall check as `ci.yml`, and also checks that the install's
    `DisplayVersion` is `X.Y.Z` and that the installed `maild.exe` and
    `mailctl.exe` report `X.Y.Z` and the tag's commit. It uses no cache:
    no `actions/cache`, and `cache: false` on `actions/setup-go`.
  - With `FROSTMAIL_VERSION` set, `scripts/windows-installer.sh` stamps
    `maild.exe` and `mailctl.exe` with `X.Y.Z` and the commit, as the
    Flatpak does, so a release's `maild -version` prints `maild X.Y.Z
    (<commit>)`. Without it, the stamp stays `git describe`.
  - Its publish job (`ubuntu-24.04`, `contents: write`, `id-token: write`,
    `attestations: write`) runs no third-party code. It refuses when the
    candidate's pre-release already has an asset of that name, so a
    second run cannot replace the bytes that a gate may have installed.
    Then it attests the `.exe` with `actions/attest-build-provenance`, and
    puts it on the GitHub pre-release of the candidate tag: it creates
    that pre-release when none exists, else it uploads to it.
- **The reader's checks run on WebView2.** ADR-0038's requirement holds
  for the NSGo client: a Windows test shows every file of
  `internal/render/testdata/hostile` in the client's reader page on
  WebView2 and fails on any request that leaves the page, and a link test
  checks that links go through `internal/desktop/opener` and open no
  window. CI's Windows job and the candidate's build job run them. No
  release carries the installer before they pass.
- **The gate installs the candidate's installer, before `make bump`.**
  The clean-install check on Windows takes the `.exe` from the candidate's
  pre-release page, not a CI artifact, and its record names the
  candidate tag and the `.exe`'s SHA-256. Brian runs `make bump` on that
  candidate only after the gate passed, and gives it that SHA-256
  (`WINDOWS_SHA256`), which `make bump` writes into the release tag's
  annotation, on a line `windows-installer-sha256: <hex>` after the
  candidate's line.
- **The release takes the candidate that `make bump` named.**
  `release.yml`'s candidate job reads the candidate from the release
  tag's annotation, and refuses a release tag with no such annotation, or
  whose candidate is not a `vX.Y.Z-rc.N` tag of the same commit. It no
  longer takes the first candidate it finds.
- **The release attaches the candidate's installer.** A new job of
  `release.yml` downloads the `.exe` from that candidate's pre-release and
  checks 2 things before the release is made. The `.exe`'s SHA-256 must
  be the one in the release tag's annotation: an annotation without it,
  or a different digest, fails the job, even when the attestation is
  valid, since an attestation proves where the bytes were built, not
  that the gate installed them. And `gh attestation verify` must pass
  with `--signer-workflow` set to `windows-candidate.yml`, `--source-ref`
  set to the candidate tag and `--source-digest` set to the release tag's
  commit. The release job attaches the
  `.exe` and the `.deb` in the same `gh release create`. It does not build
  or attest the `.exe` again: the candidate's attestation is the `.exe`'s.
- **The notifier is built in the candidate's build job, from the tag's
  commit.** It is not taken from a CI run.
- **The installer stays unsigned while Frostmail is pre-release (`v0`),**
  as ADR-0038 says. Its users in that time are the owner and the friend
  of the trial (#320); the README's Windows section says that the
  installer is unsigned and names the SmartScreen step ("More info", "Run
  anyway"). A signing ADR (a certificate or a signing service, where its
  secret lives, who renews it) must be accepted before the first `v1`
  release, or before Frostmail offers Windows to the public, whichever
  comes first. That ADR supersedes this bullet.
- **`windows-candidate.yml` joins `.github/risk-paths.json` at `L1`**
  ("publication"), in the pull request that adds it, beside
  `release.yml`, `flatpak.yml` and `promote.yml`.

## Consequences

- A release's `.deb`, Flatpak and Windows installer come from one commit,
  and the Windows bytes a user downloads are the bytes the gate installed.
- The friend of #320 downloads a versioned installer from the release
  page, with no GitHub sign-in, and Settings > Apps shows its version.
- Each candidate adds a GitHub pre-release. GitHub's generated notes
  skipped the pre-release once: `v0.9.0`'s notes compare
  `v0.8.0...v0.9.0`, though the pre-release `v0.9.0-rc.1` existed. That is
  1 observation, not a promise: the plan checks it on the first release,
  and `--notes-start-tag` sets the base if it fails.
- Every candidate costs a Windows runner build of about the length of
  CI's Windows job, and the install check runs in 2 workflows. The plan
  moves that check into 1 script that both run.
- `release.yml` gains a dependency on another workflow's output: a
  release fails when its candidate has no attested installer. A candidate
  tagged before `windows-candidate.yml` and the new `release.yml` are both
  on main has none, or gets the old `release.yml`: the first release with
  an installer needs a new candidate whose commit holds both.
- A release tag made by hand, without `make bump`'s annotation, is
  refused. `make bump` stays the only way to tag a release (ADR-0048),
  and it needs the gate's SHA-256 of the installer, so every release,
  a fix for the server only too, waits for a Windows gate.
- The NSGo client's reader gets a WebView2 test that it does not have
  today. Building it is work of its own, and may need a hook in NSGo,
  which frostyard does not own.
- Unsigned installers keep SmartScreen's warning on every `v0` release.

## Alternatives considered

- **Build the installer in `release.yml` from the tag's commit, as the
  `.deb` is:** simpler, and no pre-release. But the gate would test a CI
  artifact of another workflow, with the wrong version, and the released
  bytes would be a second build. Nothing shows that cargo, NSGo and NSIS
  build the same bytes twice.
- **Build at the candidate and build again at the release:** the gate
  tests a versioned installer, but the release still ships bytes nobody
  installed, for 2 Windows builds per version.
- **Take the notifier, or the whole installer, from the candidate
  commit's CI run:** `ci.yml` never runs on a tag, its artifacts expire
  after 14 days, and a download across workflows needs `actions: read`
  and a lookup of the right run. The attestation would then name a
  workflow that did not build all of what it attests.
- **Keep taking the first candidate of the commit:** 2 candidates on 1
  commit each build an installer, and the release could attach the one
  that the gate did not install.
- **Sign now:** ADR-0038 already decided unsigned at first. Signing needs
  a certificate or a signing service, a secret and someone to renew it,
  which is a decision of its own and does not block the trial.
- **Drop ADR-0038's WebView2 checks for the NSGo client:** the reader is
  the boundary between untrusted mail and the user's machine, and
  WebView2 is not the engine that the Linux tests prove.

## References

- Shapes: [plan 0018](../plans/0018-the-windows-installer-on-each-release.md),
  [design/desktop.md](../design/desktop.md#windows),
  [design/testing.md](../design/testing.md#windows)
- Builds on: [ADR-0038](0038-windows-as-a-second-platform.md),
  [ADR-0048](0048-tag-each-release-on-its-tested-candidates-commit.md),
  [ADR-0063](0063-make-the-nsgo-client-the-only-client.md),
  [ADR-0045](0045-the-desktop-app-builds-as-a-flatpak-in-ci.md)
- Issues: [#360](https://github.com/frostyard/frostmail/issues/360),
  [#320](https://github.com/frostyard/frostmail/issues/320)
