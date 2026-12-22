package documents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"kibinotes/internal/events"

	"github.com/google/uuid"
)

const (
	RevisionThrottleInterval    = 10 * time.Minute
	RevisionAPIThrottleInterval = 2 * time.Minute
	RevisionRetention           = 30 * 24 * time.Hour
	RevisionMinKeepPerDoc       = 30
	RevisionListLimit           = 200

	RevisionReasonAuto            = "auto"
	RevisionReasonDeviceSwitch    = "device_switch"
	RevisionReasonAPIMCP          = "api_mcp"
	RevisionReasonBeforeOverwrite = "before_overwrite"
	RevisionReasonBeforeRestore   = "before_restore"
	RevisionReasonManual          = "manual"
)

var ErrRevisionNotFound = errors.New("revision not found")

type RevisionSummary struct {
	ID          string `json:"id"`
	DocumentID  string `json:"documentId"`
	WorkspaceID string `json:"workspaceId"`
	Version     int    `json:"version"`
	Title       string `json:"title"`
	Icon        string `json:"icon"`
	Reason      string `json:"reason"`
	Actor       string `json:"actor,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

type Revision struct {
	RevisionSummary
	ContentJSON string `json:"contentJson"`
	ContentText string `json:"contentText"`
}

func isEmptyContentJSON(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return trimmed == "" || trimmed == "[]"
}

func parseRevisionTimestamp(raw string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// maybeRecordRevision snapshots current inside tx prior to a content-modifying
// write according to the coalescing rules:
//   - Always records when forceReason is non-empty (before_overwrite, before_restore).
//   - Records on device/tab switches (different client_id) or API/MCP actor writes.
//   - Otherwise throttles automatic snapshots to RevisionThrottleInterval (10m).
func (r *Repository) maybeRecordRevision(
	ctx context.Context,
	tx *sql.Tx,
	current Document,
	nextTitle, nextIcon, nextContentJSON string,
	forceReason string,
) error {
	if current.Title == nextTitle && current.Icon == nextIcon && current.ContentJSON == nextContentJSON {
		return nil
	}
	if forceReason == "" && current.Title == "Untitled" && current.Icon == "" && isEmptyContentJSON(current.ContentJSON) {
		return nil
	}

	now := r.nowUTC()
	writerID := events.ClientIDFromContext(ctx)
	actorName := ""
	isAPIMCP := false
	if actor, ok := events.ActorFromContext(ctx); ok {
		actorName = actor.Name
		isAPIMCP = actor.IsAPIMCP
		if actor.Source != "" {
			if isAPIMCP || writerID == "" {
				writerID = actor.Source
			} else {
				writerID = actor.Source + ":" + writerID
			}
		}
	}

	var (
		lastVersion   int
		lastClientID  string
		lastCreatedAt string
		hasLast       bool
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT version, client_id, created_at
		 FROM document_revisions
		 WHERE document_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT 1`,
		current.ID,
	).Scan(&lastVersion, &lastClientID, &lastCreatedAt)
	if err == nil {
		hasLast = true
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check latest revision: %w", err)
	}

	if hasLast && lastVersion == current.Version {
		return nil
	}

	lastTime, hasLastTime := parseRevisionTimestamp(lastCreatedAt)

	reason := ""
	switch {
	case forceReason != "":
		reason = forceReason
	case isAPIMCP:
		if !hasLast || lastClientID != writerID || !hasLastTime || now.Sub(lastTime) >= RevisionAPIThrottleInterval {
			reason = RevisionReasonAPIMCP
		}
	default:
		if !hasLast {
			reason = RevisionReasonAuto
		} else if lastClientID != "" && writerID != "" && lastClientID != writerID {
			reason = RevisionReasonDeviceSwitch
		} else if !hasLastTime || now.Sub(lastTime) >= RevisionThrottleInterval {
			reason = RevisionReasonAuto
		}
	}

	if reason == "" {
		return nil
	}

	return insertRevisionRow(ctx, tx, current, reason, actorName, writerID, now)
}

func insertRevisionRow(
	ctx context.Context,
	tx *sql.Tx,
	doc Document,
	reason, actor, clientID string,
	now time.Time,
) error {
	revID := uuid.NewString()
	createdAt := now.UTC().Format(time.RFC3339Nano)
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO document_revisions
		 (id, document_id, workspace_id, version, title, icon, content_json, content_text, reason, actor, client_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		revID, doc.ID, doc.WorkspaceID, doc.Version, doc.Title, doc.Icon,
		doc.ContentJSON, doc.ContentText, reason, actor, clientID, createdAt,
	)
	if err != nil {
		return fmt.Errorf("insert document revision: %w", err)
	}
	return nil
}

func (r *Repository) ListRevisions(ctx context.Context, ownerID, workspaceID, docID string) ([]RevisionSummary, error) {
	if err := verifyWorkspaceOwner(ctx, r.db, ownerID, workspaceID); err != nil {
		return nil, err
	}
	doc, err := loadDocument(ctx, r.db, workspaceID, docID)
	if err != nil {
		return nil, err
	}
	if doc.DeletedAt != nil {
		return nil, ErrNotFound
	}

	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, document_id, workspace_id, version, title, icon, reason, actor, created_at
		 FROM document_revisions
		 WHERE document_id = ? AND workspace_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT ?`,
		docID, workspaceID, RevisionListLimit,
	)
	if err != nil {
		return nil, fmt.Errorf("list document revisions: %w", err)
	}
	defer rows.Close()

	items := make([]RevisionSummary, 0)
	for rows.Next() {
		var rev RevisionSummary
		if err := rows.Scan(
			&rev.ID, &rev.DocumentID, &rev.WorkspaceID, &rev.Version,
			&rev.Title, &rev.Icon, &rev.Reason, &rev.Actor, &rev.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan document revision: %w", err)
		}
		items = append(items, rev)
	}
	return items, rows.Err()
}

func (r *Repository) GetRevision(ctx context.Context, ownerID, workspaceID, docID, revisionID string) (Revision, error) {
	if err := verifyWorkspaceOwner(ctx, r.db, ownerID, workspaceID); err != nil {
		return Revision{}, err
	}
	doc, err := loadDocument(ctx, r.db, workspaceID, docID)
	if err != nil {
		return Revision{}, err
	}
	if doc.DeletedAt != nil {
		return Revision{}, ErrNotFound
	}
	return loadRevision(ctx, r.db, workspaceID, docID, revisionID)
}

func (r *Repository) CreateRevision(ctx context.Context, ownerID, workspaceID, docID string) (RevisionSummary, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return RevisionSummary{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return RevisionSummary{}, err
	}
	current, err := loadDocument(ctx, tx, workspaceID, docID)
	if err != nil {
		return RevisionSummary{}, err
	}
	if current.DeletedAt != nil {
		return RevisionSummary{}, ErrInTrash
	}

	actorName := ""
	writerID := events.ClientIDFromContext(ctx)
	if actor, ok := events.ActorFromContext(ctx); ok {
		actorName = actor.Name
		if actor.Source != "" {
			writerID = actor.Source
		}
	}

	revID := uuid.NewString()
	createdAt := r.nowUTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO document_revisions
		 (id, document_id, workspace_id, version, title, icon, content_json, content_text, reason, actor, client_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		revID, current.ID, current.WorkspaceID, current.Version, current.Title, current.Icon,
		current.ContentJSON, current.ContentText, RevisionReasonManual, actorName, writerID, createdAt,
	); err != nil {
		return RevisionSummary{}, fmt.Errorf("create manual revision: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return RevisionSummary{}, err
	}
	return RevisionSummary{
		ID:          revID,
		DocumentID:  current.ID,
		WorkspaceID: current.WorkspaceID,
		Version:     current.Version,
		Title:       current.Title,
		Icon:        current.Icon,
		Reason:      RevisionReasonManual,
		Actor:       actorName,
		CreatedAt:   createdAt,
	}, nil
}

// RestoreRevision snapshots the current document state (before_restore), then
// restores the document's title, icon, and blocks from the chosen revision.
func (r *Repository) RestoreRevision(ctx context.Context, ownerID, workspaceID, docID, revisionID string) (Document, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return Document{}, err
	}
	current, err := loadDocument(ctx, tx, workspaceID, docID)
	if err != nil {
		return Document{}, err
	}
	if current.DeletedAt != nil {
		return Document{}, ErrInTrash
	}

	rev, err := loadRevision(ctx, tx, workspaceID, docID, revisionID)
	if err != nil {
		return Document{}, err
	}

	if err := r.maybeRecordRevision(
		ctx,
		tx,
		current,
		rev.Title,
		rev.Icon,
		rev.ContentJSON,
		RevisionReasonBeforeRestore,
	); err != nil {
		return Document{}, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE documents
		 SET title = ?, icon = ?, content_json = ?, content_text = ?, version = version + 1, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND workspace_id = ?`,
		rev.Title, rev.Icon, rev.ContentJSON, rev.ContentText, docID, workspaceID,
	); err != nil {
		return Document{}, fmt.Errorf("restore document revision: %w", err)
	}

	updated, err := loadDocument(ctx, tx, workspaceID, docID)
	if err != nil {
		return Document{}, err
	}
	if err := attachDatabaseContext(ctx, tx, &updated); err != nil {
		return Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return Document{}, err
	}

	r.publish(ctx, events.Event{
		Type:        events.TypeDocumentUpdated,
		WorkspaceID: workspaceID,
		DocumentID:  updated.ID,
		Version:     updated.Version,
	})
	if updated.DatabaseID != nil {
		r.publish(ctx, events.Event{
			Type:        events.TypeDatabaseUpdated,
			WorkspaceID: workspaceID,
			DatabaseID:  *updated.DatabaseID,
			DocumentID:  updated.ID,
			Version:     updated.Version,
		})
	}
	return updated, nil
}

// PurgeExpiredRevisions prunes revisions older than RevisionRetention (30 days)
// while always keeping at least the newest RevisionMinKeepPerDoc revisions per document.
func (r *Repository) PurgeExpiredRevisions(ctx context.Context) (int64, error) {
	return r.PurgeExpiredRevisionsBefore(ctx, r.nowUTC().Add(-RevisionRetention), RevisionMinKeepPerDoc)
}

func (r *Repository) PurgeExpiredRevisionsBefore(ctx context.Context, cutoff time.Time, minKeep int) (int64, error) {
	if minKeep < 0 {
		minKeep = 0
	}
	cutoffStr := cutoff.UTC().Format(time.RFC3339Nano)
	res, err := r.db.ExecContext(
		ctx,
		`DELETE FROM document_revisions
		 WHERE id IN (
			SELECT id FROM (
				SELECT id, created_at,
				       ROW_NUMBER() OVER (PARTITION BY document_id ORDER BY created_at DESC, rowid DESC) AS rn
				FROM document_revisions
			)
			WHERE rn > ? AND created_at <= ?
		 )`,
		minKeep, cutoffStr,
	)
	if err != nil {
		return 0, fmt.Errorf("purge expired revisions: %w", err)
	}
	return res.RowsAffected()
}

func loadRevision(ctx context.Context, q queryRower, workspaceID, docID, revisionID string) (Revision, error) {
	var rev Revision
	err := q.QueryRowContext(
		ctx,
		`SELECT id, document_id, workspace_id, version, title, icon, content_json, content_text, reason, actor, created_at
		 FROM document_revisions
		 WHERE id = ? AND document_id = ? AND workspace_id = ?`,
		revisionID, docID, workspaceID,
	).Scan(
		&rev.ID, &rev.DocumentID, &rev.WorkspaceID, &rev.Version,
		&rev.Title, &rev.Icon, &rev.ContentJSON, &rev.ContentText,
		&rev.Reason, &rev.Actor, &rev.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Revision{}, ErrRevisionNotFound
	}
	if err != nil {
		return Revision{}, fmt.Errorf("load document revision: %w", err)
	}
	return rev, nil
}
