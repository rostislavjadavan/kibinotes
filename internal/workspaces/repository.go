package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"kibinotes/internal/events"
	"kibinotes/internal/uploads"

	"github.com/google/uuid"
)

const (
	RoleAdmin  = "admin"
	RoleEditor = "editor"
)

var (
	ErrNotFound       = errors.New("workspace not found")
	ErrForbidden      = errors.New("workspace admin role required")
	ErrInvalidName    = errors.New("workspace name must be 1-80 characters")
	ErrInvalidInput   = errors.New("invalid workspace input")
	ErrInvalidRole    = errors.New("role must be 'admin' or 'editor'")
	ErrLastWorkspace  = errors.New("cannot leave or delete your last remaining workspace")
	ErrLastAdmin      = errors.New("workspace must have at least one admin")
	ErrMemberNotFound = errors.New("workspace member not found")
	ErrInviteNotFound = errors.New("invite not found or expired")
)

var allowedColors = map[string]bool{
	"":        true,
	"none":    true,
	"default": true,
	"slate":   true,
	"red":     true,
	"orange":  true,
	"amber":   true,
	"green":   true,
	"teal":    true,
	"blue":    true,
	"indigo":  true,
	"purple":  true,
	"pink":    true,
}

type Workspace struct {
	ID             string `json:"id"`
	OwnerID        string `json:"ownerId"`
	Name           string `json:"name"`
	Icon           string `json:"icon"`
	Color          string `json:"color"`
	RootDocumentID string `json:"rootDocumentId"`
	Role           string `json:"role"`
	MemberCount    int    `json:"memberCount"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

type UpdateInput struct {
	Name  *string
	Icon  *string
	Color *string
}

type Repository struct {
	db     *sql.DB
	events events.Publisher
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) SetEventPublisher(pub events.Publisher) {
	r.events = pub
}

func (r *Repository) publishWorkspaceEvent(ctx context.Context, workspaceID string) {
	if r.events == nil {
		return
	}
	r.events.Publish(ctx, events.Event{
		Type:        events.TypeWorkspaceUpdated,
		WorkspaceID: workspaceID,
		ClientID:    events.ClientIDFromContext(ctx),
	})
}

func IsValidRole(role string) bool {
	return role == RoleAdmin || role == RoleEditor
}

// VerifyMember returns the caller's role in workspaceID or ErrNotFound if they are not a member.
func (r *Repository) VerifyMember(ctx context.Context, userID, workspaceID string) (string, error) {
	var role string
	err := r.db.QueryRowContext(
		ctx,
		`SELECT role FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, userID,
	).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return role, err
}

func (r *Repository) VerifyOwner(ctx context.Context, userID, workspaceID string) error {
	_, err := r.VerifyMember(ctx, userID, workspaceID)
	return err
}

func (r *Repository) requireAdminTx(ctx context.Context, tx *sql.Tx, userID, workspaceID string) error {
	var role string
	err := tx.QueryRowContext(
		ctx,
		`SELECT role FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, userID,
	).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if role != RoleAdmin {
		return ErrForbidden
	}
	return nil
}

func (r *Repository) List(ctx context.Context, userID string) ([]Workspace, error) {
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT w.id, w.owner_id, w.name, w.icon, w.color, d.id, wm.role,
		        (SELECT COUNT(*) FROM workspace_members m2 WHERE m2.workspace_id = w.id),
		        w.created_at, w.updated_at
		 FROM workspace_members wm
		 JOIN workspaces w ON w.id = wm.workspace_id
		 JOIN documents d ON d.workspace_id = w.id AND d.is_root = 1
		 WHERE wm.user_id = ?
		 ORDER BY w.created_at ASC, w.id ASC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	defer rows.Close()

	items := make([]Workspace, 0)
	for rows.Next() {
		var w Workspace
		if err := rows.Scan(
			&w.ID, &w.OwnerID, &w.Name, &w.Icon, &w.Color, &w.RootDocumentID,
			&w.Role, &w.MemberCount, &w.CreatedAt, &w.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan workspace: %w", err)
		}
		items = append(items, w)
	}
	return items, rows.Err()
}

func loadWorkspaceForUserTx(ctx context.Context, tx *sql.Tx, userID, workspaceID string) (Workspace, error) {
	var w Workspace
	err := tx.QueryRowContext(
		ctx,
		`SELECT w.id, w.owner_id, w.name, w.icon, w.color, d.id, wm.role,
		        (SELECT COUNT(*) FROM workspace_members m2 WHERE m2.workspace_id = w.id),
		        w.created_at, w.updated_at
		 FROM workspace_members wm
		 JOIN workspaces w ON w.id = wm.workspace_id
		 JOIN documents d ON d.workspace_id = w.id AND d.is_root = 1
		 WHERE wm.workspace_id = ? AND wm.user_id = ?`,
		workspaceID, userID,
	).Scan(
		&w.ID, &w.OwnerID, &w.Name, &w.Icon, &w.Color, &w.RootDocumentID,
		&w.Role, &w.MemberCount, &w.CreatedAt, &w.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("load workspace: %w", err)
	}
	return w, nil
}

func (r *Repository) Create(ctx context.Context, ownerID, name string) (Workspace, error) {
	name = strings.TrimSpace(name)
	if len(name) == 0 || len(name) > 80 {
		return Workspace{}, ErrInvalidName
	}

	workspaceID := uuid.NewString()
	rootDocID := uuid.NewString()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Workspace{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO workspaces (id, owner_id, name) VALUES (?, ?, ?)`,
		workspaceID, ownerID, name,
	); err != nil {
		return Workspace{}, fmt.Errorf("insert workspace: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO workspace_members (workspace_id, user_id, role) VALUES (?, ?, ?)`,
		workspaceID, ownerID, RoleAdmin,
	); err != nil {
		return Workspace{}, fmt.Errorf("insert workspace admin member: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO documents (id, workspace_id, parent_id, is_root, title, content_json, content_text, position)
		 VALUES (?, ?, NULL, 1, ?, '[]', '', 0)`,
		rootDocID, workspaceID, name,
	); err != nil {
		return Workspace{}, fmt.Errorf("insert root document: %w", err)
	}

	w, err := loadWorkspaceForUserTx(ctx, tx, ownerID, workspaceID)
	if err != nil {
		return Workspace{}, err
	}

	if err := tx.Commit(); err != nil {
		return Workspace{}, err
	}
	return w, nil
}

func (r *Repository) Update(ctx context.Context, userID, workspaceID string, input UpdateInput) (Workspace, error) {
	if input.Name == nil && input.Icon == nil && input.Color == nil {
		return Workspace{}, ErrInvalidInput
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Workspace{}, err
	}
	defer tx.Rollback()

	current, err := loadWorkspaceForUserTx(ctx, tx, userID, workspaceID)
	if err != nil {
		return Workspace{}, err
	}
	if current.Role != RoleAdmin {
		return Workspace{}, ErrForbidden
	}

	name := current.Name
	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if len(trimmed) == 0 || len(trimmed) > 80 {
			return Workspace{}, ErrInvalidName
		}
		name = trimmed
	}

	icon := current.Icon
	if input.Icon != nil {
		trimmed := strings.TrimSpace(*input.Icon)
		if !isValidIconName(trimmed) {
			return Workspace{}, ErrInvalidInput
		}
		if err := uploads.ValidateWorkspaceIconReference(ctx, tx, workspaceID, trimmed); err != nil {
			if errors.Is(err, uploads.ErrNotFound) || errors.Is(err, uploads.ErrInvalidImage) {
				return Workspace{}, ErrInvalidInput
			}
			return Workspace{}, err
		}
		icon = trimmed
	}

	color := current.Color
	if input.Color != nil {
		trimmed := strings.TrimSpace(*input.Color)
		if !allowedColors[trimmed] {
			return Workspace{}, ErrInvalidInput
		}
		if trimmed == "default" {
			trimmed = ""
		}
		color = trimmed
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE workspaces SET name = ?, icon = ?, color = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		name, icon, color, workspaceID,
	); err != nil {
		return Workspace{}, fmt.Errorf("update workspace: %w", err)
	}

	updated, err := loadWorkspaceForUserTx(ctx, tx, userID, workspaceID)
	if err != nil {
		return Workspace{}, err
	}

	if err := tx.Commit(); err != nil {
		return Workspace{}, err
	}
	r.publishWorkspaceEvent(ctx, workspaceID)
	return updated, nil
}

func (r *Repository) Rename(ctx context.Context, userID, workspaceID, name string) (Workspace, error) {
	return r.Update(ctx, userID, workspaceID, UpdateInput{Name: &name})
}

func (r *Repository) Delete(ctx context.Context, userID, workspaceID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := r.requireAdminTx(ctx, tx, userID, workspaceID); err != nil {
		return err
	}

	var count int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM workspace_members WHERE user_id = ?`,
		userID,
	).Scan(&count); err != nil {
		return err
	}
	if count <= 1 {
		return ErrLastWorkspace
	}

	// Ensure no other member is stranded with zero workspaces after this shared workspace is deleted.
	rows, err := tx.QueryContext(
		ctx,
		`SELECT wm.user_id
		 FROM workspace_members wm
		 WHERE wm.workspace_id = ? AND wm.user_id != ?
		   AND (SELECT COUNT(*) FROM workspace_members m2 WHERE m2.user_id = wm.user_id) = 1`,
		workspaceID, userID,
	)
	if err != nil {
		return fmt.Errorf("check stranded members: %w", err)
	}
	var strandedUserIDs []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			rows.Close()
			return err
		}
		strandedUserIDs = append(strandedUserIDs, uid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, uid := range strandedUserIDs {
		if err := provisionPersonalWorkspaceTx(ctx, tx, uid); err != nil {
			return fmt.Errorf("provision personal workspace for member %s: %w", uid, err)
		}
	}

	// Clean up FTS index explicitly since ON DELETE CASCADE does not fire SQLite triggers.
	if _, err := tx.ExecContext(ctx, `DELETE FROM documents_fts WHERE workspace_id = ?`, workspaceID); err != nil {
		return fmt.Errorf("delete workspace fts entries: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, workspaceID); err != nil {
		return fmt.Errorf("delete workspace: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.publishWorkspaceEvent(ctx, workspaceID)
	return nil
}

func provisionPersonalWorkspaceTx(ctx context.Context, tx *sql.Tx, userID string) error {
	wsID := uuid.NewString()
	rootDocID := uuid.NewString()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO workspaces (id, owner_id, name) VALUES (?, ?, 'Personal')`,
		wsID, userID,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO workspace_members (workspace_id, user_id, role) VALUES (?, ?, ?)`,
		wsID, userID, RoleAdmin,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO documents (id, workspace_id, parent_id, is_root, title, content_json, content_text, position)
		 VALUES (?, ?, NULL, 1, 'Home', '[]', '', 0)`,
		rootDocID, wsID,
	); err != nil {
		return err
	}
	return nil
}

func isValidIconName(icon string) bool {
	if len(icon) > 96 {
		return false
	}
	for _, r := range icon {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != ':' {
			return false
		}
	}
	return true
}
