-- Draft copy identity (plan 0019 P1-S1, ADR-0065): a saved Drafts copy is
-- tagged with a random per-save value, and its path and tag are stored beside
-- its UID. The pending pair records the copy a save is about to APPEND.
ALTER TABLE drafts ADD COLUMN server_path TEXT NOT NULL DEFAULT '';
ALTER TABLE drafts ADD COLUMN server_tag TEXT NOT NULL DEFAULT '';
ALTER TABLE drafts ADD COLUMN pending_path TEXT NOT NULL DEFAULT '';
ALTER TABLE drafts ADD COLUMN pending_tag TEXT NOT NULL DEFAULT '';
