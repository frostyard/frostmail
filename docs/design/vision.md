# Product vision

Status: Approved by the product owner on 2026-12-09. The merged pull request
that adds this file is the approval record.

## Who it serves

Frostmail is for people who manage several mail accounts on Linux or Windows and feel at home in Apple Mail. It brings their inboxes into one window, with calendars, contacts, and tasks close at hand. Recent mail stays on the computer, so people can read and search it offline. Opening a message keeps remote images and trackers blocked.

## What they should be able to do

People should be able to start a reply, realize they’re using the wrong account, and switch senders with their words and attachments intact. Someone with an ordinary Gmail account should eventually be able to sign in without creating developer credentials. Both are goals for the experience Frostmail should deliver.

## Scope

Apple Mail guides how Frostmail feels. When we consider a feature, we should be able to name the person it helps and the task it makes easier.

## References

- [README](../../README.md): what Frostmail does today and how to install it.
- [ADR-0038](../adr/0038-windows-as-a-second-platform.md): Windows as a
  second platform.
- [ADR-0016](../adr/0016-sync-a-window-of-recent-mail.md): the window of
  recent mail kept on the computer.
- [ADR-0005](../adr/0005-html-mail-rendering.md): HTML mail in a sandboxed
  frame, with remote content blocked.
- [ADR-0020](../adr/0020-one-window-for-mail-calendar-people-and-tasks.md):
  one window for mail, calendar, people and tasks.
- [ADR-0011](../adr/0011-sign-in-and-credentials.md): Gmail sign-in today
  uses the user's own OAuth client or an app password.
- [Compose UI](../specs/compose-ui.md): which account a new message is
  from today; [#495](https://github.com/frostyard/frostmail/issues/495)
  tracks choosing it.
- [Mail.app parity](../specs/parity.md): Frostmail's features against
  Apple Mail's.
