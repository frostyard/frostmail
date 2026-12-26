-- Delete a draft on SMTP acceptance only if it still has the content sent.
-- Rows queued before this migration have no recorded draft version.
ALTER TABLE outbox ADD COLUMN draft_version TEXT;

-- Keep the Drafts copy's stable identity separate from the submission's
-- Message-ID. For existing rows, NULL falls back to msgid_hdr.
ALTER TABLE outbox ADD COLUMN draft_msgid_hdr TEXT;
