package workspaces

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const DefaultInviteTTL = 7 * 24 * time.Hour

type Member struct {
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	CreatedAt string `json:"createdAt"`
}

type Invite struct {
	ID                string `json:"id"`
	WorkspaceID       string `json:"workspaceId"`
	Role              string `json:"role"`
	CreatedByUsername string `json:"createdByUsername"`
	ExpiresAt         string `json:"expiresAt"`
	CreatedAt         string `json:"createdAt"`
}

type InvitePreview struct {
	WorkspaceID    string `json:"workspaceId"`
	WorkspaceName  string `json:"workspaceName"`
	WorkspaceIcon  string `json:"workspaceIcon"`
	WorkspaceColor string `json:"workspaceColor"`
	Role           string `json:"role"`
	InvitedBy      string `json:"invitedBy"`
	ExpiresAt      string `json:"expiresAt"`
	AlreadyMember  bool   `json:"alreadyMember"`
}

// HashInviteToken returns the SHA-256 hex digest stored in workspace_invites.token_hash.
func HashInviteToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func generateInviteToken() (raw, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashInviteToken(raw), nil
}

// ListMembers returns all members of a workspace (accessible to any workspace member).
func (r *Repository) ListMembers(ctx context.Context, userID, workspaceID string) ([]Member, error) {
	if _, err := r.VerifyMember(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT wm.user_id, u.username, wm.role, wm.created_at
		 FROM workspace_members wm
		 JOIN users u ON u.id = wm.user_id
		 WHERE wm.workspace_id = ?
		 ORDER BY CASE wm.role WHEN 'admin' THEN 0 ELSE 1 END, u.username COLLATE NOCASE ASC`,
		workspaceID,
	)
	if err != nil {
		return nil, fmt.Errorf("list workspace members: %w", err)
	}
	defer rows.Close()

	members := make([]Member, 0)
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Username, &m.Role, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan workspace member: %w", err)
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

// UpdateMemberRole changes a member's role (admin only, preserving at least one admin).
func (r *Repository) UpdateMemberRole(ctx context.Context, actorUserID, workspaceID, targetUserID, newRole string) (Member, error) {
	newRole = strings.ToLower(strings.TrimSpace(newRole))
	if !IsValidRole(newRole) {
		return Member{}, ErrInvalidRole
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Member{}, err
	}
	defer tx.Rollback()

	if err := r.requireAdminTx(ctx, tx, actorUserID, workspaceID); err != nil {
		return Member{}, err
	}

	var currentRole string
	err = tx.QueryRowContext(
		ctx,
		`SELECT role FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, targetUserID,
	).Scan(&currentRole)
	if errors.Is(err, sql.ErrNoRows) {
		return Member{}, ErrMemberNotFound
	}
	if err != nil {
		return Member{}, err
	}

	if currentRole == RoleAdmin && newRole != RoleAdmin {
		var adminCount int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM workspace_members WHERE workspace_id = ? AND role = ?`,
			workspaceID, RoleAdmin,
		).Scan(&adminCount); err != nil {
			return Member{}, err
		}
		if adminCount <= 1 {
			return Member{}, ErrLastAdmin
		}
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE workspace_members SET role = ? WHERE workspace_id = ? AND user_id = ?`,
		newRole, workspaceID, targetUserID,
	); err != nil {
		return Member{}, fmt.Errorf("update member role: %w", err)
	}

	// Keep workspaces.owner_id pointing to an admin if the owner was demoted.
	if currentRole == RoleAdmin && newRole != RoleAdmin {
		var anotherAdminID string
		if err := tx.QueryRowContext(
			ctx,
			`SELECT user_id FROM workspace_members WHERE workspace_id = ? AND role = ? LIMIT 1`,
			workspaceID, RoleAdmin,
		).Scan(&anotherAdminID); err == nil {
			_, _ = tx.ExecContext(
				ctx,
				`UPDATE workspaces SET owner_id = ? WHERE id = ? AND owner_id = ?`,
				anotherAdminID, workspaceID, targetUserID,
			)
		}
	}

	var updated Member
	if err := tx.QueryRowContext(
		ctx,
		`SELECT wm.user_id, u.username, wm.role, wm.created_at
		 FROM workspace_members wm
		 JOIN users u ON u.id = wm.user_id
		 WHERE wm.workspace_id = ? AND wm.user_id = ?`,
		workspaceID, targetUserID,
	).Scan(&updated.UserID, &updated.Username, &updated.Role, &updated.CreatedAt); err != nil {
		return Member{}, fmt.Errorf("load updated member: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Member{}, err
	}
	r.publishWorkspaceEvent(ctx, workspaceID)
	return updated, nil
}

// RemoveMember removes targetUserID from workspaceID. Allowed for self-leave or by an admin.
func (r *Repository) RemoveMember(ctx context.Context, actorUserID, workspaceID, targetUserID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var actorRole string
	err = tx.QueryRowContext(
		ctx,
		`SELECT role FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, actorUserID,
	).Scan(&actorRole)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	isSelf := actorUserID == targetUserID
	if !isSelf && actorRole != RoleAdmin {
		return ErrForbidden
	}

	var targetRole string
	err = tx.QueryRowContext(
		ctx,
		`SELECT role FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, targetUserID,
	).Scan(&targetRole)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMemberNotFound
	}
	if err != nil {
		return err
	}

	// Never allow removing/leaving as the last admin.
	if targetRole == RoleAdmin {
		var adminCount int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM workspace_members WHERE workspace_id = ? AND role = ?`,
			workspaceID, RoleAdmin,
		).Scan(&adminCount); err != nil {
			return err
		}
		if adminCount <= 1 {
			return ErrLastAdmin
		}
	}

	var targetWorkspaceCount int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM workspace_members WHERE user_id = ?`,
		targetUserID,
	).Scan(&targetWorkspaceCount); err != nil {
		return err
	}
	if targetWorkspaceCount <= 1 {
		if isSelf {
			return ErrLastWorkspace
		}
		// Admin removing a member whose only workspace is this one: auto-provision a fresh Personal workspace.
		if err := provisionPersonalWorkspaceTx(ctx, tx, targetUserID); err != nil {
			return fmt.Errorf("provision personal workspace for removed member: %w", err)
		}
	}

	// If departing user is workspaces.owner_id, transfer owner_id to another remaining admin.
	var nextAdminID string
	if err := tx.QueryRowContext(
		ctx,
		`SELECT user_id FROM workspace_members WHERE workspace_id = ? AND user_id != ? AND role = ? LIMIT 1`,
		workspaceID, targetUserID, RoleAdmin,
	).Scan(&nextAdminID); err == nil {
		_, _ = tx.ExecContext(
			ctx,
			`UPDATE workspaces SET owner_id = ? WHERE id = ? AND owner_id = ?`,
			nextAdminID, workspaceID, targetUserID,
		)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, targetUserID,
	); err != nil {
		return fmt.Errorf("delete workspace member: %w", err)
	}

	// Remove any API key workspace bindings for the removed user on this workspace.
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM api_key_workspaces
		 WHERE workspace_id = ?
		   AND api_key_id IN (SELECT id FROM api_keys WHERE user_id = ?)`,
		workspaceID, targetUserID,
	); err != nil {
		return fmt.Errorf("cleanup api key workspace bindings: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.publishWorkspaceEvent(ctx, workspaceID)
	return nil
}

// ListInvites returns active (unused, unexpired) invite links for a workspace (admin only).
func (r *Repository) ListInvites(ctx context.Context, userID, workspaceID string) ([]Invite, error) {
	role, err := r.VerifyMember(ctx, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	if role != RoleAdmin {
		return nil, ErrForbidden
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	_, _ = r.db.ExecContext(
		ctx,
		`DELETE FROM workspace_invites WHERE workspace_id = ? AND used_at IS NULL AND expires_at <= ?`,
		workspaceID, nowStr,
	)

	rows, err := r.db.QueryContext(
		ctx,
		`SELECT wi.id, wi.workspace_id, wi.role, u.username, wi.expires_at, wi.created_at
		 FROM workspace_invites wi
		 JOIN users u ON u.id = wi.created_by
		 WHERE wi.workspace_id = ? AND wi.used_at IS NULL AND wi.expires_at > ?
		 ORDER BY wi.created_at DESC, wi.id DESC`,
		workspaceID, nowStr,
	)
	if err != nil {
		return nil, fmt.Errorf("list workspace invites: %w", err)
	}
	defer rows.Close()

	invites := make([]Invite, 0)
	for rows.Next() {
		var inv Invite
		if err := rows.Scan(&inv.ID, &inv.WorkspaceID, &inv.Role, &inv.CreatedByUsername, &inv.ExpiresAt, &inv.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan workspace invite: %w", err)
		}
		invites = append(invites, inv)
	}
	return invites, rows.Err()
}

// CreateInvite generates a single-use, expiring shareable invite token (admin only).
func (r *Repository) CreateInvite(ctx context.Context, userID, workspaceID, role string, ttl time.Duration) (Invite, string, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = RoleEditor
	}
	if !IsValidRole(role) {
		return Invite{}, "", ErrInvalidRole
	}
	if ttl <= 0 {
		ttl = DefaultInviteTTL
	}

	callerRole, err := r.VerifyMember(ctx, userID, workspaceID)
	if err != nil {
		return Invite{}, "", err
	}
	if callerRole != RoleAdmin {
		return Invite{}, "", ErrForbidden
	}

	rawToken, tokenHash, err := generateInviteToken()
	if err != nil {
		return Invite{}, "", fmt.Errorf("generate invite token: %w", err)
	}

	inviteID := uuid.NewString()
	expiresAt := time.Now().UTC().Add(ttl).Format(time.RFC3339)

	if _, err := r.db.ExecContext(
		ctx,
		`INSERT INTO workspace_invites (id, workspace_id, created_by, token_hash, role, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		inviteID, workspaceID, userID, tokenHash, role, expiresAt,
	); err != nil {
		return Invite{}, "", fmt.Errorf("insert workspace invite: %w", err)
	}

	var inv Invite
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT wi.id, wi.workspace_id, wi.role, u.username, wi.expires_at, wi.created_at
		 FROM workspace_invites wi
		 JOIN users u ON u.id = wi.created_by
		 WHERE wi.id = ?`,
		inviteID,
	).Scan(&inv.ID, &inv.WorkspaceID, &inv.Role, &inv.CreatedByUsername, &inv.ExpiresAt, &inv.CreatedAt); err != nil {
		return Invite{}, "", fmt.Errorf("load created invite: %w", err)
	}
	return inv, rawToken, nil
}

// RevokeInvite deletes an invite link (admin only).
func (r *Repository) RevokeInvite(ctx context.Context, userID, workspaceID, inviteID string) error {
	callerRole, err := r.VerifyMember(ctx, userID, workspaceID)
	if err != nil {
		return err
	}
	if callerRole != RoleAdmin {
		return ErrForbidden
	}

	res, err := r.db.ExecContext(
		ctx,
		`DELETE FROM workspace_invites WHERE id = ? AND workspace_id = ?`,
		inviteID, workspaceID,
	)
	if err != nil {
		return fmt.Errorf("delete workspace invite: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrInviteNotFound
	}
	return nil
}

// PreviewInvite returns public invite metadata for a raw token (optional viewerUserID checks membership).
func (r *Repository) PreviewInvite(ctx context.Context, rawToken, viewerUserID string) (InvitePreview, error) {
	if strings.TrimSpace(rawToken) == "" {
		return InvitePreview{}, ErrInviteNotFound
	}
	tokenHash := HashInviteToken(rawToken)

	var p InvitePreview
	var usedAt sql.NullString
	err := r.db.QueryRowContext(
		ctx,
		`SELECT wi.workspace_id, w.name, w.icon, w.color, wi.role, u.username, wi.expires_at, wi.used_at
		 FROM workspace_invites wi
		 JOIN workspaces w ON w.id = wi.workspace_id
		 JOIN users u ON u.id = wi.created_by
		 WHERE wi.token_hash = ?`,
		tokenHash,
	).Scan(
		&p.WorkspaceID, &p.WorkspaceName, &p.WorkspaceIcon, &p.WorkspaceColor,
		&p.Role, &p.InvitedBy, &p.ExpiresAt, &usedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return InvitePreview{}, ErrInviteNotFound
	}
	if err != nil {
		return InvitePreview{}, fmt.Errorf("preview invite: %w", err)
	}
	if usedAt.Valid {
		return InvitePreview{}, ErrInviteNotFound
	}
	expiresAt, err := time.Parse(time.RFC3339, p.ExpiresAt)
	if err != nil || time.Now().UTC().After(expiresAt) {
		return InvitePreview{}, ErrInviteNotFound
	}

	if viewerUserID != "" {
		var exists int
		if err := r.db.QueryRowContext(
			ctx,
			`SELECT 1 FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
			p.WorkspaceID, viewerUserID,
		).Scan(&exists); err == nil {
			p.AlreadyMember = true
		}
	}
	return p, nil
}

// AcceptInvite joins an authenticated user to the workspace named by rawToken.
// If the user is already a member, it returns the workspace without consuming the invite.
func (r *Repository) AcceptInvite(ctx context.Context, rawToken, userID string) (Workspace, error) {
	if strings.TrimSpace(rawToken) == "" {
		return Workspace{}, ErrInviteNotFound
	}
	tokenHash := HashInviteToken(rawToken)

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Workspace{}, err
	}
	defer tx.Rollback()

	var inviteID, workspaceID, role, expiresRaw string
	var usedAt sql.NullString
	err = tx.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, role, expires_at, used_at
		 FROM workspace_invites
		 WHERE token_hash = ?`,
		tokenHash,
	).Scan(&inviteID, &workspaceID, &role, &expiresRaw, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrInviteNotFound
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("lookup invite: %w", err)
	}
	if usedAt.Valid {
		return Workspace{}, ErrInviteNotFound
	}
	expiresAt, err := time.Parse(time.RFC3339, expiresRaw)
	if err != nil || time.Now().UTC().After(expiresAt) {
		return Workspace{}, ErrInviteNotFound
	}

	var already int
	err = tx.QueryRowContext(
		ctx,
		`SELECT 1 FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, userID,
	).Scan(&already)
	if err == nil {
		ws, err := loadWorkspaceForUserTx(ctx, tx, userID, workspaceID)
		if err != nil {
			return Workspace{}, err
		}
		if err := tx.Commit(); err != nil {
			return Workspace{}, err
		}
		return ws, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO workspace_members (workspace_id, user_id, role) VALUES (?, ?, ?)`,
		workspaceID, userID, role,
	); err != nil {
		return Workspace{}, fmt.Errorf("insert workspace member: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE workspace_invites SET used_at = CURRENT_TIMESTAMP, used_by = ? WHERE id = ?`,
		userID, inviteID,
	); err != nil {
		return Workspace{}, fmt.Errorf("consume workspace invite: %w", err)
	}

	ws, err := loadWorkspaceForUserTx(ctx, tx, userID, workspaceID)
	if err != nil {
		return Workspace{}, err
	}

	if err := tx.Commit(); err != nil {
		return Workspace{}, err
	}
	r.publishWorkspaceEvent(ctx, workspaceID)
	return ws, nil
}
