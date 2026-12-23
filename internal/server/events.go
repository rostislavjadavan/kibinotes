package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"kibinotes/internal/events"
	"kibinotes/internal/workspaces"

	"github.com/labstack/echo/v4"
)

const sseHeartbeatInterval = 25 * time.Second

func (a *App) handleWorkspaceEvents(c echo.Context) error {
	user := currentUser(c)
	workspaceID := c.Param("workspaceId")
	if err := a.workspaces.VerifyOwner(c.Request().Context(), user.ID, workspaceID); err != nil {
		if errors.Is(err, workspaces.ErrNotFound) {
			return echo.NewHTTPError(http.StatusNotFound, err.Error())
		}
		return err
	}

	clientID := strings.TrimSpace(c.QueryParam("clientId"))
	if clientID == "" {
		clientID = strings.TrimSpace(c.Request().Header.Get("X-Kibinotes-Client-ID"))
	}
	if len(clientID) > 64 {
		clientID = clientID[:64]
	}

	ch, unsubscribe := a.events.Subscribe(workspaceID, clientID)
	defer unsubscribe()

	res := c.Response()
	res.Header().Set(echo.HeaderContentType, "text/event-stream; charset=utf-8")
	res.Header().Set("Cache-Control", "no-cache, no-transform")
	res.Header().Set("Connection", "keep-alive")
	res.Header().Set("X-Accel-Buffering", "no")
	res.WriteHeader(http.StatusOK)

	connectedMap := map[string]string{
		"workspaceId": workspaceID,
		"version":     a.version,
	}
	if a.buildID != "" {
		connectedMap["buildId"] = a.buildID
	}
	connectedPayload, _ := json.Marshal(connectedMap)
	if _, err := fmt.Fprintf(res, "event: connected\ndata: %s\n\n", connectedPayload); err != nil {
		return nil
	}
	res.Flush()

	ctx := c.Request().Context()
	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case evt := <-ch:
			data, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(res, "event: %s\ndata: %s\n\n", evt.Type, data); err != nil {
				return nil
			}
			res.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprint(res, ": ping\n\n"); err != nil {
				return nil
			}
			res.Flush()
		}
	}
}

func attachClientID(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		clientID := strings.TrimSpace(c.Request().Header.Get("X-Kibinotes-Client-ID"))
		if len(clientID) > 64 {
			clientID = clientID[:64]
		}
		if clientID != "" {
			req := c.Request()
			c.SetRequest(req.WithContext(events.WithClientID(req.Context(), clientID)))
		}
		return next(c)
	}
}
