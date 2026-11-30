# Plan 0018: The Windows installer on each release

- **Status:** Proposed (2026-11-29), with
  [ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)
  (Proposed). No phase has started.

Each GitHub release `vX.Y.Z` gets the Windows installer
`frostmail-X.Y.Z-windows-x64-setup.exe`, beside the `.deb`. The installer
is built and attested once, at the candidate `vX.Y.Z-rc.N`, the
clean-install gate installs it from the candidate's pre-release before
`make bump`, and the release attaches the same bytes
([ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)).
It stays unsigned while Frostmail is `v0`
([ADR-0038](../adr/0038-windows-as-a-second-platform.md)). Before any
release carries it, the NSGo client's reader passes ADR-0038's checks on
WebView2. The M7 trial
([#320](https://github.com/frostyard/frostmail/issues/320), plan 0010's
old Phase 6) takes its installer from a release made by this plan. This
plan replaces the plan stub in issue
[#360](https://github.com/frostyard/frostmail/issues/360).

Agents never tag, release or run Promote (AGENTS.md, Releases): each
"Done when" below that needs a candidate or a release waits for Brian to
push the tag. The checks after it are an agent's.

## Phase 1 — The install check as 1 script (S)

- Move the step "Install and uninstall" of `ci.yml`'s job "Windows app
  (installer, native e2e)" into `scripts/windows-install-check.ps1`. It
  does what the step does today, and takes 2 more parameters:
  - `-Version` (required): after the install, it reads `DisplayVersion`
    under
    `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail`
    and fails when it is not this version;
  - `-BinaryVersion` and `-Commit` (optional, together): the installed
    `maild.exe -version` must print `maild <BinaryVersion> (<Commit>)`,
    and `mailctl.exe --version` must name both.
  It prints each value it read.
- `ci.yml` calls it with `-Version` set to the version of
  `cmd/frostmail-nsgo/nsgo.yaml`, which its unstamped build carries, and
  without `-BinaryVersion`.
- The pull request touches `.github/workflows/ci.yml` (`L2`, `risk:high`).
  The job's display name does not change, so the main branch rulesets do
  not change.
- **Done when:** on that pull request and on main after the merge, the
  job "Windows app (installer, native e2e)" passes, its log shows the
  `DisplayVersion` that the script read, and `ci.yml` holds no inline
  install check; and a run of the script with a wrong `-Version`, on the
  pull request's branch, fails on that check (recorded in the pull
  request).

## Phase 2 — The reader on WebView2 (M)

- A Windows test of the NSGo client's reader (`cmd/frostmail-nsgo`, a
  build tag of its own, in `windows-2025`): it shows each file of
  `internal/render/testdata/hostile` (53 on 2026-11-29), rendered by
  maild's renderer, in the reader page on WebView2, with the page's CSP,
  and records every request that leaves the page. It fails on any
  request, and fails when the number of files it showed is not the number
  of files in the folder. It prints that number and the request count.
- A link test on WebView2: a click on an `https:` link of a message goes
  through `internal/desktop/opener` to the system browser (a stub in the
  test); `javascript:`, `file:` and a link to a Windows type that never
  opens (`.lnk`) open nothing; no click makes a window.
- How the test sees WebView2's requests (WebView2's
  `WebResourceRequested` through NSGo, or a loopback proxy that the test
  starts) is the first step of this phase. A hook in NSGo, which
  frostyard does not own, goes through NSGo's maintainers.
- `ci.yml`'s Windows job runs both tests.
- **Done when:** on main, CI's Windows job runs both tests, its log
  shows 53 (or the folder's count at that time) files shown and 0
  requests, and the link test's cases pass; and the pull request records
  2 runs that fail on purpose: the reader test on a page without the CSP
  (a test-only option), and the link test with the opener's check off.

## Phase 3 — The candidate's installer (M)

- `scripts/windows-installer.sh`: with `FROSTMAIL_VERSION` set, stamp
  `maild.exe` and `mailctl.exe` with `-X main.version=X.Y.Z` and
  `-X main.commit=` the short commit, as
  `packaging/flatpak/stamp-version.sh` does for the Flatpak. Without it,
  keep `git describe`.
- `.github/workflows/windows-candidate.yml`, on `push` of tags
  `v*-rc.*`, as ADR-0064 says:
  - a check that the tag is `^v[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+$`;
  - the build job on `windows-2025` (`contents: read`, no `id-token`):
    `actions/setup-go` with `cache: false` and no `actions/cache`; the
    notifier's `cargo test` and `cargo build --release --locked` on
    `ci.yml`'s `RUST_TOOLCHAIN`; Phase 2's tests; the installer with
    `FROSTMAIL_VERSION=X.Y.Z`; Phase 1's script with `-Version X.Y.Z
    -BinaryVersion X.Y.Z -Commit` the short commit; and an upload of the
    `.exe`;
  - the publish job on `ubuntu-24.04` (`contents: write`,
    `id-token: write`, `attestations: write`): first a refusal when the
    tag's release already has an asset of the `.exe`'s name; then
    `actions/attest-build-provenance` on the `.exe`; then `gh release
    create "$TAG" --verify-tag --prerelease` with the `.exe` when the tag
    has no release, else `gh release upload "$TAG"` without `--clobber`.
- `internal/workflowcheck`: the new workflow follows frostyard/core
  ADR-0021 as the others do (pinned actions, `permissions: {}` at the
  top); new tests fail when its build job has a permission other than
  `contents: read`, when it uses `actions/cache` or `actions/setup-go`
  without `cache: false`, and when its `RUST_TOOLCHAIN` differs from
  `ci.yml`'s.
- `.github/risk-paths.json`: the `L1` publication glob becomes
  `.github/workflows/{release,flatpak,promote,windows-candidate}.yml`.
- The pull request touches `.github/workflows/**`,
  `.github/risk-paths.json` and `scripts/windows-installer.sh`: it is
  `risk:high`, and its body names each path and why the change is safe.
- **Done when:** after the merge, Brian's next candidate tag
  `vX.Y.Z-rc.N` gives a GitHub pre-release that lists
  `frostmail-X.Y.Z-windows-x64-setup.exe`, and:
  - on a download of it, `gh attestation verify
    frostmail-X.Y.Z-windows-x64-setup.exe --repo frostyard/frostmail
    --signer-workflow
    frostyard/frostmail/.github/workflows/windows-candidate.yml
    --source-ref refs/tags/vX.Y.Z-rc.N --source-digest "$(git rev-list -n1
    vX.Y.Z-rc.N)" --deny-self-hosted-runners` exits 0;
  - the run's log shows Phase 2's tests passed, and Phase 1's script
    read `DisplayVersion` `X.Y.Z` and `maild X.Y.Z (<commit>)`;
  - a re-run of the publish job fails on the existing asset, and the
    asset's SHA-256 is the same before and after it.

## Phase 4 — The release takes the gated candidate (M)

- `release.yml`:
  - the candidate job reads the release tag's annotation (`Version vX.Y.Z
    (candidate vX.Y.Z-rc.N)`, which `make bump` writes), and refuses a
    lightweight tag, an annotation without a candidate, and a candidate
    that is not a `vX.Y.Z-rc.N` tag of the release tag's commit; it puts
    `candidate` beside `commit` in its `outputs`, and no longer takes the
    first matching candidate;
  - a new job "The candidate's Windows installer" (`needs: candidate`,
    `ubuntu-24.04`, `contents: read`, `attestations: read`) downloads
    `frostmail-X.Y.Z-windows-x64-setup.exe` from that candidate's
    pre-release with `gh release download`, runs Phase 3's `gh
    attestation verify` command with the candidate tag and the release
    tag's commit, and uploads the `.exe` as an artifact;
  - the release job needs it too, downloads both artifacts, attests the
    `.deb` only, and passes `dist/*.deb` and the `.exe` to the same `gh
    release create`;
  - the header comment says what the release holds now.
- `scripts/release_candidate_test.go` (the dry run of the candidate job)
  gets cases: 2 candidates on 1 commit, with the annotation naming
  `rc.2`, give `rc.2`; a lightweight tag is refused; an annotation that
  names a candidate of another commit is refused. `internal/workflowcheck`
  holds that the release job needs the installer job, and that the
  installer job verifies with `--signer-workflow` `windows-candidate.yml`.
- `README.md`: the Windows row names the release page as the place to
  get the installer, says that it is unsigned, and names the SmartScreen
  step ("More info", "Run anyway"). `docs/design/desktop.md` (Windows) and
  `docs/design/testing.md` (Windows): the candidate's workflow, the
  release's installer, the install check's script and Phase 2's tests.
- `release.yml` is `L1` in `.github/risk-paths.json`: the pull request is
  `risk:high`, and Brian reads it before he approves or merges it.
- **Done when:** the pull request's tests pass in CI, and each new case
  of `scripts/release_candidate_test.go` fails when the annotation's
  candidate is ignored (the old first-match code; recorded in the pull
  request).

## Phase 5 — The first release with the installer (S)

No code. Brian pushes a new candidate whose commit holds Phases 3 and 4
(a candidate tagged before them gives a release without the installer,
or none).

- **Done when:**
  1. The gate passed before `make bump`: on a Windows 11 machine with no
     FrostMail install (the Windows VM restored to a state from before
     any install, or a new Windows user on it), the `.exe` of the
     candidate's pre-release, downloaded in a browser that is not signed
     in to GitHub, installs after SmartScreen's "More info" and "Run
     anyway", with no administrator rights; Settings > Apps shows
     FrostMail `X.Y.Z`; FrostMail's window opens; and `maild.exe
     -version` in the install folder prints `maild X.Y.Z (<commit>)`. The
     record names the candidate tag and the `.exe`'s SHA-256, and states
     what was seen.
  2. After Brian's `make bump CANDIDATE=` that candidate, the release
     page of `vX.Y.Z` lists `frostyard-maild_X.Y.Z_amd64.deb` and
     `frostmail-X.Y.Z-windows-x64-setup.exe`.
  3. The release's `.exe` has the SHA-256 that the gate's record names.
  4. Phase 3's `gh attestation verify` command passes on the release's
     `.exe`, with `--source-ref refs/tags/<the gated candidate>` and
     `--source-digest "$(git rev-list -n1 vX.Y.Z)"`.
  5. The release notes' "Full Changelog" compares the previous `vX.Y.Z`
     tag, not a candidate. If not, a fix sets `--notes-start-tag`, and
     this item waits for the next release.
- Issue #320's "Waits for" then points to the release.

## Later / ideas

- Signing the installer: the signing ADR that ADR-0064 requires before
  the first `v1` release or a public offer of Windows (certificate or
  signing service, where the secret lives, who renews it).
- Automatic updates on Windows (ADR-0038: later).
- An installer for Windows on Arm (NSGo's `windows_arm64` target).

## Open questions

- **How Phase 2's test sees WebView2's requests:** decided at the start
  of Phase 2 (see there); an ADR if it needs a change in NSGo.

ADR-0064 answers #360's 3 questions: unsigned while `v0`; the notifier
built in the candidate's build job; candidates publish a pre-release
installer.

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
