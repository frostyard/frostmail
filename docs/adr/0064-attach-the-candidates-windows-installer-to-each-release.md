# 0064 — Attach the candidate's Windows installer to each release

- **Status:** Superseded by [0072](0072-build-the-desktop-app-only-for-linux.md)
- **Previous status:** Accepted (Brian, 2026-12-04: "Accept both now", of this
  ADR and plan 0018, with his answers to the plan's 5 questions). It was
  revised that day, before acceptance, for the Wails client and
  Frostmail's own installer
  ([ADR-0069](0069-make-the-wails-client-the-windows-desktop-app.md),
  [plan 0022](../plans/0022-the-wails-client-on-windows.md)), on his word
  ("Revise it now, as the next plan"). Its first form (2026-11-29) named
  the NSGo client and NSGo's installer, and was not accepted.
- **Date:** 2026-11-29

## Context

Frostmail supports Windows 10 and 11 on x64
([ADR-0038](0038-windows-as-a-second-platform.md)). The Windows app is the
Wails client (ADR-0069), and its installer is Frostmail's own NSIS script,
per user, with no administrator rights
([design/desktop.md](../design/desktop.md#windows)). The facts below were
read at `origin/main` on 2026-12-04.

- **Where the installer is built today.** By hand: `make windows-installer`
  runs `scripts/windows-installer.sh` in the nsl machine, which builds the
  client, `maild.exe` and `mailctl.exe` for Windows, and compiles
  `packaging/windows/frostmail.nsi` on them, the notifier
  (`app/notify`, Rust) and the toast's icon. There the notifier is linked
  with MinGW and the compiler is Debian's NSIS 3.11. On Windows the script
  downloads NSIS 3.13, pinned by its SHA-256; no run has compiled the
  installer that way (plan 0022, Phase 4, What no run shows). The client
  embeds its UI, so the UI is built first.
- **What CI does on Windows.** No CI job builds, uploads or checks an
  installer (Brian's decision of 2026-12-01, until plan 0018 is built).
  `ci.yml`'s job "Windows app (native window)" (`windows-2025`) builds
  the notifier with `cargo test` and `cargo build --release --locked`,
  the UI with the pinned pnpm, and the 3 programs; opens the client's
  window; and runs `scripts/wails-live.ps1`. `ci.yml` runs on pull
  requests, pushes to main, the merge queue, a nightly schedule and by
  hand, never on a tag.
- **The version.** `scripts/windows-installer.sh` takes
  `FROSTMAIL_VERSION` (`MAJOR.MINOR.PATCH`) as the installer's version and
  the client's; without one the installer is `0.0.0`. It stamps
  `maild.exe` and `mailctl.exe` with `FROSTMAIL_BUILD_VERSION` and
  `FROSTMAIL_BUILD_COMMIT`, and without them with what git says
  (`git describe --tags --always --dirty`, which names a candidate's tag
  on a candidate's commit). The Flatpak stamps its maild and mailctl with
  `X.Y.Z` (`packaging/flatpak/stamp-version.sh`), so the app, maild and
  mailctl of a release record their problems under 1 version. `maild
  -version` prints `maild <version> (<commit>)`. The script names the file
  `frostmail-<version>-windows-x64-setup.exe`, and the installer writes
  the version as `DisplayVersion` under
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail`,
  which Windows' Settings > Apps shows.
- **What has been shown of the installer.** Check builds, under names of
  their own, ran on the Windows VM (plan 0022, Phase 4, The installer's
  record). The owner ran 1 build under the real names on the VM, over an
  NSGo trial install with his accounts, and said that it worked (plan
  0022, Phase 5). No run shows an install over what a Tauri or a MyGo
  installer wrote, a silent install under the real names, or the
  uninstaller under the real names. Brian deferred those 4 runs to this
  decision's gate (2026-12-04; plan 0022, What remained), and then left
  the 2 installs-over out of it (below).
- **What a release holds.** `release.yml` runs on `vX.Y.Z` tags only
  (`!v*-*`). Its candidate job takes the first `vX.Y.Z-rc.N` tag that it
  finds on the release tag's commit, and refuses a release tag with none.
  It builds `frostyard-maild_X.Y.Z_amd64.deb` from that commit, attests
  it, and makes the GitHub release with `gh release create
  --generate-notes`. The release `v0.13.0` lists only the `.deb`.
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
  release. The Wails client has them (plan 0022, Phases 1 and 2): its live
  tests show the 53 files of `internal/render/testdata/hostile` in the
  reader's frame in a real WebView2 window and fail on any request, press
  links, and observe what every web view asks of its proxy, which sends
  nothing on
  ([ADR-0071](0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)).
  `scripts/wails-live.ps1` runs them, and CI's Windows job runs it on
  every pull request and on main. They run in a test program built from
  the commit, with the UI embedded: not in an installed `Frostmail.exe`.
- **Signing and updates.** ADR-0038 (Accepted) says releases are unsigned
  at first, SmartScreen warns once per release, and signing and automatic
  updates come later. Its consequences say that an unsigned installer is
  acceptable for one friend, not for a public release. No release of
  Frostmail has a signed installer. Frostmail is pre-release: its versions
  are `v0.x` (`.svu.yml`, `v0: true`). Brian said on 2026-12-04 that he
  decides signing
  ([#530](https://github.com/frostyard/frostmail/issues/530)) and updates
  from inside the app
  ([#531](https://github.com/frostyard/frostmail/issues/531)) with plan
  0018.
- **Notices.** The installer installs no third-party notices file, and
  deletes the one NSGo's installer left. Brian's answer of 2026-12-04: an
  install carries one, made at the installer's build
  ([#526](https://github.com/frostyard/frostmail/issues/526)).
- **Who needs it.** The M7 trial
  ([#320](https://github.com/frostyard/frostmail/issues/320)) puts the
  Windows build on a friend's machine for a week. A by-hand build has no
  attestation and no place to download it from, and carries a release's
  version only when its builder sets one.
  Issue [#360](https://github.com/frostyard/frostmail/issues/360) asks for
  the installer on each release and leaves 3 questions open: signing now
  or later; whether the release job builds the notifier or takes it from
  CI; and whether a candidate publishes a pre-release installer for the
  gate.

## Decision

Each release `vX.Y.Z` carries the Windows installer
`frostmail-X.Y.Z-windows-x64-setup.exe`, unsigned and attested. The
installer is built once, at the candidate, the gate installs it, and the
release attaches those same bytes, as Promote does for the Flatpak.

- **A candidate publishes a pre-release installer.** A new workflow,
  `.github/workflows/windows-candidate.yml`, publishes on `vX.Y.Z-rc.N`
  tags only. It refuses any other tag name.
  - Its build job (`windows-2025`, `contents: read`, no `id-token`) checks
    out the tag and builds the UI with the pinned pnpm
    (`--frozen-lockfile`) and the notifier with `cargo test` and `cargo
    build --release --locked`, on the Node and Rust versions that `ci.yml`
    pins. It runs the reader's checks on WebView2 (below). It then builds
    the installer with `FROSTMAIL_VERSION=X.Y.Z` (the tag without `v` and
    `-rc.N`), `FROSTMAIL_BUILD_VERSION=X.Y.Z` and
    `FROSTMAIL_BUILD_COMMIT` set to the tag's short commit, so a
    release's `maild -version` prints `maild X.Y.Z (<commit>)`, as the
    Flatpak's does. It installs that installer on the runner, which holds
    no Frostmail install and no mail, and checks the install's
    `DisplayVersion`, its files, that the installed `maild.exe` and
    `mailctl.exe` report `X.Y.Z` and the tag's commit, and that the
    installed client opens its window; then it uninstalls it and checks
    what is left. It uses no cache: no `actions/cache`, `cache: false` on
    `actions/setup-go`, and no cache of `actions/setup-node`.
  - Its publish job (`ubuntu-24.04`, `contents: write`, `id-token: write`,
    `attestations: write`) runs no third-party code. It refuses when the
    candidate's pre-release already has an asset of that name, so a
    second run cannot replace the bytes that a gate may have installed.
    Then it attests the `.exe` with `actions/attest-build-provenance`, and
    puts it on the GitHub pre-release of the candidate tag: it creates
    that pre-release when none exists, else it uploads to it.
  - **A rehearsal** (Brian, 2026-12-04: "Yes, with the rehearsal"). On a
    pull request that changes the workflow, the
    installer's script, `packaging/windows` or the install check, the
    build job runs alone, with version `0.0.0`: it uploads nothing, and
    the publish job does not run. So the build is proved before a
    candidate's tag, which only Brian can make.
- **The installer holds a notices file.** The installer's build writes
  `THIRD_PARTY_NOTICES.txt` from what the 4 programs are built from (the
  Go modules, the UI's npm packages, the notifier's crates), the
  installer puts it beside the app, and the uninstaller removes it. The
  build fails when it finds no license text for one of them. The Flatpak
  and the `.deb` stay with #526.
- **The reader's checks run on WebView2 before the installer is built.**
  ADR-0038's requirement holds for the Wails client. The candidate's
  build job runs `scripts/wails-live.ps1` on the tag's commit, and a
  failure ends the job before an installer exists. No release carries
  the installer before they pass.
- **The gate installs the candidate's installer, before `make bump`.**
  The clean-install check on Windows takes the `.exe` from the candidate's
  pre-release page, on a Windows VM made for the gate, which holds none
  of the owner's mail (Brian, 2026-12-04: "A new Windows VM"), and its
  record names the candidate tag and the `.exe`'s SHA-256. The gate has a
  silent install and the uninstaller under the real names. It has no
  install over what a Tauri or a MyGo installer wrote: Brian left both
  out on 2026-12-04 ("Drop both lines").
  Brian runs `make bump` on that candidate only after the gate passed,
  and gives it that SHA-256 (`WINDOWS_SHA256`), which `make bump` writes
  into the release tag's annotation, on a line
  `windows-installer-sha256: <hex>` after the candidate's line.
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
  comes first (#530). That ADR supersedes this bullet. Brian chose it on
  2026-12-04 ("Unsigned while v0").
- **A release has no update from inside the app.** A user finds a new
  version on the release page. Updates come after signing (#531; Brian,
  2026-12-04: "Later, after signing").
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
- Every candidate costs a Windows runner build that runs the live tests
  too, as CI's Windows job does. An installer is built in CI again, on
  candidates and on pull requests that change it: Brian's decision of
  2026-12-01 held until this plan is built.
- `release.yml` gains a dependency on another workflow's output: a
  release fails when its candidate has no attested installer. A candidate
  tagged before `windows-candidate.yml` and the new `release.yml` are both
  on main has none, or gets the old `release.yml`: the first release with
  an installer needs a new candidate whose commit holds both.
- A release tag made by hand, without `make bump`'s annotation, is
  refused. `make bump` stays the only way to tag a release (ADR-0048),
  and it needs the gate's SHA-256 of the installer, so every release,
  a fix for the server only too, waits for a Windows gate.
- The reader's checks run in a test program, not in the installed
  program. What the candidate's job shows of the installed program is
  that it opens its window. The gate is where a person sees mail in it.
- The candidate's installer is the first compiled on Windows, with the
  pinned NSIS 3.13, and its notifier is linked with MSVC where the
  by-hand builds linked it with MinGW. The rehearsal and the gate are
  their first checks.
- The gate needs a new Windows VM, beside the one whose install holds
  the owner's mail. Somebody has to make it before the first check runs
  there.
- No run shows the installer over what a Tauri or a MyGo installer
  wrote, and the gate will not show it. What stands for it is plan
  0022's runs on stand-ins (its Phase 4).
- Unsigned installers keep SmartScreen's warning on every `v0` release.

## Alternatives considered

- **Build the installer in `release.yml` from the tag's commit, as the
  `.deb` is:** simpler, and no pre-release. But the gate would test a
  by-hand build, with the wrong version, and the released bytes would be
  a second build. Nothing shows that cargo, pnpm, Go and NSIS build the
  same bytes twice.
- **Build at the candidate and build again at the release:** the gate
  tests a versioned installer, but the release still ships bytes nobody
  installed, for 2 Windows builds per version.
- **Build the installer on Linux, as the by-hand build does:** 1 way to
  build it, on a cheaper runner. But the install check needs a Windows
  runner in any case, the `.exe` would pass between 2 jobs before it is
  attested, and the notifier would be the MinGW build, where CI tests the
  MSVC one.
- **Take the notifier, or the whole installer, from the candidate
  commit's CI run:** `ci.yml` never runs on a tag, its artifacts expire,
  and a download across workflows needs `actions: read` and a lookup of
  the right run. The attestation would then name a workflow that did not
  build all of what it attests.
- **Keep taking the first candidate of the commit:** 2 candidates on 1
  commit each build an installer, and the release could attach the one
  that the gate did not install.
- **No rehearsal:** the workflow is simpler and runs on tags alone. But
  its first run would be Brian's candidate, and a build that fails there
  costs a candidate.
- **Sign now:** ADR-0038 already decided unsigned at first. Signing needs
  a certificate or a signing service, a secret and someone to renew it,
  which is a decision of its own and does not block the trial.

## References

- Shapes: [plan 0018](../plans/0018-the-windows-installer-on-each-release.md),
  [design/desktop.md](../design/desktop.md#windows),
  [design/testing.md](../design/testing.md#windows)
- Builds on: [ADR-0038](0038-windows-as-a-second-platform.md),
  [ADR-0048](0048-tag-each-release-on-its-tested-candidates-commit.md),
  [ADR-0069](0069-make-the-wails-client-the-windows-desktop-app.md),
  [ADR-0071](0071-give-every-web-view-a-proxy-that-sends-nothing-on.md),
  [ADR-0045](0045-the-desktop-app-builds-as-a-flatpak-in-ci.md)
- Issues: [#360](https://github.com/frostyard/frostmail/issues/360),
  [#320](https://github.com/frostyard/frostmail/issues/320),
  [#526](https://github.com/frostyard/frostmail/issues/526),
  [#530](https://github.com/frostyard/frostmail/issues/530),
  [#531](https://github.com/frostyard/frostmail/issues/531)
