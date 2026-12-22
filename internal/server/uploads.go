package server

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"kibinotes/internal/uploads"

	"github.com/labstack/echo/v4"
)

func (a *App) handleUploadFile(c echo.Context) error {
	if a.uploads == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "file uploads are not configured")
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

		rec, uploadErr := a.uploads.Create(
			c.Request().Context(),
			user.ID,
			workspaceID,
			part.FileName(),
			part,
			a.maxUploadBytes,
		)
		_ = part.Close()
		if uploadErr != nil {
			switch {
			case errors.Is(uploadErr, uploads.ErrNotFound):
				return echo.NewHTTPError(http.StatusNotFound, "workspace not found")
			case errors.Is(uploadErr, uploads.ErrEmptyFile):
				return echo.NewHTTPError(http.StatusBadRequest, uploadErr.Error())
			case errors.Is(uploadErr, uploads.ErrFileTooLarge):
				return echo.NewHTTPError(http.StatusRequestEntityTooLarge, a.maxUploadTooLargeMessage())
			default:
				return uploadErr
			}
		}
		return c.JSON(http.StatusCreated, rec)
	}

	return echo.NewHTTPError(http.StatusBadRequest, "missing 'file' form field")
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

func (a *App) maxUploadTooLargeMessage() string {
	mb := a.maxUploadBytes / (1024 * 1024)
	if mb < 1 {
		return fmt.Sprintf("file exceeds maximum size of %d bytes", a.maxUploadBytes)
	}
	return fmt.Sprintf("file exceeds maximum size of %d MB", mb)
}
