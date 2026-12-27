-- An accepted create stays in the existing row until its read-back is stored.
-- The recorded answer makes replay read-only for the completed POST.
ALTER TABLE pim_ops ADD COLUMN answer_json TEXT NOT NULL DEFAULT '';
