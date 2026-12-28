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

const (
	KindMedia = "media"
	KindIcon  = "icon"

	MaxIconUploadBytes int64 = 5 * 1024 * 1024
	MaxIconDimension   int   = 512
)

var (
	ErrNotFound              = errors.New("upload not found")
	ErrEmptyFile             = errors.New("uploaded file is empty")
	ErrFileTooLarge          = errors.New("uploaded file exceeds maximum size")
	ErrInvalidKind           = errors.New("upload kind must be 'media' or 'icon'")
	ErrInvalidImage          = errors.New("uploaded icon must be a PNG, JPEG, WebP, GIF, or AVIF image")
	ErrIconDimensionsTooLarge = errors.New("uploaded icon dimensions must not exceed 512x512 pixels")
)

type Upload struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	OwnerID     string `json:"-"`
	Kind        string `json:"kind"`
	Filename    string `json:"filename"`
	MimeType    string `json:"mimeType"`
	SizeBytes   int64  `json:"sizeBytes"`
	StorageKey  string `json:"-"`
	URL         string `json:"url"`
	Inline      bool   `json:"inline"`
	CreatedAt   string `json:"createdAt"`
}

func IsValidKind(kind string) bool {
	return kind == KindMedia || kind == KindIcon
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
// into <workspaceId>/<uuid><ext>, and records metadata in SQLite as a media upload.
func (r *Repository) Create(
	ctx context.Context,
	ownerID, workspaceID, rawFilename string,
	src io.Reader,
	maxBytes int64,
) (Upload, error) {
	return r.CreateWithKind(ctx, ownerID, workspaceID, KindMedia, rawFilename, src, maxBytes)
}

// CreateWithKind stores an upload tagged as either 'media' or 'icon'.
// Icon uploads are restricted to inline-safe raster images (PNG, JPEG, WebP, GIF, AVIF)
// and capped at MaxIconUploadBytes (or maxBytes if smaller).
func (r *Repository) CreateWithKind(
	ctx context.Context,
	ownerID, workspaceID, kind, rawFilename string,
	src io.Reader,
	maxBytes int64,
) (Upload, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = KindMedia
	}
	if !IsValidKind(kind) {
		return Upload{}, ErrInvalidKind
	}

	if maxBytes <= 0 {
		maxBytes = 25 * 1024 * 1024
	}
	if kind == KindIcon && maxBytes > MaxIconUploadBytes {
		maxBytes = MaxIconUploadBytes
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
	if kind == KindIcon && !IsInlineSafeImage(mimeType) {
		return Upload{}, ErrInvalidImage
	}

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

	if kind == KindIcon {
		if f, _, openErr := r.store.Open(ctx, storageKey); openErr == nil {
			w, h, ok := DetectImageDimensions(f, mimeType)
			_ = f.Close()
			if ok && (w > MaxIconDimension || h > MaxIconDimension) {
				_ = r.store.Delete(ctx, storageKey)
				return Upload{}, ErrIconDimensionsTooLarge
			}
		}
	}

	if _, err := r.db.ExecContext(
		ctx,
		`INSERT INTO uploads (id, workspace_id, owner_id, kind, filename, mime_type, size_bytes, storage_key)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		uploadID, workspaceID, ownerID, kind, filename, mimeType, written, storageKey,
	); err != nil {
		_ = r.store.Delete(ctx, storageKey)
		return Upload{}, fmt.Errorf("insert upload record: %w", err)
	}

	var rec Upload
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, owner_id, kind, filename, mime_type, size_bytes, storage_key, created_at
		 FROM uploads
		 WHERE id = ?`,
		uploadID,
	).Scan(
		&rec.ID, &rec.WorkspaceID, &rec.OwnerID, &rec.Kind, &rec.Filename,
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
		`SELECT u.id, u.workspace_id, u.owner_id, u.kind, u.filename, u.mime_type, u.size_bytes, u.storage_key, u.created_at
		 FROM uploads u
		 JOIN workspace_members wm ON wm.workspace_id = u.workspace_id
		 WHERE u.id = ? AND wm.user_id = ?`,
		uploadID, userID,
	).Scan(
		&rec.ID, &rec.WorkspaceID, &rec.OwnerID, &rec.Kind, &rec.Filename,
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

// ListByKind lists workspace uploads (optionally filtered by kind) newest-first for a workspace member.
func (r *Repository) ListByKind(ctx context.Context, userID, workspaceID, kind string, limit int) ([]Upload, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" && !IsValidKind(kind) {
		return nil, ErrInvalidKind
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}

	var exists int
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT 1 FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, userID,
	).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("verify workspace membership: %w", err)
	}

	var (
		rows *sql.Rows
		err  error
	)
	if kind != "" {
		rows, err = r.db.QueryContext(
			ctx,
			`SELECT id, workspace_id, owner_id, kind, filename, mime_type, size_bytes, storage_key, created_at
			 FROM uploads
			 WHERE workspace_id = ? AND kind = ?
			 ORDER BY created_at DESC, id DESC
			 LIMIT ?`,
			workspaceID, kind, limit,
		)
	} else {
		rows, err = r.db.QueryContext(
			ctx,
			`SELECT id, workspace_id, owner_id, kind, filename, mime_type, size_bytes, storage_key, created_at
			 FROM uploads
			 WHERE workspace_id = ?
			 ORDER BY created_at DESC, id DESC
			 LIMIT ?`,
			workspaceID, limit,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list uploads: %w", err)
	}
	defer rows.Close()

	items := make([]Upload, 0)
	for rows.Next() {
		var rec Upload
		if err := rows.Scan(
			&rec.ID, &rec.WorkspaceID, &rec.OwnerID, &rec.Kind, &rec.Filename,
			&rec.MimeType, &rec.SizeBytes, &rec.StorageKey, &rec.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan upload: %w", err)
		}
		rec.URL = "/api/uploads/" + rec.ID
		rec.Inline = IsInlineSafe(rec.MimeType)
		items = append(items, rec)
	}
	return items, rows.Err()
}

// GetForInviteIcon returns an upload record scoped strictly to workspaceID if it is an
// inline-safe raster image. Used exclusively to serve the workspace icon on valid invite previews.
func (r *Repository) GetForInviteIcon(ctx context.Context, workspaceID, uploadID string) (Upload, error) {
	var rec Upload
	err := r.db.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, owner_id, kind, filename, mime_type, size_bytes, storage_key, created_at
		 FROM uploads
		 WHERE id = ? AND workspace_id = ?`,
		uploadID, workspaceID,
	).Scan(
		&rec.ID, &rec.WorkspaceID, &rec.OwnerID, &rec.Kind, &rec.Filename,
		&rec.MimeType, &rec.SizeBytes, &rec.StorageKey, &rec.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Upload{}, ErrNotFound
	}
	if err != nil {
		return Upload{}, fmt.Errorf("get invite icon upload: %w", err)
	}
	if !IsInlineSafeImage(rec.MimeType) {
		return Upload{}, ErrNotFound
	}
	rec.URL = "/api/uploads/" + rec.ID
	rec.Inline = true
	return rec, nil
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ValidateWorkspaceIconReference verifies that if icon is an "upload:<id>" reference,
// the upload exists in workspaceID and is an inline-safe raster image.
func ValidateWorkspaceIconReference(ctx context.Context, q queryRower, workspaceID, icon string) error {
	if !strings.HasPrefix(icon, "upload:") {
		return nil
	}
	uploadID := strings.TrimPrefix(icon, "upload:")
	if uploadID == "" || strings.Contains(uploadID, ":") {
		return ErrInvalidImage
	}
	var mimeType string
	err := q.QueryRowContext(
		ctx,
		`SELECT mime_type FROM uploads WHERE id = ? AND workspace_id = ?`,
		uploadID, workspaceID,
	).Scan(&mimeType)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("verify icon upload: %w", err)
	}
	if !IsInlineSafeImage(mimeType) {
		return ErrInvalidImage
	}
	return nil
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
		iconRef := "upload:" + cand.id
		var referenced int
		err := r.db.QueryRowContext(
			ctx,
			`SELECT 1 FROM (
				SELECT 1 FROM documents WHERE workspace_id = ? AND content_json LIKE ?
				UNION ALL
				SELECT 1 FROM document_revisions WHERE workspace_id = ? AND content_json LIKE ?
				UNION ALL
				SELECT 1 FROM workspaces WHERE id = ? AND icon = ?
				UNION ALL
				SELECT 1 FROM documents WHERE workspace_id = ? AND icon = ?
				UNION ALL
				SELECT 1 FROM document_revisions WHERE workspace_id = ? AND icon = ?
			) LIMIT 1`,
			cand.workspaceID, pattern,
			cand.workspaceID, pattern,
			cand.workspaceID, iconRef,
			cand.workspaceID, iconRef,
			cand.workspaceID, iconRef,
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
