# Plan 0018: The Windows installer on each release

- **Status:** Proposed (2026-11-29), with
  [ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)
  (Proposed). No phase has started.

  **2026-12-01:** Brian decided to drop the trial installer CI. `ci.yml`'s
  job "Windows app (installer, native e2e)" no longer builds, uploads or
  checks an installer; it is now "Windows app (native window)", which
  builds the client and maild on the runner and opens the client's window.
  `scripts/windows-installer.sh`, `packaging/windows/` and
  `tools/nsgoinstaller` stay as this plan's reference, and the phases below
  build their own workflows. The removal and its guard are recorded in
  `.memory/corrections/2026-12-01-windows-installer-ci-retired.json`.

  **The reference cannot run with NSGo v0.4.0 (checked 2026-12-01).**
  NSGo's build writes its own installer and no `.nsi` script now, so
  `scripts/windows-installer.sh` stops at `nsgo build wrote no …
  /FrostMail.nsi`, and `tools/nsgoinstaller`, which patches that script,
  has nothing to patch. Replacing that generator dependency is the first
  prerequisite for resuming: this plan's phases need a build step that
  writes the installer's script again, or NSGo's own installer made to
  take Frostmail's steps. `scripts/windows-installer.sh` keeps its refusal
  and `internal/workflowcheck` holds it, so a run cannot pass for an
  installer build.

  **2026-12-03:** [plan 0022](0022-the-wails-client-on-windows.md) and
  [ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md)
  (both Accepted, Brian, 2026-12-03) make the Wails client the Windows
  app. This plan's program is that client, its Phase 2 is plan
  0022's Phase 2, and the generator it waits for is plan 0022's Phase 4,
  Frostmail's own NSIS script. This plan and ADR-0064 are revised to
  say so before they are accepted; the text below still names the NSGo
  client.

  **2026-12-03, the generator:** plan 0022's Phase 4 built that script,
  `packaging/windows/frostmail.nsi`, which `scripts/windows-installer.sh`
  compiles on the Wails client, maild, mailctl, the notifier and the
  icon. `tools/nsgoinstaller` is gone, and `make windows-installer`
  builds an installer by hand again; no CI job builds one. The refusal
  named above is gone with NSGo's build: the script now stops on a
  build with no UI, a package without one of its 5 files, or no
  installer written (`internal/workflowcheck` holds these).
  `scripts/windows-installer-check.ps1` runs a check build's steps on a
  Windows desktop. Phase 1's `scripts/windows-install-check.ps1`, of a
  candidate's installer on a runner, is not built; what it takes from
  that script is for this plan's revision.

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

Who may tag and release is [AGENTS.md's release rule](../../AGENTS.md):
Brian tags and releases, and besides him only the chief-of-staff agent, on
Brian's explicit request for that specific tag or release. Each "Done when"
below that needs a candidate or a release waits for that tag. The checks
after it are an agent's.

## Phase 1 — The install check as 1 script (S)

- Move the removed step "Install and uninstall" of `ci.yml`'s old job
  "Windows app (installer, native e2e)" into
  `scripts/windows-install-check.ps1`. The step is gone from `ci.yml`
  (2026-12-01, the status note above); its last version is the reference
  in this branch's history, and it did what the script must do. Its
  parameters:
  - `-Installer` (required): the path of the `.exe` to check, which the
    old step found with `Get-Item build/windows-installer/*-setup.exe`;
  - `-Version` (required): after the install, it reads `DisplayVersion`
    under
    `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail`
    and fails when it is not this version;
  - `-BinaryVersion` and `-Commit` (optional, together): the installed
    `maild.exe -version` must print `maild <BinaryVersion> (<Commit>)`,
    and `mailctl.exe --version` must name both.
  It prints each value it read.
- The check runs where an installer is built, which is Phase 3's
  candidate workflow once it exists; until then a person runs it on a
  scratch install. It is called with `-Version` set to the version of
  `cmd/frostmail-nsgo/nsgo.yaml`, which an unstamped build carries, and
  without `-BinaryVersion`.
- The pull request touches `scripts/windows-install-check.ps1` and,
  once Phase 3's workflow exists, that workflow (`L2`, `risk:high`). No
  job's display name changes, so the main branch rulesets do not.
- **Done when:** on that pull request and on main after the merge, the
  job that builds an installer passes, its log shows the
  `DisplayVersion` that the script read, and no workflow holds an inline
  install check; and a run of the script with a wrong `-Version`, on the
  pull request's branch, fails on that check (recorded in the pull
  request).

## Phase 2 — The reader on WebView2 (M)

This phase sets the properties the tests must have, not their design.
How a test sees WebView2's requests through NSGo is not known yet (see
Open questions), so the design is this phase's first step: a section of
`docs/design/testing.md` (Windows), in the phase's first pull request,
that says for each property below what the test observes and why that
observation covers it. A hook in NSGo, which frostyard does not own,
goes through NSGo's maintainers.

- **The reader test** shows each file of
  `internal/render/testdata/hostile` (53 on 2026-11-29), rendered by
  maild's renderer, in the NSGo client's reader page on WebView2, with
  the page's CSP. Its observer sees every request that the page starts,
  to any destination (a loopback address, a name such as `canary.test`,
  any scheme), not only requests to a server of the test. It fails on any
  request, and when the number of files it showed is not the number of
  files in the folder. It prints both numbers.
- **The observer's control:** a test-only page that does start a request
  to a destination outside the test's own servers. The observer must
  report it, else the test fails.
- **The link test** checks that links of the reader page go through the
  client's link handler and `internal/desktop/opener`, and that no click
  makes a window. Its success control: a click on 1 valid `https:`
  link must reach the system browser (a stub in the test) with that exact
  URL, and must open no WebView2 window. For each refused target, the
  test first asserts that
  the handler received the target as the test wrote it, and only then
  that the system browser (a stub in the test) received nothing. A target
  that WebView2 changes before the handler sees it (`https:///no-host`
  can become `https://no-host/`) is tested at the opener's own boundary,
  in `internal/desktop/opener`'s Go tests, with the exact string.
- CI's Windows job runs both tests.
- **Done when:**
  - on main, CI's Windows job runs both tests, and its log shows the
    number of hostile files shown (the folder's count), 0 requests, the
    control's request, and each link case, the valid `https:` link's
    URL at the browser stub among them;
  - the design section above is merged and names, for each property,
    what the test observes;
  - the pull request records 2 runs that fail on purpose, each on an
    assertion of the property it proves: the observer's control with the
    observer wired to nothing, and the link test with the opener's
    checks off (a test-only option), where a refused target that the
    handler received reaches the stub.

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

- `Makefile`, `bump`: a second required variable, `WINDOWS_SHA256`, the
  SHA-256 of the `.exe` that the gate installed (64 lowercase hex
  digits; any other value is refused before the tag is made). The tag's
  annotation becomes 2 paragraphs: the line it has today, `Version vX.Y.Z
  (candidate vX.Y.Z-rc.N)`, then a line `windows-installer-sha256:
  <WINDOWS_SHA256>`. `make bump` runs under [AGENTS.md's release
  rule](../../AGENTS.md): Brian runs it, or the chief-of-staff agent on
  Brian's explicit request for that tag, supplying `WINDOWS_SHA256` from the
  installer gate's evidence. So the annotation is the gate's record in a
  place that `release.yml` can read.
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
    pre-release with `gh release download`, refuses a release tag whose
    annotation has no `windows-installer-sha256:` line of 64 lowercase
    hex digits, refuses an `.exe` whose SHA-256 is not that value, runs
    Phase 3's `gh attestation verify` command with the candidate tag and
    the release tag's commit, and uploads the `.exe` as an artifact. Each
    refusal comes before the release job, so no release is made;
  - the release job needs it too, downloads both artifacts, attests the
    `.deb` only, and passes `dist/*.deb` and the `.exe` to the same `gh
    release create`;
  - the header comment says what the release holds now.
- `scripts/release_candidate_test.go` (the dry run of the candidate job)
  gets cases: 2 candidates on 1 commit, with the annotation naming
  `rc.2`, give `rc.2`; a lightweight tag is refused; an annotation that
  names a candidate of another commit is refused. A dry run of the
  installer job (the same way, with `gh` played by a stub) gets cases: an
  annotation without the digest line is refused; a digest that differs
  from the `.exe`'s is refused, with the attestation stub passing; the
  matching digest passes. `internal/workflowcheck`
  holds that the release job needs the installer job, and that the
  installer job verifies with `--signer-workflow` `windows-candidate.yml`.
- `README.md`: the Windows row names the release page as the place to
  get the installer, says that it is unsigned, and names the SmartScreen
  step ("More info", "Run anyway"). `docs/design/desktop.md` (Windows) and
  `docs/design/testing.md` (Windows): the candidate's workflow, the
  release's installer, the install check's script and Phase 2's tests.
- `release.yml` is `L1` and `Makefile` is `L2` in
  `.github/risk-paths.json`: the pull request is `risk:high`, and Brian
  reads it before he approves or merges it.
- **Done when:** the pull request's tests pass in CI; each new candidate
  case fails when the annotation's candidate is ignored (the old
  first-match code); the missing-digest and wrong-digest cases fail on
  their assertions when the job skips the digest check, and the
  matching-digest case passes in both runs, as the success control (both
  runs recorded in the pull request); and `make bump`
  without `WINDOWS_SHA256`, or with 63 hex digits, exits with its message
  before it tags (run on a scratch clone with no push; recorded in the
  pull request).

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
  2. After Brian's `make bump CANDIDATE=<that candidate>
     WINDOWS_SHA256=<the recorded SHA-256>`, the release
     page of `vX.Y.Z` lists `frostyard-maild_X.Y.Z_amd64.deb` and
     `frostmail-X.Y.Z-windows-x64-setup.exe`.
  3. The release's `.exe` has the SHA-256 that the gate's record and the
     release tag's annotation name, and the run's log shows the
     installer job's digest check.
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

- **How Phase 2's reader test sees every request of the page, to any
  destination** (WebView2's `WebResourceRequested` through NSGo, or
  another observer): decided in Phase 2's design section, its first step;
  an ADR if it needs a change in NSGo.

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
