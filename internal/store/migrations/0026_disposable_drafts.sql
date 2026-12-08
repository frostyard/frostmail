-- Only a newly created, untouched Compose draft can be discarded on close.
-- Treat existing rows as saved, including drafts moved by an earlier build.
ALTER TABLE drafts ADD COLUMN disposable INTEGER NOT NULL DEFAULT 0 CHECK (disposable IN (0, 1));
