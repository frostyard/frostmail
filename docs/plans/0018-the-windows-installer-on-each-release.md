# Plan 0018: The Windows installer on each release

- **Status:** Proposed (2026-11-29), with
  [ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)
  (Proposed). No phase has started.

Each GitHub release `vX.Y.Z` gets the Windows installer
`frostmail-X.Y.Z-windows-x64-setup.exe`, beside the `.deb`. The installer
is built and attested once, at the candidate `vX.Y.Z-rc.N`, the
clean-install gate installs it from the candidate's pre-release, and the
release attaches the same bytes
([ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)).
It stays unsigned
([ADR-0038](../adr/0038-windows-as-a-second-platform.md)). The M7 trial
([#320](https://github.com/frostyard/frostmail/issues/320), plan 0010's
old Phase 6) takes its installer from a release made by this plan. This
plan replaces the plan stub in issue
[#360](https://github.com/frostyard/frostmail/issues/360).

Agents never tag, release or run Promote (AGENTS.md, Releases): each
"Done when" below that needs a candidate or a release waits for Brian to
push the tag. The checks after it are an agent's.

## Phase 1 — The install check as 1 script (S)

- Move the step "Install and uninstall" of `ci.yml`'s job "Windows app
  (installer, native e2e)" into `scripts/windows-install-check.ps1`, which
  takes the installer's path and the version the install must show. The
  script does what the step does today, and also reads `DisplayVersion`
  under
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail`
  after the install, and fails when it is not that version.
- `ci.yml` calls the script with the version of
  `cmd/frostmail-nsgo/nsgo.yaml`, which is what its unstamped build
  carries.
- The pull request touches `.github/workflows/ci.yml` (`L2`, `risk:high`).
  The job's display name does not change, so the main branch rulesets do
  not change.
- **Done when:** on that pull request and on main after the merge, the
  job "Windows app (installer, native e2e)" passes, its log shows the
  script's line with the `DisplayVersion` it read, and `ci.yml` holds no
  inline install check.

## Phase 2 — The candidate's installer (M)

- `scripts/windows-installer.sh`: with `FROSTMAIL_VERSION` set, stamp
  `maild.exe` and `mailctl.exe` with `-X main.version=X.Y.Z` and
  `-X main.commit=` the commit, as `packaging/flatpak/stamp-version.sh`
  does for the Flatpak. Without it, keep `git describe`.
- `.github/workflows/windows-candidate.yml`, on `push` of tags
  `v*-rc.*`, as ADR-0064 says:
  - a check that the tag is `^v[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+$`;
  - the build job on `windows-2025` (`contents: read`): the notifier's
    `cargo test` and `cargo build --release --locked` on `ci.yml`'s
    `RUST_TOOLCHAIN`, the installer with `FROSTMAIL_VERSION=X.Y.Z`,
    Phase 1's script with `X.Y.Z`, and an upload of the `.exe`; no
    `actions/cache`;
  - the publish job on `ubuntu-24.04` (`contents: write`,
    `id-token: write`, `attestations: write`):
    `actions/attest-build-provenance` on the `.exe`, then `gh release
    create "$TAG" --verify-tag --prerelease` with the `.exe` when the tag
    has no release, else `gh release upload "$TAG"` without `--clobber`,
    which fails on an asset of the same name.
- `internal/workflowcheck` holds the new workflow to frostyard/core
  ADR-0021 as it holds the others (pinned actions, least permissions),
  and a new test fails when its `RUST_TOOLCHAIN` differs from `ci.yml`'s.
- `.github/risk-paths.json`: the `L1` publication glob becomes
  `.github/workflows/{release,flatpak,promote,windows-candidate}.yml`.
- The pull request touches `.github/workflows/**`,
  `.github/risk-paths.json` and `scripts/windows-installer.sh`: it is
  `risk:high`, and its body names each path and why the change is safe.
- **Done when:** after the merge, Brian's next candidate tag
  `vX.Y.Z-rc.N` gives a GitHub pre-release that lists
  `frostmail-X.Y.Z-windows-x64-setup.exe`, and on a download of it:
  - `gh attestation verify frostmail-X.Y.Z-windows-x64-setup.exe --repo
    frostyard/frostmail --signer-workflow
    frostyard/frostmail/.github/workflows/windows-candidate.yml
    --source-ref refs/tags/vX.Y.Z-rc.N --source-digest "$(git rev-list -n1
    vX.Y.Z-rc.N)" --deny-self-hosted-runners` exits 0;
  - the run's log shows Phase 1's script with `DisplayVersion` `X.Y.Z`;
  - a re-run of the publish job fails, and the asset's SHA-256 is the
    same before and after it.

## Phase 3 — The release attaches it (M)

- `release.yml`:
  - the candidate job adds `candidate` (the tag it found) to its
    `outputs`;
  - a new job "The candidate's Windows installer" (`needs: candidate`,
    `ubuntu-24.04`, `contents: read`, `attestations: read`) downloads
    `frostmail-X.Y.Z-windows-x64-setup.exe` from that candidate's
    pre-release with `gh release download`, runs Phase 2's `gh attestation
    verify` command with the candidate's tag and the release tag's commit,
    and uploads the `.exe` as an artifact;
  - the release job needs it too, downloads both artifacts, attests the
    `.deb` only, and passes `dist/*.deb` and the `.exe` to the same `gh
    release create`;
  - the header comment says what the release holds now.
- `internal/workflowcheck` holds that the release job needs the
  installer job and that the installer job verifies with
  `--signer-workflow` `windows-candidate.yml`.
- `release.yml` is `L1` in `.github/risk-paths.json`: the pull request is
  `risk:high`, and Brian reads it before he approves or merges it.
- **Done when:** after Brian's `make bump CANDIDATE=vX.Y.Z-rc.N` on a
  candidate of Phase 2:
  - the release page of `vX.Y.Z` lists `frostyard-maild_X.Y.Z_amd64.deb`
    and `frostmail-X.Y.Z-windows-x64-setup.exe`;
  - the `.exe` of the release and the `.exe` of the candidate's
    pre-release have the same SHA-256 (`gh release download` of both,
    `sha256sum`);
  - Phase 2's `gh attestation verify` command passes on the release's
    `.exe`, with `--source-digest "$(git rev-list -n1 vX.Y.Z)"`;
  - the release notes' "Full Changelog" compares the previous `vX.Y.Z`
    tag, not a candidate.

## Phase 4 — The clean install and the docs (S)

- `README.md`: the Windows row names the release page as the place to
  get the installer, and the SmartScreen step ("More info", "Run
  anyway").
- `docs/design/desktop.md` (Windows) and `docs/design/testing.md`
  (Windows): the candidate's workflow, the release's installer and the
  install check's script.
- Issue #320's "Waits for" points to the release.
- **Done when:** on a Windows 11 machine with no FrostMail install (the
  Windows VM restored to a state from before any install, or a new
  Windows user on it), the release's `.exe`, downloaded from the release
  page in a browser that is not signed in to GitHub:
  - installs after SmartScreen's "More info" and "Run anyway", and needs
    no administrator rights;
  - shows in Settings > Apps as FrostMail with version `X.Y.Z`;
  - opens FrostMail's window, and `maild.exe -version` in the install
    folder prints `X.Y.Z`.
  The record states what was seen: the release, the machine and the
  texts.

## Later / ideas

- Signing the installer: a new ADR (certificate or signing service,
  where the secret lives, who renews it), which supersedes ADR-0064's
  unsigned bullet and ADR-0038's.
- Automatic updates on Windows (ADR-0038: later).
- An installer for Windows on Arm (NSGo's `windows_arm64` target).

## Open questions

- None. ADR-0064 answers #360's 3 questions: unsigned at first; the
  notifier built in the candidate's build job; candidates publish a
  pre-release installer.

## References

- Implements: [ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md),
  [design/desktop.md](../design/desktop.md#windows),
  [design/testing.md](../design/testing.md#windows)
- Builds on: [ADR-0038](../adr/0038-windows-as-a-second-platform.md),
  [ADR-0048](../adr/0048-tag-each-release-on-its-tested-candidates-commit.md),
  [plan 0013](0013-m6-the-standalone-desktop-flatpak.md) (Phases 8 to 10,
  release by promotion),
  [plan 0017](0017-nsgo-as-the-only-client.md) (Phase 3, the NSGo
  installer)
- For: [plan 0010](0010-m7-microsoft-and-windows.md),
  [#320](https://github.com/frostyard/frostmail/issues/320)
- Replaces the stub in: [#360](https://github.com/frostyard/frostmail/issues/360)
