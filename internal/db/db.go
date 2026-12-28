package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	_ "modernc.org/sqlite"
)

func Open(path string) (*sql.DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database path is required")
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)

	for _, pragma := range []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
	} {
		if _, err := conn.Exec(pragma); err != nil {
			conn.Close()
			return nil, fmt.Errorf("configure sqlite: %w", err)
		}
	}
	if path != ":memory:" {
		if _, err := conn.Exec("PRAGMA journal_mode = WAL"); err != nil {
			conn.Close()
			return nil, fmt.Errorf("enable sqlite WAL: %w", err)
		}
	}
	return conn, nil
}

type migration struct {
	id   int
	name string
	sql  string
}

var migrations = []migration{
	{1, "initial_schema", `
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
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_workspaces_owner_id ON workspaces(owner_id);

CREATE TABLE documents (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    parent_id    TEXT REFERENCES documents(id) ON DELETE CASCADE,
    is_root      INTEGER NOT NULL DEFAULT 0 CHECK (is_root IN (0, 1)),
    title        TEXT NOT NULL DEFAULT 'Untitled',
    content_json TEXT NOT NULL DEFAULT '[]',
    content_text TEXT NOT NULL DEFAULT '',
    position     INTEGER NOT NULL DEFAULT 0,
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((is_root = 1 AND parent_id IS NULL) OR (is_root = 0 AND parent_id IS NOT NULL))
);
CREATE UNIQUE INDEX idx_documents_single_root ON documents(workspace_id) WHERE is_root = 1;
CREATE INDEX idx_documents_workspace_parent_pos ON documents(workspace_id, parent_id, position);

CREATE VIRTUAL TABLE documents_fts USING fts5(
    doc_id UNINDEXED,
    workspace_id UNINDEXED,
    title,
    content_text,
    tokenize = 'unicode61'
);

CREATE TRIGGER documents_fts_insert AFTER INSERT ON documents BEGIN
    INSERT INTO documents_fts(doc_id, workspace_id, title, content_text)
    VALUES (NEW.id, NEW.workspace_id, NEW.title, NEW.content_text);
END;

CREATE TRIGGER documents_fts_update AFTER UPDATE OF title, content_text ON documents BEGIN
    DELETE FROM documents_fts WHERE doc_id = OLD.id;
    INSERT INTO documents_fts(doc_id, workspace_id, title, content_text)
    VALUES (NEW.id, NEW.workspace_id, NEW.title, NEW.content_text);
END;

CREATE TRIGGER documents_fts_delete AFTER DELETE ON documents BEGIN
    DELETE FROM documents_fts WHERE doc_id = OLD.id;
END;
`},
	{2, "add_document_icon", `
ALTER TABLE documents ADD COLUMN icon TEXT NOT NULL DEFAULT '';
`},
	{3, "add_workspace_icon_and_color", `
ALTER TABLE workspaces ADD COLUMN icon TEXT NOT NULL DEFAULT '';
ALTER TABLE workspaces ADD COLUMN color TEXT NOT NULL DEFAULT '';
`},
	{4, "add_document_trash", `
ALTER TABLE documents ADD COLUMN deleted_at TEXT;
CREATE INDEX idx_documents_workspace_deleted ON documents(workspace_id, deleted_at);
`},
	{5, "add_api_keys", `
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
`},
	{6, "add_databases", `
CREATE TABLE databases (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    document_id  TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    title        TEXT NOT NULL DEFAULT 'Untitled database',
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
    type        TEXT NOT NULL CHECK (type IN ('table', 'list', 'board', 'gallery')),
    config_json TEXT NOT NULL DEFAULT '{}',
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_database_views_db_pos ON database_views(database_id, position);

ALTER TABLE documents ADD COLUMN full_width INTEGER NOT NULL DEFAULT 0 CHECK (full_width IN (0, 1));
ALTER TABLE documents ADD COLUMN database_id TEXT REFERENCES databases(id) ON DELETE SET NULL;
ALTER TABLE documents ADD COLUMN properties_json TEXT NOT NULL DEFAULT '{}';
CREATE INDEX idx_documents_database_pos ON documents(database_id, position) WHERE database_id IS NOT NULL;
`},
	{7, "database_show_title_and_drop_gallery", `
ALTER TABLE databases ADD COLUMN show_title INTEGER NOT NULL DEFAULT 1 CHECK (show_title IN (0, 1));

CREATE TABLE database_views_new (
    id          TEXT PRIMARY KEY,
    database_id TEXT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (length(trim(name)) > 0),
    type        TEXT NOT NULL CHECK (type IN ('table', 'list', 'board')),
    config_json TEXT NOT NULL DEFAULT '{}',
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO database_views_new (id, database_id, name, type, config_json, position, created_at, updated_at)
SELECT id, database_id, name, CASE WHEN type = 'gallery' THEN 'list' ELSE type END, config_json, position, created_at, updated_at
FROM database_views;
DROP TABLE database_views;
ALTER TABLE database_views_new RENAME TO database_views;
CREATE INDEX idx_database_views_db_pos ON database_views(database_id, position);
`},
	{8, "add_document_version", `
ALTER TABLE documents ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
`},
	{9, "add_document_revisions", `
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
`},
	{10, "add_uploads", `
CREATE TABLE uploads (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    owner_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    filename     TEXT NOT NULL,
    mime_type    TEXT NOT NULL,
    size_bytes   INTEGER NOT NULL,
    storage_key  TEXT NOT NULL UNIQUE,
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_uploads_workspace_id ON uploads(workspace_id);
CREATE INDEX idx_uploads_created_at ON uploads(created_at);
`},
	{11, "add_workspace_collaboration", `
CREATE TABLE workspace_members (
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role         TEXT NOT NULL CHECK (role IN ('admin', 'editor')),
    created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX idx_workspace_members_user_id ON workspace_members(user_id);

INSERT INTO workspace_members (workspace_id, user_id, role, created_at)
SELECT id, owner_id, 'admin', created_at FROM workspaces;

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
`},
	{12, "add_upload_kind", `
ALTER TABLE uploads ADD COLUMN kind TEXT NOT NULL DEFAULT 'media' CHECK (kind IN ('media', 'icon'));
CREATE INDEX idx_uploads_workspace_kind_created ON uploads(workspace_id, kind, created_at DESC);
`},
}

func Migrate(ctx context.Context, conn *sql.DB) error {
	if _, err := conn.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}

	for _, m := range migrations {
		var exists int
		err := conn.QueryRowContext(ctx, "SELECT 1 FROM schema_migrations WHERE id = ?", m.id).Scan(&exists)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check migration %d: %w", m.id, err)
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, m.sql); err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations (id, name) VALUES (?, ?)", m.id, m.name)
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("apply migration %d (%s): %w", m.id, m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.id, err)
		}
	}
	return nil
}
