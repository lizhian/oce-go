CREATE TABLE sources (
    hash TEXT PRIMARY KEY, size INTEGER NOT NULL, body BLOB NOT NULL
) WITHOUT ROWID;
-- IDs are never reused. A stale native record cannot refer to a new file.
CREATE TABLE blobs (
    id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE NOT NULL,
    path TEXT NOT NULL, source TEXT REFERENCES sources(hash), size INTEGER NOT NULL,
    kind TEXT NOT NULL, language TEXT NOT NULL, last_seen INTEGER NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('pending','ready','error','deleting')),
    retries INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '',
    updated INTEGER NOT NULL, path_pending INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX blobs_status ON blobs(status,updated);
CREATE INDEX blobs_seen ON blobs(last_seen);
CREATE INDEX blobs_sources ON blobs(source);
CREATE TABLE chains(id TEXT PRIMARY KEY, version INTEGER NOT NULL, updated INTEGER NOT NULL);
CREATE TABLE chain_members (
    chain TEXT REFERENCES chains(id) ON DELETE CASCADE,
    name TEXT NOT NULL, PRIMARY KEY(chain,name)
) WITHOUT ROWID;
CREATE INDEX members_name ON chain_members(name);
CREATE TABLE generations (
    id TEXT PRIMARY KEY, config TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 0,
    created INTEGER NOT NULL, state TEXT NOT NULL
);
CREATE UNIQUE INDEX active_generation ON generations(active) WHERE active=1;
CREATE TABLE chunks (hash TEXT PRIMARY KEY, content TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE blob_chunks (
    gen TEXT REFERENCES generations(id) ON DELETE CASCADE,
    file_id INTEGER REFERENCES blobs(id) ON DELETE CASCADE,
    id TEXT NOT NULL, hash TEXT NOT NULL REFERENCES chunks(hash), start INTEGER NOT NULL,
    end INTEGER NOT NULL, PRIMARY KEY(gen,id)
) WITHOUT ROWID;
CREATE INDEX file_chunks ON blob_chunks(gen,file_id,start);
CREATE INDEX chunk_references ON blob_chunks(hash);
CREATE TABLE symbol_occurrences (
    gen TEXT NOT NULL, symbol TEXT NOT NULL, endpoint INTEGER NOT NULL, chunk_id TEXT NOT NULL,
    file_id INTEGER NOT NULL, PRIMARY KEY(gen,symbol,chunk_id),
    FOREIGN KEY(gen,chunk_id) REFERENCES blob_chunks(gen,id) ON DELETE CASCADE
) WITHOUT ROWID;
CREATE INDEX symbols_chunk ON symbol_occurrences(gen,chunk_id);
CREATE TABLE model_credentials (
    id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, model TEXT,
    key_hash TEXT NOT NULL, config TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
    UNIQUE(kind,model,key_hash)
);
CREATE TABLE metrics (
    id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, kind TEXT NOT NULL, data TEXT NOT NULL
);
CREATE INDEX metrics_window ON metrics(kind,ts);
