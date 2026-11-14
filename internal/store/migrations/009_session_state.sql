-- A run records who it acts for (owner, member or guest), as does a queued
-- message. Earlier runs acted for the owner, except those answering a
-- reply-once address, which only guest and inline requests use.
ALTER TABLE runs ADD COLUMN role TEXT NOT NULL DEFAULT 'owner';
UPDATE runs SET role = 'guest'
WHERE id IN (SELECT run_id FROM client_deliveries WHERE type = 'run' AND reply_once = 1);
ALTER TABLE session_inputs ADD COLUMN role TEXT NOT NULL DEFAULT '';
UPDATE session_inputs SET role = 'guest' WHERE reply_once = 1;
