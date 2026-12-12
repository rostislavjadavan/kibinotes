package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"kibinotes/internal/blocks"
	"kibinotes/internal/databases"

	"github.com/labstack/echo/v4"
)

func mapDatabaseError(err error) error {
	switch {
	case errors.Is(err, databases.ErrWorkspaceNotFound),
		errors.Is(err, databases.ErrNotFound),
		errors.Is(err, databases.ErrPropertyNotFound),
		errors.Is(err, databases.ErrViewNotFound),
		errors.Is(err, databases.ErrRowNotFound):
		return echo.NewHTTPError(http.StatusNotFound, err.Error())
	case errors.Is(err, databases.ErrDocumentNotFound),
		errors.Is(err, databases.ErrLastView),
		errors.Is(err, databases.ErrInvalidInput):
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	default:
		return err
	}
}

func (a *App) handleListDatabases(c echo.Context) error {
	user := currentUser(c)
	items, err := a.databases.List(c.Request().Context(), user.ID, c.Param("workspaceId"), c.QueryParam("documentId"))
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusOK, map[string]any{"databases": items})
}

func (a *App) handleCreateDatabase(c echo.Context) error {
	var input struct {
		DocumentID      string `json:"documentId"`
		Title           string `json:"title"`
		InitialViewType string `json:"initialViewType"`
		ShowTitle       *bool  `json:"showTitle"`
		EmbedInDocument bool   `json:"embedInDocument"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	wsID := c.Param("workspaceId")
	detail, err := a.databases.Create(c.Request().Context(), user.ID, wsID, databases.CreateInput{
		DocumentID:      input.DocumentID,
		Title:           input.Title,
		InitialViewType: input.InitialViewType,
		ShowTitle:       input.ShowTitle,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	if input.EmbedInDocument {
		blockJSON, _ := json.Marshal(map[string]any{
			"type": "database",
			"props": map[string]any{
				"databaseId": detail.Database.ID,
			},
		})
		if _, err := a.documents.MutateBlocks(c.Request().Context(), user.ID, wsID, detail.Database.DocumentID, blocks.Mutation{
			Action: "append",
			Block:  blockJSON,
		}); err != nil {
			return mapDocumentError(err)
		}
	}
	return c.JSON(http.StatusCreated, detail)
}

func (a *App) handleGetDatabase(c echo.Context) error {
	user := currentUser(c)
	detail, err := a.databases.Get(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"))
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusOK, detail)
}

func (a *App) handleUpdateDatabase(c echo.Context) error {
	var input struct {
		Title     *string `json:"title"`
		ShowTitle *bool   `json:"showTitle"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	updated, err := a.databases.Update(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), databases.UpdateInput{
		Title:     input.Title,
		ShowTitle: input.ShowTitle,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusOK, updated)
}

func (a *App) handleDeleteDatabase(c echo.Context) error {
	user := currentUser(c)
	if err := a.databases.Delete(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId")); err != nil {
		return mapDatabaseError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleCreateDatabaseProperty(c echo.Context) error {
	var input struct {
		Name   string          `json:"name"`
		Type   string          `json:"type"`
		Config json.RawMessage `json:"config"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	prop, err := a.databases.CreateProperty(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), databases.CreatePropertyInput{
		Name:   input.Name,
		Type:   input.Type,
		Config: input.Config,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusCreated, prop)
}

func (a *App) handleUpdateDatabaseProperty(c echo.Context) error {
	var input struct {
		Name   *string         `json:"name"`
		Type   *string         `json:"type"`
		Config json.RawMessage `json:"config"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	prop, err := a.databases.UpdateProperty(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), c.Param("propertyId"), databases.UpdatePropertyInput{
		Name:   input.Name,
		Type:   input.Type,
		Config: input.Config,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusOK, prop)
}

func (a *App) handleDeleteDatabaseProperty(c echo.Context) error {
	user := currentUser(c)
	if err := a.databases.DeleteProperty(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), c.Param("propertyId")); err != nil {
		return mapDatabaseError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleReorderDatabaseProperties(c echo.Context) error {
	var input struct {
		PropertyIDs []string `json:"propertyIds"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	if err := a.databases.ReorderProperties(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), input.PropertyIDs); err != nil {
		return mapDatabaseError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleCreateDatabaseView(c echo.Context) error {
	var input struct {
		Name   string          `json:"name"`
		Type   string          `json:"type"`
		Config json.RawMessage `json:"config"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	view, err := a.databases.CreateView(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), databases.CreateViewInput{
		Name:   input.Name,
		Type:   input.Type,
		Config: input.Config,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusCreated, view)
}

func (a *App) handleUpdateDatabaseView(c echo.Context) error {
	var input struct {
		Name   *string         `json:"name"`
		Type   *string         `json:"type"`
		Config json.RawMessage `json:"config"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	view, err := a.databases.UpdateView(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), c.Param("viewId"), databases.UpdateViewInput{
		Name:   input.Name,
		Type:   input.Type,
		Config: input.Config,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusOK, view)
}

func (a *App) handleDeleteDatabaseView(c echo.Context) error {
	user := currentUser(c)
	if err := a.databases.DeleteView(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), c.Param("viewId")); err != nil {
		return mapDatabaseError(err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (a *App) handleCreateDatabaseRow(c echo.Context) error {
	var input struct {
		Title       string          `json:"title"`
		Icon        string          `json:"icon"`
		Properties  map[string]any  `json:"properties"`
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
	row, err := a.databases.CreateRow(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), databases.CreateRowInput{
		Title:       input.Title,
		Icon:        input.Icon,
		Properties:  input.Properties,
		ContentJSON: contentJSON,
		ContentText: input.ContentText,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusCreated, row)
}

func (a *App) handleUpdateDatabaseRow(c echo.Context) error {
	var input struct {
		Title      *string        `json:"title"`
		Icon       *string        `json:"icon"`
		Properties map[string]any `json:"properties"`
		Position   *int           `json:"position"`
	}
	if err := c.Bind(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid request body")
	}

	user := currentUser(c)
	row, err := a.databases.UpdateRow(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), c.Param("rowId"), databases.UpdateRowInput{
		Title:      input.Title,
		Icon:       input.Icon,
		Properties: input.Properties,
		Position:   input.Position,
	})
	if err != nil {
		return mapDatabaseError(err)
	}
	return c.JSON(http.StatusOK, row)
}

func (a *App) handleDeleteDatabaseRow(c echo.Context) error {
	user := currentUser(c)
	if err := a.databases.DeleteRow(c.Request().Context(), user.ID, c.Param("workspaceId"), c.Param("databaseId"), c.Param("rowId")); err != nil {
		return mapDatabaseError(err)
	}
	return c.NoContent(http.StatusNoContent)
}
