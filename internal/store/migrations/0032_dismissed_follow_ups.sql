-- Sent messages the user no longer waits on: thread.awaitingOthers leaves
-- a conversation out while its newest message is one of them. By
-- Message-ID, so that it holds when a message gets a new row (another
-- client moved it, or the server renumbered the mailbox); by row ID for a
-- message without one. The row ID is kept for every message: Undo names the
-- message by it, also when that row is gone.
CREATE TABLE dismissed_follow_ups (
  account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  msgid_hdr  TEXT NOT NULL,    -- '' for a message without a Message-ID
  message_id INTEGER NOT NULL, -- the row that was dismissed; it can be gone
  PRIMARY KEY (account_id, msgid_hdr, message_id)
) STRICT, WITHOUT ROWID;
