-- Track the mail handoff separately from the calendar's PARTSTAT. Keep the
-- record even when Undo Send removes its outbox row, or a later answer
-- supersedes it. Outbox IDs are never reused.
CREATE TABLE invitation_replies (
  outbox_id     INTEGER PRIMARY KEY,
  account_id    INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  uid           TEXT NOT NULL,
  recurrence_id TEXT NOT NULL,
  organizer     TEXT NOT NULL,
  attendee      TEXT NOT NULL,
  answer        TEXT NOT NULL,
  undone        INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX invitation_replies_target ON invitation_replies
  (account_id, uid, recurrence_id, organizer, attendee, outbox_id);
