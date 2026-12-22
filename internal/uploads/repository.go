package uploads

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound     = errors.New("upload not found")
	ErrEmptyFile    = errors.New("uploaded file is empty")
	ErrFileTooLarge = errors.New("uploaded file exceeds maximum size")
)

type Upload struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	OwnerID     string `json:"-"`
	Filename    string `json:"filename"`
	MimeType    string `json:"mimeType"`
	SizeBytes   int64  `json:"sizeBytes"`
	StorageKey  string `json:"-"`
	URL         string `json:"url"`
	Inline      bool   `json:"inline"`
	CreatedAt   string `json:"createdAt"`
}

type Repository struct {
	db    *sql.DB
	store Store
}

func NewRepository(db *sql.DB, store Store) *Repository {
	return &Repository{db: db, store: store}
}

func (r *Repository) Store() Store {
	return r.store
}

// Create reads up to maxBytes from src, sniffs MIME type from magic bytes, writes the file
// into <workspaceId>/<uuid><ext>, and records metadata in SQLite.
func (r *Repository) Create(
	ctx context.Context,
	ownerID, workspaceID, rawFilename string,
	src io.Reader,
	maxBytes int64,
) (Upload, error) {
	if maxBytes <= 0 {
		maxBytes = 25 * 1024 * 1024
	}

	var exists int
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT 1 FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, ownerID,
	).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Upload{}, ErrNotFound
		}
		return Upload{}, fmt.Errorf("verify workspace membership: %w", err)
	}

	filename := SanitizeFilename(rawFilename)
	ext := SafeExtension(filename)

	// Read up to 1024 bytes up front for reliable magic-byte MIME sniffing (ISO BMFF, EBML, Ogg, etc.).
	headBuf := make([]byte, 1024)
	n, readErr := io.ReadFull(src, headBuf)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return Upload{}, fmt.Errorf("read upload header: %w", readErr)
	}
	if n == 0 {
		return Upload{}, ErrEmptyFile
	}
	header := headBuf[:n]
	mimeType := DetectMIME(header, filename)

	uploadID := uuid.NewString()
	storageKey := workspaceID + "/" + uploadID + ext

	// Limit total bytes read to maxBytes+1 so we can detect oversize cleanly.
	combined := io.MultiReader(bytes.NewReader(header), src)
	limited := io.LimitReader(combined, maxBytes+1)

	written, err := r.store.Put(ctx, storageKey, limited)
	if err != nil {
		return Upload{}, fmt.Errorf("store upload: %w", err)
	}
	if written > maxBytes {
		_ = r.store.Delete(ctx, storageKey)
		return Upload{}, ErrFileTooLarge
	}

	if _, err := r.db.ExecContext(
		ctx,
		`INSERT INTO uploads (id, workspace_id, owner_id, filename, mime_type, size_bytes, storage_key)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uploadID, workspaceID, ownerID, filename, mimeType, written, storageKey,
	); err != nil {
		_ = r.store.Delete(ctx, storageKey)
		return Upload{}, fmt.Errorf("insert upload record: %w", err)
	}

	var rec Upload
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, owner_id, filename, mime_type, size_bytes, storage_key, created_at
		 FROM uploads
		 WHERE id = ?`,
		uploadID,
	).Scan(
		&rec.ID, &rec.WorkspaceID, &rec.OwnerID, &rec.Filename,
		&rec.MimeType, &rec.SizeBytes, &rec.StorageKey, &rec.CreatedAt,
	); err != nil {
		return Upload{}, fmt.Errorf("load upload record: %w", err)
	}
	rec.URL = "/api/uploads/" + rec.ID
	rec.Inline = IsInlineSafe(rec.MimeType)
	return rec, nil
}

// GetByIDForOwner returns an upload record if the caller is a member of its workspace.
func (r *Repository) GetByIDForOwner(ctx context.Context, userID, uploadID string) (Upload, error) {
	var rec Upload
	err := r.db.QueryRowContext(
		ctx,
		`SELECT u.id, u.workspace_id, u.owner_id, u.filename, u.mime_type, u.size_bytes, u.storage_key, u.created_at
		 FROM uploads u
		 JOIN workspace_members wm ON wm.workspace_id = u.workspace_id
		 WHERE u.id = ? AND wm.user_id = ?`,
		uploadID, userID,
	).Scan(
		&rec.ID, &rec.WorkspaceID, &rec.OwnerID, &rec.Filename,
		&rec.MimeType, &rec.SizeBytes, &rec.StorageKey, &rec.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Upload{}, ErrNotFound
	}
	if err != nil {
		return Upload{}, fmt.Errorf("get upload: %w", err)
	}
	rec.URL = "/api/uploads/" + rec.ID
	rec.Inline = IsInlineSafe(rec.MimeType)
	return rec, nil
}

// Open opens the binary file for an already-authorized Upload record.
func (r *Repository) Open(ctx context.Context, rec Upload) (ReadSeekCloser, time.Time, error) {
	return r.store.Open(ctx, rec.StorageKey)
}

// DeleteWorkspaceFiles removes a workspace's upload folder from disk after workspace deletion.
func (r *Repository) DeleteWorkspaceFiles(ctx context.Context, workspaceID string) error {
	return r.store.DeleteWorkspace(ctx, workspaceID)
}

// ListOwnerWorkspaceIDs returns all workspace IDs owned by a user (captured before account deletion).
func (r *Repository) ListOwnerWorkspaceIDs(ctx context.Context, ownerID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM workspaces WHERE owner_id = ?`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list owner workspaces for upload cleanup: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PurgeOrphans removes uploads older than gracePeriod that are not referenced by any document
// (including trashed documents) or any stored document revision in the same workspace.
func (r *Repository) PurgeOrphans(ctx context.Context, gracePeriod time.Duration) (int, error) {
	if gracePeriod < 0 {
		gracePeriod = 0
	}
	cutoff := time.Now().UTC().Add(-gracePeriod).Format("2006-01-02 15:04:05")

	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, workspace_id, storage_key
		 FROM uploads
		 WHERE created_at <= ?`,
		cutoff,
	)
	if err != nil {
		return 0, fmt.Errorf("list candidate orphan uploads: %w", err)
	}
	defer rows.Close()

	type candidate struct {
		id          string
		workspaceID string
		storageKey  string
	}
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.workspaceID, &c.storageKey); err != nil {
			return 0, err
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(candidates) == 0 {
		return 0, nil
	}

	purged := 0
	for _, cand := range candidates {
		pattern := "%/api/uploads/" + cand.id + "%"
		var referenced int
		err := r.db.QueryRowContext(
			ctx,
			`SELECT 1 FROM (
				SELECT 1 FROM documents WHERE workspace_id = ? AND content_json LIKE ?
				UNION ALL
				SELECT 1 FROM document_revisions WHERE workspace_id = ? AND content_json LIKE ?
			) LIMIT 1`,
			cand.workspaceID, pattern, cand.workspaceID, pattern,
		).Scan(&referenced)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return purged, fmt.Errorf("check upload reference %s: %w", cand.id, err)
		}

		res, err := r.db.ExecContext(ctx, `DELETE FROM uploads WHERE id = ?`, cand.id)
		if err != nil {
			return purged, fmt.Errorf("delete orphan upload row %s: %w", cand.id, err)
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			if err := r.store.Delete(ctx, cand.storageKey); err != nil {
				slog.Warn("failed to delete orphan upload file from disk", "uploadId", cand.id, "key", cand.storageKey, "error", err)
			}
			purged++
		}
	}
	return purged, nil
}

// ParseUploadIDFromURL extracts the upload UUID from an internal "/api/uploads/<id>" URL.
func ParseUploadIDFromURL(rawURL string) (string, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, "/api/uploads/") {
		return "", false
	}
	id := strings.TrimPrefix(trimmed, "/api/uploads/")
	if idx := strings.IndexAny(id, "?#/"); idx >= 0 {
		id = id[:idx]
	}
	if id == "" {
		return "", false
	}
	return id, true
}
