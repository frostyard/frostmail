# Plan 0018: The Windows installer on each release

- **Status:** Proposed, with
  [ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)
  (Proposed). Both were revised on 2026-12-04, before acceptance, for the
  Wails client and Frostmail's own installer, on Brian's word of that day
  ("Revise it now, as the next plan";
  [plan 0022](0022-the-wails-client-on-windows.md), What remained). No
  phase has started: nothing of this plan is built before Brian accepts
  it, and no workflow changes before that.

  **What came before the revision.** The first form (2026-11-29) named
  the NSGo client and NSGo's installer. Brian stopped the trial installer
  builds in CI on 2026-12-01, until this plan is built
  (`.memory/corrections/2026-12-01-windows-installer-ci-retired.json`).
  Plan 0022 made the Wails client the Windows app
  ([ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md)),
  proved its reader on WebView2 (its Phases 1 and 2), built Frostmail's
  own installer (its Phase 4, `packaging/windows/frostmail.nsi`), and
  removed the NSGo client (its Phase 6).

Each GitHub release `vX.Y.Z` gets the Windows installer
`frostmail-X.Y.Z-windows-x64-setup.exe`, beside the `.deb`. The installer
is built and attested once, at the candidate `vX.Y.Z-rc.N`, the
clean-install gate installs it from the candidate's pre-release before
`make bump`, and the release attaches the same bytes
([ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)).
It stays unsigned while Frostmail is `v0`
([ADR-0038](../adr/0038-windows-as-a-second-platform.md)), which is
Brian's to decide with this plan (Open questions). Before the candidate's
installer is built, the Wails client's reader passes ADR-0038's checks on
WebView2, on the candidate's commit. The M7 trial
([#320](https://github.com/frostyard/frostmail/issues/320), plan 0010's
old Phase 6) takes its installer from a release made by this plan. This
plan replaces the plan stub in issue
[#360](https://github.com/frostyard/frostmail/issues/360).

Who may tag and release is [AGENTS.md's release rule](../../AGENTS.md):
Brian tags and releases, and besides him only the chief-of-staff agent, on
Brian's explicit request for that specific tag or release. Each "Done when"
below that needs a candidate or a release waits for that tag. The checks
after it are an agent's.

## What is there today (2026-12-04)

- **The installer:** `scripts/windows-installer.sh NOTIFIER` builds the
  client, `maild.exe` and `mailctl.exe` for Windows and compiles
  `packaging/windows/frostmail.nsi` on them, the notifier and the toast's
  icon. `FROSTMAIL_VERSION` is the installer's version and the client's;
  `FROSTMAIL_BUILD_VERSION` and `FROSTMAIL_BUILD_COMMIT` are what maild
  and mailctl print. It is built by hand (`make windows-installer`, in
  the nsl machine), and no CI job builds one.
- **Its check under a check's names:**
  `scripts/windows-installer-check.ps1` runs a check build's steps on a
  Windows desktop, beside a real install that it never touches.
- **The reader on WebView2:** the client's live tests
  (`cmd/frostmail-wails/live_test.go`, `live_windows_test.go`), which
  `scripts/wails-live.ps1` runs in a real WebView2 window and CI's job
  "Windows app (native window)" runs on every pull request and on main.
- **What no run shows of the installer** (plan 0022, Phase 4, What no
  run shows, and Phase 5): an install over what a Tauri or a MyGo
  installer wrote; a silent install and the uninstaller under the real
  names; the installer's pages with a person at them, the owner's 1 run
  aside; a computer with no WebView2 runtime; the installer compiled on
  Windows with the pinned NSIS 3.13; a release's version stamp.

## Phase 1 — The install check of an installer under the real names (S)

A candidate's installer has the real names: it installs as "Frostmail",
under the entry `org.frostyard.Frostmail`, with the mail in
`%LOCALAPPDATA%\Frostmail`. Its check runs on a machine that has no
Frostmail: a runner, or the gate's machine.

- `scripts/windows-install-check.ps1`, with the steps `install`, `state`,
  `start`, `uninstall`, as `scripts/windows-installer-check.ps1` has them
  for a check's names. What both scripts read (the entry, the files, the
  registrations, the first lines of `maild.exe -version` and `mailctl.exe
  --version`) is in 1 file that both load. Its parameters:
  - `-Installer` (required for `install`): the path of the `.exe`;
  - `-Version` (required): after the install, `DisplayVersion` under
    `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail`
    must be this version;
  - `-BinaryVersion` and `-Commit` (optional, together): the installed
    `maild.exe -version` must print `maild <BinaryVersion> (<Commit>)`,
    and `mailctl.exe --version` must name both.
  It prints each value it read.
- **It never touches an install it did not make.** The `install` step
  stops before it runs anything when the machine has the entry
  `org.frostyard.Frostmail` or the folder `%LOCALAPPDATA%\Frostmail`, and
  says which it found. When it has installed, it writes a marker file
  beside its output. Every other step stops when the marker is not
  there.
- `install` is a silent install (`/S`), then `state`. `start` starts the
  installed client and reads its window's title, as CI's step "The
  client's window" does, then stops it and the maild it started.
  `uninstall` is a silent uninstall, then `state`: the files, the entry,
  the 2 registrations, the Run value and Wails' keys under the name
  `Frostmail` are gone, and the mail's folder is still there (a silent
  uninstall keeps it).
- Until Phase 4's workflow exists, a person runs the script on a Windows
  machine with no Frostmail, on a by-hand build.
- **Done when:**
  - on the gate's machine (Open questions), which has no Frostmail
    install and none of the owner's mail, the 4 steps run on a by-hand
    build made with
    `FROSTMAIL_VERSION` set, and the record holds each value the script
    printed: the `DisplayVersion`, the installed files, the first lines
    of the 2 programs, the window's title, and what `state` found after
    the uninstall;
  - **failure case, the wrong version:** the `install` step with a
    `-Version` that the installer does not carry exits with a code that
    is not 0, on the `DisplayVersion` check, and prints both versions;
  - **failure case, a machine with Frostmail:** with the entry
    `org.frostyard.Frostmail` made by hand on that machine, with no
    install behind it, the `install` step exits with a code that is not
    0 before it starts the installer: no file is in the install's
    folder, and the entry's values are the same before and after;
  - **failure case, no marker:** on a machine where the script has not
    installed, the `uninstall` step exits with a code that is not 0 and
    starts no program.

## Phase 2 — The reader on WebView2 (built by plan 0022)

ADR-0038's checks before a release, for the Wails client. Plan 0022 built
them (its Phases 1 and 2, done on 2026-12-03, with 2 differences from its
"Done when" that Brian accepted; plan 0022, Phase 2, Done):

- **The reader test** (`TestHostileMailInTheFrame`) shows each file of
  `internal/render/testdata/hostile` (53 on 2026-12-04), raw and as
  maild's renderer writes it, in the reader's frame in a WebView2 window,
  under the app's policy. It fails on any request a web view makes, and
  prints the number of files shown.
- **The observer** is the proxy every web view is given, the shell's sink
  ([ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)),
  and its control is a window with no policy, whose request must be seen
  there.
- **The link tests** (`TestALinkOpensOutsideOnThePress`,
  `TestALinkOfARegisteredSchemeStartsNothing`,
  `TestZTheWindowLoadsOnlyTheApp`) press links through WebView2's own
  input and observe what the handlers received, what the opener was
  given, what Windows started for a scheme it has a program for, and
  the number of windows.
- `scripts/wails-live.ps1` runs them with the shell's other tests, and
  CI's job "Windows app (native window)" runs it.

What this plan adds is in Phase 4: the candidate's build job runs
`scripts/wails-live.ps1` on the tag's commit before it builds the
installer. The tests run in a test program, not in the installed
program.

## Phase 3 — The notices file (M)

An install carries `THIRD_PARTY_NOTICES.txt`, made at the installer's
build (Brian's answer of 2026-12-04;
[#526](https://github.com/frostyard/frostmail/issues/526)). This phase
is the Windows installer's part of #526; the Flatpak and the `.deb` stay
with the issue.

How the file is made is this phase's first step: a section of
`docs/design/desktop.md` (Windows), in the phase's first pull request,
that names the generator for each of the 3 kinds below and where it reads
each license text. A tool that the build downloads is pinned and checked
by its SHA-256 (frostyard/core ADR-0023). The properties it must have:

- **It lists what the programs are built from, not what the repository
  names.** For `Frostmail.exe`, `maild.exe` and `mailctl.exe`: the
  modules that `go version -m` prints for the built file. For the UI: the
  npm packages of the production build. For `frostmail-notify.exe`: the
  crates of its release build for Windows.
- **Each entry has the name, the version and the license's text.** The
  build stops when one has no license text, and names it.
- `scripts/windows-installer.sh` writes the file into the package, as a
  6th file; `frostmail.nsi` installs it beside the app, and no longer
  deletes a file of that name; the uninstaller removes it.
  `internal/workflowcheck` holds the 6 files where it holds 5 today.
  Phase 1's `state` reads the file's size and its first line.
- **Done when:**
  - a by-hand build's installer, installed by Phase 1's script, has
    `THIRD_PARTY_NOTICES.txt` beside the app, and after the uninstall it
    is gone (the script's lines, in the record);
  - a test compares the Go modules the file names with what `go version
    -m` prints for the 3 built programs, and the record holds both
    counts;
  - **failure case:** with 1 module's license text made unreadable to the
    generator (a test-only input that names a module with no license
    file), the build stops with a code that is not 0 and names that
    module, and no notices file and no installer are written;
  - the design section is merged.

## Phase 4 — The candidate's installer (M)

- `.github/workflows/windows-candidate.yml`, on `push` of tags
  `v*-rc.*`, as ADR-0064 says:
  - a check that the tag is `^v[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+$`;
  - the build job on `windows-2025` (`contents: read`, no `id-token`):
    `actions/setup-go` with `cache: false`, `actions/setup-node` with no
    cache, and no `actions/cache`; the UI with `pnpm install
    --frozen-lockfile` and `vite build`, on `ci.yml`'s `NODE_VERSION`;
    the notifier's `cargo test` and `cargo build --release --locked` on
    `ci.yml`'s `RUST_TOOLCHAIN`; `scripts/wails-live.ps1`; then the
    installer with `FROSTMAIL_VERSION=X.Y.Z`,
    `FROSTMAIL_BUILD_VERSION=X.Y.Z` and `FROSTMAIL_BUILD_COMMIT` the
    short commit; Phase 1's script with `-Version X.Y.Z -BinaryVersion
    X.Y.Z -Commit` the short commit, its 4 steps; and an upload of the
    `.exe`. A step that fails ends the job: no installer is uploaded
    when the live tests or the install check failed;
  - the publish job on `ubuntu-24.04` (`contents: write`,
    `id-token: write`, `attestations: write`), on a tag's push only:
    first a refusal when the tag's release already has an asset of the
    `.exe`'s name; then `actions/attest-build-provenance` on the `.exe`;
    then `gh release create "$TAG" --verify-tag --prerelease` with the
    `.exe` when the tag has no release, else `gh release upload "$TAG"`
    without `--clobber`.
- **The rehearsal:** the same workflow runs on a pull request that
  changes `.github/workflows/windows-candidate.yml`,
  `scripts/windows-installer.sh`, `scripts/windows-install-check.ps1` or
  `packaging/windows/**`. Then the build job runs with version `0.0.0`
  and no upload, and the publish job does not run.
- `internal/workflowcheck`: the new workflow follows frostyard/core
  ADR-0021 as the others do (pinned actions, `permissions: {}` at the
  top). New tests fail when its build job has a permission other than
  `contents: read`; when it uses `actions/cache`, `actions/setup-go`
  without `cache: false` or `actions/setup-node` with a cache; when its
  `RUST_TOOLCHAIN` or `NODE_VERSION` differs from `ci.yml`'s; when the
  build job's installer step does not come after
  `scripts/wails-live.ps1`; and when the publish job can run on an event
  that is not a tag's push. The tests that hold "no CI job builds an
  installer" change to hold that only this workflow does.
- `.github/risk-paths.json`: the `L1` publication glob becomes
  `.github/workflows/{release,flatpak,promote,windows-candidate}.yml`.
- `docs/design/desktop.md` (Windows) and `docs/design/testing.md`
  (Windows): the candidate's workflow, its rehearsal and the install
  check; `AGENTS.md`'s lines that say no CI job builds an installer.
- The pull request touches `.github/workflows/**`,
  `.github/risk-paths.json` and `internal/workflowcheck/**`: it is
  `risk:high`, and its body names each path and why the change is safe.
- **Done when:**
  - on the pull request, the rehearsal's build job passes, and its log
    shows the live tests' count of hostile files and 0 requests, the
    installer compiled on the runner with the pinned NSIS, and Phase 1's
    lines: `DisplayVersion` `0.0.0`, the installed files with the
    notices file, the window's title, and what was left after the
    uninstall. The run uploaded no artifact, and its publish job did not
    run;
  - **failure case:** a commit on that pull request's branch that makes
    1 live test fail on purpose gives a run whose build job fails at the
    live tests and has no installer step run (recorded in the pull
    request, then the commit is taken back);
  - after the merge, Brian's next candidate tag `vX.Y.Z-rc.N` gives a
    GitHub pre-release that lists
    `frostmail-X.Y.Z-windows-x64-setup.exe`, and:
    - on a download of it, `gh attestation verify
      frostmail-X.Y.Z-windows-x64-setup.exe --repo frostyard/frostmail
      --signer-workflow
      frostyard/frostmail/.github/workflows/windows-candidate.yml
      --source-ref refs/tags/vX.Y.Z-rc.N --source-digest "$(git rev-list
      -n1 vX.Y.Z-rc.N)" --deny-self-hosted-runners` exits 0;
    - the run's log shows the live tests passed, and Phase 1's script
      read `DisplayVersion` `X.Y.Z` and `maild X.Y.Z (<commit>)`;
    - a re-run of the publish job fails on the existing asset, and the
      asset's SHA-256 is the same before and after it.

## Phase 5 — The release takes the gated candidate (M)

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
    Phase 4's `gh attestation verify` command with the candidate tag and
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
  `docs/design/testing.md` (Windows): the release's installer.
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

## Phase 6 — The first release with the installer (S)

No code. Brian pushes a new candidate whose commit holds Phases 4 and 5
(a candidate tagged before them gives a release without the installer,
or none).

**The gate's machine** is a Windows 11 machine with no Frostmail install
and none of the owner's mail: not the Windows VM's user whose install
holds his accounts. Which machine is an open question, answered before
the candidate. Accounts in the gate are made-up mail's.

- **Done when:**
  1. The gate passed before `make bump`. Its record names the candidate
     tag and the `.exe`'s SHA-256, says who ran each line, and states
     what was seen. A line that did not run is recorded as not run, and
     the release waits for it unless Brian accepts the release without
     it; the record then names the line and that he accepted it.
     - **The install by a person:** the `.exe` of the candidate's
       pre-release, downloaded in a browser that is not signed in to
       GitHub, installs after SmartScreen's "More info" and "Run
       anyway", with no administrator rights. Settings > Apps shows
       Frostmail `X.Y.Z` with the publisher "Frostyard"; the `.exe`'s
       properties show "Copyright (c) 2026 Brian Ketelsen"; Frostmail's
       window opens; `maild.exe -version` in the install folder prints
       `maild X.Y.Z (<commit>)`; and `THIRD_PARTY_NOTICES.txt` is beside
       the app.
     - **A notification:** with an account of made-up mail, a new
       message gives a toast, and a press of it opens the message. The
       notifier is the candidate's, linked with MSVC.
     - **The uninstaller under the real names, by a person:** it asks
       about the mail; with the answer that keeps it, the mail's folder
       has the same file count after, and the files, the entry, the 2
       registrations, the Run value and Wails' keys are gone.
     - **A silent install and a silent uninstall under the real names**
       (`/S`): each exits 0, with Phase 1's `state` lines after each.
       The candidate's build job shows the same on its runner; this
       line is the gate machine's.
     - **An install over what a Tauri installer wrote, and over what a
       MyGo installer wrote** (`v0.10.0` or before): for each, what was
       installed before, with an account of made-up mail in it; what
       the install's folder held after; and whether maild listed the
       same account. Where the 2 old installers come from is an open
       question.
  2. After Brian's `make bump CANDIDATE=<that candidate>
     WINDOWS_SHA256=<the recorded SHA-256>`, the release
     page of `vX.Y.Z` lists `frostyard-maild_X.Y.Z_amd64.deb` and
     `frostmail-X.Y.Z-windows-x64-setup.exe`.
  3. The release's `.exe` has the SHA-256 that the gate's record and the
     release tag's annotation name, and the run's log shows the
     installer job's digest check.
  4. Phase 4's `gh attestation verify` command passes on the release's
     `.exe`, with `--source-ref refs/tags/<the gated candidate>` and
     `--source-digest "$(git rev-list -n1 vX.Y.Z)"`.
  5. The release notes' "Full Changelog" compares the previous `vX.Y.Z`
     tag, not a candidate. If not, a fix sets `--notes-start-tag`, and
     this item waits for the next release.
- Issue #320's "Waits for" then points to the release.

## Later / ideas

- Signing the installer
  ([#530](https://github.com/frostyard/frostmail/issues/530)): the
  signing ADR that ADR-0064 requires before the first `v1` release or a
  public offer of Windows (certificate or signing service, where the
  secret lives, who renews it), unless Brian decides it with this plan
  (Open questions).
- Updates from inside the app on Windows
  ([#531](https://github.com/frostyard/frostmail/issues/531); ADR-0038:
  later).
- An installer for Windows on Arm
  ([#532](https://github.com/frostyard/frostmail/issues/532)).
- The notices file in the Flatpak and the `.deb` (#526).

## Open questions

- **Signing: unsigned while `v0`, or signed from the first release with
  an installer?** Brian said on 2026-12-04 that he decides it with this
  plan (#530). ADR-0064 proposes unsigned while `v0`, with a signing ADR
  before `v1` or a public offer: accepting the ADR as it stands accepts
  that. The other answer needs a certificate or a signing service, a
  place for its secret and someone who renews it, in an ADR of its own
  before Phase 4, whose publish job would sign. Decided by Brian when he
  accepts or sends back the ADR.
- **Updates from inside the app** (#531): this plan builds none. Brian
  said on 2026-12-04 that he decides it with this plan; the proposal is
  later, after signing, since an updater that installs unsigned bytes
  has only the release page's word for them. Decided by Brian with the
  ADR.
- **Which machine is the gate's.** It holds none of his mail and no
  Frostmail: another Windows VM, or a machine made for the gate. A
  second Windows user on the VM that holds his mail is not shown to be
  apart from his install (nobody has read whether 2 users' maild pipes
  can meet). Phase 1's "Done when" runs there too, so it is decided by
  Brian before Phase 1.
- **Where a Tauri installer and a MyGo installer come from.** No release
  holds one, and CI's artifacts of them have expired. Each could be
  built from the repository's history at the last commit that held its
  client, or the gate's line is recorded as not run and Brian accepts
  the release without it. Decided before Phase 6's candidate.
- **Whether the rehearsal is wanted.** It builds an installer in CI on
  pull requests that change the installer, which Brian's decision of
  2026-12-01 stopped until this plan is built. Without it the
  workflow's first run is his candidate. Decided by Brian with the ADR.

ADR-0064 answers #360's 3 questions: unsigned while `v0`; the notifier
built in the candidate's build job; candidates publish a pre-release
installer.

## References

- Implements: [ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md),
  [design/desktop.md](../design/desktop.md#windows),
  [design/testing.md](../design/testing.md#windows)
- Builds on: [ADR-0038](../adr/0038-windows-as-a-second-platform.md),
  [ADR-0048](../adr/0048-tag-each-release-on-its-tested-candidates-commit.md),
  [ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md),
  [ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md),
  [plan 0013](0013-m6-the-standalone-desktop-flatpak.md) (Phases 8 to 10,
  release by promotion),
  [plan 0022](0022-the-wails-client-on-windows.md) (the client, its
  reader's proof on WebView2 and its installer)
- For: [plan 0010](0010-m7-microsoft-and-windows.md),
  [#320](https://github.com/frostyard/frostmail/issues/320)
- Replaces the stub in: [#360](https://github.com/frostyard/frostmail/issues/360)
- Issues: [#526](https://github.com/frostyard/frostmail/issues/526),
  [#530](https://github.com/frostyard/frostmail/issues/530),
  [#531](https://github.com/frostyard/frostmail/issues/531),
  [#532](https://github.com/frostyard/frostmail/issues/532)
