-- Copies of new events, contacts and tasks whose creation failed for good
-- (ADR-0080), kept until the user dismisses each or removes the account.
-- They stand apart from collections, objects and pim_ops: nothing sends,
-- syncs or edits them.
CREATE TABLE kept_copies (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- never reused: a dismissal names one copy
  account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  collection TEXT NOT NULL, -- the calendar's, address book's or task list's name then
  kind       TEXT NOT NULL CHECK (kind IN ('event', 'contact', 'task')),
  title      TEXT NOT NULL,
  date       TEXT NOT NULL, -- an event's start (as events.start_at) or a task's due date, or ''
  reason     TEXT NOT NULL, -- the last error
  source     BLOB NOT NULL, -- iCalendar, or a contact's vCard
  kept_at    TEXT NOT NULL
) STRICT;
