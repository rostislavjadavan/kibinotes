package server

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"kibinotes/internal/uploads"
	"kibinotes/internal/workspaces"

	"github.com/labstack/echo/v4"
)

func (a *App) handleUploadFile(c echo.Context) error {
	if a.uploads == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "file uploads are not configured")
	}

	kind := strings.ToLower(strings.TrimSpace(c.QueryParam("kind")))
	if kind == "" {
		kind = uploads.KindMedia
	}
	if !uploads.IsValidKind(kind) {
		return echo.NewHTTPError(http.StatusBadRequest, uploads.ErrInvalidKind.Error())
	}

	maxBytes := a.maxUploadBytes
	if kind == uploads.KindIcon && maxBytes > uploads.MaxIconUploadBytes {
		maxBytes = uploads.MaxIconUploadBytes
	}

	mr, err := c.Request().MultipartReader()
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "expected multipart/form-data upload")
	}

	user := currentUser(c)
	workspaceID := c.Param("workspaceId")

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "invalid multipart upload")
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}

		rec, uploadErr := a.uploads.CreateWithKind(
			c.Request().Context(),
			user.ID,
			workspaceID,
			kind,
			part.FileName(),
			part,
			maxBytes,
		)
		_ = part.Close()
		if uploadErr != nil {
			switch {
			case errors.Is(uploadErr, uploads.ErrNotFound):
				return echo.NewHTTPError(http.StatusNotFound, "workspace not found")
			case errors.Is(uploadErr, uploads.ErrEmptyFile),
				errors.Is(uploadErr, uploads.ErrInvalidKind),
				errors.Is(uploadErr, uploads.ErrInvalidImage),
				errors.Is(uploadErr, uploads.ErrIconDimensionsTooLarge):
				return echo.NewHTTPError(http.StatusBadRequest, uploadErr.Error())
			case errors.Is(uploadErr, uploads.ErrFileTooLarge):
				return echo.NewHTTPError(http.StatusRequestEntityTooLarge, uploadTooLargeMessage(maxBytes))
			default:
				return uploadErr
			}
		}
		return c.JSON(http.StatusCreated, rec)
	}

	return echo.NewHTTPError(http.StatusBadRequest, "missing 'file' form field")
}

func (a *App) handleListUploads(c echo.Context) error {
	if a.uploads == nil {
		return c.JSON(http.StatusOK, map[string]any{"uploads": []uploads.Upload{}})
	}

	kind := strings.ToLower(strings.TrimSpace(c.QueryParam("kind")))
	if kind != "" && !uploads.IsValidKind(kind) {
		return echo.NewHTTPError(http.StatusBadRequest, uploads.ErrInvalidKind.Error())
	}

	user := currentUser(c)
	items, err := a.uploads.ListByKind(c.Request().Context(), user.ID, c.Param("workspaceId"), kind, 100)
	if err != nil {
		if errors.Is(err, uploads.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "workspace not found")
		}
		if errors.Is(err, uploads.ErrInvalidKind) {
			return echo.NewHTTPError(http.StatusBadRequest, err.Error())
		}
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"uploads": items})
}

func (a *App) handleServeUpload(c echo.Context) error {
	if a.uploads == nil {
		return echo.NewHTTPError(http.StatusNotFound, "upload not found")
	}

	user := currentUser(c)
	uploadID := c.Param("uploadId")
	rec, err := a.uploads.GetByIDForOwner(c.Request().Context(), user.ID, uploadID)
	if err != nil {
		if errors.Is(err, uploads.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "upload not found")
		}
		return err
	}

	if key := currentAPIKey(c); key != nil && !key.CanAccessWorkspace(rec.WorkspaceID) {
		return echo.NewHTTPError(http.StatusForbidden, "API key does not have access to this workspace")
	}

	f, modTime, err := a.uploads.Open(c.Request().Context(), rec)
	if err != nil {
		if errors.Is(err, uploads.ErrFileNotFound) {
			slog.Warn("upload record exists in DB but file is missing on disk", "uploadId", rec.ID, "key", rec.StorageKey)
			return echo.NewHTTPError(http.StatusNotFound, "upload file not found")
		}
		return err
	}
	defer f.Close()

	headers := c.Response().Header()
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Cache-Control", "private, max-age=31536000, immutable")

	if uploads.IsInlineSafe(rec.MimeType) {
		headers.Set("Content-Type", rec.MimeType)
		headers.Set("Content-Disposition", uploads.ContentDisposition("inline", rec.Filename))
	} else {
		// Force download and sandbox any non-allowlisted type so HTML/SVG/scripts can never execute in-origin.
		headers.Set("Content-Type", "application/octet-stream")
		headers.Set("Content-Disposition", uploads.ContentDisposition("attachment", rec.Filename))
		headers.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	}

	// Pass empty name so http.ServeContent never overrides our explicit Content-Type from the extension.
	http.ServeContent(c.Response(), c.Request(), "", modTime, f)
	return nil
}

// handleServeInviteIcon serves a workspace's custom uploaded icon for a valid, active invite token
// without granting access to any other upload in the workspace.
func (a *App) handleServeInviteIcon(c echo.Context) error {
	if a.uploads == nil {
		return echo.NewHTTPError(http.StatusNotFound, "icon not found")
	}

	preview, err := a.workspaces.PreviewInvite(c.Request().Context(), c.Param("token"), "")
	if err != nil {
		if errors.Is(err, workspaces.ErrInviteNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "invite not found or expired")
		}
		return err
	}
	if !strings.HasPrefix(preview.WorkspaceIcon, "upload:") {
		return echo.NewHTTPError(http.StatusNotFound, "workspace has no uploaded icon")
	}
	uploadID := strings.TrimPrefix(preview.WorkspaceIcon, "upload:")
	if uploadID == "" || strings.Contains(uploadID, ":") {
		return echo.NewHTTPError(http.StatusNotFound, "icon not found")
	}

	rec, err := a.uploads.GetForInviteIcon(c.Request().Context(), preview.WorkspaceID, uploadID)
	if err != nil {
		if errors.Is(err, uploads.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "icon not found")
		}
		return err
	}

	f, modTime, err := a.uploads.Open(c.Request().Context(), rec)
	if err != nil {
		if errors.Is(err, uploads.ErrFileNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, "icon not found")
		}
		return err
	}
	defer f.Close()

	headers := c.Response().Header()
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Cache-Control", "private, max-age=300")
	headers.Set("Content-Type", rec.MimeType)
	headers.Set("Content-Disposition", uploads.ContentDisposition("inline", rec.Filename))
	http.ServeContent(c.Response(), c.Request(), "", modTime, f)
	return nil
}

func uploadTooLargeMessage(maxBytes int64) string {
	mb := maxBytes / (1024 * 1024)
	if mb < 1 {
		return fmt.Sprintf("file exceeds maximum size of %d bytes", maxBytes)
	}
	return fmt.Sprintf("file exceeds maximum size of %d MB", mb)
}
