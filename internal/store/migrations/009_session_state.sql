-- A run records who it acts for (owner, member or guest), as does a queued
-- message. Earlier runs acted for the owner, except those answering a
-- reply-once address, which only guest and inline requests use.
ALTER TABLE runs ADD COLUMN role TEXT NOT NULL DEFAULT 'owner';
UPDATE runs SET role = 'guest'
WHERE id IN (SELECT run_id FROM client_deliveries WHERE type = 'run' AND reply_once = 1);
ALTER TABLE session_inputs ADD COLUMN role TEXT NOT NULL DEFAULT '';
UPDATE session_inputs SET role = 'guest' WHERE reply_once = 1;

-- The version of each file a session last read or wrote, so the file tools
-- still know it after a restart; it goes with its session.
CREATE TABLE session_files (
    session_id TEXT NOT NULL,
    path TEXT NOT NULL,
    size INTEGER NOT NULL,
    hash INTEGER NOT NULL,
    seen_at TEXT NOT NULL,
    PRIMARY KEY (session_id, path),
    FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
) WITHOUT ROWID;
