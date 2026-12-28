-- kept_copies also tells of edits and deletes that failed, and of changes
-- that have waited long (ADR-0080). Existing rows are of new items.
ALTER TABLE kept_copies ADD COLUMN change TEXT NOT NULL DEFAULT 'create' CHECK (change IN ('create', 'edit', 'delete'));
-- The change that still waits; NULL once it ended. Its row goes with it.
ALTER TABLE kept_copies ADD COLUMN op_id INTEGER REFERENCES pim_ops (id) ON DELETE CASCADE;
-- A dismissed row of a waiting change stays, so that it is not told again.
ALTER TABLE kept_copies ADD COLUMN dismissed INTEGER NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX kept_copies_op ON kept_copies (op_id);
