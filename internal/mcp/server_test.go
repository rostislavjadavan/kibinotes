package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kibinotes/internal/apikeys"
	"kibinotes/internal/auth"
	"kibinotes/internal/databases"
	"kibinotes/internal/db"
	"kibinotes/internal/documents"
	"kibinotes/internal/mcp"
	"kibinotes/internal/workspaces"
)

func setupMCP(t *testing.T) (*mcp.Server, *auth.Service, *workspaces.Repository, *documents.Repository, *apikeys.Repository) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	authSvc := auth.NewService(conn)
	wsRepo := workspaces.NewRepository(conn)
	docRepo := documents.NewRepository(conn)
	dbRepo := databases.NewRepository(conn)
	keyRepo := apikeys.NewRepository(conn)
	return mcp.NewServer(keyRepo, wsRepo, docRepo, dbRepo), authSvc, wsRepo, docRepo, keyRepo
}

func postMCP(t *testing.T, handler http.Handler, token string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal rpc: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestMCPAuthAndTransport(t *testing.T) {
	srv, authSvc, _, _, keyRepo := setupMCP(t)
	ctx := context.Background()

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	apiOnly, err := keyRepo.Create(ctx, alice.User.ID, apikeys.CreateInput{
		Name:          "API only",
		AllowAPI:      true,
		AllowMCP:      false,
		Permission:    apikeys.PermissionWrite,
		AllWorkspaces: true,
	})
	if err != nil {
		t.Fatalf("create api-only key: %v", err)
	}

	// Missing auth -> 401
	rec := postMCP(t, srv, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// API-only key -> 403
	rec = postMCP(t, srv, apiOnly.Secret, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for API-only key on /mcp, got %d", rec.Code)
	}

	// GET /mcp -> 405, DELETE /mcp -> 204
	getRec := httptest.NewRecorder()
	srv.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /mcp, got %d", getRec.Code)
	}
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/mcp", nil))
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for DELETE /mcp, got %d", delRec.Code)
	}
}

func TestMCPScopesAndBlockMutationFlow(t *testing.T) {
	srv, authSvc, wsRepo, _, keyRepo := setupMCP(t)
	ctx := context.Background()

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	wsWork, err := wsRepo.Create(ctx, alice.User.ID, "Work")
	if err != nil {
		t.Fatalf("create Work ws: %v", err)
	}

	readOnlyScoped, err := keyRepo.Create(ctx, alice.User.ID, apikeys.CreateInput{
		Name:         "Read Work MCP",
		AllowMCP:     true,
		Permission:   apikeys.PermissionRead,
		WorkspaceIDs: []string{wsWork.ID},
	})
	if err != nil {
		t.Fatalf("create readonly key: %v", err)
	}

	writeAll, err := keyRepo.Create(ctx, alice.User.ID, apikeys.CreateInput{
		Name:          "Write All MCP",
		AllowMCP:      true,
		Permission:    apikeys.PermissionWrite,
		AllWorkspaces: true,
	})
	if err != nil {
		t.Fatalf("create writeAll key: %v", err)
	}

	// Future workspace created AFTER writeAll key.
	wsFuture, err := wsRepo.Create(ctx, alice.User.ID, "Future")
	if err != nil {
		t.Fatalf("create Future ws: %v", err)
	}

	// Initialize + notification
	rec := postMCP(t, srv, writeAll.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": "2025-03-26"},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kibinotes"`) {
		t.Fatalf("unexpected initialize response: %d %s", rec.Code, rec.Body.String())
	}

	notifRec := postMCP(t, srv, writeAll.Secret, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	if notifRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for notification, got %d", notifRec.Code)
	}

	// Read schema resource and agent guide resource + get_guide tool
	resRec := postMCP(t, srv, readOnlyScoped.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "resources/read",
		"params":  map[string]any{"uri": "kibinotes://schema/blocks"},
	})
	if resRec.Code != http.StatusOK || !strings.Contains(resRec.Body.String(), "pageLink") {
		t.Fatalf("expected schema resource with pageLink, got %d %s", resRec.Code, resRec.Body.String())
	}

	guideResRec := postMCP(t, srv, readOnlyScoped.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      21,
		"method":  "resources/read",
		"params":  map[string]any{"uri": "kibinotes://guide"},
	})
	if guideResRec.Code != http.StatusOK || !strings.Contains(guideResRec.Body.String(), "name: kibinotes") || !strings.Contains(guideResRec.Body.String(), "text/markdown") {
		t.Fatalf("expected guide resource with SKILL.md markdown, got %d %s", guideResRec.Code, guideResRec.Body.String())
	}

	guideToolRec := postMCP(t, srv, readOnlyScoped.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      22,
		"method":  "tools/call",
		"params":  map[string]any{"name": "get_guide", "arguments": map[string]any{}},
	})
	if guideToolRec.Code != http.StatusOK || !strings.Contains(guideToolRec.Body.String(), "kibinotes Agent Guide") || !strings.Contains(guideToolRec.Body.String(), `"isError":false`) {
		t.Fatalf("expected get_guide tool to return SKILL.md, got %d %s", guideToolRec.Code, guideToolRec.Body.String())
	}

	// Read-only key tools/list hides write tools
	toolsRec := postMCP(t, srv, readOnlyScoped.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/list",
	})
	if strings.Contains(toolsRec.Body.String(), `"mutate_blocks"`) {
		t.Fatalf("read-only key should not list write tools: %s", toolsRec.Body.String())
	}

	// Read-only key cannot invoke create_document
	deniedRec := postMCP(t, srv, readOnlyScoped.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_document",
			"arguments": map[string]any{
				"workspaceId": wsWork.ID,
				"parentId":    wsWork.RootDocumentID,
				"title":       "Blocked",
			},
		},
	})
	if !strings.Contains(deniedRec.Body.String(), `"isError":true`) || !strings.Contains(deniedRec.Body.String(), "read-only") {
		t.Fatalf("expected read-only tool error, got %s", deniedRec.Body.String())
	}

	// Scoped key list_workspaces returns ONLY wsWork, and cannot read default workspace
	wsListRec := postMCP(t, srv, readOnlyScoped.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params":  map[string]any{"name": "list_workspaces", "arguments": map[string]any{}},
	})
	if !strings.Contains(wsListRec.Body.String(), wsWork.ID) || strings.Contains(wsListRec.Body.String(), wsFuture.ID) {
		t.Fatalf("expected only Work workspace in scoped list, got %s", wsListRec.Body.String())
	}

	// All-workspaces write key can create & mutate a doc in wsFuture (created after key!)
	createRec := postMCP(t, srv, writeAll.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_document",
			"arguments": map[string]any{
				"workspaceId": wsFuture.ID,
				"parentId":    wsFuture.RootDocumentID,
				"title":       "Cluster Runbook",
				"blocks": []map[string]any{
					{
						"id":      "blk-1",
						"type":    "paragraph",
						"content": []map[string]any{{"type": "text", "text": "Initial kubernetes notes"}},
					},
				},
			},
		},
	})
	var rpcResp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &rpcResp); err != nil || rpcResp.Result.IsError {
		t.Fatalf("create_document failed: err=%v body=%s", err, createRec.Body.String())
	}
	var createdDoc struct {
		ID     string           `json:"id"`
		Blocks []map[string]any `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(rpcResp.Result.Content[0].Text), &createdDoc); err != nil || createdDoc.ID == "" {
		t.Fatalf("parse created doc: err=%v text=%s", err, rpcResp.Result.Content[0].Text)
	}

	// Surgical append via mutate_blocks
	mutateRec := postMCP(t, srv, writeAll.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "mutate_blocks",
			"arguments": map[string]any{
				"workspaceId": wsFuture.ID,
				"documentId":  createdDoc.ID,
				"action":      "append",
				"blocks": []map[string]any{
					{
						"type":    "paragraph",
						"content": []map[string]any{{"type": "text", "text": "Prometheus alertmanager config"}},
					},
				},
			},
		},
	})
	if !strings.Contains(mutateRec.Body.String(), "Prometheus alertmanager config") || !strings.Contains(mutateRec.Body.String(), `"isError":false`) {
		t.Fatalf("mutate_blocks failed: %s", mutateRec.Body.String())
	}

	// FTS search should automatically find the appended block text!
	searchRec := postMCP(t, srv, writeAll.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      8,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "search_documents",
			"arguments": map[string]any{
				"workspaceId": wsFuture.ID,
				"query":       "alertmanager",
			},
		},
	})
	if !strings.Contains(searchRec.Body.String(), createdDoc.ID) {
		t.Fatalf("expected search to find auto-indexed appended block, got %s", searchRec.Body.String())
	}
}

func TestMCPDatabaseToolsAndScoping(t *testing.T) {
	srv, authSvc, wsRepo, _, keyRepo := setupMCP(t)
	ctx := context.Background()

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	wsOther, err := wsRepo.Create(ctx, alice.User.ID, "Other")
	if err != nil {
		t.Fatalf("create other ws: %v", err)
	}

	readOnlyKey, err := keyRepo.Create(ctx, alice.User.ID, apikeys.CreateInput{
		Name:         "Read Default",
		AllowMCP:     true,
		Permission:   apikeys.PermissionRead,
		WorkspaceIDs: []string{alice.DefaultWorkspaceID},
	})
	if err != nil {
		t.Fatalf("create readonly key: %v", err)
	}

	writeKey, err := keyRepo.Create(ctx, alice.User.ID, apikeys.CreateInput{
		Name:          "Write All",
		AllowMCP:      true,
		Permission:    apikeys.PermissionWrite,
		AllWorkspaces: true,
	})
	if err != nil {
		t.Fatalf("create write key: %v", err)
	}

	callTool := func(token, toolName string, args map[string]any) (string, bool) {
		t.Helper()
		rec := postMCP(t, srv, token, map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      toolName,
				"arguments": args,
			},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("tool %s HTTP %d: %s", toolName, rec.Code, rec.Body.String())
		}
		var resp struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal tool %s: %v", toolName, err)
		}
		text := ""
		if len(resp.Result.Content) > 0 {
			text = resp.Result.Content[0].Text
		}
		return text, resp.Result.IsError
	}

	// Read-only key lists read database tools but hides write database tools.
	toolsRec := postMCP(t, srv, readOnlyKey.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "tools/list",
	})
	toolsBody := toolsRec.Body.String()
	if !strings.Contains(toolsBody, `"list_databases"`) || !strings.Contains(toolsBody, `"get_database"`) {
		t.Fatalf("expected read database tools in tools/list: %s", toolsBody)
	}
	if strings.Contains(toolsBody, `"create_database"`) || strings.Contains(toolsBody, `"create_database_row"`) {
		t.Fatalf("read-only key should not see write database tools: %s", toolsBody)
	}

	// Read-only key rejected on create_database, and scoped key rejected on wsOther.
	if _, isErr := callTool(readOnlyKey.Secret, "create_database", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"documentId":  alice.DefaultDocumentID,
		"title":       "Blocked",
	}); !isErr {
		t.Fatal("expected read-only key to fail create_database")
	}
	if _, isErr := callTool(readOnlyKey.Secret, "list_databases", map[string]any{
		"workspaceId": wsOther.ID,
	}); !isErr {
		t.Fatal("expected scoped key to be rejected on wsOther")
	}

	// Create database with writeKey (embeds database block in root document by default).
	createText, isErr := callTool(writeKey.Secret, "create_database", map[string]any{
		"workspaceId":     alice.DefaultWorkspaceID,
		"documentId":      alice.DefaultDocumentID,
		"title":           "Agent Tasks",
		"initialViewType": "board",
	})
	if isErr {
		t.Fatalf("create_database failed: %s", createText)
	}
	var created struct {
		Database struct {
			ID        string `json:"id"`
			ShowTitle bool   `json:"showTitle"`
		} `json:"database"`
		Views []struct {
			ID string `json:"id"`
		} `json:"views"`
	}
	_ = json.Unmarshal([]byte(createText), &created)
	dbID := created.Database.ID
	if dbID == "" || !created.Database.ShowTitle {
		t.Fatalf("unexpected create_database payload: %s", createText)
	}

	// Verify host document now has the embedded database block.
	hostText, isErr := callTool(readOnlyKey.Secret, "get_document", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"documentId":  alice.DefaultDocumentID,
	})
	if isErr || !strings.Contains(hostText, dbID) || !strings.Contains(hostText, `"type":"database"`) {
		t.Fatalf("expected embedded database block in host doc, got: %s", hostText)
	}

	// Add custom property + second view + row with blocks.
	propText, isErr := callTool(writeKey.Secret, "create_database_property", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"name":        "Points",
		"type":        "number",
	})
	if isErr {
		t.Fatalf("create_database_property failed: %s", propText)
	}
	var prop struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(propText), &prop)

	viewText, isErr := callTool(writeKey.Secret, "create_database_view", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"name":        "All",
		"type":        "table",
	})
	if isErr {
		t.Fatalf("create_database_view failed: %s", viewText)
	}
	var secondView struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(viewText), &secondView)

	rowText, isErr := callTool(writeKey.Secret, "create_database_row", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"title":       "Ship MCP",
		"properties":  map[string]any{prop.ID: 3},
		"blocks": []map[string]any{
			{"type": "paragraph", "content": []map[string]any{{"type": "text", "text": "Verify MCP database tools"}}},
		},
	})
	if isErr {
		t.Fatalf("create_database_row failed: %s", rowText)
	}
	var row struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(rowText), &row)

	// Read-only key can list_databases (seeing rowCount: 1), get_database, and get_document on the row with databaseContext!
	listText, isErr := callTool(readOnlyKey.Secret, "list_databases", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"documentId":  alice.DefaultDocumentID,
	})
	if isErr || !strings.Contains(listText, dbID) || !strings.Contains(listText, `"rowCount":1`) {
		t.Fatalf("unexpected list_databases: %s", listText)
	}

	rowDocText, isErr := callTool(readOnlyKey.Secret, "get_document", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"documentId":  row.ID,
	})
	if isErr || !strings.Contains(rowDocText, `"databaseContext"`) || !strings.Contains(rowDocText, "Verify MCP database tools") {
		t.Fatalf("expected row document with databaseContext and body blocks, got: %s", rowDocText)
	}

	// Update database (hide title), update row, delete row, delete second view, delete property, delete database.
	if out, isErr := callTool(writeKey.Secret, "update_database", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"showTitle":   false,
	}); isErr || !strings.Contains(out, `"showTitle":false`) {
		t.Fatalf("update_database failed: %s", out)
	}
	if out, isErr := callTool(writeKey.Secret, "update_database_row", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"rowId":       row.ID,
		"title":       "Ship MCP v1",
		"properties":  map[string]any{prop.ID: 5},
	}); isErr || !strings.Contains(out, "Ship MCP v1") {
		t.Fatalf("update_database_row failed: %s", out)
	}
	if out, isErr := callTool(writeKey.Secret, "delete_database_row", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"rowId":       row.ID,
	}); isErr {
		t.Fatalf("delete_database_row failed: %s", out)
	}
	if out, isErr := callTool(writeKey.Secret, "delete_database_view", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"viewId":      secondView.ID,
	}); isErr {
		t.Fatalf("delete_database_view failed: %s", out)
	}
	if out, isErr := callTool(writeKey.Secret, "delete_database_property", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
		"propertyId":  prop.ID,
	}); isErr {
		t.Fatalf("delete_database_property failed: %s", out)
	}
	if out, isErr := callTool(writeKey.Secret, "delete_database", map[string]any{
		"workspaceId": alice.DefaultWorkspaceID,
		"databaseId":  dbID,
	}); isErr {
		t.Fatalf("delete_database failed: %s", out)
	}
}

func TestMCPWorkspaceWriteToolsAndScoping(t *testing.T) {
	srv, authSvc, _, _, keyRepo := setupMCP(t)
	ctx := context.Background()

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}

	scopedWriteKey, err := keyRepo.Create(ctx, alice.User.ID, apikeys.CreateInput{
		Name:         "Scoped Write",
		AllowMCP:     true,
		Permission:   apikeys.PermissionWrite,
		WorkspaceIDs: []string{alice.DefaultWorkspaceID},
	})
	if err != nil {
		t.Fatalf("create scoped write key: %v", err)
	}

	allWriteKey, err := keyRepo.Create(ctx, alice.User.ID, apikeys.CreateInput{
		Name:          "All Write",
		AllowMCP:      true,
		Permission:    apikeys.PermissionWrite,
		AllWorkspaces: true,
	})
	if err != nil {
		t.Fatalf("create all write key: %v", err)
	}

	callTool := func(token, toolName string, args map[string]any) (string, bool) {
		t.Helper()
		rec := postMCP(t, srv, token, map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params":  map[string]any{"name": toolName, "arguments": args},
		})
		var resp struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		text := ""
		if len(resp.Result.Content) > 0 {
			text = resp.Result.Content[0].Text
		}
		return text, resp.Result.IsError
	}

	// Scoped write key should NOT list or execute create_workspace.
	toolsRec := postMCP(t, srv, scopedWriteKey.Secret, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	if strings.Contains(toolsRec.Body.String(), `"create_workspace"`) {
		t.Fatalf("scoped key should not list create_workspace: %s", toolsRec.Body.String())
	}
	if _, isErr := callTool(scopedWriteKey.Secret, "create_workspace", map[string]any{"name": "Denied"}); !isErr {
		t.Fatal("expected scoped key to fail create_workspace")
	}

	// Cannot delete last remaining workspace.
	if _, isErr := callTool(allWriteKey.Secret, "delete_workspace", map[string]any{"workspaceId": alice.DefaultWorkspaceID}); !isErr {
		t.Fatal("expected error deleting last remaining workspace")
	}

	// All-workspaces write key can create, update, and delete a workspace.
	createdText, isErr := callTool(allWriteKey.Secret, "create_workspace", map[string]any{"name": "Sandbox"})
	if isErr {
		t.Fatalf("create_workspace failed: %s", createdText)
	}
	var ws struct {
		ID             string `json:"id"`
		RootDocumentID string `json:"rootDocumentId"`
	}
	_ = json.Unmarshal([]byte(createdText), &ws)
	if ws.ID == "" || ws.RootDocumentID == "" {
		t.Fatalf("unexpected created workspace: %s", createdText)
	}

	updText, isErr := callTool(allWriteKey.Secret, "update_workspace", map[string]any{
		"workspaceId": ws.ID,
		"name":        "Sandbox Renamed",
		"color":       "blue",
	})
	if isErr || !strings.Contains(updText, "Sandbox Renamed") {
		t.Fatalf("update_workspace failed: %s", updText)
	}

	// Scoped key cannot delete the newly created workspace it doesn't have access to.
	if _, isErr := callTool(scopedWriteKey.Secret, "delete_workspace", map[string]any{"workspaceId": ws.ID}); !isErr {
		t.Fatal("expected scoped key rejected on unscoped workspace delete")
	}

	// All-workspaces write key deletes Sandbox cleanly.
	if delText, isErr := callTool(allWriteKey.Secret, "delete_workspace", map[string]any{"workspaceId": ws.ID}); isErr {
		t.Fatalf("delete_workspace failed: %s", delText)
	}
}
