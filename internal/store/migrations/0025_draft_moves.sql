-- A lost draft.move reply can be recovered without applying the edit twice.
CREATE TABLE draft_moves (
  old_id INTEGER PRIMARY KEY,
  new_id INTEGER NOT NULL REFERENCES drafts (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX draft_moves_destination ON draft_moves (new_id);
