-- What calendar reconciliation removed, for comparing to older invitations.
-- Keep only the highest removed sequence for each meeting and occurrence.
CREATE TABLE removed_event_versions (
  account_id    INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  uid           TEXT NOT NULL,
  recurrence_id TEXT NOT NULL,
  organizer     TEXT NOT NULL,
  sequence      INTEGER NOT NULL,
  start_at      TEXT NOT NULL,
  end_at        TEXT NOT NULL,
  PRIMARY KEY (account_id, uid, recurrence_id, organizer)
) STRICT, WITHOUT ROWID;

-- Versions whose sequence Frostmail changed. An echoed copy can arrive
-- under a different href or ETag, so this is keyed by version, not object.
CREATE TABLE local_event_versions (
  account_id    INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  uid           TEXT NOT NULL,
  recurrence_id TEXT NOT NULL,
  organizer     TEXT NOT NULL,
  sequence      INTEGER NOT NULL,
  start_at      TEXT NOT NULL,
  end_at        TEXT NOT NULL,
  PRIMARY KEY (account_id, uid, recurrence_id, organizer, sequence, start_at, end_at)
) STRICT, WITHOUT ROWID;
