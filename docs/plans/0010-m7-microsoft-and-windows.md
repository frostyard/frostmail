# Plan 0010: M7 Microsoft accounts and Windows

> **2026-12-24:** Historical platform work: Windows and macOS app support is no longer planned. The Microsoft interoperability work stays. See [ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md).

M7 makes Frostmail usable by the user's friend: Hotmail mail, contacts and
calendar, in Frostmail on Windows. It adds the `microsoft` account kind with
Microsoft sign-in (mail over IMAP and SMTP, contacts and calendars over
Microsoft Graph, [ADR-0039](../adr/0039-microsoft-accounts-over-imap-smtp-and-graph.md))
and a Windows build of maild, mailctl and the app with an installer
([ADR-0038](../adr/0038-windows-as-a-second-platform.md)). It runs after
[M5.5](0009-m5.5-edit-events-and-contacts.md) and before M6's Flatpak
packaging in the [roadmap](0002-roadmap.md). Microsoft comes first, on
Linux, where it can be tested against the user's Outlook.com account with
today's tools. Windows follows; Phase 4 can run alongside Phase 3.

Status (2026-11-13): **open.** Phases 1 and 3 are done, and Phase 4 is
built, each with its evidence under it; Phase 4's Gmail half waited for
Phase 5's trial, and goes with Phase 5. Phase 2 is open: its 3 days on the
user's own maild and its sign-out have no record. Phase 5 moved to
[plan 0015](0015-mygo-desktop.md#phase-9--packaging-and-ci-m): it was
written for the Tauri app, which
[PR #300](https://github.com/frostyard/frostmail/pull/300) removed (merged
2026-11-12), and plan 0015's Phase 9 built the native app's Windows
installer (2026-11-10). Its clean install on one of the user's Windows
machines waits there for the parity gate
([#253](https://github.com/frostyard/frostmail/issues/253)). Phase 6, the
friend's trial, never started; it moved to issue
[#320](https://github.com/frostyard/frostmail/issues/320). The plan is done
when Phase 2 has its record.

## Decisions for M7

The user chose these on 2026-10-15:

- **Windows now, macOS later, not ruled out.** Platform code goes behind
  per-OS files, so a third platform does not reshape the second.
- **A personal account.** The friend's account is Hotmail, so tenant
  consent and SMTP AUTH policy are out of scope. Work and school accounts
  are Later.
- **Mail, contacts and calendar.** Contacts and calendars need Graph,
  since Outlook.com has no CardDAV or CalDAV. Microsoft To Do is Later;
  flagged mail stays the account's tasks.
- **The user's Outlook.com account is the test account.** It is barely
  used. Test mail and invitations go only among the user's own accounts
  (bjeffreyket@gmail.com, bketelsen@gmail.com, brianketelsen@icloud.com
  and the Outlook.com address), as in M5.5. Scrubbed recordings of it may
  be committed, as the throwaway Gmail's are.
- **Frostmail's Microsoft client** is registered (the user, 2026-10-15):
  client ID `8007f9b9-a6b6-4029-8295-3e6af287317b`, built into maild in
  Phase 2.
- **The user's Windows machines** are for installs, trials and checks that
  CI cannot make.

## Phase 1 — Probe Outlook.com (planner, small) — done

- The user registers Frostmail's public client in Microsoft Entra (setup
  below) and gives its client ID. Done 2026-10-15.
- `tools/msprobe` signs in through maild's loopback flow and reports,
  read-only except one message to the user's own address:
  - which scope forms get tokens that IMAP, SMTP and Graph accept, from
    one sign-in, and how refresh tokens rotate and expire;
  - IMAP's capabilities (CONDSTORE, QRESYNC, IDLE, MOVE, UIDPLUS,
    SPECIAL-USE, ESEARCH), its folders and their roles, connection limits,
    and how it reports flags, deletes and moves;
  - SMTP's submission with XOAUTH2, and whether Outlook.com saves a Sent
    copy itself;
  - Graph's calendars, `calendarView/delta`, a recurring series with an
    exception and a cancelled occurrence, attendees and responses,
    reminders, and change keys;
  - Graph's contact folders, contacts, photos, and whether contacts delta
    works for a personal account.
- **Done when:** the findings are recorded here, the profile's quirks are
  known, and an ADR (0040) decides how Graph's events and contacts are
  stored, synced, edited and undone.

**Findings (2026-10-15).** The probe signed in once as the user's
Outlook.com account and ran `imap`, `smtp`, `graph`, `writes` and `send`.
The user allowed the probe items and the one message. Everything the
probe made was deleted, and a last listing found none left.

- **Sign-in:**
  - One authorization at the `common` authority, with the resource-prefixed
    scopes (`https://outlook.office.com/IMAP.AccessAsUser.All`,
    `.../SMTP.Send`, `https://graph.microsoft.com/Calendars.ReadWrite`,
    `.../Contacts.ReadWrite`, `.../User.Read`) plus `offline_access`,
    consents to both audiences.
  - The code is redeemed with the Outlook scopes, and the refresh token is
    redeemed again for Graph's.
  - The refresh token rotates on every redemption (457–501 bytes), and
    access tokens last an hour.
  - The redirect `http://localhost:<port>` matches the registered
    `http://localhost`. The ID token's `email` claim names the account.
- **IMAP:**
  - `outlook.office365.com:993` and `imap-mail.outlook.com:993` are
    identical, with XOAUTH2 as the account's address.
  - Capabilities: `IMAP4rev1 IDLE MOVE UIDPLUS NAMESPACE CHILDREN LITERAL+
    SASL-IR UNSELECT ID AUTH=XOAUTH2`. There is no CONDSTORE, QRESYNC,
    SPECIAL-USE, ESEARCH, BINARY or LIST-STATUS.
  - LIST still marks `Sent`, `Drafts`, `Deleted` (`\Trash`) and `Junk`.
    `Archive` has no attribute.
  - Outlook's own folders show too: `Notes`, `Outbox`, and `Sync Issues`
    with three children.
  - `HIGHESTMODSEQ` is 0 everywhere, and INBOX's UIDs are sparse (1,808
    messages, `UIDNEXT` 13485).
  - It held six connections at once.
- **SMTP:** `smtp-mail.outlook.com:587` and `smtp.office365.com:587` take
  XOAUTH2 after STARTTLS, with `SIZE` 157286400. A message sent to the
  account itself was in `Sent` and INBOX within 5 seconds. Outlook.com
  saves the Sent copy itself (`SavesSent`).
- **Graph calendars:**
  - The account has `Calendar` (the default), `Birthday calendar` and
    `US Holidays` (read-only), and `Your family`, a group calendar that can
    be edited.
  - `/me/calendars/{id}/calendarView/delta` works on each of them over a
    window, and returns masters, singles, exceptions and bare occurrences.
    A deletion is `@removed` with only the ID, once per series.
  - Default IDs equal the immutable IDs.
  - A stale `If-Match` gets 412.
  - Zones are kept as written, IANA or Windows. All-day events run from
    midnight to midnight. Each event has one reminder.
  - Masters list `cancelledOccurrences` and `exceptionOccurrences` (v1.0).
    Renaming a master renamed its moved occurrence.
  - Filtering events by `seriesMasterId` is unsupported (501).
- **Graph contacts:**
  - The account has the default folder only.
  - `/me/contacts/delta` works for a personal account.
  - A photo is `PUT .../photo/$value`, and comes back as JPEG.
- **To Do:** 401 without its scope, as expected (Later).

The probe also left these for Phase 2:
- what `SELECT` (not `EXAMINE`) gives as `PERMANENTFLAGS`, which decides
  whether keywords and flag colors reach the server;
- whether Outlook.com's `\Recent` and sparse UIDs need anything;
- how a deleted occurrence alone shows in delta.

[ADR-0040](../adr/0040-graph-events-and-contacts-as-derived-sources.md)
records how Graph's events and contacts are stored.

## Phase 2 — Outlook mail (large)

- The `microsoft` account kind, which the API and the store already had,
  its provider profile, and discovery for Microsoft's domains. Done.
- `oauth`: the Microsoft endpoint with the built-in client ID, the
  `localhost` redirect, Outlook's scopes on every token request, and the
  refresh token stored on every rotation before it is used. Google's path
  does not change. An access token per audience comes with Graph in
  Phase 3. Done.
- The engine with Outlook's quirks: flags without CONDSTORE (the generic
  path), folder roles by attribute and name, no Sent append, and
  `NoKeywords`, since Outlook.com drops keywords and flag colors (found
  2026-10-15 on the probe's own message). Done.
- The account form signs in with Microsoft
  ([specs/settings-ui.md](../specs/settings-ui.md)). Done.
- Recordings of the user's Outlook.com account, scrubbed, replayed in
  `make check` (`TestReplayOutlook`). Done.
- **Evidence so far (2026-10-16):**
  - **Sign-in:** a dev maild with its own store signed the user's
    Outlook.com account in through `mailctl account connect --oauth`.
  - **Sync and verify:** it synced 30 days, and verify was clean once a
    pass had taken Deleted's three stand-ins.
  - **Recorded ops:** mailctl's flag, color, unread, move to Archive and
    back were recorded and replay as they ran. The color reached Outlook.com
    as `\Flagged` alone.
  - **Display copies:** the 37 display copies matched the whole messages
    after the Exchange CRLF fix ([sync.md](../design/sync.md#bodies)).
  - **Sending:** a message from the account to the user's Gmail arrived
    there. It also turned up two bugs, now fixed with tests:
    - maild appended a Sent copy, since only Gmail's kind skipped it, so
      Sent held two. The profile's `SavesSent` now decides.
    - Outlook.com rewrites the Message-ID, keeping the client's in
      `X-Microsoft-Original-Message-ID`, so a send interrupted after
      delivery would have gone out again. The profile's
      `OriginalMessageID` now finds it.
  - **Restart:** the dev maild restarted on its stored, rotated refresh
    token without asking to sign in.
  - **Still to do:** three days on the user's own maild, and a sign-out.
- **Done when:** on Linux, the user's Outlook.com account syncs, sends to
  their own addresses, survives a restart and a sign-out, and verifies
  clean for three days, with `make check` green.

## Phase 3 — Outlook contacts and calendars (large) — done

- `internal/graph`: a small Graph client (delta, paging, `$batch`
  if Phase 1 shows it is needed, throttling with `Retry-After`) and
  `internal/graphtest`, an in-process Graph fake for tests, as davx and
  davtest are for DAV.
- pimsync's Graph backend, per ADR-0040:
  - collections: calendars and contact folders, with names and colors;
  - reading: delta sync, or comparison by change key;
  - the store: events, instances, alarms, contacts and people, so the
    Calendar, People, invitations and reminders work unchanged;
  - writes: create, edit, delete and restore through `pim_ops`, with
    conflicts on change keys and the 412 re-application where it fits;
  - recurring edits in all three scopes, and invitations through
    Outlook's own scheduling (accept, tentative, decline; invitees on
    events the user organizes);
  - contact photos.
- Verify for Graph accounts, and recordings replayed in `make check`.
- Deleting an event through Graph moves it to Deleted Items, which IMAP
  shows as a "Retrieval using the IMAP4 protocol failed" message (found in
  Phase 2). Deletes stay plain `DELETE`s, not `permanentDelete`: undo
  restores by creating the event again either way, and Outlook keeps its
  own recovery (ADR-0040).
- **3a, reading (2026-10-16):** Graph's audience in `oauth`
  (`AccessTokenFor`, `ErrNoScope` for a missing consent, which leaves mail
  signed in); `internal/graph` (the client and the derivations);
  `internal/graphtest`; migration 0018 (`objects.remote`); pimsync's Graph
  sync and verify; contacts and calendars offered for Microsoft accounts
  in the engine and Settings.

  Evidence: a dev maild with its own store, holding the user's
  Outlook.com account read-only with contacts and calendars on:
  - it synced four calendars and the contact folder, with no source that
    failed to parse;
  - US Holidays' 32 objects (13 yearly series) and Birthdays' two series
    expand to the occurrences Graph's own `calendarView` lists for 2026;
  - `mailctl verify` was clean for both services;
  - its three passes, scrubbed, replay in `make check`
    (`TestGraphReplayFirstSync`).

  The default calendar's two events from 2017 are outside the window, as
  designed.
- **3b, writing:** what remains of the list above. Writes, recurring
  scopes, invitations and photos go through the Graph object server; the
  collections become writable; the write session is recorded and
  replayed.

  Done (2026-10-16): `graph`'s projections (`ProjectEvent`,
  `ProjectContact`, `RecurrenceFromRule`, `Diff`) and writes; the Graph
  object server in pimsync (`graphObjects`), routed from the replay;
  calendars writable as `canEdit` says, contact folders writable;
  Microsoft accounts schedule as Google's do (`Schedules`,
  `SchedulesCopies`, `SchedulesOrganizer`); maild names its local zone
  for all-day writes; graphtest's writes; `davsession.Microsoft` and its
  recording.

  Evidence, on the user's Outlook.com account with a dev maild, FM items
  only, everything deleted after:
  - every write took: events and a series made, changed in each scope,
    deleted and restored; a contact made, changed, given a photo, deleted
    and restored; `mailctl verify` clean after;
  - the session, recorded with `tools/davsession` and scrubbed, replays
    in `make check` (`TestMicrosoftWriteReplay`, 252 exchanges);
  - an FM meeting from Outlook.com to the throwaway Gmail made exactly one
    invitation, one update and one cancellation there; the throwaway's FM
    invitation to Outlook.com, accepted and then declined in the dev maild
    from its message, sent one acceptance and one decline, through
    Outlook, with nothing in maild's outbox.

  Found and fixed on the way:
  - an edit made while its object's put was in flight was lost (DAV
    too): the change now goes on from the version the put left;
  - exceptions had Outlook's own `iCalUId`, so their series showed them
    twice; outside invitations had Outlook's wrapped `iCalUId`, so their
    mail did not match the calendar's copy;
  - the fake's guesses replaced by what Outlook does (all-day times,
    exceptions kept or dropped, photos not deletable, declined
    invitations removed; pim.md, Microsoft Graph).

  bketelsen@gmail.com is an alias of the Outlook.com account, so Outlook
  invites nobody at it; the throwaway stood in, as the user chose. An
  editor that offers Outlook calendars one reminder, and hides a photo's
  removal for Outlook contacts, are Later.
- **Done when:** the user's Outlook.com calendar and contacts show in
  Frostmail, and edits from either side reach the other within a pass,
  with clean verifies. An invitation between the user's Outlook.com and
  Gmail accounts gets exactly one invitation, update and cancellation
  each.

## Phase 4 — maild and mailctl on Windows (medium) — built

- Per-OS files ([ADR-0038](../adr/0038-windows-as-a-second-platform.md)):
  - the named pipe with its DACL and client SID check;
  - Windows paths;
  - the DPAPI secret store;
  - embedded tzdata and the local zone's IANA name;
  - autostart, and maild's side of the notifier.
- Test helpers that run on Windows (`rpctest`, temp dirs, sockets).
- A Windows CI job: `go vet` and `go test ./...` on `windows-latest`. The
  Linux jobs also cross-compile for Windows.
- **Done when:** the Windows job passes the Go suite, and on one of the
  user's Windows machines maild syncs the Outlook.com and Gmail accounts,
  which `mailctl ls` and `mailctl show` read.
- **Built (2026-10-16):** the named pipe (go-winio: a DACL for the user's
  SID alone, remote clients refused, each client's SID checked) in
  `rpcserver` and `api.Dial`; `%LOCALAPPDATA%\Frostmail` paths and the
  per-user pipe in `config`; the DPAPI-sealed secrets file; embedded
  tzdata and `calendar.LocalZone` (the registry's zone through the Windows
  table); `maild -autostart on|off` (the Run key), a log file, and a GUI
  build (`make build-windows`); maild's side of the notifier (one JSON
  operation per run of `frostmail-notify.exe`); `rpctest.SocketPath`; the
  Windows CI job and a Windows vet in `make verify`; `dev/windows/vm.sh`
  for an incus Windows 11 VM (`frostmail-win11`), where the whole Go
  suite passes.

  Found on the way:
  - Go's rule-based zone periods end the last day of a leap year before
    it begins (Go 1.27, with the slim tzdata Go embeds and reads on
    Windows), so `VTimezone`'s walk never ended: any event written in a
    zone would have hung maild on Windows. The walk steps over that day.
  - Local task positions tie within one clock tick, which Windows' clock
    makes common: ties now put the later task first, as intended.
  - The parts cache's path check takes `filepath.IsLocal`, which on
    Windows also refuses rooted, drive-relative and device names.
  - The pipe's client check impersonates the client to read its token:
    opening the client's process fails across logon sessions (mailctl
    over SSH, maild in the desktop). Clients connect at the
    identification level, since go-winio dials anonymously by default.

  Evidence, in `frostmail-win11`: the Go suite passes (43 packages);
  `maild.exe` (the GUI build) runs in the desktop session from its Run
  key's path, with the default paths and DPAPI-sealed secrets, and a
  second maild exits; the user's Outlook.com account, signed in read-only,
  syncs its twelve folders, which `mailctl ls` and `mailctl show` read
  over SSH from another logon session. The Gmail half waits for Phase 5's
  trial, as the user chose; the Windows CI job proves itself on the PR.

## Phase 5 — The app on Windows — moved to plan 0015

Moved on 2026-11-13. This phase was written for the Tauri app, which
[ADR-0054](../adr/0054-draw-the-desktop-app-natively-with-mygo-and-frostui.md)
replaced with a native Go app and
[PR #300](https://github.com/frostyard/frostmail/pull/300) removed. The
native app's Windows build, its installer and `frostmail-notify.exe` are
plan 0015's [Phase 9](0015-mygo-desktop.md#phase-9--packaging-and-ci-m),
and its reader's hostile-mail suite on WebView2 is plan 0015's Phase 4.
What this phase still asked for is in Phase 9 now: after the parity gate
([#253](https://github.com/frostyard/frostmail/issues/253)), a clean
install from the installer on one of the user's Windows machines reads,
sends and edits all three of the user's test accounts, and a reminder and
a new-mail notification arrive with the app closed.

The record of the Tauri app on Windows, as it was kept until then:

- Built ([desktop.md](../design/desktop.md#windows)): maild's data
  moved into `%LOCALAPPDATA%\Frostmail\Data`, out of the per-user install
  directory Tauri's installer uses; the notifier (`app/notify`), whose
  clicks are `frostmail-toast:` URIs it handles itself; the Windows
  config (`tauri.windows.conf.json`: CSP, NSIS per user, sidecars) and
  the installer hooks; WebView2's `http://tauri.localhost` origin in the
  navigation guard and its `http://mailpart.localhost` parts; the
  harness on msedgedriver; and CI's Windows app job, which builds the
  installer and runs hostile, links, smoke and remote on WebView2, as
  well as the window chrome and the keyboard map
  (`app/e2e/window.e2e.ts`).
  Checked in `frostmail-win11` with a local MinGW build: toasts show,
  replace and go under the AppUserModelID, a reminder carries Snooze and
  Dismiss, Windows hands `frostmail-toast:` URIs to the notifier verbatim,
  and Dismiss reaches maild over the pipe; the app reads the Outlook.com
  account over the pipe, and the CSP admits `http://mailpart.localhost`
  and blocks loopback and `mailpart:`.

  Trial in `frostmail-win11` (2026-10-16), with the CI installer and the
  user's Outlook.com account, made read-write: installing, upgrading over
  a running install and uninstalling did what the hooks say; the app read
  the account, sent from its compose window (to Sent and back to the
  Inbox), and marked read, flagged and archived, which `mailctl verify`
  found on the server. With the app closed, a new message raised a toast
  whose click started the app on it, and a Remind Me reminder raised its
  "Reminder:" toast. That run found the deadlock of windows opened from
  synchronous commands.

  Then, with the user's consent to Graph and their Gmail and iCloud
  accounts signed in: the app read all three; iCloud and Gmail sent
  through maild; on each, a contact was added, edited and deleted and an
  event added, renamed and deleted, which `mailctl verify` found on the
  Outlook.com and iCloud servers (Gmail's first sync of 690,000 messages
  had not finished, and verify waits for it). With the app closed, an
  Outlook.com event's reminder raised its toast on time; Snooze, through
  the `frostmail-toast:` URI a click sends, cleared it in maild, which
  withdrew the toast and showed it again ten minutes later; Dismiss
  cleared it for good. New mail on iCloud and Gmail raised toasts too.
  Gmail's sign-in found that the account form showed its error out of
  sight. Left: the clean install on one of the user's machines.

## Phase 6 — Trial and hand-off — moved to issue #320

The trial never started. It moved on 2026-11-13 to issue
[#320](https://github.com/frostyard/frostmail/issues/320), with its steps
(a week of the user's own use, then the friend's Hotmail account with a
short guide) and its "Done when": the friend has read, sent and edited his
calendar and contacts on Frostmail for a week without data loss.

## Setup for the user (Phase 1, done 2026-10-15)

Register Frostmail with Microsoft once. Its client ID ships in maild, so
nobody else has to:

1. Sign in at [entra.microsoft.com](https://entra.microsoft.com) with a
   Microsoft account. If it has no directory, a free Azure account
   creates one ("Default Directory"); registering an app costs nothing.
2. **App registrations → New registration:** name `Frostmail`; supported
   account types "Accounts in any organizational directory and personal
   Microsoft accounts"; redirect URI platform "Public client/native
   (mobile & desktop)" with `http://localhost`.
3. **Authentication:** "Allow public client flows" set to Yes. Add no
   client secret.
4. **API permissions** (delegated, Microsoft Graph): `offline_access`,
   `openid`, `email`, `User.Read`, `IMAP.AccessAsUser.All`, `SMTP.Send`,
   `Calendars.ReadWrite`, `Contacts.ReadWrite`. Personal accounts consent
   at sign-in, so these mainly document what Frostmail asks for.
5. Copy the **Application (client) ID** from Overview.

## Later / ideas

- macOS (ADR-0038 left the seams for it).
- Hiding Outlook's own folders (Outbox, Sync Issues and its children),
  which Exchange's IMAP lists like any other.
- Work and school Microsoft 365 accounts: tenant admin consent, SMTP AUTH
  or Graph `sendMail`, publisher verification.
- Microsoft To Do lists and tasks over Graph.
- Signed installers and automatic updates.
- Windows on arm64.

## Open questions

- **Reaching a Windows machine from the planner's side:** answered
  2026-10-16: an incus Windows 11 VM on the user's machine, reached over
  SSH with a dedicated key (`dev/windows/vm.sh`); the incus agent's
  `exec` does not work there yet (its vsock server never starts).

## References

- Implements: [ADR-0038](../adr/0038-windows-as-a-second-platform.md),
  [ADR-0039](../adr/0039-microsoft-accounts-over-imap-smtp-and-graph.md),
  [ADR-0040](../adr/0040-graph-events-and-contacts-as-derived-sources.md)
- Shapes: [design/accounts.md](../design/accounts.md),
  [design/pim.md](../design/pim.md),
  [design/sync.md](../design/sync.md),
  [design/desktop.md](../design/desktop.md),
  [design/testing.md](../design/testing.md)
