# Documentation

Docs are split by the question they answer (frostyard/core ADR-0025):

| Directory | Question | Contents |
| --- | --- | --- |
| [adr/](adr/) | **Why** did we choose this? | Architecture Decision Records; immutable once accepted |
| [design/](design/) | **How** does it fit together? | Living documents describing the current architecture |
| [specs/](specs/) | **What exactly** is the contract? | Precise, testable interface definitions |
| [plans/](plans/) | **When/in what order** do we build? | Milestone plans with "done when" outcomes |
| [tasks/](tasks/) | **What does the executor do next?** | Task cards for the local executor model ([agent workflow](design/agent-workflow.md)) |

Org-wide decisions that bind this repository: [org-adrs.md](org-adrs.md).

## Index

ADRs and dated plans record the decisions made at the time. The design and
spec sections describe the current app.

### Decisions (ADRs)

- [0001 — Record architecture decisions](adr/0001-record-architecture-decisions.md)
- [0002 — A headless daemon with thin clients](adr/0002-daemon-and-thin-clients.md)
- [0003 — SQLite store with a single writer and a durable event log](adr/0003-sqlite-store.md)
- [0004 — Fork go-imap for Gmail extensions](adr/0004-go-imap-fork.md)
- [0005 — Render HTML mail in a sandboxed iframe under a strict CSP](adr/0005-html-mail-rendering.md)
- [0006 — Development environment: host engine, nsl app toolchain, incus mail server](adr/0006-development-environment.md)
- [0007 — A YAML IDL generates the RPC contract](adr/0007-rpc-contract.md)
- [0008 — Claude plans and verifies; a local model executes task cards](adr/0008-local-executor-workflow.md)
- [0009 — Build the app as a thin client over live views](adr/0009-ui-architecture.md)
- [0010 — maild owns drafts and the outbox; the app edits them](adr/0010-compose-and-send.md)
- [0011 — maild signs in with the user's own OAuth client and keeps secrets in the Secret Service](adr/0011-sign-in-and-credentials.md)
- [0012 — Gmail is synced as one store with labels as memberships](adr/0012-gmail-labels-as-memberships.md)
- [0013 — The app installs as a local Flatpak; maild stays on the host](adr/0013-app-as-a-local-flatpak.md)
- [0014 — Images reach the reader's frame as data: URLs](adr/0014-images-embedded-in-the-reader-frame.md)
- [0015 — Use a Frostyard mail icon](adr/0015-use-a-frostyard-mail-icon.md)
- [0016 — Sync a window of recent mail](adr/0016-sync-a-window-of-recent-mail.md)
- [0017 — Sync contacts, calendars and tasks with CardDAV, CalDAV and Google Tasks](adr/0017-sync-contacts-calendars-and-tasks.md)
- [0018 — Keep each contact, event and task as the server sent it](adr/0018-keep-contacts-events-and-tasks-as-sent.md)
- [0019 — Answer invitations through the server's scheduling, else by mail](adr/0019-answer-invitations-through-the-server.md)
- [0020 — One window for mail, calendar, people and tasks](adr/0020-one-window-for-mail-calendar-people-and-tasks.md)
- [0021 — Run task cards with Codex](adr/0021-run-task-cards-with-codex.md)
- [0022 — Mail the reply the server will not send](adr/0022-mail-the-reply-the-server-will-not-send.md)
- [0023 — One condition language for smart mailboxes and rules](adr/0023-one-condition-language-for-smart-mailboxes-and-rules.md)
- [0024 — Rules run in maild on new mail](adr/0024-rules-run-in-maild-on-new-mail.md)
- [0025 — maild keeps Send Later, Remind Me and Undo Send](adr/0025-maild-keeps-send-later-remind-me-and-undo-send.md)
- [0026 — Preferences live in maild](adr/0026-preferences-live-in-maild.md)
- [0027 — Unsubscribe with one click through the sender's server](adr/0027-unsubscribe-with-one-click.md)
- [0028 — Mute and block are maild's; Undo is the app's](adr/0028-mute-and-block-in-maild-undo-in-the-app.md)
- [0029 — Show no mail categories](adr/0029-show-no-mail-categories.md)
- [0030 — Edit contacts and events as patches, and re-apply a refused change](adr/0030-edit-contacts-and-events-as-patches.md) (Accepted; superseded in part by [0088](adr/0088-match-vcard-rows-when-a-contact-list-shrinks.md) for shrinking contact lists)
- [0031 — Edit a recurring event in three scopes](adr/0031-edit-a-recurring-event-in-three-scopes.md)
- [0032 — Undo restores what a change replaced](adr/0032-undo-restores-what-a-change-replaced.md)
- [0033 — Write new events with their zone's VTIMEZONE](adr/0033-write-new-events-with-their-zones-vtimezone.md)
- [0034 — Invite from the organizer's copy, and ask before telling invitees](adr/0034-invite-from-the-organizers-copy-and-ask-before-telling-invitees.md)
- [0035 — Invite through the provider's scheduling, and confirm before it sends](adr/0035-invite-through-the-providers-scheduling.md)
- [0036 — Links in the reader's frame open as new-window requests](adr/0036-reader-links-open-as-new-window-requests.md)
- [0037 — Fetch what the reader shows, and prefetch it](adr/0037-fetch-what-the-reader-shows.md)
- [0038 — Windows is a second platform, with maild and the app as on Linux](adr/0038-windows-as-a-second-platform.md) (Superseded by [0072](adr/0072-build-the-desktop-app-only-for-linux.md))
- [0039 — Microsoft accounts: mail over IMAP and SMTP, contacts and calendars over Graph](adr/0039-microsoft-accounts-over-imap-smtp-and-graph.md)
- [0040 — Store Graph's events and contacts as iCalendar and vCard derived from its JSON](adr/0040-graph-events-and-contacts-as-derived-sources.md)
- [0041 — maild runs as a lodge app](adr/0041-maild-runs-as-a-lodge-app.md) (Superseded by [0076](adr/0076-remove-the-server-build.md))
- [0042 — Agents get calendar, task and contact tools](adr/0042-agents-get-calendar-task-and-contact-tools.md) (Superseded by [0076](adr/0076-remove-the-server-build.md))
- [0043 — Finish an OAuth sign-in with a pasted address when the browser cannot reach maild](adr/0043-finish-a-sign-in-with-a-pasted-address.md)
- [0044 — On a server, maild seals its secrets file with a key from a systemd credential](adr/0044-seal-the-servers-secrets-with-a-systemd-credential.md) (Superseded in part by [0076](adr/0076-remove-the-server-build.md) for the packaged service; the sealed store remains)
- [0045 — The desktop app builds as a Flatpak in CI](adr/0045-the-desktop-app-builds-as-a-flatpak-in-ci.md)
- [0046 — The desktop Flatpak carries its own maild; lodge is a connection the user chooses](adr/0046-the-desktop-flatpak-carries-its-own-maild.md) (Superseded in part by [0075](adr/0075-use-only-the-local-mail-daemon.md) for the desktop app’s server connection and by [0083](adr/0083-drop-the-flatpaks-home-permission.md) for home access and the move note)
- [0047 — The .deb makes the secrets key at first start](adr/0047-make-the-secrets-key-at-first-start.md) (Superseded by [0076](adr/0076-remove-the-server-build.md))
- [0048 — Tag each release on its tested candidate's commit](adr/0048-tag-each-release-on-its-tested-candidates-commit.md) (Superseded in part by [0076](adr/0076-remove-the-server-build.md) for the server package; the Flatpak release gate remains)
- [0049 — Record problems in the local journal](adr/0049-record-problems-in-the-local-journal.md)
- [0050 — Warn when the provider's sender checks fail](adr/0050-warn-when-the-providers-sender-checks-fail.md) (Accepted)
- [0051 — maild erases old Trash and Junk mail when the user asks](adr/0051-erase-old-trash-and-junk-when-the-user-asks.md) (Accepted)
- [0052 — Ctrl+F finds in the message shown](adr/0052-find-in-the-message-shown.md) (Accepted)
- [0053 — Reply quotes the selected text, as plain text](adr/0053-reply-quotes-the-selected-text.md) (Accepted)
- [0054 — Draw the desktop app natively with MyGo and frostui](adr/0054-draw-the-desktop-app-natively-with-mygo-and-frostui.md) (Superseded by 0063)
- [0055 — maild streams its background activity as typed entries with no free text](adr/0055-maild-streams-its-activity-as-typed-entries.md) (Accepted)
- [0056 — Filter mailto links before opening them](adr/0056-filter-mailto-links-before-opening-them.md)
- [0057 — Name cached draft images on Lodge's content route](adr/0057-name-cached-draft-images-on-lodges-content-route.md) (Superseded by [0076](adr/0076-remove-the-server-build.md))
- [0058 — Pin MyGo's quote-depth fix from the owner's fork](adr/0058-pin-mygo-quote-depth-from-the-owners-fork.md) (Accepted)
- [0059 — Add a published event from mail as the user's own event](adr/0059-add-a-published-event-from-mail-as-the-users-own.md) (Proposed)
- [0060 — Close to the tray is an opt-in setting; the tray icon shows while the app runs](adr/0060-close-to-the-tray-is-an-opt-in-setting.md) (Accepted)
- [0061 — Share the mail client with NSGo](adr/0061-share-the-mail-client-with-nsgo.md) (Accepted; superseded by 0066, 0068 and 0069)
- [0062 — Give the NSGo client the Frostyard look from the shared kit](adr/0062-give-the-nsgo-client-the-frostyard-look-from-the-shared-kit.md) (Accepted; superseded by 0066, 0068 and 0069)
- [0063 — Make the NSGo client the only client](adr/0063-make-the-nsgo-client-the-only-client.md) (Accepted; superseded for the Linux desktop by 0066, for Lodge by 0068 and for Windows by 0069)
- [0064 — Attach the candidate's Windows installer to each release](adr/0064-attach-the-candidates-windows-installer-to-each-release.md) (Superseded by [0072](adr/0072-build-the-desktop-app-only-for-linux.md))
- [0065 — Delete a draft's server copy only when its content proves it](adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md) (Accepted)
- [0066 — Draw the desktop app in a Wails window](adr/0066-draw-the-desktop-app-in-a-wails-window.md) (Accepted)
- [0067 — The Flatpak takes the Wails client's UI as built files](adr/0067-the-flatpak-takes-the-ui-as-built-files.md) (Accepted)
- [0068 — Serve the React UI as Lodge's mail app](adr/0068-serve-the-react-ui-as-lodges-mail-app.md) (Superseded by [0076](adr/0076-remove-the-server-build.md))
- [0069 — Make the Wails client the Windows desktop app](adr/0069-make-the-wails-client-the-windows-desktop-app.md) (Superseded by [0072](adr/0072-build-the-desktop-app-only-for-linux.md))
- [0070 — Read the web view out of Wails' window on Windows](adr/0070-read-the-web-view-out-of-wails-window-on-windows.md) (Superseded by [0072](adr/0072-build-the-desktop-app-only-for-linux.md))
- [0071 — Give every web view a proxy that sends nothing on](adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md) (Accepted)
- [0072 — Build the desktop app only for Linux](adr/0072-build-the-desktop-app-only-for-linux.md) (Accepted)
- [0073 — Own the web UI primitives](adr/0073-own-the-web-ui-primitives.md) (Accepted)
- [0074 — Own the local mail runtime](adr/0074-own-the-local-mail-runtime.md) (Accepted)
- [0075 — Use only the local mail daemon](adr/0075-use-only-the-local-mail-daemon.md) (Accepted; superseded in part by [0085](adr/0085-leave-a-retired-server-from-the-window.md) for how the user leaves the old server selection)
- [0076 — Remove the server build](adr/0076-remove-the-server-build.md) (Accepted; superseded in part by [0085](adr/0085-leave-a-retired-server-from-the-window.md) for how the user leaves the old server selection)
- [0077 — Sync outbox handoffs to disk](adr/0077-sync-outbox-handoffs-to-disk.md) (Proposed)
- [0078 — Follow the organizer's changes to a meeting](adr/0078-follow-the-organizers-changes-to-a-meeting.md) (Proposed)
- [0079 — Scope mail actions to the conversation in its mailbox](adr/0079-scope-mail-actions-to-the-conversation-in-its-mailbox.md) (Proposed)
- [0080 — Keep a copy of an item that was not saved](adr/0080-keep-a-copy-of-an-item-that-was-not-saved.md) (Proposed)
- [0081 — Refuse a save over a value the editor did not show](adr/0081-refuse-a-save-over-a-value-the-editor-did-not-show.md) (Proposed)
- [0082 — Keep evidence of a removed meeting version](adr/0082-keep-evidence-of-a-removed-meeting-version.md) (Proposed)
- [0083 — Drop the Flatpak's home permission](adr/0083-drop-the-flatpaks-home-permission.md) (Accepted)
- [0084 — Take compose file drops through GTK](adr/0084-take-compose-file-drops-through-gtk.md) (Proposed)
- [0085 — Leave a retired server from the window](adr/0085-leave-a-retired-server-from-the-window.md) (Proposed)
- [0086 — Budget attachments for the SMTP account](adr/0086-budget-attachments-for-the-smtp-account.md) (Proposed)
- [0087 — Show full width on request](adr/0087-show-full-width-on-request.md) (Proposed)
- [0088 — Match vCard rows when a contact list shrinks](adr/0088-match-vcard-rows-when-a-contact-list-shrinks.md) (Proposed)
- [0089 — Install Frostmail Dev beside Frostmail](adr/0089-separate-the-development-flatpak.md) (Proposed)
- [0090 — Read attached mail in the desktop reader](adr/0090-read-attached-mail-in-the-desktop-reader.md) (Proposed)
- [0091 — Bound the tree of a mail's HTML](adr/0091-bound-the-tree-of-a-mails-html.md) (Proposed)

### Design

- [Product vision](design/vision.md): intended users, experience and scope
- [Overview](design/overview.md): the entry point
- [Storage](design/storage.md)
- [Sync engine](design/sync.md)
- [Message rendering](design/rendering.md)
- [Drafts and sending](design/send.md)
- [Accounts, sign-in and providers](design/accounts.md)
- [Running on the desktop](design/desktop.md)
- [Contacts, calendars and tasks](design/pim.md)
- [Write states for contacts, events and tasks](design/calendar-write-states.md): what a lost answer or another device's change does to a write; being built
- [Organizing mail](design/organize.md): conditions, smart mailboxes, rules, VIPs, flags, Remind Me (M5)
- [Testing](design/testing.md)
- [Agent workflow](design/agent-workflow.md)

### Specs

- [RPC protocol](specs/rpc-protocol.md): framing, connection setup, events
- [RPC API](specs/rpc-api.md): every method, type and event (generated)
- [Reader UI](specs/ui.md): tokens, layout, behavior and keyboard map
- [Compose UI](specs/compose-ui.md): the compose window, undo toast and outbox
- [Search language](specs/search.md): what the search field accepts
- [Settings UI](specs/settings-ui.md): accounts, signatures and the Google client
- [People, calendar and tasks UI](specs/pim-ui.md): the module bar, the People module, the contact card (M4.5)
- [Mail.app parity](specs/parity.md): every Mail feature, its status and its test (M5)
- [Condition editor and smart mailboxes](specs/organize-ui.md): the editor rules share, the smart mailbox sheet (M5)

### Plans

- [0001 — M0 foundations](plans/0001-m0-foundations.md), with its evidence
- [0002 — Roadmap to Mail.app parity](plans/0002-roadmap.md)
- [0003 — M1 headless read path](plans/0003-m1-headless-read-path.md), done, with its evidence
- [0004 — M2 UI read path](plans/0004-m2-ui-read-path.md), done, with its evidence
- [0005 — M3 compose and send](plans/0005-m3-compose-and-send.md), done, with its evidence
- [0006 — M4 daily driver](plans/0006-m4-daily-driver.md), done, with its evidence
- [0007 — M4.5 people, calendar and tasks](plans/0007-m4.5-people-calendar-tasks.md), done, with its evidence
- [0008 — M5 Mail.app parity](plans/0008-m5-mail-app-parity.md), done, with its evidence
- [0009 — M5.5 edit events and contacts](plans/0009-m5.5-edit-events-and-contacts.md)
- [0010 — M7 Microsoft accounts and Windows](plans/0010-m7-microsoft-and-windows.md): Microsoft interoperability stays; the Windows app work is historical.
- [0011 — M8 Mail in lodge](plans/0011-m8-mail-in-lodge.md)
- [0012 — M8.5 Calendar, tasks and contacts for agents](plans/0012-calendar-tasks-and-contacts-for-agents.md)
- [0013 — M6 The standalone desktop Flatpak](plans/0013-m6-the-standalone-desktop-flatpak.md)
- [0014 — Small features from the nexmail review](plans/0014-small-features-from-the-nexmail-review.md): the sender check, the attachment reminder, snippets, erasing old Trash and Junk
- [0015 — The desktop app in MyGo](plans/0015-mygo-desktop.md): the native desktop app, its window and console, the spikes and the parity gate
- [0016 — A shared look for the NSGo apps](plans/0016-a-shared-look-for-the-nsgo-apps.md): the kit FrostMail, Frostnotes and PocketGo share, the standard window and FrostMail's restyle
- [0017 — NSGo as the only client](plans/0017-nsgo-as-the-only-client.md): from 2 desktop clients to 1 in FrostMail, Frostnotes and PocketGo, and a release of each; accepted in its order and answers (2026-11-24); FrostMail's Phase 2 done on Brian's report of its gate (the plan's Phase 2, The gate, names what it lacks), Phases 3 and 3.5 built and not released, and Phase 3.5's web build removed again by plan 0021's Phase 3 (2026-12-03); Frostnotes (2026-11-25) and PocketGo, retired (2026-11-26), left it
- [0018 — The Windows installer on each release](plans/0018-the-windows-installer-on-each-release.md): cancelled before implementation ([ADR-0072](adr/0072-build-the-desktop-app-only-for-linux.md)).
- [0019 — Prove a draft copy before deleting it](plans/0019-prove-a-draft-copy-before-deleting-it.md): tag every Drafts copy, then delete a copy only when its Message-ID and tag match on the server ([ADR-0065](adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md), Accepted, Brian, 2026-12-02; #449); done (2026-12-04): Phase 1 done (2026-12-02); Phase 2 closed (2026-12-04) without 1 piece of its "Done when" evidence, accepted by Brian's merge of #518 ([the plan's Phase 2 Dovecot check](plans/0019-prove-a-draft-copy-before-deleting-it.md#phase-2-dovecot-check-2026-12-04) names it); #449 stays open for its no-UIDPLUS discard control
- [0020 — The Wails client](plans/0020-the-wails-client.md): the React UI restored, with a Go shell on Wails v3 beside the NSGo client ([ADR-0066](adr/0066-draw-the-desktop-app-in-a-wails-window.md)); its 4 phases are done or closed (2026-12-03): Phase 1 built and merged, Phase 2 closed on Brian's word without its evidence (2026-12-02; the plan's Phase 2 names what is missing), and Phase 3 done (2026-12-02): 12 of its comparison's 15 rows built, and rows 6, 7 and 13 left out on Brian's word; Phase 4 closed on Brian's word without its evidence (2026-12-03; the plan's Phase 4 names what is missing): `v0.13.0` is the first release whose Flatpak holds this client (ADR-0067, merged in #482), and Brian reported that its clean-install gate passed in a fresh VM
- [0021 — Historical web client rollout](plans/0021-the-react-ui-in-lodge.md)
- [0022 — The Wails client on Windows](plans/0022-the-wails-client-on-windows.md): historical record of the retired Windows client and its tests ([ADR-0072](adr/0072-build-the-desktop-app-only-for-linux.md)).

## Conventions

- New docs start from their category's `TEMPLATE.md`.
- A new decision gets a new ADR with the next number; reversing one marks the
  old ADR `Superseded by NNNN` instead of editing it.
- Adding a doc means indexing it here and linking it from related docs.
