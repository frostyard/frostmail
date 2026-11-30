-- A moved draft's old ID names the draft that holds its content now, so
-- that a caller whose draft.move reply was lost can call it again and get
-- that draft (ADR-0065). The row goes with that draft.
CREATE TABLE draft_moves (
  old_id INTEGER PRIMARY KEY,
  new_id INTEGER NOT NULL REFERENCES drafts (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX draft_moves_new ON draft_moves (new_id);
