package server

import (
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"kibinotes/internal/apikeys"
	"kibinotes/internal/auth"
	"kibinotes/internal/databases"
	"kibinotes/internal/documents"
	"kibinotes/internal/events"
	"kibinotes/internal/mcp"
	"kibinotes/internal/uploads"
	"kibinotes/internal/version"
	"kibinotes/internal/workspaces"
	"kibinotes/skills"
	"kibinotes/web"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

const (
	sessionCookieName = "kibinotes_session"
	userContextKey    = "auth_user"
	apiKeyContextKey  = "auth_api_key"
)

type Options struct {
	CookieSecure   bool
	DisableSignup  bool
	MaxUploadBytes int64
	Version        string
	BuildID        string
}

type App struct {
	echo           *echo.Echo
	auth           *auth.Service
	workspaces     *workspaces.Repository
	documents      *documents.Repository
	databases      *databases.Repository
	apiKeys        *apikeys.Repository
	uploads        *uploads.Repository
	events         *events.Hub
	mcp            *mcp.Server
	cookieSecure   bool
	disableSignup  bool
	maxUploadBytes int64
	version        string
	buildID        string
}

func New(
	authSvc *auth.Service,
	workspaceRepo *workspaces.Repository,
	docRepo *documents.Repository,
	dbRepo *databases.Repository,
	apiKeysRepo *apikeys.Repository,
	uploadsRepo *uploads.Repository,
	opts Options,
) *App {
	maxUploadBytes := opts.MaxUploadBytes
	if maxUploadBytes <= 0 {
		maxUploadBytes = 25 * 1024 * 1024
	}

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.Use(
		middleware.Recover(),
		middleware.RequestID(),
		middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{
			Limit: "4M",
			Skipper: func(c echo.Context) bool {
				p := c.Request().URL.Path
				return c.Request().Method == http.MethodPost &&
					strings.HasPrefix(p, "/api/workspaces/") &&
					strings.HasSuffix(p, "/uploads")
			},
		}),
		middleware.Logger(),
	)

	hub := events.NewHub()
	workspaceRepo.SetEventPublisher(hub)
	docRepo.SetEventPublisher(hub)
	dbRepo.SetEventPublisher(hub)

	appVersion := strings.TrimSpace(opts.Version)
	if appVersion == "" {
		appVersion = version.Display()
	}
	buildID := strings.TrimSpace(opts.BuildID)
	if buildID == "" && os.Getenv("VITE_DEV_URL") == "" {
		var indexBytes []byte
		if staticFS, err := fs.Sub(web.Dist, "dist"); err == nil {
			indexBytes, _ = fs.ReadFile(staticFS, "index.html")
		}
		buildID = version.ComputeBuildID(appVersion, version.ShortCommit(), indexBytes)
	}

	app := &App{
		echo:           e,
		auth:           authSvc,
		workspaces:     workspaceRepo,
		documents:      docRepo,
		databases:      dbRepo,
		apiKeys:        apiKeysRepo,
		uploads:        uploadsRepo,
		events:         hub,
		mcp:            mcp.NewServer(apiKeysRepo, workspaceRepo, docRepo, dbRepo),
		cookieSecure:   opts.CookieSecure,
		disableSignup:  opts.DisableSignup,
		maxUploadBytes: maxUploadBytes,
		version:        appVersion,
		buildID:        buildID,
	}
	app.registerAPI()
	app.registerMCP()
	app.registerFrontend()
	return app
}

func (a *App) Start(address string) error {
	slog.Info("starting web server", "address", address)
	return a.echo.Start(address)
}

func (a *App) Handler() http.Handler {
	return a.echo
}

func (a *App) registerMCP() {
	a.echo.Any("/mcp", echo.WrapHandler(a.mcp))
}

func (a *App) registerAPI() {
	a.echo.GET("/skill.md", func(c echo.Context) error {
		return c.Blob(http.StatusOK, "text/markdown; charset=utf-8", []byte(skills.KibinotesSkill))
	})

	api := a.echo.Group("/api", a.attachVersionHeaders)
	api.GET("/health", func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		payload := map[string]string{
			"status":  "ok",
			"version": a.version,
		}
		if a.buildID != "" {
			payload["buildId"] = a.buildID
		}
		return c.JSON(http.StatusOK, payload)
	})

	api.GET("/auth/config", a.handleAuthConfig)
	api.POST("/auth/signup", a.handleSignup)
	api.POST("/auth/login", a.handleLogin)
	api.POST("/auth/logout", a.handleLogout)

	// Shareable workspace invite preview and invite-based signup (allowed even when ALLOW_SIGNUP=false).
	api.GET("/invites/:token", a.handlePreviewInvite)
	api.GET("/invites/:token/icon", a.handleServeInviteIcon)
	api.POST("/invites/:token/signup", a.handleSignupWithInvite)

	authed := api.Group("", a.requireAuth, attachClientID)
	authed.GET("/auth/me", a.handleMe)
	authed.PATCH("/auth/password", a.handleUpdatePassword, a.requireSession)
	authed.DELETE("/auth/me", a.handleDeleteAccount, a.requireSession)
	authed.POST("/invites/:token/accept", a.handleAcceptInvite, a.requireSession)
	authed.GET("/schema/blocks", a.handleGetBlockSchema)

	// API / MCP key management requires browser session authentication.
	authed.GET("/keys", a.handleListAPIKeys, a.requireSession)
	authed.POST("/keys", a.handleCreateAPIKey, a.requireSession)
	authed.DELETE("/keys/:keyId", a.handleDeleteAPIKey, a.requireSession)

	authed.GET("/workspaces", a.handleListWorkspaces)
	authed.POST("/workspaces", a.handleCreateWorkspace, a.requireWrite)
	authed.GET("/uploads/:uploadId", a.handleServeUpload)

	uploadBodyLimit := middleware.BodyLimit(fmt.Sprintf("%dB", a.maxUploadBytes+1024*1024))

	ws := authed.Group("/workspaces/:workspaceId", a.requireWorkspaceScope)
	ws.GET("/events", a.handleWorkspaceEvents)
	ws.PATCH("", a.handleRenameWorkspace, a.requireWrite)
	ws.DELETE("", a.handleDeleteWorkspace, a.requireWrite)
	ws.GET("/members", a.handleListWorkspaceMembers)
	ws.PATCH("/members/:userId", a.handleUpdateWorkspaceMemberRole, a.requireSession)
	ws.DELETE("/members/:userId", a.handleRemoveWorkspaceMember, a.requireSession)
	ws.GET("/invites", a.handleListWorkspaceInvites, a.requireSession)
	ws.POST("/invites", a.handleCreateWorkspaceInvite, a.requireSession)
	ws.DELETE("/invites/:inviteId", a.handleRevokeWorkspaceInvite, a.requireSession)
	ws.GET("/uploads", a.handleListUploads)
	ws.POST("/uploads", a.handleUploadFile, a.requireWrite, uploadBodyLimit)

	ws.GET("/documents", a.handleListDocuments)
	ws.POST("/documents", a.handleCreateDocument, a.requireWrite)
	ws.GET("/documents/:docId", a.handleGetDocument)
	ws.PATCH("/documents/:docId", a.handleUpdateDocument, a.requireWrite)
	ws.POST("/documents/:docId/blocks", a.handleMutateDocumentBlocks, a.requireWrite)
	ws.POST("/documents/:docId/move", a.handleMoveDocument, a.requireWrite)
	ws.DELETE("/documents/:docId", a.handleDeleteDocument, a.requireWrite)
	ws.GET("/documents/:docId/revisions", a.handleListDocumentRevisions)
	ws.POST("/documents/:docId/revisions", a.handleCreateDocumentRevision, a.requireWrite)
	ws.GET("/documents/:docId/revisions/:revisionId", a.handleGetDocumentRevision)
	ws.POST("/documents/:docId/revisions/:revisionId/restore", a.handleRestoreDocumentRevision, a.requireWrite)
	ws.GET("/search", a.handleSearchDocuments)

	ws.GET("/trash", a.handleListTrash)
	ws.POST("/trash/:docId/restore", a.handleRestoreDocument, a.requireWrite)
	ws.DELETE("/trash/:docId", a.handlePermanentDeleteDocument, a.requireWrite)
	ws.DELETE("/trash", a.handleEmptyTrash, a.requireWrite)

	ws.GET("/databases", a.handleListDatabases)
	ws.POST("/databases", a.handleCreateDatabase, a.requireWrite)
	ws.GET("/databases/:databaseId", a.handleGetDatabase)
	ws.PATCH("/databases/:databaseId", a.handleUpdateDatabase, a.requireWrite)
	ws.DELETE("/databases/:databaseId", a.handleDeleteDatabase, a.requireWrite)
	ws.POST("/databases/:databaseId/properties", a.handleCreateDatabaseProperty, a.requireWrite)
	ws.PATCH("/databases/:databaseId/properties/:propertyId", a.handleUpdateDatabaseProperty, a.requireWrite)
	ws.DELETE("/databases/:databaseId/properties/:propertyId", a.handleDeleteDatabaseProperty, a.requireWrite)
	ws.POST("/databases/:databaseId/properties/reorder", a.handleReorderDatabaseProperties, a.requireWrite)
	ws.POST("/databases/:databaseId/views", a.handleCreateDatabaseView, a.requireWrite)
	ws.PATCH("/databases/:databaseId/views/:viewId", a.handleUpdateDatabaseView, a.requireWrite)
	ws.DELETE("/databases/:databaseId/views/:viewId", a.handleDeleteDatabaseView, a.requireWrite)
	ws.POST("/databases/:databaseId/rows", a.handleCreateDatabaseRow, a.requireWrite)
	ws.PATCH("/databases/:databaseId/rows/:rowId", a.handleUpdateDatabaseRow, a.requireWrite)
	ws.DELETE("/databases/:databaseId/rows/:rowId", a.handleDeleteDatabaseRow, a.requireWrite)
}

func (a *App) attachVersionHeaders(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if a.version != "" {
			c.Response().Header().Set("X-Kibinotes-Version", a.version)
		}
		if a.buildID != "" {
			c.Response().Header().Set("X-Kibinotes-Build", a.buildID)
		}
		return next(c)
	}
}

func (a *App) requireAuth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		authHeader := strings.TrimSpace(c.Request().Header.Get("Authorization"))
		if authHeader != "" {
			if len(authHeader) < 8 || !strings.EqualFold(authHeader[:7], "Bearer ") {
				return echo.NewHTTPError(http.StatusUnauthorized, "invalid Authorization header")
			}
			token := strings.TrimSpace(authHeader[7:])
			if token == "" {
				return echo.NewHTTPError(http.StatusUnauthorized, "invalid API key")
			}
			authCtx, err := a.apiKeys.Authenticate(c.Request().Context(), token)
			if err != nil {
				return echo.NewHTTPError(http.StatusUnauthorized, "invalid API key")
			}
			if !authCtx.Key.AllowAPI {
				return echo.NewHTTPError(http.StatusForbidden, "API key is not enabled for REST API access")
			}
			keyCopy := authCtx.Key
			c.Set(userContextKey, authCtx.User)
			c.Set(apiKeyContextKey, &keyCopy)
			req := c.Request()
			c.SetRequest(req.WithContext(events.WithActor(req.Context(), keyCopy.Name, "key:"+keyCopy.ID)))
			return next(c)
		}

		cookie, err := c.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			return echo.NewHTTPError(http.StatusUnauthorized, "authentication required")
		}
		user, err := a.auth.Authenticate(c.Request().Context(), cookie.Value)
		if err != nil {
			a.clearSessionCookie(c)
			return echo.NewHTTPError(http.StatusUnauthorized, "authentication required")
		}
		c.Set(userContextKey, user)
		req := c.Request()
		c.SetRequest(req.WithContext(events.WithUserActor(req.Context(), user.Username, user.ID)))
		return next(c)
	}
}

func (a *App) requireSession(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if currentAPIKey(c) != nil {
			return echo.NewHTTPError(http.StatusForbidden, "session authentication required")
		}
		return next(c)
	}
}

func (a *App) requireWrite(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if key := currentAPIKey(c); key != nil && !key.CanWrite() {
			return echo.NewHTTPError(http.StatusForbidden, "API key is read-only")
		}
		return next(c)
	}
}

func (a *App) requireWorkspaceScope(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if key := currentAPIKey(c); key != nil && !key.CanAccessWorkspace(c.Param("workspaceId")) {
			return echo.NewHTTPError(http.StatusForbidden, "API key does not have access to this workspace")
		}
		return next(c)
	}
}

func currentUser(c echo.Context) auth.User {
	user, _ := c.Get(userContextKey).(auth.User)
	return user
}

func currentAPIKey(c echo.Context) *apikeys.APIKey {
	key, _ := c.Get(apiKeyContextKey).(*apikeys.APIKey)
	return key
}

func (a *App) setSessionCookie(c echo.Context, token string, expiresAt time.Time) {
	c.SetCookie(&http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.cookieSecure,
	})
}

func (a *App) clearSessionCookie(c echo.Context) {
	c.SetCookie(&http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.cookieSecure,
	})
}
