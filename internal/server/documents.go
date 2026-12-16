package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"kibinotes/internal/blocks"
	"kibinotes/internal/documents"

	"github.com/labstack/echo/v4"
)

func mapDocumentError(err error) error {
	switch {
	case errors.Is(err, documents.ErrWorkspaceNotFound),
		errors.Is(err, documents.ErrNotFound),
		errors.Is(err, documents.ErrBlockNotFound),
		errors.Is(err, documents.ErrRevisionNotFound):
		return echo.NewHTTPError(http.StatusNotFound, err.Error())
	case errors.Is(err, documents.ErrParentNotFound),
		errors.Is(err, documents.ErrRootImmutable),
		errors.Is(err, documents.ErrCycle),
		errors.Is(err, documents.ErrInvalidInput),
		errors.Is(err, documents.ErrInTrash):
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	case errors.Is(err, documents.ErrConflict):
		return echo.NewHTTPError(http.StatusConflict, err.Error())
	default:
		return err
	}
}

func (a *App) handleListDocuments(c echo.Context) error {
	user := currentUser(c)
	items, err := a.documents.ListTree(c.Request().Context(), user.ID, c.Param("workspaceId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"documents": items})
}

func (a *App) handleCreateDocument(c echo.Context) error {
	var input struct {
		ParentID    string          `json:"parentId"`
		Title       string          `json:"title"`
		Icon        string          `json:"icon"`
		ContentJSON string          `json:"contentJson"`
		Blocks      json.RawMessage `json:"blocks"`
		ContentText *string         `json:"contentText"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	contentJSON := input.ContentJSON
	if trimmed := bytes.TrimSpace(input.Blocks); len(trimmed) > 0 && string(trimmed) != "null" {
		contentJSON = string(trimmed)
	}

	user := currentUser(c)
	doc, err := a.documents.CreateWithInput(c.Request().Context(), user.ID, c.Param("workspaceId"), documents.CreateInput{
		ParentID:    input.ParentID,
		Title:       input.Title,
		Icon:        input.Icon,
		ContentJSON: contentJSON,
		ContentText: input.ContentText,
	})
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusCreated, doc)
}

func (a *App) handleGetDocument(c echo.Context) error {
	user := currentUser(c)
	doc, err := a.documents.Get(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, doc)
}

func (a *App) handleUpdateDocument(c echo.Context) error {
	var input struct {
		Title           *string         `json:"title"`
		Icon            *string         `json:"icon"`
		FullWidth       *bool           `json:"fullWidth"`
		Properties      map[string]any  `json:"properties"`
		ContentJSON     *string         `json:"contentJson"`
		Blocks          json.RawMessage `json:"blocks"`
		ContentText     *string         `json:"contentText"`
		ExpectedVersion *int            `json:"expectedVersion"`
		SnapshotReason  string          `json:"snapshotReason"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	contentJSON := input.ContentJSON
	if trimmed := bytes.TrimSpace(input.Blocks); len(trimmed) > 0 && string(trimmed) != "null" {
		s := string(trimmed)
		contentJSON = &s
	}

	snapshotReason := ""
	if input.SnapshotReason == documents.RevisionReasonBeforeOverwrite {
		snapshotReason = documents.RevisionReasonBeforeOverwrite
	}

	user := currentUser(c)
	doc, err := a.documents.Update(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"), documents.UpdateInput{
		Title:           input.Title,
		Icon:            input.Icon,
		FullWidth:       input.FullWidth,
		Properties:      input.Properties,
		ContentJSON:     contentJSON,
		ContentText:     input.ContentText,
		ExpectedVersion: input.ExpectedVersion,
		SnapshotReason:  snapshotReason,
	})
	if err != nil {
		var conflictErr *documents.ConflictError
		if errors.As(err, &conflictErr) {
			return c.JSON(http.StatusConflict, map[string]any{
				"message": conflictErr.Error(),
				"code":    "version_conflict",
				"current": conflictErr.Current,
			})
		}
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, doc)
}

func (a *App) handleMutateDocumentBlocks(c echo.Context) error {
	var mutation blocks.Mutation
	if err := c.Bind(&mutation); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	doc, err := a.documents.MutateBlocks(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"), mutation)
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, doc)
}

func (a *App) handleMoveDocument(c echo.Context) error {
	var input struct {
		ParentID string `json:"parentId"`
		Position int    `json:"position"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	if err := a.documents.Move(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"), input.ParentID, input.Position); err != nil {
		return mapDocumentError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleDeleteDocument(c echo.Context) error {
	user := currentUser(c)
	if err := a.documents.Delete(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId")); err != nil {
		return mapDocumentError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleSearchDocuments(c echo.Context) error {
	user := currentUser(c)
	results, err := a.documents.Search(c.Request().Context(), user.ID, c.Param("workspaceId"), c.QueryParam("q"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"results": results})
}

func (a *App) handleListTrash(c echo.Context) error {
	user := currentUser(c)
	items, err := a.documents.ListTrash(c.Request().Context(), user.ID, c.Param("workspaceId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"documents": items})
}

func (a *App) handleRestoreDocument(c echo.Context) error {
	user := currentUser(c)
	doc, err := a.documents.Restore(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, doc)
}

func (a *App) handleListDocumentRevisions(c echo.Context) error {
	user := currentUser(c)
	revisions, err := a.documents.ListRevisions(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"revisions": revisions})
}

func (a *App) handleGetDocumentRevision(c echo.Context) error {
	user := currentUser(c)
	rev, err := a.documents.GetRevision(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"), c.Param("revisionId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, rev)
}

func (a *App) handleCreateDocumentRevision(c echo.Context) error {
	user := currentUser(c)
	rev, err := a.documents.CreateRevision(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusCreated, rev)
}

func (a *App) handleRestoreDocumentRevision(c echo.Context) error {
	user := currentUser(c)
	doc, err := a.documents.RestoreRevision(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId"), c.Param("revisionId"))
	if err != nil {
		return mapDocumentError(err)
	}
	return c.JSON(http.StatusOK, doc)
}

func (a *App) handlePermanentDeleteDocument(c echo.Context) error {
	user := currentUser(c)
	if err := a.documents.PermanentDelete(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("docId")); err != nil {
		return mapDocumentError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleEmptyTrash(c echo.Context) error {
	user := currentUser(c)
	if err := a.documents.EmptyTrash(c.Request().Context(), user.ID, c.Param("workspaceId")); err != nil {
		return mapDocumentError(err)
	}
	return c.NoContent(http.StatusNoContent)
}
