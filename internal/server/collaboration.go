package server

import (
	"errors"
	"net/http"

	"kibinotes/internal/auth"
	"kibinotes/internal/events"
	"kibinotes/internal/workspaces"

	"github.com/labstack/echo/v4"
)

func (a *App) handleListWorkspaceMembers(c echo.Context) error {
	user := currentUser(c)
	members, err := a.workspaces.ListMembers(c.Request().Context(), user.ID, c.Param("workspaceId"))
	if err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"members": members})
}

func (a *App) handleUpdateWorkspaceMemberRole(c echo.Context) error {
	var input struct {
		Role string `json:"role"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	member, err := a.workspaces.UpdateMemberRole(
		c.Request().Context(),
		user.ID,
		c.Param("workspaceId"),
		c.Param("userId"),
		input.Role,
	)
	if err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.JSON(http.StatusOK, member)
}

func (a *App) handleRemoveWorkspaceMember(c echo.Context) error {
	user := currentUser(c)
	if err := a.workspaces.RemoveMember(
		c.Request().Context(),
		user.ID,
		c.Param("workspaceId"),
		c.Param("userId"),
	); err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleListWorkspaceInvites(c echo.Context) error {
	user := currentUser(c)
	invites, err := a.workspaces.ListInvites(c.Request().Context(), user.ID, c.Param("workspaceId"))
	if err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"invites": invites})
}

func (a *App) handleCreateWorkspaceInvite(c echo.Context) error {
	var input struct {
		Role string `json:"role"`
	}
	// Body is optional; defaults to "editor".
	_ = c.Bind(&input)

	user := currentUser(c)
	inv, rawToken, err := a.workspaces.CreateInvite(
		c.Request().Context(),
		user.ID,
		c.Param("workspaceId"),
		input.Role,
		workspaces.DefaultInviteTTL,
	)
	if err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.JSON(http.StatusCreated, map[string]any{
		"invite": inv,
		"token":  rawToken,
		"path":   "/invite/" + rawToken,
	})
}

func (a *App) handleRevokeWorkspaceInvite(c echo.Context) error {
	user := currentUser(c)
	if err := a.workspaces.RevokeInvite(
		c.Request().Context(),
		user.ID,
		c.Param("workspaceId"),
		c.Param("inviteId"),
	); err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handlePreviewInvite(c echo.Context) error {
	viewerUserID := ""
	if cookie, err := c.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		if user, authErr := a.auth.Authenticate(c.Request().Context(), cookie.Value); authErr == nil {
			viewerUserID = user.ID
		}
	}
	preview, err := a.workspaces.PreviewInvite(c.Request().Context(), c.Param("token"), viewerUserID)
	if err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.JSON(http.StatusOK, preview)
}

func (a *App) handleAcceptInvite(c echo.Context) error {
	user := currentUser(c)
	ws, err := a.workspaces.AcceptInvite(c.Request().Context(), c.Param("token"), user.ID)
	if err != nil {
		return mapWorkspaceCollaborationError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"workspace": ws})
}

func (a *App) handleSignupWithInvite(c echo.Context) error {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	res, err := a.auth.SignupWithInvite(
		c.Request().Context(),
		input.Username,
		input.Password,
		c.Param("token"),
	)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidUsername), errors.Is(err, auth.ErrInvalidPassword):
			return echo.NewHTTPError(http.StatusBadRequest, err.Error())
		case errors.Is(err, auth.ErrUsernameTaken):
			return echo.NewHTTPError(http.StatusConflict, err.Error())
		case errors.Is(err, auth.ErrInvalidInvite):
			return echo.NewHTTPError(http.StatusNotFound, err.Error())
		default:
			return err
		}
	}

	if a.events != nil {
		a.events.Publish(c.Request().Context(), events.Event{
			Type:        events.TypeWorkspaceUpdated,
			WorkspaceID: res.DefaultWorkspaceID,
		})
	}

	a.setSessionCookie(c, res.SessionToken, res.ExpiresAt)
	return c.JSON(http.StatusCreated, map[string]any{
		"user":               res.User,
		"defaultWorkspaceId": res.DefaultWorkspaceID,
		"defaultDocumentId":  res.DefaultDocumentID,
	})
}

func mapWorkspaceCollaborationError(err error) error {
	switch {
	case errors.Is(err, workspaces.ErrNotFound),
		errors.Is(err, workspaces.ErrMemberNotFound),
		errors.Is(err, workspaces.ErrInviteNotFound):
		return echo.NewHTTPError(http.StatusNotFound, err.Error())
	case errors.Is(err, workspaces.ErrForbidden):
		return echo.NewHTTPError(http.StatusForbidden, err.Error())
	case errors.Is(err, workspaces.ErrInvalidRole),
		errors.Is(err, workspaces.ErrLastAdmin),
		errors.Is(err, workspaces.ErrLastWorkspace),
		errors.Is(err, workspaces.ErrInvalidInput):
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	default:
		return err
	}
}
