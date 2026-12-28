# Data Model (SQLite)

All schema changes are applied sequentially on startup by `internal/db/db.go` and recorded in `schema_migrations`. Shipped migrations are immutable; new schema changes append the next integer ID.

## Current Schema

```sql
CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_sessions_user_id ON sessions(user_id);

CREATE TABLE workspaces (
    id         TEXT PRIMARY KEY,
    owner_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (length(trim(name)) > 0),
    icon       TEXT NOT NULL DEFAULT '',
    color      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_workspaces_owner_id ON workspaces(owner_id);

CREATE TABLE documents (
    id              TEXT PRIMARY KEY,
    workspace_id    TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    parent_id       TEXT REFERENCES documents(id) ON DELETE CASCADE,
    is_root         INTEGER NOT NULL DEFAULT 0 CHECK (is_root IN (0, 1)),
    title           TEXT NOT NULL DEFAULT 'Untitled',
    icon            TEXT NOT NULL DEFAULT '',
    full_width      INTEGER NOT NULL DEFAULT 0 CHECK (full_width IN (0, 1)),
    database_id     TEXT REFERENCES databases(id) ON DELETE SET NULL,
    properties_json TEXT NOT NULL DEFAULT '{}',
    content_json    TEXT NOT NULL DEFAULT '[]',
    content_text    TEXT NOT NULL DEFAULT '',
    position        INTEGER NOT NULL DEFAULT 0,
    version         INTEGER NOT NULL DEFAULT 1,
    deleted_at      TEXT,
    created_at      TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((is_root = 1 AND parent_id IS NULL) OR (is_root = 0 AND parent_id IS NOT NULL))
);
CREATE UNIQUE INDEX idx_documents_single_root ON documents(workspace_id) WHERE is_root = 1;
CREATE INDEX idx_documents_workspace_parent_pos ON documents(workspace_id, parent_id, position);
CREATE INDEX idx_documents_workspace_deleted ON documents(workspace_id, deleted_at);
CREATE INDEX idx_documents_database_pos ON documents(database_id, position) WHERE database_id IS NOT NULL;

CREATE TABLE document_revisions (
    id           TEXT PRIMARY KEY,
    document_id  TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    version      INTEGER NOT NULL,
    title        TEXT NOT NULL,
    icon         TEXT NOT NULL DEFAULT '',
    content_json TEXT NOT NULL DEFAULT '[]',
    content_text TEXT NOT NULL DEFAULT '',
    reason       TEXT NOT NULL DEFAULT 'auto',
    actor        TEXT NOT NULL DEFAULT '',
    client_id    TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_document_revisions_doc_created ON document_revisions(document_id, created_at DESC, id DESC);
CREATE INDEX idx_document_revisions_workspace_created ON document_revisions(workspace_id, created_at DESC);

CREATE TABLE databases (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    document_id  TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    title        TEXT NOT NULL DEFAULT 'Untitled database',
    show_title   INTEGER NOT NULL DEFAULT 1 CHECK (show_title IN (0, 1)),
    deleted_at   TEXT,
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_databases_workspace_doc ON databases(workspace_id, document_id);

CREATE TABLE database_properties (
    id          TEXT PRIMARY KEY,
    database_id TEXT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (length(trim(name)) > 0),
    type        TEXT NOT NULL CHECK (type IN ('text', 'number', 'checkbox', 'select', 'multi_select', 'date', 'url')),
    config_json TEXT NOT NULL DEFAULT '{}',
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_database_properties_db_pos ON database_properties(database_id, position);

CREATE TABLE database_views (
    id          TEXT PRIMARY KEY,
    database_id TEXT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (length(trim(name)) > 0),
    type        TEXT NOT NULL CHECK (type IN ('table', 'list', 'board')),
    config_json TEXT NOT NULL DEFAULT '{}',
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_database_views_db_pos ON database_views(database_id, position);

CREATE TABLE api_keys (
    id             TEXT PRIMARY KEY,
    user_id        TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name           TEXT NOT NULL CHECK (length(trim(name)) > 0),
    key_prefix     TEXT NOT NULL,
    key_hash       TEXT NOT NULL UNIQUE,
    allow_api      INTEGER NOT NULL DEFAULT 0 CHECK (allow_api IN (0, 1)),
    allow_mcp      INTEGER NOT NULL DEFAULT 0 CHECK (allow_mcp IN (0, 1)),
    permission     TEXT NOT NULL CHECK (permission IN ('read', 'write')),
    all_workspaces INTEGER NOT NULL DEFAULT 0 CHECK (all_workspaces IN (0, 1)),
    last_used_at   TEXT,
    created_at     TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (allow_api = 1 OR allow_mcp = 1)
);
CREATE INDEX idx_api_keys_user_id ON api_keys(user_id);

CREATE TABLE api_key_workspaces (
    api_key_id   TEXT NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    PRIMARY KEY (api_key_id, workspace_id)
);
CREATE INDEX idx_api_key_workspaces_workspace_id ON api_key_workspaces(workspace_id);

CREATE TABLE uploads (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    owner_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL DEFAULT 'media' CHECK (kind IN ('media', 'icon')),
    filename     TEXT NOT NULL,
    mime_type    TEXT NOT NULL,
    size_bytes   INTEGER NOT NULL,
    storage_key  TEXT NOT NULL UNIQUE,
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_uploads_workspace_id ON uploads(workspace_id);
CREATE INDEX idx_uploads_created_at ON uploads(created_at);
CREATE INDEX idx_uploads_workspace_kind_created ON uploads(workspace_id, kind, created_at DESC);

CREATE TABLE workspace_members (
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role         TEXT NOT NULL CHECK (role IN ('admin', 'editor')),
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX idx_workspace_members_user_id ON workspace_members(user_id);

CREATE TABLE workspace_invites (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    created_by   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   TEXT NOT NULL UNIQUE,
    role         TEXT NOT NULL CHECK (role IN ('admin', 'editor')),
    expires_at   TEXT NOT NULL,
    used_at      TEXT,
    used_by      TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_workspace_invites_workspace_id ON workspace_invites(workspace_id);
```

## Full-Text Search (FTS5)

```sql
CREATE VIRTUAL TABLE documents_fts USING fts5(
    doc_id UNINDEXED,
    workspace_id UNINDEXED,
    title,
    content_text,
    tokenize = 'unicode61'
);
```

- **Sync triggers:** `AFTER INSERT`, `AFTER UPDATE OF title, content_text`, and `AFTER DELETE` on `documents` maintain `documents_fts` during normal single-row mutations.
- **Explicit transactional maintenance:** Because SQLite `ON DELETE CASCADE` does not fire triggers and soft-deleted pages remain in `documents`, repositories explicitly clean up or re-insert `documents_fts` rows during:
  - Document soft-delete into Trash (`documents.Delete`) — removes trashed subtree from FTS5.
  - Document restore (`documents.Restore`) — re-inserts restored subtree into FTS5.
  - Permanent delete, Empty Trash, 30-day purge, workspace deletion, and account deletion — removes affected `doc_id`s from FTS5.
- **Query safety:** Search queries tokenize user input into safe quoted FTS5 prefix tokens (`"term"*`), join against `documents d ON d.id = documents_fts.doc_id`, filter `d.workspace_id = ? AND d.deleted_at IS NULL`, and rank by `bm25(documents_fts, 0.0, 0.0, 5.0, 1.0)` (5x title weight).

## Migration History

| ID | Name | Summary |
|---|---|---|
| `1` | `initial_schema` | `users`, `sessions`, `workspaces`, `documents`, single-root index, `documents_fts` + triggers |
| `2` | `add_document_icon` | Adds `documents.icon TEXT NOT NULL DEFAULT ''` |
| `3` | `add_workspace_icon_and_color` | Adds `workspaces.icon` and `workspaces.color` |
| `4` | `add_document_trash` | Adds nullable `documents.deleted_at TEXT` and `idx_documents_workspace_deleted` |
| `5` | `add_api_keys` | Adds `api_keys` (SHA-256 hashed Bearer keys with API/MCP, read/write, and all-workspaces flags) and `api_key_workspaces` join table |
| `6` | `add_databases` | Adds `databases`, `database_properties`, `database_views`, and `documents.full_width`, `documents.database_id`, `documents.properties_json` |
| `7` | `database_show_title_and_drop_gallery` | Adds `databases.show_title` (`1` default) and narrows `database_views.type` to `table`, `list`, `board` |
| `8` | `add_document_version` | Adds `documents.version INTEGER NOT NULL DEFAULT 1` for optimistic concurrency conflict detection |
| `9` | `add_document_revisions` | Adds `document_revisions` table and indexes for coalesced document version history snapshots |
| `10` | `add_uploads` | Adds `uploads` table and indexes for workspace-scoped media and file attachment metadata |
| `11` | `add_workspace_collaboration` | Adds `workspace_members` (backfilling existing workspace owners as `admin`) and `workspace_invites` (SHA-256 hashed single-use invite links) |
| `12` | `add_upload_kind` | Adds `uploads.kind` (`'media'` default, `'icon'` for custom page/workspace icons) and `idx_uploads_workspace_kind_created` |
