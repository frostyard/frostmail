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
  (`app/notify`, Rust) with `cargo build --release --locked`, then runs
  `scripts/windows-installer.sh` on it, then installs, opens and uninstalls
  the installer, and uploads it as the artifact
  `frostmail-windows-installer` for 14 days. `ci.yml` runs on pull
  requests, pushes to main, the merge queue, a nightly schedule and by
  hand, never on a tag. It sets no `FROSTMAIL_VERSION`, so its installer
  carries `nsgo.yaml`'s version (`0.9.0` today), not the release's.
- **The version.** `scripts/windows-installer.sh` takes
  `FROSTMAIL_VERSION` (`MAJOR.MINOR.PATCH`) as the installer's version and
  the client's. It stamps `maild.exe` and `mailctl.exe` with `git describe
  --tags` instead, which on a candidate's checkout gives `vX.Y.Z-rc.N`.
  The Flatpak stamps its maild and mailctl with `X.Y.Z`
  (`packaging/flatpak/stamp-version.sh`), so the app, maild and mailctl of
  a release record their problems under 1 version. NSGo's script names the file
  `frostmail-<version>-windows-x64-setup.exe` and writes the version as
  `DisplayVersion` under
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail`,
  which Windows' Settings > Apps shows.
- **What a release holds.** `release.yml` runs on `vX.Y.Z` tags only
  (`!v*-*`). It refuses a tag that is not the commit of a `vX.Y.Z-rc.N`
  tag, builds `frostyard-maild_X.Y.Z_amd64.deb` from that commit, attests
  it, and makes the GitHub release with `gh release create
  --generate-notes`. The release `v0.11.0` lists only the `.deb`.
- **Candidates.** `flatpak.yml` publishes and attests a Flatpak image only
  on a `vX.Y.Z-rc.N` tag, stamped `X.Y.Z`. The clean-install gate tests
  that image, and Promote copies the same digest to `vX.Y.Z`: the release
  serves the bytes that were gated, and builds nothing
  ([ADR-0048](0048-tag-each-release-on-its-tested-candidates-commit.md)).
  `release.yml` ignores candidate tags.
- **Signing.** ADR-0038 (Accepted) says releases are unsigned at first,
  SmartScreen warns once per release, and signing comes later. No release
  of Frostmail has a signed installer.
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
installer is built once, at the candidate, and the release attaches those
same bytes, as Promote does for the Flatpak.

- **A candidate publishes a pre-release installer.** A new workflow,
  `.github/workflows/windows-candidate.yml`, runs on `vX.Y.Z-rc.N` tags
  only. It refuses any other tag name.
  - Its build job (`windows-2025`, `contents: read`, no `id-token`) checks
    out the tag, builds and tests the notifier with `cargo --locked` on the
    Rust toolchain that `ci.yml` pins, and builds the installer with
    `FROSTMAIL_VERSION=X.Y.Z` (the tag without `v` and `-rc.N`). It runs
    the same install, open and uninstall check as `ci.yml`, and also
    checks that the install's `DisplayVersion` is `X.Y.Z`. It restores no
    cache.
  - With `FROSTMAIL_VERSION` set, `scripts/windows-installer.sh` stamps
    `maild.exe` and `mailctl.exe` with `X.Y.Z` too, as the Flatpak does,
    so `maild -version` in a release's install prints `X.Y.Z`, not
    `vX.Y.Z-rc.N`. Without it, the stamp stays `git describe`.
  - Its publish job (`ubuntu-24.04`, `contents: write`, `id-token: write`,
    `attestations: write`) runs no third-party code. It attests the `.exe`
    with `actions/attest-build-provenance`, and puts it on the GitHub
    pre-release of the candidate tag: it creates that pre-release when
    none exists, else it uploads to it. It refuses when the pre-release
    already has an asset of that name, so a second run cannot replace
    gated bytes.
- **The gate installs the candidate's installer.** The clean-install
  check on Windows takes the `.exe` from the candidate's pre-release page,
  not a CI artifact.
- **The release attaches the candidate's installer.** `release.yml` gets
  a job that downloads the `.exe` from the pre-release of the candidate
  that its candidate job found. That job runs `gh attestation verify` with
  `--signer-workflow` set to `windows-candidate.yml`, `--source-ref` set to
  the candidate tag and `--source-digest` set to the release tag's commit,
  and fails when the check fails. The release job attaches the `.exe` and
  the `.deb` in the same `gh release create`. It does not build or attest
  the `.exe` again: the candidate's attestation is the `.exe`'s.
- **The notifier is built in the candidate's build job, from the tag's
  commit.** It is not taken from a CI run.
- **The installer stays unsigned, as ADR-0038 says.** The README's Windows
  section names the SmartScreen step ("More info", "Run anyway"). Signing
  (a certificate or a signing service, where its secret lives, who renews
  it) needs its own ADR, which supersedes this bullet.
- **`windows-candidate.yml` joins `.github/risk-paths.json` at `L1`**
  ("publication"), in the pull request that adds it, beside
  `release.yml`, `flatpak.yml` and `promote.yml`.

## Consequences

- A release's `.deb`, Flatpak and Windows installer come from one commit,
  and the Windows bytes a user downloads are the bytes the gate installed.
- The friend of #320 downloads a versioned installer from the release
  page, with no GitHub sign-in, and Settings > Apps shows its version.
- Each candidate adds a GitHub pre-release. The release's generated notes
  skip pre-releases: `v0.9.0`'s notes compare `v0.8.0...v0.9.0`, though the
  pre-release `v0.9.0-rc.1` existed.
- Every candidate costs a Windows runner build of about the length of
  CI's Windows job, and the install check runs in 2 workflows. The plan
  moves that check into 1 script that both run.
- `release.yml` gains a dependency on another workflow's output: a
  release fails when its candidate has no attested installer. A candidate
  tagged before `windows-candidate.yml` exists has none, so the first
  release with an installer needs a new candidate.
- 2 candidate tags on one commit each build an installer. The release
  takes the installer of the candidate that its candidate job names; the
  gate must test that one.
- Unsigned installers keep SmartScreen's warning on every release. That
  is acceptable for the trial, not for a public release (ADR-0038).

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
- **Sign now:** ADR-0038 already decided unsigned at first. Signing needs
  a certificate or a signing service, a secret and someone to renew it,
  which is a decision of its own and does not block the trial.

## References

- Shapes: [plan 0018](../plans/0018-the-windows-installer-on-each-release.md),
  [design/desktop.md](../design/desktop.md#windows),
  [design/testing.md](../design/testing.md)
- Builds on: [ADR-0038](0038-windows-as-a-second-platform.md),
  [ADR-0048](0048-tag-each-release-on-its-tested-candidates-commit.md),
  [ADR-0063](0063-make-the-nsgo-client-the-only-client.md),
  [ADR-0045](0045-the-desktop-app-builds-as-a-flatpak-in-ci.md)
- Issues: [#360](https://github.com/frostyard/frostmail/issues/360),
  [#320](https://github.com/frostyard/frostmail/issues/320)
