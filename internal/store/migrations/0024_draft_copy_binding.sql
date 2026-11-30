-- A draft's server copy is a UID within 1 UIDVALIDITY of 1 mailbox
-- (ADR-0065). maild deletes a replaced or discarded copy only in that
-- mailbox and only while the server keeps that UIDVALIDITY; a copy saved
-- before this migration has neither, and maild never deletes it by its
-- UID alone.
ALTER TABLE drafts ADD COLUMN server_mailbox INTEGER REFERENCES mailboxes (id) ON DELETE SET NULL;
ALTER TABLE drafts ADD COLUMN server_uidvalidity INTEGER CHECK (server_uidvalidity > 0);

-- A moved draft's old ID names its new draft, so that a caller whose
-- draft.move reply was lost can call it again (ADR-0065). The row goes
-- with the new draft.
CREATE TABLE draft_moves (
  old_id INTEGER PRIMARY KEY,
  new_id INTEGER NOT NULL REFERENCES drafts (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX draft_moves_new ON draft_moves (new_id);
