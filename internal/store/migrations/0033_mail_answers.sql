-- The last answer the user gave to an invitation from its mail, so that the
-- mail can say so when it is opened again. By the message's row, for that
-- mail alone: no other copy of it and no other mail about the meeting.
CREATE TABLE mail_answers (
  message_id  INTEGER PRIMARY KEY REFERENCES messages (id) ON DELETE CASCADE,
  answer      TEXT NOT NULL,
  answered_at TEXT NOT NULL,
  -- The reply maild mails for it, NULL when it mails none. Sent replies
  -- keep their outbox row; one that is cancelled, superseded or dismissed
  -- loses it, and the mail no longer tells of the answer.
  outbox_id   INTEGER REFERENCES outbox (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX mail_answers_outbox ON mail_answers (outbox_id);
