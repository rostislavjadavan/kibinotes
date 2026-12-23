package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v4"
)

func TestFrontendHandlersCacheAndVersionMeta(t *testing.T) {
	staticFS := fstest.MapFS{
		"index.html": {
			Data: []byte("<!doctype html><html><head><title>kibinotes</title></head><body></body></html>"),
		},
		"favicon.png": {
			Data: []byte("png-bytes"),
		},
		"assets/index-ABC123.js": {
			Data: []byte("console.log('ok')"),
		},
	}

	e := echo.New()
	e.GET("/favicon.ico", faviconHandler(staticFS))
	e.GET("/static/app/*", staticHandler(staticFS))
	e.Any("/*", indexHandler(staticFS, "v0.9.3", "build-hash-123"))

	// SPA index route must never be cached and must carry injected version/build meta tags.
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/w/ws1/d/doc1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for index route, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache, no-store, must-revalidate" {
		t.Fatalf("unexpected index Cache-Control: %q", cc)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<meta name="kibinotes-version" content="v0.9.3" />`) {
		t.Fatalf("expected kibinotes-version meta tag in index.html, got: %s", body)
	}
	if !strings.Contains(body, `<meta name="kibinotes-build" content="build-hash-123" />`) {
		t.Fatalf("expected kibinotes-build meta tag in index.html, got: %s", body)
	}

	// Hashed Vite assets under /static/app/assets/* get immutable 1-year caching.
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app/assets/index-ABC123.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for hashed asset, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("unexpected hashed asset Cache-Control: %q", cc)
	}

	// Missing hashed asset must 404 and must NOT be cached as immutable.
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app/assets/missing-OLD.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
		t.Fatalf("missing asset should not be cached as immutable: %q", cc)
	}

	// Unhashed static files (favicon.png) get no-cache.
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app/favicon.png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for favicon.png, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("unexpected favicon Cache-Control: %q", cc)
	}
}
