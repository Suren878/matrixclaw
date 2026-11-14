-- A memory entry gets the one-line description the prompt's index shows and
-- the time a run last read it; memory_fts searches the entries.
ALTER TABLE memories ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN used_at TEXT NOT NULL DEFAULT '';

CREATE VIRTUAL TABLE memory_fts USING fts5(id UNINDEXED, key, description, content, tokenize = 'unicode61');
INSERT INTO memory_fts(id, key, description, content) SELECT id, key, description, content FROM memories;

CREATE TRIGGER memories_search_insert AFTER INSERT ON memories BEGIN
    INSERT INTO memory_fts(id, key, description, content) VALUES (new.id, new.key, new.description, new.content);
END;

CREATE TRIGGER memories_search_update AFTER UPDATE OF key, description, content ON memories BEGIN
    DELETE FROM memory_fts WHERE id = old.id;
    INSERT INTO memory_fts(id, key, description, content) VALUES (new.id, new.key, new.description, new.content);
END;

CREATE TRIGGER memories_search_delete AFTER DELETE ON memories BEGIN
    DELETE FROM memory_fts WHERE id = old.id;
END;
