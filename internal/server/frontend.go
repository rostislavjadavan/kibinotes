package server

import (
	"bytes"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"strings"

	"kibinotes/web"

	"github.com/labstack/echo/v4"
)

func (a *App) registerFrontend() {
	if viteURL := os.Getenv("VITE_DEV_URL"); viteURL != "" {
		slog.Info("proxying frontend to Vite", "url", viteURL)
		a.echo.Any("/*", viteProxy(viteURL))
		return
	}
	staticFS, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	a.echo.GET("/favicon.ico", faviconHandler(staticFS))
	a.echo.GET("/static/app/*", staticHandler(staticFS))
	a.echo.Any("/*", indexHandler(staticFS, a.version, a.buildID))
}

func faviconHandler(staticFS fs.FS) echo.HandlerFunc {
	return func(c echo.Context) error {
		if content, err := fs.ReadFile(staticFS, "favicon.ico"); err == nil {
			c.Response().Header().Set("Cache-Control", "no-cache")
			return c.Blob(http.StatusOK, "image/x-icon", content)
		}
		if content, err := fs.ReadFile(staticFS, "favicon.png"); err == nil {
			c.Response().Header().Set("Cache-Control", "no-cache")
			return c.Blob(http.StatusOK, "image/png", content)
		}
		return echo.ErrNotFound
	}
}

func staticHandler(staticFS fs.FS) echo.HandlerFunc {
	server := http.FileServer(http.FS(staticFS))
	return func(c echo.Context) error {
		if isAPI(c.Request().URL.Path) {
			return echo.ErrNotFound
		}
		cleanPath := strings.TrimPrefix(path.Clean("/"+c.Param("*")), "/")
		if cleanPath == "" || cleanPath == "." {
			return echo.ErrNotFound
		}
		info, err := fs.Stat(staticFS, cleanPath)
		if err != nil || info.IsDir() {
			return echo.ErrNotFound
		}
		if strings.HasPrefix(cleanPath, "assets/") {
			c.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			c.Response().Header().Set("Cache-Control", "no-cache")
		}
		c.Request().URL.Path = "/" + cleanPath
		server.ServeHTTP(c.Response(), c.Request())
		return nil
	}
}

func indexHandler(staticFS fs.FS, appVersion, buildID string) echo.HandlerFunc {
	var rendered []byte
	if content, err := fs.ReadFile(staticFS, "index.html"); err == nil {
		rendered = injectVersionMeta(content, appVersion, buildID)
	}
	return func(c echo.Context) error {
		if isAPI(c.Request().URL.Path) {
			return echo.ErrNotFound
		}
		if len(rendered) == 0 {
			return echo.ErrNotFound
		}
		c.Response().Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Response().Header().Set("Pragma", "no-cache")
		return c.HTMLBlob(http.StatusOK, rendered)
	}
}

func injectVersionMeta(content []byte, appVersion, buildID string) []byte {
	var tags strings.Builder
	if appVersion != "" {
		tags.WriteString(`    <meta name="kibinotes-version" content="`)
		tags.WriteString(html.EscapeString(appVersion))
		tags.WriteString("\" />\n")
	}
	if buildID != "" {
		tags.WriteString(`    <meta name="kibinotes-build" content="`)
		tags.WriteString(html.EscapeString(buildID))
		tags.WriteString("\" />\n")
	}
	if tags.Len() == 0 {
		return content
	}
	headClose := []byte("</head>")
	idx := bytes.Index(content, headClose)
	if idx < 0 {
		return content
	}
	out := make([]byte, 0, len(content)+tags.Len())
	out = append(out, content[:idx]...)
	out = append(out, tags.String()...)
	out = append(out, content[idx:]...)
	return out
}

func viteProxy(rawURL string) echo.HandlerFunc {
	target, err := url.Parse(rawURL)
	if err != nil {
		panic(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	return func(c echo.Context) error {
		if isAPI(c.Request().URL.Path) {
			return echo.ErrNotFound
		}
		req := c.Request()
		req.URL.Host, req.URL.Scheme, req.Host = target.Host, target.Scheme, target.Host
		proxy.ServeHTTP(c.Response(), req)
		return nil
	}
}

func isAPI(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/") || path == "/mcp" || strings.HasPrefix(path, "/mcp/") || path == "/skill.md"
}
