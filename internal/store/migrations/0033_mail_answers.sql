-- Answers the user gave to an invitation from its mail, one row for each,
-- so that the mail can say so when it is opened again. By the message's
-- row, for that mail alone: no other copy of it and no other mail about the
-- meeting. outbox_id is the reply maild mailed for the answer; NULL when
-- the server tells the organizer, or nothing was sent.
CREATE TABLE mail_answers (
  id          INTEGER PRIMARY KEY,
  message_id  INTEGER NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
  answer      TEXT NOT NULL,
  answered_at TEXT NOT NULL,
  outbox_id   INTEGER
) STRICT;
CREATE INDEX mail_answers_message ON mail_answers (message_id, id);
