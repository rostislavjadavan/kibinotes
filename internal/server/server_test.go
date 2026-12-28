package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kibinotes/internal/apikeys"
	"kibinotes/internal/auth"
	"kibinotes/internal/databases"
	"kibinotes/internal/db"
	"kibinotes/internal/documents"
	"kibinotes/internal/server"
	"kibinotes/internal/uploads"
	"kibinotes/internal/workspaces"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	app := server.New(
		auth.NewService(conn),
		workspaces.NewRepository(conn),
		documents.NewRepository(conn),
		databases.NewRepository(conn),
		apikeys.NewRepository(conn),
		uploads.NewRepository(conn, uploads.NewLocalFSStore(t.TempDir())),
		server.Options{},
	)
	return app.Handler()
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAPIFullFlowAndAuthBoundaries(t *testing.T) {
	h := newTestServer(t)

	// Health endpoint is public.
	rec := doJSON(t, h, http.MethodGet, "/api/health", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on health, got %d", rec.Code)
	}

	// Agent skill guide endpoint is public and serves Markdown with YAML frontmatter.
	rec = doJSON(t, h, http.MethodGet, "/skill.md", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/markdown") || !strings.Contains(rec.Body.String(), "name: kibinotes") {
		t.Fatalf("expected 200 text/markdown on /skill.md, got %d ct=%q body=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}

	// Auth config is public and reports allowSignup: true by default.
	rec = doJSON(t, h, http.MethodGet, "/api/auth/config", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"allowSignup":true`) {
		t.Fatalf("expected allowSignup=true by default, got %d %s", rec.Code, rec.Body.String())
	}

	// Protected routes reject unauthenticated calls.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without cookie, got %d", rec.Code)
	}

	// Alice signs up.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "alice",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on signup, got %d: %s", rec.Code, rec.Body.String())
	}
	aliceCookies := rec.Result().Cookies()
	if len(aliceCookies) == 0 {
		t.Fatal("expected session cookie on signup")
	}
	var signupResp struct {
		User               auth.User `json:"user"`
		DefaultWorkspaceID string    `json:"defaultWorkspaceId"`
		DefaultDocumentID  string    `json:"defaultDocumentId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &signupResp); err != nil {
		t.Fatalf("decode signup: %v", err)
	}

	// Bob signs up.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "bob",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on bob signup, got %d", rec.Code)
	}
	bobCookies := rec.Result().Cookies()

	// Bob cannot access Alice's workspace documents.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/documents", nil, bobCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when bob accesses alice workspace, got %d", rec.Code)
	}

	// Alice cannot delete her last workspace.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+signupResp.DefaultWorkspaceID, nil, aliceCookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting last workspace, got %d", rec.Code)
	}

	// Alice creates a child document under root.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/documents", map[string]string{
		"parentId": signupResp.DefaultDocumentID,
		"title":    "Project Plan",
	}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating doc, got %d: %s", rec.Code, rec.Body.String())
	}
	var docA documents.Document
	_ = json.Unmarshal(rec.Body.Bytes(), &docA)

	// Alice cannot delete root document.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/documents/"+signupResp.DefaultDocumentID, nil, aliceCookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting root doc, got %d", rec.Code)
	}

	// Alice updates docA and searches for it.
	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/documents/"+docA.ID, map[string]string{
		"title":       "kibinotes Launch Plan",
		"contentJson": `[{"type":"paragraph","content":[{"type":"text","text":"Ship v1"}]}]`,
		"contentText": "Ship v1 with BlockNote editor",
	}, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 updating doc, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/search?q=BlockNote", nil, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on search, got %d: %s", rec.Code, rec.Body.String())
	}
	var searchResp struct {
		Results []documents.SearchResult `json:"results"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &searchResp)
	if len(searchResp.Results) != 1 || searchResp.Results[0].ID != docA.ID {
		t.Fatalf("expected docA in search results, got %+v", searchResp.Results)
	}

	// Alice moves docA to Trash -> shows in /trash, restore brings it back, then trash + empty removes it.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/documents/"+docA.ID, nil, aliceCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 trashing docA, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/trash", nil, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing trash, got %d", rec.Code)
	}
	var trashResp struct {
		Documents []documents.TrashItem `json:"documents"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &trashResp)
	if len(trashResp.Documents) != 1 || trashResp.Documents[0].ID != docA.ID {
		t.Fatalf("expected docA in trash, got %+v", trashResp.Documents)
	}
	// Bob cannot view Alice's trash.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/trash", nil, bobCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when bob accesses alice trash, got %d", rec.Code)
	}
	// Alice restores docA.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/trash/"+docA.ID+"/restore", nil, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 restoring docA, got %d: %s", rec.Code, rec.Body.String())
	}
	// Trash again and empty trash.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/documents/"+docA.ID, nil, aliceCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 re-trashing docA, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/trash", nil, aliceCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 emptying trash, got %d", rec.Code)
	}

	// Alice logs out -> /api/auth/me returns 401.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/logout", nil, aliceCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on logout, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/auth/me", nil, aliceCookies)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", rec.Code)
	}

	// Bob deletes everything -> /api/auth/me returns 401 and login fails.
	rec = doJSON(t, h, http.MethodDelete, "/api/auth/me", nil, bobCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on account delete, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/auth/me", nil, bobCookies)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after account delete, got %d", rec.Code)
	}
}

func doBearerJSON(t *testing.T, handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAPIKeysRESTAndMCPIntegration(t *testing.T) {
	h := newTestServer(t)

	// Signup Alice and create a second workspace "Homelab".
	rec := doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "alice",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body.String())
	}
	aliceCookies := rec.Result().Cookies()
	var signupResp struct {
		DefaultWorkspaceID string `json:"defaultWorkspaceId"`
		DefaultDocumentID  string `json:"defaultDocumentId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &signupResp)

	rec = doJSON(t, h, http.MethodPost, "/api/workspaces", map[string]string{"name": "Homelab"}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create Homelab: %d %s", rec.Code, rec.Body.String())
	}
	var homelab workspaces.Workspace
	_ = json.Unmarshal(rec.Body.Bytes(), &homelab)

	// 1. Create a read-only API key scoped ONLY to Homelab.
	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "Homelab Reader",
		"allowApi":      true,
		"allowMcp":      false,
		"permission":    "read",
		"allWorkspaces": false,
		"workspaceIds":  []string{homelab.ID},
	}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create reader key: %d %s", rec.Code, rec.Body.String())
	}
	var readerKey apikeys.CreateResult
	_ = json.Unmarshal(rec.Body.Bytes(), &readerKey)

	// 2. Create an MCP-only key.
	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "MCP Only",
		"allowApi":      false,
		"allowMcp":      true,
		"permission":    "read",
		"allWorkspaces": true,
	}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create mcp-only key: %d %s", rec.Code, rec.Body.String())
	}
	var mcpOnlyKey apikeys.CreateResult
	_ = json.Unmarshal(rec.Body.Bytes(), &mcpOnlyKey)

	// 3. Create an API+MCP write key with allWorkspaces = true.
	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "Full Automation",
		"allowApi":      true,
		"allowMcp":      true,
		"permission":    "write",
		"allWorkspaces": true,
	}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create full key: %d %s", rec.Code, rec.Body.String())
	}
	var fullKey apikeys.CreateResult
	_ = json.Unmarshal(rec.Body.Bytes(), &fullKey)

	// MCP-only key cannot access REST /api/* (403).
	rec = doBearerJSON(t, h, http.MethodGet, "/api/workspaces", mcpOnlyKey.Secret, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for MCP-only key on /api/workspaces, got %d", rec.Code)
	}

	// API-only key cannot access /mcp (403).
	rec = doBearerJSON(t, h, http.MethodPost, "/mcp", readerKey.Secret, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "ping",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for API-only key on /mcp, got %d", rec.Code)
	}

	// Reader key sees only Homelab in GET /api/workspaces, gets 403 on Personal workspace, and 403 on writes.
	rec = doBearerJSON(t, h, http.MethodGet, "/api/workspaces", readerKey.Secret, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), homelab.ID) || strings.Contains(rec.Body.String(), signupResp.DefaultWorkspaceID) {
		t.Fatalf("unexpected scoped workspace list: %d %s", rec.Code, rec.Body.String())
	}
	rec = doBearerJSON(t, h, http.MethodGet, "/api/workspaces/"+signupResp.DefaultWorkspaceID+"/documents", readerKey.Secret, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 accessing unscoped workspace, got %d", rec.Code)
	}
	rec = doBearerJSON(t, h, http.MethodPost, "/api/workspaces/"+homelab.ID+"/documents", readerKey.Secret, map[string]any{
		"parentId": homelab.RootDocumentID, "title": "Blocked",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on read-only key write, got %d", rec.Code)
	}

	// Even full write key cannot manage keys or delete account (session-only -> 403).
	rec = doBearerJSON(t, h, http.MethodGet, "/api/keys", fullKey.Secret, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Bearer token on /api/keys, got %d", rec.Code)
	}
	rec = doBearerJSON(t, h, http.MethodDelete, "/api/auth/me", fullKey.Secret, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Bearer token on DELETE /api/auth/me, got %d", rec.Code)
	}

	// Schema endpoint works with Bearer token.
	rec = doBearerJSON(t, h, http.MethodGet, "/api/schema/blocks", readerKey.Secret, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pageLink") {
		t.Fatalf("expected block schema, got %d %s", rec.Code, rec.Body.String())
	}

	// Full key creates a future workspace, creates a doc with blocks, mutates a block, and queries via /mcp!
	rec = doBearerJSON(t, h, http.MethodPost, "/api/workspaces", fullKey.Secret, map[string]string{"name": "FutureOps"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating future workspace with allWorkspaces key, got %d: %s", rec.Code, rec.Body.String())
	}
	var futureWS workspaces.Workspace
	_ = json.Unmarshal(rec.Body.Bytes(), &futureWS)

	rec = doBearerJSON(t, h, http.MethodPost, "/api/workspaces/"+futureWS.ID+"/documents", fullKey.Secret, map[string]any{
		"parentId": futureWS.RootDocumentID,
		"title":    "API Created Page",
		"blocks": []map[string]any{
			{"id": "b1", "type": "paragraph", "content": []map[string]any{{"type": "text", "text": "Hello from REST API"}}},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create doc with blocks: %d %s", rec.Code, rec.Body.String())
	}
	var createdDoc documents.Document
	_ = json.Unmarshal(rec.Body.Bytes(), &createdDoc)
	if !strings.Contains(createdDoc.ContentText, "Hello from REST API") {
		t.Fatalf("expected auto-extracted contentText, got %q", createdDoc.ContentText)
	}

	// Mutate blocks via REST POST /blocks
	rec = doBearerJSON(t, h, http.MethodPost, "/api/workspaces/"+futureWS.ID+"/documents/"+createdDoc.ID+"/blocks", fullKey.Secret, map[string]any{
		"action": "append",
		"blocks": []map[string]any{
			{"type": "paragraph", "content": []map[string]any{{"type": "text", "text": "Tailscale mesh routing"}}},
		},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Tailscale mesh routing") {
		t.Fatalf("mutate blocks: %d %s", rec.Code, rec.Body.String())
	}

	// Verify /mcp can search the newly created doc in the future workspace!
	rec = doBearerJSON(t, h, http.MethodPost, "/mcp", fullKey.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "search_documents",
			"arguments": map[string]any{
				"workspaceId": futureWS.ID,
				"query":       "Tailscale",
			},
		},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), createdDoc.ID) {
		t.Fatalf("expected MCP search to find doc, got %d %s", rec.Code, rec.Body.String())
	}

	// Revoke fullKey via session cookie -> Bearer token immediately returns 401.
	rec = doJSON(t, h, http.MethodDelete, "/api/keys/"+fullKey.Key.ID, nil, aliceCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 revoking key, got %d", rec.Code)
	}
	rec = doBearerJSON(t, h, http.MethodGet, "/api/workspaces", fullKey.Secret, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after key revocation, got %d", rec.Code)
	}
}

func TestDisableSignupBlocksRegistrationButAllowsLogin(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	authSvc := auth.NewService(conn)
	if _, err := authSvc.Signup(context.Background(), "owner", "password123"); err != nil {
		t.Fatalf("seed owner: %v", err)
	}

	h := server.New(
		authSvc,
		workspaces.NewRepository(conn),
		documents.NewRepository(conn),
		databases.NewRepository(conn),
		apikeys.NewRepository(conn),
		uploads.NewRepository(conn, uploads.NewLocalFSStore(t.TempDir())),
		server.Options{DisableSignup: true},
	).Handler()

	// Auth config reports allowSignup: false.
	rec := doJSON(t, h, http.MethodGet, "/api/auth/config", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"allowSignup":false`) {
		t.Fatalf("expected allowSignup=false, got %d %s", rec.Code, rec.Body.String())
	}

	// Signup is rejected with 403.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "stranger",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when signup disabled, got %d %s", rec.Code, rec.Body.String())
	}

	// Existing account login still succeeds.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "owner",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on existing user login, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestUpdatePasswordAPI(t *testing.T) {
	h := newTestServer(t)

	// Unauthenticated request fails with 401.
	rec := doJSON(t, h, http.MethodPatch, "/api/auth/password", map[string]string{
		"currentPassword": "password123",
		"newPassword":     "newpassword456",
	}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rec.Code)
	}

	// Sign up Alice and also log in from a second browser session.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "alice",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body.String())
	}
	sessionA := rec.Result().Cookies()

	rec = doJSON(t, h, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "alice",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("second login: %d %s", rec.Code, rec.Body.String())
	}
	sessionB := rec.Result().Cookies()

	// Create a Bearer API key and verify it is blocked from changing password (403).
	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "cli",
		"allowApi":      true,
		"allowMcp":      false,
		"permission":    "write",
		"allWorkspaces": true,
	}, sessionA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body.String())
	}
	var keyResp struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &keyResp)

	rec = doBearerJSON(t, h, http.MethodPatch, "/api/auth/password", keyResp.Secret, map[string]string{
		"currentPassword": "password123",
		"newPassword":     "newpassword456",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bearer key on password update, got %d %s", rec.Code, rec.Body.String())
	}

	// Wrong current password -> 400.
	rec = doJSON(t, h, http.MethodPatch, "/api/auth/password", map[string]string{
		"currentPassword": "wrongpassword",
		"newPassword":     "newpassword456",
	}, sessionA)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong current password, got %d %s", rec.Code, rec.Body.String())
	}

	// Invalid new password -> 400.
	rec = doJSON(t, h, http.MethodPatch, "/api/auth/password", map[string]string{
		"currentPassword": "password123",
		"newPassword":     "short",
	}, sessionA)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short new password, got %d %s", rec.Code, rec.Body.String())
	}

	// Unchanged password -> 400.
	rec = doJSON(t, h, http.MethodPatch, "/api/auth/password", map[string]string{
		"currentPassword": "password123",
		"newPassword":     "password123",
	}, sessionA)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unchanged password, got %d %s", rec.Code, rec.Body.String())
	}

	// Valid password change -> 204 + rotated session cookie.
	rec = doJSON(t, h, http.MethodPatch, "/api/auth/password", map[string]string{
		"currentPassword": "password123",
		"newPassword":     "newpassword456",
	}, sessionA)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 updating password, got %d %s", rec.Code, rec.Body.String())
	}
	rotatedCookies := rec.Result().Cookies()
	if len(rotatedCookies) == 0 {
		t.Fatal("expected rotated session cookie after password update")
	}

	// Old sessions A and B are both revoked; rotated session stays valid.
	rec = doJSON(t, h, http.MethodGet, "/api/auth/me", nil, sessionA)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old sessionA invalidated, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/auth/me", nil, sessionB)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected other sessionB invalidated, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/auth/me", nil, rotatedCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected rotated session valid, got %d %s", rec.Code, rec.Body.String())
	}

	// Old password cannot log in; new password can.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "alice",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old password rejected on login, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "alice",
		"password": "newpassword456",
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected new password accepted on login, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestDatabasesHTTPFlow(t *testing.T) {
	h := newTestServer(t)

	rec := doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "dbowner",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	var signupResp struct {
		DefaultWorkspaceID string `json:"defaultWorkspaceId"`
		DefaultDocumentID  string `json:"defaultDocumentId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &signupResp)
	wsID := signupResp.DefaultWorkspaceID
	rootDocID := signupResp.DefaultDocumentID

	// Create a database on the root doc with embedInDocument: true.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/databases", map[string]any{
		"documentId":      rootDocID,
		"title":           "Tasks",
		"initialViewType": "table",
		"embedInDocument": true,
	}, cookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create database: %d %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Database struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"database"`
		Properties []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"properties"`
		Views []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"views"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	dbID := detail.Database.ID
	if dbID == "" || len(detail.Properties) != 2 || len(detail.Views) != 1 {
		t.Fatalf("unexpected database detail: %s", rec.Body.String())
	}

	// Host document should now contain the embedded database block.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/documents/"+rootDocID, nil, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), dbID) {
		t.Fatalf("expected embedded database block in host doc, got %d %s", rec.Code, rec.Body.String())
	}

	// Add a row with initial blocks.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/databases/"+dbID+"/rows", map[string]any{
		"title": "First task",
		"blocks": []map[string]any{
			{"type": "paragraph", "content": []map[string]any{{"type": "text", "text": "Task body details"}}},
		},
	}, cookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create row: %d %s", rec.Code, rec.Body.String())
	}
	var rowResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rowResp)

	// List databases endpoint returns the database with rowCount: 1.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/databases?documentId="+rootDocID, nil, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), dbID) || !strings.Contains(rec.Body.String(), `"rowCount":1`) {
		t.Fatalf("expected database in list with rowCount=1, got %d %s", rec.Code, rec.Body.String())
	}

	// Open the row as a full document -> includes databaseContext and row blocks.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/documents/"+rowResp.ID, nil, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"databaseContext"`) || !strings.Contains(rec.Body.String(), "Task body details") {
		t.Fatalf("expected databaseContext and body on row doc, got %d %s", rec.Code, rec.Body.String())
	}

	// Delete row via database row endpoint -> 204.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+wsID+"/databases/"+dbID+"/rows/"+rowResp.ID, nil, cookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting row, got %d %s", rec.Code, rec.Body.String())
	}

	// Read-only Bearer API key can GET /databases but gets 403 on POST /databases.
	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "read-api",
		"allowApi":      true,
		"allowMcp":      false,
		"permission":    "read",
		"allWorkspaces": true,
	}, cookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create api key: %d %s", rec.Code, rec.Body.String())
	}
	var roKey struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &roKey)

	rec = doBearerJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/databases", roKey.Secret, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), dbID) {
		t.Fatalf("expected 200 listing databases with read API key, got %d %s", rec.Code, rec.Body.String())
	}
	rec = doBearerJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/databases", roKey.Secret, map[string]any{
		"documentId": rootDocID,
		"title":      "Blocked",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 creating database with read-only API key, got %d %s", rec.Code, rec.Body.String())
	}

	// Toggle fullWidth on host page.
	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+wsID+"/documents/"+rootDocID, map[string]any{
		"fullWidth": true,
	}, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"fullWidth":true`) {
		t.Fatalf("expected fullWidth=true, got %d %s", rec.Code, rec.Body.String())
	}

	// Toggle showTitle off via PATCH /databases/:databaseId.
	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+wsID+"/databases/"+dbID, map[string]any{
		"showTitle": false,
	}, cookies)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"showTitle":false`) {
		t.Fatalf("expected showTitle=false, got %d %s", rec.Code, rec.Body.String())
	}

	// Cannot create unsupported gallery view -> 400.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/databases/"+dbID+"/views", map[string]any{
		"type": "gallery",
	}, cookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for gallery view, got %d %s", rec.Code, rec.Body.String())
	}

	// Cannot delete the last remaining view -> 400.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+wsID+"/databases/"+dbID+"/views/"+detail.Views[0].ID, nil, cookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting last view, got %d %s", rec.Code, rec.Body.String())
	}

	// Soft-delete database -> 204, subsequent GET -> 404.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+wsID+"/databases/"+dbID, nil, cookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting database, got %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/databases/"+dbID, nil, cookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after database delete, got %d", rec.Code)
	}
}

func TestDocumentConflictAndWorkspaceSSE(t *testing.T) {
	h := newTestServer(t)

	// Sign up Alice and Bob.
	rec := doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "alice",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("alice signup: %d %s", rec.Code, rec.Body.String())
	}
	aliceCookies := rec.Result().Cookies()
	var aliceSignup struct {
		DefaultWorkspaceID string `json:"defaultWorkspaceId"`
		DefaultDocumentID  string `json:"defaultDocumentId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &aliceSignup)

	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "bob",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob signup: %d %s", rec.Code, rec.Body.String())
	}
	bobCookies := rec.Result().Cookies()

	wsID := aliceSignup.DefaultWorkspaceID
	docID := aliceSignup.DefaultDocumentID

	// Unauthenticated SSE -> 401.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/events", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated SSE, got %d", rec.Code)
	}

	// Bob cannot subscribe to Alice's workspace SSE -> 404.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/events", nil, bobCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user SSE, got %d %s", rec.Code, rec.Body.String())
	}

	// Start a real httptest.Server to stream SSE cleanly.
	ts := httptest.NewServer(h)
	defer ts.Close()

	streamCtx, cancelStream := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelStream()

	sseReq, err := http.NewRequestWithContext(streamCtx, http.MethodGet, ts.URL+"/api/workspaces/"+wsID+"/events?clientId=tab-office", nil)
	if err != nil {
		t.Fatalf("new sse req: %v", err)
	}
	for _, ck := range aliceCookies {
		sseReq.AddCookie(ck)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer sseResp.Body.Close()

	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on SSE stream, got %d", sseResp.StatusCode)
	}
	if !strings.Contains(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", sseResp.Header.Get("Content-Type"))
	}

	type sseFrame struct {
		event string
		data  string
	}
	frames := make(chan sseFrame, 16)
	go func() {
		scanner := bufio.NewScanner(sseResp.Body)
		var cur sseFrame
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if cur.event != "" || cur.data != "" {
					frames <- cur
					cur = sseFrame{}
				}
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				cur.event = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				cur.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()

	// First frame must be "connected".
	select {
	case f := <-frames:
		if f.event != "connected" {
			t.Fatalf("expected connected frame, got %+v", f)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE connected frame")
	}

	// Home computer (tab-home) updates document from v1 -> v2.
	patchReqBody, _ := json.Marshal(map[string]any{
		"title":           "Updated At Home",
		"expectedVersion": 1,
	})
	patchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/workspaces/"+wsID+"/documents/"+docID, bytes.NewReader(patchReqBody))
	patchReq.Header.Set("Content-Type", "application/json")
	patchReq.Header.Set("X-Kibinotes-Client-ID", "tab-home")
	for _, ck := range aliceCookies {
		patchReq.AddCookie(ck)
	}
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatalf("home patch: %v", err)
	}
	patchResp.Body.Close()
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for home patch, got %d", patchResp.StatusCode)
	}

	// Office tab receives document.updated with version 2.
	select {
	case f := <-frames:
		if f.event != "document.updated" {
			t.Fatalf("expected document.updated, got %+v", f)
		}
		var evt struct {
			DocumentID string `json:"documentId"`
			Version    int    `json:"version"`
		}
		if err := json.Unmarshal([]byte(f.data), &evt); err != nil {
			t.Fatalf("decode sse event: %v", err)
		}
		if evt.DocumentID != docID || evt.Version != 2 {
			t.Fatalf("unexpected sse payload: %+v", evt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for document.updated SSE event")
	}

	// Office tab attempts a stale save with expectedVersion=1 -> 409 Conflict with latest doc!
	staleBody, _ := json.Marshal(map[string]any{
		"title":           "Stale Office Overwrite",
		"expectedVersion": 1,
	})
	staleReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/workspaces/"+wsID+"/documents/"+docID, bytes.NewReader(staleBody))
	staleReq.Header.Set("Content-Type", "application/json")
	staleReq.Header.Set("X-Kibinotes-Client-ID", "tab-office")
	for _, ck := range aliceCookies {
		staleReq.AddCookie(ck)
	}
	staleResp, err := http.DefaultClient.Do(staleReq)
	if err != nil {
		t.Fatalf("stale patch: %v", err)
	}
	var conflictResp struct {
		Code    string             `json:"code"`
		Current documents.Document `json:"current"`
	}
	_ = json.NewDecoder(staleResp.Body).Decode(&conflictResp)
	staleResp.Body.Close()
	if staleResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %d", staleResp.StatusCode)
	}
	if conflictResp.Code != "version_conflict" || conflictResp.Current.Version != 2 || conflictResp.Current.Title != "Updated At Home" {
		t.Fatalf("unexpected 409 payload: %+v", conflictResp)
	}

	// Office tab resolves with expectedVersion=2 -> 200 OK (v3), and does NOT get its own event echoed back.
	resolveBody, _ := json.Marshal(map[string]any{
		"title":           "Resolved Office Edit",
		"expectedVersion": 2,
	})
	resolveReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/workspaces/"+wsID+"/documents/"+docID, bytes.NewReader(resolveBody))
	resolveReq.Header.Set("Content-Type", "application/json")
	resolveReq.Header.Set("X-Kibinotes-Client-ID", "tab-office")
	for _, ck := range aliceCookies {
		resolveReq.AddCookie(ck)
	}
	resolveResp, err := http.DefaultClient.Do(resolveReq)
	if err != nil {
		t.Fatalf("resolve patch: %v", err)
	}
	var resolvedDoc documents.Document
	_ = json.NewDecoder(resolveResp.Body).Decode(&resolvedDoc)
	resolveResp.Body.Close()
	if resolveResp.StatusCode != http.StatusOK || resolvedDoc.Version != 3 {
		t.Fatalf("expected 200 v3 on resolve, got %d v=%d", resolveResp.StatusCode, resolvedDoc.Version)
	}

	select {
	case f := <-frames:
		t.Fatalf("did not expect tab-office to receive its own SSE echo: %+v", f)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestDocumentRevisionsHTTPAndAuth(t *testing.T) {
	h := newTestServer(t)

	// Sign up Alice and Bob.
	rec := doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "alice",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("alice signup: %d", rec.Code)
	}
	aliceCookies := rec.Result().Cookies()
	var aliceSignup struct {
		DefaultWorkspaceID string `json:"defaultWorkspaceId"`
		DefaultDocumentID  string `json:"defaultDocumentId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &aliceSignup)
	wsID := aliceSignup.DefaultWorkspaceID
	docID := aliceSignup.DefaultDocumentID

	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "bob",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob signup: %d", rec.Code)
	}
	bobCookies := rec.Result().Cookies()

	// Create a manual snapshot on Alice's root doc.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions", nil, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating manual revision, got %d %s", rec.Code, rec.Body.String())
	}
	var manualRev documents.RevisionSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &manualRev); err != nil {
		t.Fatalf("decode manual rev: %v", err)
	}
	if manualRev.Reason != documents.RevisionReasonManual {
		t.Fatalf("expected manual reason, got %q", manualRev.Reason)
	}

	// Bob cannot list, read, or restore Alice's revisions -> 404.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions", nil, bobCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user list revisions, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions/"+manualRev.ID, nil, bobCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user get revision, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions/"+manualRev.ID+"/restore", nil, bobCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user restore revision, got %d", rec.Code)
	}

	// Create a read-only API key and a write API key.
	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "Read Bot",
		"allowApi":      true,
		"allowMcp":      false,
		"permission":    "read",
		"allWorkspaces": true,
	}, aliceCookies)
	var roKey struct{ Secret string `json:"secret"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &roKey)

	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "Sync Agent",
		"allowApi":      true,
		"allowMcp":      false,
		"permission":    "write",
		"allWorkspaces": true,
	}, aliceCookies)
	var rwKey struct{ Secret string `json:"secret"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &rwKey)

	// Read-only key can list & read revisions, but gets 403 on create/restore.
	rec = doBearerJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions", roKey.Secret, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 listing revisions with read key, got %d", rec.Code)
	}
	rec = doBearerJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions", roKey.Secret, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 creating revision with read key, got %d", rec.Code)
	}
	rec = doBearerJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions/"+manualRev.ID+"/restore", roKey.Secret, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 restoring revision with read key, got %d", rec.Code)
	}

	// Write API key modifies document -> captures api_mcp revision with actor="Sync Agent".
	rec = doBearerJSON(t, h, http.MethodPatch, "/api/workspaces/"+wsID+"/documents/"+docID, rwKey.Secret, map[string]any{
		"title": "Edited by Agent",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on write key patch, got %d %s", rec.Code, rec.Body.String())
	}

	// Second write after agent edit (browser) creates another snapshot or list shows manual + api_mcp.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions", nil, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("list revisions: %d", rec.Code)
	}
	var listResp struct {
		Revisions []documents.RevisionSummary `json:"revisions"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	if len(listResp.Revisions) < 1 {
		t.Fatalf("expected revisions listed, got %+v", listResp.Revisions)
	}

	// Restore back to the original manual snapshot ("Home").
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions/"+manualRev.ID+"/restore", nil, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 restoring revision, got %d %s", rec.Code, rec.Body.String())
	}
	var restored documents.Document
	_ = json.Unmarshal(rec.Body.Bytes(), &restored)
	if restored.Title != "Home" {
		t.Fatalf("expected restored title 'Home', got %q", restored.Title)
	}

	// Verify before_restore snapshot of "Edited by Agent" is now present in history!
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+wsID+"/documents/"+docID+"/revisions", nil, aliceCookies)
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	if len(listResp.Revisions) < 2 || listResp.Revisions[0].Reason != documents.RevisionReasonBeforeRestore || listResp.Revisions[0].Title != "Edited by Agent" {
		t.Fatalf("expected before_restore revision of 'Edited by Agent', got %+v", listResp.Revisions)
	}
}

func doMultipartUpload(
	t *testing.T,
	handler http.Handler,
	path, filename string,
	data []byte,
	cookies []*http.Cookie,
	bearer string,
) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := io.Copy(part, bytes.NewReader(data)); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestUploadsHTTPFlowSecurityAndCleanup(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	uploadsDir := t.TempDir()
	h := server.New(
		auth.NewService(conn),
		workspaces.NewRepository(conn),
		documents.NewRepository(conn),
		databases.NewRepository(conn),
		apikeys.NewRepository(conn),
		uploads.NewRepository(conn, uploads.NewLocalFSStore(uploadsDir)),
		server.Options{MaxUploadBytes: 4096},
	).Handler()

	// Alice and Bob sign up.
	rec := doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "alice_up", "password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup alice: %d %s", rec.Code, rec.Body.String())
	}
	aliceCookies := rec.Result().Cookies()
	var aliceSignup struct {
		DefaultWorkspaceID string `json:"defaultWorkspaceId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &aliceSignup)
	wsID := aliceSignup.DefaultWorkspaceID

	// Create a second workspace so we can test workspace deletion disk cleanup.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces", map[string]string{"name": "Media WS"}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create second workspace: %d %s", rec.Code, rec.Body.String())
	}
	var ws2 workspaces.Workspace
	_ = json.Unmarshal(rec.Body.Bytes(), &ws2)

	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "bob_up", "password": "password123",
	}, nil)
	bobCookies := rec.Result().Cookies()

	// 1. Upload a real PNG into ws2.
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws2.ID+"/uploads", "diagram.png", pngBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 uploading png, got %d %s", rec.Code, rec.Body.String())
	}
	var pngUp uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &pngUp)
	if pngUp.MimeType != "image/png" || !pngUp.Inline || pngUp.URL != "/api/uploads/"+pngUp.ID {
		t.Fatalf("unexpected png upload response: %+v", pngUp)
	}

	// Verify disk layout: <uploadsDir>/<workspaceId>/<uploadId>.png.
	expectedDiskFile := filepath.Join(uploadsDir, ws2.ID, pngUp.ID+".png")
	if _, err := os.Stat(expectedDiskFile); err != nil {
		t.Fatalf("expected file at %s: %v", expectedDiskFile, err)
	}

	// Serve PNG -> inline, nosniff, immutable cache.
	rec = doJSON(t, h, http.MethodGet, pngUp.URL, nil, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 serving png, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Type") != "image/png" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected png serve headers: %+v", rec.Header())
	}
	if !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("served png body mismatch")
	}

	// Range request support (206 Partial Content).
	rangeReq := httptest.NewRequest(http.MethodGet, pngUp.URL, nil)
	rangeReq.Header.Set("Range", "bytes=0-3")
	for _, ck := range aliceCookies {
		rangeReq.AddCookie(ck)
	}
	rangeRec := httptest.NewRecorder()
	h.ServeHTTP(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent || !bytes.Equal(rangeRec.Body.Bytes(), pngBytes[:4]) {
		t.Fatalf("expected 206 partial content with first 4 bytes, got %d %x", rangeRec.Code, rangeRec.Body.Bytes())
	}

	// 2. Upload real PDF -> served inline in new tab.
	pdfBytes := []byte("%PDF-1.7\n%hello\n%%EOF\n")
	rec = doMultipartUpload(t, h, "/api/workspaces/"+wsID+"/uploads", "notes.pdf", pdfBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload pdf: %d %s", rec.Code, rec.Body.String())
	}
	var pdfUp uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &pdfUp)
	rec = doJSON(t, h, http.MethodGet, pdfUp.URL, nil, aliceCookies)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("expected inline pdf, got %d headers=%+v", rec.Code, rec.Header())
	}

	// 3. Upload HTML disguised as .png AND an SVG -> both accepted as attachments, NEVER served inline!
	htmlBytes := []byte("<html><body><script>alert(1)</script></body></html>")
	rec = doMultipartUpload(t, h, "/api/workspaces/"+wsID+"/uploads", "spoofed.png", htmlBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload spoofed html: %d %s", rec.Code, rec.Body.String())
	}
	var htmlUp uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &htmlUp)
	if htmlUp.Inline {
		t.Fatalf("spoofed html must not be marked inline")
	}
	rec = doJSON(t, h, http.MethodGet, htmlUp.URL, nil, aliceCookies)
	if rec.Code != http.StatusOK ||
		rec.Header().Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("expected sandboxed attachment for spoofed html, got %d headers=%+v", rec.Code, rec.Header())
	}

	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	rec = doMultipartUpload(t, h, "/api/workspaces/"+wsID+"/uploads", "vector.svg", svgBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload svg: %d %s", rec.Code, rec.Body.String())
	}
	var svgUp uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &svgUp)
	if svgUp.Inline {
		t.Fatalf("svg must not be marked inline")
	}
	rec = doJSON(t, h, http.MethodGet, svgUp.URL, nil, aliceCookies)
	if rec.Code != http.StatusOK ||
		rec.Header().Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("expected sandboxed attachment for svg, got %d headers=%+v", rec.Code, rec.Header())
	}

	// 4. Oversize file (> 4096 bytes) -> 413 Request Entity Too Large.
	bigData := bytes.Repeat([]byte("x"), 5000)
	rec = doMultipartUpload(t, h, "/api/workspaces/"+wsID+"/uploads", "huge.bin", bigData, aliceCookies, "")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversize upload, got %d %s", rec.Code, rec.Body.String())
	}

	// 5. Auth & authorization boundaries: unauthenticated -> 401, Bob -> 404.
	rec = doJSON(t, h, http.MethodGet, pngUp.URL, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, pngUp.URL, nil, bobCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for Bob fetching Alice's upload, got %d", rec.Code)
	}

	// 6. API key read-only & workspace scope boundaries.
	rec = doJSON(t, h, http.MethodPost, "/api/keys", map[string]any{
		"name":          "Scoped RO",
		"allowApi":      true,
		"allowMcp":      false,
		"permission":    "read",
		"allWorkspaces": false,
		"workspaceIds":  []string{wsID},
	}, aliceCookies)
	var roKey struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &roKey)

	// Read-only key cannot upload.
	rec = doMultipartUpload(t, h, "/api/workspaces/"+wsID+"/uploads", "ro.txt", []byte("hi"), nil, roKey.Secret)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 uploading with read-only key, got %d", rec.Code)
	}
	// Key scoped to wsID can read pdfUp (wsID) but gets 403 for pngUp (ws2).
	rec = doBearerJSON(t, h, http.MethodGet, pdfUp.URL, roKey.Secret, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 reading upload in allowed workspace, got %d", rec.Code)
	}
	rec = doBearerJSON(t, h, http.MethodGet, pngUp.URL, roKey.Secret, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 reading upload outside key workspace scope, got %d", rec.Code)
	}

	// 7. Deleting ws2 removes its upload directory from disk.
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+ws2.ID, nil, aliceCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting ws2, got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(uploadsDir, ws2.ID)); !os.IsNotExist(err) {
		t.Fatalf("expected ws2 upload directory deleted from disk, stat err=%v", err)
	}
}

func TestWorkspaceCollaborationRolesInvitesAndSharing(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	uploadsDir := t.TempDir()
	authSvc := auth.NewService(conn)
	// Seed Alice and Charlie while signup is open at service level; run HTTP with DisableSignup: true
	// to also verify invite-based registration works when ALLOW_SIGNUP=false.
	aliceSeed, err := authSvc.Signup(context.Background(), "alice_col", "password123")
	if err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	charlieSeed, err := authSvc.Signup(context.Background(), "charlie_col", "password123")
	if err != nil {
		t.Fatalf("seed charlie: %v", err)
	}

	h := server.New(
		authSvc,
		workspaces.NewRepository(conn),
		documents.NewRepository(conn),
		databases.NewRepository(conn),
		apikeys.NewRepository(conn),
		uploads.NewRepository(conn, uploads.NewLocalFSStore(uploadsDir)),
		server.Options{DisableSignup: true},
	).Handler()

	// Login Alice and Charlie.
	rec := doJSON(t, h, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "alice_col", "password": "password123",
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login alice: %d", rec.Code)
	}
	aliceCookies := rec.Result().Cookies()

	rec = doJSON(t, h, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "charlie_col", "password": "password123",
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login charlie: %d", rec.Code)
	}
	charlieCookies := rec.Result().Cookies()

	// Alice creates a shared workspace "Team Hub" and uploads a PNG into it.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces", map[string]string{"name": "Team Hub"}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create Team Hub: %d %s", rec.Code, rec.Body.String())
	}
	var teamWS workspaces.Workspace
	_ = json.Unmarshal(rec.Body.Bytes(), &teamWS)
	if teamWS.Role != workspaces.RoleAdmin || teamWS.MemberCount != 1 {
		t.Fatalf("expected role=admin memberCount=1, got %+v", teamWS)
	}

	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	rec = doMultipartUpload(t, h, "/api/workspaces/"+teamWS.ID+"/uploads", "team.png", pngBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("alice upload png: %d %s", rec.Code, rec.Body.String())
	}
	var aliceUpload uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &aliceUpload)

	// Alice creates an Editor invite link.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+teamWS.ID+"/invites", map[string]string{"role": "editor"}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite: %d %s", rec.Code, rec.Body.String())
	}
	var invResp struct {
		Invite workspaces.Invite `json:"invite"`
		Token  string            `json:"token"`
		Path   string            `json:"path"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &invResp)
	if invResp.Token == "" || invResp.Invite.Role != workspaces.RoleEditor {
		t.Fatalf("unexpected invite response: %+v", invResp)
	}

	// Public preview works without auth.
	rec = doJSON(t, h, http.MethodGet, "/api/invites/"+invResp.Token, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview invite: %d %s", rec.Code, rec.Body.String())
	}
	var preview workspaces.InvitePreview
	_ = json.Unmarshal(rec.Body.Bytes(), &preview)
	if preview.WorkspaceName != "Team Hub" || preview.Role != workspaces.RoleEditor || preview.InvitedBy != "alice_col" {
		t.Fatalf("unexpected invite preview: %+v", preview)
	}

	// Regular public signup is disabled, but invite signup succeeds!
	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "bob_col", "password": "password123",
	}, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on disabled public signup, got %d", rec.Code)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/invites/"+invResp.Token+"/signup", map[string]string{
		"username": "bob_col", "password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on invite signup, got %d %s", rec.Code, rec.Body.String())
	}
	bobCookies := rec.Result().Cookies()
	var bobSignup struct {
		User               auth.User `json:"user"`
		DefaultWorkspaceID string    `json:"defaultWorkspaceId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bobSignup)
	if bobSignup.DefaultWorkspaceID != teamWS.ID {
		t.Fatalf("expected bob redirected to Team Hub %s, got %s", teamWS.ID, bobSignup.DefaultWorkspaceID)
	}

	// Consumed single-use invite now returns 404.
	rec = doJSON(t, h, http.MethodGet, "/api/invites/"+invResp.Token, nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on consumed invite, got %d", rec.Code)
	}

	// Editor Bob can CRUD documents, view Alice's upload, and use full Trash controls.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+teamWS.ID+"/documents", map[string]any{
		"parentId": teamWS.RootDocumentID,
		"title":    "Bob Spec",
	}, bobCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob create doc: %d %s", rec.Code, rec.Body.String())
	}
	var bobDoc documents.Document
	_ = json.Unmarshal(rec.Body.Bytes(), &bobDoc)

	rec = doJSON(t, h, http.MethodGet, aliceUpload.URL, nil, bobCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for collaborator Bob reading Alice's upload, got %d", rec.Code)
	}
	// Non-member Charlie still cannot read Alice's upload (404).
	rec = doJSON(t, h, http.MethodGet, aliceUpload.URL, nil, charlieCookies)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-member Charlie reading upload, got %d", rec.Code)
	}

	// Bob deletes Bob Spec to Trash and empties Trash (full Trash control for editor).
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+teamWS.ID+"/documents/"+bobDoc.ID, nil, bobCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("bob soft-delete doc: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+teamWS.ID+"/trash", nil, bobCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("bob empty trash: %d %s", rec.Code, rec.Body.String())
	}

	// Bob can list members, but CANNOT modify workspace settings, invites, roles, or delete workspace (403).
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+teamWS.ID+"/members", nil, bobCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob list members: %d %s", rec.Code, rec.Body.String())
	}
	for _, forbidden := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPatch, "/api/workspaces/" + teamWS.ID, map[string]string{"name": "Hijacked"}},
		{http.MethodDelete, "/api/workspaces/" + teamWS.ID, nil},
		{http.MethodGet, "/api/workspaces/" + teamWS.ID + "/invites", nil},
		{http.MethodPost, "/api/workspaces/" + teamWS.ID + "/invites", map[string]string{"role": "editor"}},
		{http.MethodPatch, "/api/workspaces/" + teamWS.ID + "/members/" + aliceSeed.User.ID, map[string]string{"role": "editor"}},
		{http.MethodDelete, "/api/workspaces/" + teamWS.ID + "/members/" + aliceSeed.User.ID, nil},
	} {
		rec = doJSON(t, h, forbidden.method, forbidden.path, forbidden.body, bobCookies)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for editor on %s %s, got %d %s", forbidden.method, forbidden.path, rec.Code, rec.Body.String())
		}
	}

	// Last-admin guards: Alice cannot demote herself or delete her account while sole admin of Team Hub.
	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+teamWS.ID+"/members/"+aliceSeed.User.ID, map[string]string{"role": "editor"}, aliceCookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 demoting sole admin, got %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodDelete, "/api/auth/me", nil, aliceCookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting sole admin of shared workspace, got %d %s", rec.Code, rec.Body.String())
	}

	// Alice invites existing user Charlie, Charlie accepts and then leaves cleanly.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+teamWS.ID+"/invites", map[string]string{"role": "editor"}, aliceCookies)
	var inv2 struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inv2)
	rec = doJSON(t, h, http.MethodPost, "/api/invites/"+inv2.Token+"/accept", nil, charlieCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("charlie accept invite: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodDelete, "/api/workspaces/"+teamWS.ID+"/members/"+charlieSeed.User.ID, nil, charlieCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("charlie leave workspace: %d %s", rec.Code, rec.Body.String())
	}

	// Alice promotes Bob to Admin -> Bob can now rename Team Hub, and Alice can delete her account
	// while Team Hub and Alice's uploaded image survive intact for Bob!
	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+teamWS.ID+"/members/"+bobSignup.User.ID, map[string]string{"role": "admin"}, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("promote bob to admin: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+teamWS.ID, map[string]string{"name": "Team Hub v2"}, bobCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin bob rename workspace: %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, http.MethodDelete, "/api/auth/me", nil, aliceCookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting alice after promoting bob, got %d %s", rec.Code, rec.Body.String())
	}

	// Verify Team Hub AND Alice's uploaded PNG survived for Bob!
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+teamWS.ID+"/documents", nil, bobCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected Team Hub to survive for Bob, got %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, aliceUpload.URL, nil, bobCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected shared upload to survive Alice's account deletion for Bob, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestVersionHeadersHealthAndSSEConnected(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	app := server.New(
		auth.NewService(conn),
		workspaces.NewRepository(conn),
		documents.NewRepository(conn),
		databases.NewRepository(conn),
		apikeys.NewRepository(conn),
		uploads.NewRepository(conn, uploads.NewLocalFSStore(t.TempDir())),
		server.Options{
			Version: "v0.9.3",
			BuildID: "abcdef0123456789",
		},
	)
	h := app.Handler()

	// Health endpoint returns version/buildId JSON, no-store caching, and version headers.
	rec := doJSON(t, h, http.MethodGet, "/api/health", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status: %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on health, got %q", cc)
	}
	if got := rec.Header().Get("X-Kibinotes-Version"); got != "v0.9.3" {
		t.Fatalf("expected X-Kibinotes-Version=v0.9.3, got %q", got)
	}
	if got := rec.Header().Get("X-Kibinotes-Build"); got != "abcdef0123456789" {
		t.Fatalf("expected X-Kibinotes-Build=abcdef0123456789, got %q", got)
	}
	var health struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		BuildID string `json:"buildId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if health.Status != "ok" || health.Version != "v0.9.3" || health.BuildID != "abcdef0123456789" {
		t.Fatalf("unexpected health payload: %+v", health)
	}

	// Error responses on /api/* also include version headers so stale clients detect updates.
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if got := rec.Header().Get("X-Kibinotes-Version"); got != "v0.9.3" {
		t.Fatalf("expected X-Kibinotes-Version on 401, got %q", got)
	}
	if got := rec.Header().Get("X-Kibinotes-Build"); got != "abcdef0123456789" {
		t.Fatalf("expected X-Kibinotes-Build on 401, got %q", got)
	}

	// SSE connected event includes version and buildId.
	rec = doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "veruser",
		"password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	var seed struct {
		DefaultWorkspaceID string `json:"defaultWorkspaceId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &seed)

	ts := httptest.NewServer(h)
	defer ts.Close()
	sseReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/workspaces/"+seed.DefaultWorkspaceID+"/events", nil)
	for _, ck := range cookies {
		sseReq.AddCookie(ck)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("sse connect: %v", err)
	}
	defer sseResp.Body.Close()

	reader := bufio.NewReader(sseResp.Body)
	var eventName, dataLine string
	for i := 0; i < 6; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read sse line: %v", err)
		}
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			dataLine = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			break
		}
	}
	if eventName != "connected" {
		t.Fatalf("expected connected event, got %q", eventName)
	}
	var connected struct {
		WorkspaceID string `json:"workspaceId"`
		Version     string `json:"version"`
		BuildID     string `json:"buildId"`
	}
	if err := json.Unmarshal([]byte(dataLine), &connected); err != nil {
		t.Fatalf("decode connected event %q: %v", dataLine, err)
	}
	if connected.WorkspaceID != seed.DefaultWorkspaceID || connected.Version != "v0.9.3" || connected.BuildID != "abcdef0123456789" {
		t.Fatalf("unexpected connected payload: %+v", connected)
	}
}

func TestCustomUploadedIconsForPagesWorkspacesAndInvites(t *testing.T) {
	h := newTestServer(t)

	// Alice signs up and creates a second workspace to test cross-workspace isolation.
	rec := doJSON(t, h, http.MethodPost, "/api/auth/signup", map[string]string{
		"username": "alice_icons", "password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup alice: %d %s", rec.Code, rec.Body.String())
	}
	aliceCookies := rec.Result().Cookies()
	var aliceSeed struct {
		DefaultWorkspaceID string `json:"defaultWorkspaceId"`
		DefaultDocumentID  string `json:"defaultDocumentId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &aliceSeed)
	ws1 := aliceSeed.DefaultWorkspaceID
	rootDoc1 := aliceSeed.DefaultDocumentID

	rec = doJSON(t, h, http.MethodPost, "/api/workspaces", map[string]string{"name": "Other WS"}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create ws2: %d %s", rec.Code, rec.Body.String())
	}
	var ws2 workspaces.Workspace
	_ = json.Unmarshal(rec.Body.Bytes(), &ws2)

	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	pdfBytes := []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)

	// 1. Icon upload rejects non-images (PDF and SVG) and images exceeding 512x512.
	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws1+"/uploads?kind=icon", "spec.pdf", pdfBytes, aliceCookies, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for pdf icon upload, got %d %s", rec.Code, rec.Body.String())
	}
	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws1+"/uploads?kind=icon", "evil.svg", svgBytes, aliceCookies, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for svg icon upload, got %d %s", rec.Code, rec.Body.String())
	}
	var oversizePNGBuf bytes.Buffer
	if err := png.Encode(&oversizePNGBuf, image.NewRGBA(image.Rect(0, 0, 513, 512))); err != nil {
		t.Fatalf("encode oversize png: %v", err)
	}
	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws1+"/uploads?kind=icon", "too-large.png", oversizePNGBuf.Bytes(), aliceCookies, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for 513x512 icon upload, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Upload a media PDF in ws1, an icon PNG in ws1, and an icon PNG in ws2.
	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws1+"/uploads", "spec.pdf", pdfBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload media pdf: %d %s", rec.Code, rec.Body.String())
	}
	var mediaPDF uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &mediaPDF)

	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws1+"/uploads?kind=icon", "logo.png", pngBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload icon png in ws1: %d %s", rec.Code, rec.Body.String())
	}
	var icon1 uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &icon1)
	if icon1.Kind != uploads.KindIcon {
		t.Fatalf("expected kind=icon, got %q", icon1.Kind)
	}

	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws2.ID+"/uploads?kind=icon", "other.png", pngBytes, aliceCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload icon png in ws2: %d %s", rec.Code, rec.Body.String())
	}
	var icon2 uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &icon2)

	// 3. Listing ?kind=icon returns only icon1 (excludes mediaPDF and ws2's icon2).
	rec = doJSON(t, h, http.MethodGet, "/api/workspaces/"+ws1+"/uploads?kind=icon", nil, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("list ws1 icons: %d %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Uploads []uploads.Upload `json:"uploads"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	if len(listResp.Uploads) != 1 || listResp.Uploads[0].ID != icon1.ID {
		t.Fatalf("expected only icon1 in ws1 icon list, got %+v", listResp.Uploads)
	}

	// 4. Reject non-image upload ID and cross-workspace upload ID on documents and workspaces.
	for _, badIcon := range []string{"upload:" + mediaPDF.ID, "upload:" + icon2.ID, "upload:nonexistent"} {
		rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+ws1+"/documents/"+rootDoc1, map[string]string{
			"icon": badIcon,
		}, aliceCookies)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 setting document icon %q, got %d %s", badIcon, rec.Code, rec.Body.String())
		}
		rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+ws1, map[string]string{
			"icon": badIcon,
		}, aliceCookies)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 setting workspace icon %q, got %d %s", badIcon, rec.Code, rec.Body.String())
		}
	}

	// 5. Set valid uploaded icon on root document and workspace.
	iconToken := "upload:" + icon1.ID
	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+ws1+"/documents/"+rootDoc1, map[string]string{
		"icon": iconToken,
	}, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("set document icon: %d %s", rec.Code, rec.Body.String())
	}
	var updatedDoc documents.Document
	_ = json.Unmarshal(rec.Body.Bytes(), &updatedDoc)
	if updatedDoc.Icon != iconToken {
		t.Fatalf("expected doc icon %q, got %q", iconToken, updatedDoc.Icon)
	}

	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+ws1, map[string]string{
		"icon":  iconToken,
		"color": "none",
	}, aliceCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("set workspace icon: %d %s", rec.Code, rec.Body.String())
	}
	var updatedWS workspaces.Workspace
	_ = json.Unmarshal(rec.Body.Bytes(), &updatedWS)
	if updatedWS.Icon != iconToken || updatedWS.Color != "none" {
		t.Fatalf("expected ws icon=%q color=none, got icon=%q color=%q", iconToken, updatedWS.Icon, updatedWS.Color)
	}

	// 6. Invite preview icon endpoint serves the workspace's uploaded icon publicly ONLY for valid tokens.
	rec = doJSON(t, h, http.MethodPost, "/api/workspaces/"+ws1+"/invites", map[string]string{"role": "editor"}, aliceCookies)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite: %d %s", rec.Code, rec.Body.String())
	}
	var inviteResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inviteResp)

	rec = doJSON(t, h, http.MethodGet, "/api/invites/"+inviteResp.Token+"/icon", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 serving public invite workspace icon, got %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected invite icon headers: %+v", rec.Header())
	}
	if !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("invite icon body mismatch")
	}

	rec = doJSON(t, h, http.MethodGet, "/api/invites/bogus-token/icon", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for bogus invite icon, got %d", rec.Code)
	}

	// 7. Editor joins via invite: can upload and set a page icon, but cannot change workspace icon.
	rec = doJSON(t, h, http.MethodPost, "/api/invites/"+inviteResp.Token+"/signup", map[string]string{
		"username": "bob_editor_icons", "password": "password123",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob signup with invite: %d %s", rec.Code, rec.Body.String())
	}
	bobCookies := rec.Result().Cookies()

	// Consumed invite no longer serves icon.
	rec = doJSON(t, h, http.MethodGet, "/api/invites/"+inviteResp.Token+"/icon", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for consumed invite icon, got %d", rec.Code)
	}

	// Editor can upload a page icon and apply it to a page, but gets 403 on workspace settings.
	rec = doMultipartUpload(t, h, "/api/workspaces/"+ws1+"/uploads?kind=icon", "editor-icon.png", pngBytes, bobCookies, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected editor to upload page icon, got %d %s", rec.Code, rec.Body.String())
	}
	var editorIcon uploads.Upload
	_ = json.Unmarshal(rec.Body.Bytes(), &editorIcon)

	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+ws1+"/documents/"+rootDoc1, map[string]string{
		"icon": "upload:" + editorIcon.ID,
	}, bobCookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected editor to update page icon, got %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, http.MethodPatch, "/api/workspaces/"+ws1, map[string]string{
		"icon": "upload:" + editorIcon.ID,
	}, bobCookies)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when editor tries to update workspace icon, got %d %s", rec.Code, rec.Body.String())
	}
}
