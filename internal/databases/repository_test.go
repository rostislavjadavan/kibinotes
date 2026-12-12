package databases_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"kibinotes/internal/auth"
	"kibinotes/internal/databases"
	"kibinotes/internal/db"
	"kibinotes/internal/documents"
)

func setupRepos(t *testing.T) (*auth.Service, *documents.Repository, *databases.Repository) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return auth.NewService(conn), documents.NewRepository(conn), databases.NewRepository(conn)
}

func TestDatabaseCRUDPropertiesViewsRowsAndOwnership(t *testing.T) {
	authSvc, docRepo, dbRepo := setupRepos(t)
	ctx := context.Background()

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup alice: %v", err)
	}
	bob, err := authSvc.Signup(ctx, "bob", "password123")
	if err != nil {
		t.Fatalf("signup bob: %v", err)
	}

	wsID := alice.DefaultWorkspaceID
	hostDoc, err := docRepo.Create(ctx, alice.User.ID, wsID, alice.DefaultDocumentID, "Projects")
	if err != nil {
		t.Fatalf("create host doc: %v", err)
	}

	// Create inline database on hostDoc.
	detail, err := dbRepo.Create(ctx, alice.User.ID, wsID, databases.CreateInput{
		DocumentID:      hostDoc.ID,
		Title:           "Roadmap",
		InitialViewType: "board",
	})
	if err != nil {
		t.Fatalf("create database: %v", err)
	}
	if detail.Database.Title != "Roadmap" || !detail.Database.ShowTitle || len(detail.Properties) != 2 || len(detail.Views) != 1 {
		t.Fatalf("unexpected initial database detail: %+v", detail)
	}
	if detail.Views[0].Type != "board" || detail.Views[0].Name != "Board" {
		t.Fatalf("expected board view, got %+v", detail.Views[0])
	}

	// Reject unsupported gallery view type.
	if _, err := dbRepo.CreateView(ctx, alice.User.ID, wsID, detail.Database.ID, databases.CreateViewInput{
		Name: "Cards",
		Type: "gallery",
	}); !errors.Is(err, databases.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for gallery view, got %v", err)
	}

	// Hide and re-show database title.
	hideTitle := false
	updatedDB, err := dbRepo.Update(ctx, alice.User.ID, wsID, detail.Database.ID, databases.UpdateInput{
		ShowTitle: &hideTitle,
	})
	if err != nil || updatedDB.ShowTitle {
		t.Fatalf("expected showTitle=false, got %+v err=%v", updatedDB, err)
	}

	// Ownership boundary: Bob cannot access Alice's database.
	if _, err := dbRepo.Get(ctx, bob.User.ID, wsID, detail.Database.ID); !errors.Is(err, databases.ErrWorkspaceNotFound) {
		t.Fatalf("expected ErrWorkspaceNotFound for bob, got %v", err)
	}

	// Add a number property and verify it gets added to view visibility.
	priorityProp, err := dbRepo.CreateProperty(ctx, alice.User.ID, wsID, detail.Database.ID, databases.CreatePropertyInput{
		Name: "Estimate",
		Type: "number",
	})
	if err != nil {
		t.Fatalf("create property: %v", err)
	}

	// Add a second view and verify last-view delete guard.
	tableView, err := dbRepo.CreateView(ctx, alice.User.ID, wsID, detail.Database.ID, databases.CreateViewInput{
		Name: "All Items",
		Type: "table",
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	if err := dbRepo.DeleteView(ctx, alice.User.ID, wsID, detail.Database.ID, tableView.ID); err != nil {
		t.Fatalf("delete second view: %v", err)
	}
	if err := dbRepo.DeleteView(ctx, alice.User.ID, wsID, detail.Database.ID, detail.Views[0].ID); !errors.Is(err, databases.ErrLastView) {
		t.Fatalf("expected ErrLastView, got %v", err)
	}

	// Create two rows and verify they are excluded from ListTree but searchable via FTS.
	row1, err := dbRepo.CreateRow(ctx, alice.User.ID, wsID, detail.Database.ID, databases.CreateRowInput{
		Title: "Ship Databases",
		Properties: map[string]any{
			priorityProp.ID: 5,
		},
	})
	if err != nil {
		t.Fatalf("create row1: %v", err)
	}
	row2, err := dbRepo.CreateRow(ctx, alice.User.ID, wsID, detail.Database.ID, databases.CreateRowInput{
		Title: "Polish Gallery",
	})
	if err != nil {
		t.Fatalf("create row2: %v", err)
	}

	tree, err := docRepo.ListTree(ctx, alice.User.ID, wsID)
	if err != nil {
		t.Fatalf("list tree: %v", err)
	}
	for _, item := range tree {
		if item.ID == row1.ID || item.ID == row2.ID {
			t.Fatalf("database row %s leaked into sidebar tree", item.ID)
		}
	}

	searchRes, err := docRepo.Search(ctx, alice.User.ID, wsID, "Gallery")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(searchRes) != 1 || searchRes[0].ID != row2.ID {
		t.Fatalf("expected row2 in FTS search, got %+v", searchRes)
	}

	// Verify document Get returns databaseContext and properties.
	docRow1, err := docRepo.Get(ctx, alice.User.ID, wsID, row1.ID)
	if err != nil {
		t.Fatalf("get row1 doc: %v", err)
	}
	if docRow1.DatabaseContext == nil || docRow1.DatabaseContext.ID != detail.Database.ID {
		t.Fatalf("expected databaseContext on row doc, got %+v", docRow1.DatabaseContext)
	}
	if len(docRow1.DatabaseContext.Properties) != 3 {
		t.Fatalf("expected 3 properties in databaseContext, got %d", len(docRow1.DatabaseContext.Properties))
	}

	// Reorder row2 to position 0 and clear estimate on row1.
	pos0 := 0
	if _, err := dbRepo.UpdateRow(ctx, alice.User.ID, wsID, detail.Database.ID, row2.ID, databases.UpdateRowInput{
		Position: &pos0,
	}); err != nil {
		t.Fatalf("reorder row2: %v", err)
	}
	if _, err := dbRepo.UpdateRow(ctx, alice.User.ID, wsID, detail.Database.ID, row1.ID, databases.UpdateRowInput{
		Properties: map[string]any{priorityProp.ID: nil},
	}); err != nil {
		t.Fatalf("clear property on row1: %v", err)
	}

	reloaded, err := dbRepo.Get(ctx, alice.User.ID, wsID, detail.Database.ID)
	if err != nil {
		t.Fatalf("reload detail: %v", err)
	}
	if len(reloaded.Rows) != 2 || reloaded.Rows[0].ID != row2.ID {
		t.Fatalf("expected row2 first after reorder, got %+v", reloaded.Rows)
	}
	if _, exists := reloaded.Rows[1].Properties[priorityProp.ID]; exists {
		t.Fatalf("expected priority property cleared on row1")
	}

	// Database rows cannot be moved via sidebar tree Move.
	if err := docRepo.Move(ctx, alice.User.ID, wsID, row1.ID, alice.DefaultDocumentID, 0); !errors.Is(err, documents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput moving database row, got %v", err)
	}

	// Regular document cannot set database properties, but can toggle fullWidth.
	fw := true
	updatedHost, err := docRepo.Update(ctx, alice.User.ID, wsID, hostDoc.ID, documents.UpdateInput{
		FullWidth: &fw,
	})
	if err != nil || !updatedHost.FullWidth {
		t.Fatalf("expected hostDoc fullWidth=true, got %+v err=%v", updatedHost, err)
	}
	if _, err := docRepo.Update(ctx, alice.User.ID, wsID, hostDoc.ID, documents.UpdateInput{
		Properties: map[string]any{"x": "y"},
	}); !errors.Is(err, documents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput setting properties on regular doc, got %v", err)
	}

	// Reorder properties and verify config JSON on views.
	if err := dbRepo.ReorderProperties(ctx, alice.User.ID, wsID, detail.Database.ID, []string{priorityProp.ID, detail.Properties[0].ID}); err != nil {
		t.Fatalf("reorder properties: %v", err)
	}
	afterReorder, err := dbRepo.Get(ctx, alice.User.ID, wsID, detail.Database.ID)
	if err != nil {
		t.Fatalf("get after reorder: %v", err)
	}
	if afterReorder.Properties[0].ID != priorityProp.ID {
		t.Fatalf("expected priorityProp first after reorder, got %s", afterReorder.Properties[0].ID)
	}
	var viewCfg map[string]any
	if err := json.Unmarshal(afterReorder.Views[0].Config, &viewCfg); err != nil {
		t.Fatalf("unmarshal view config: %v", err)
	}
	if vis, ok := viewCfg["visiblePropertyIds"].([]any); !ok || len(vis) != 3 {
		t.Fatalf("expected 3 visible properties in view config, got %+v", viewCfg)
	}
}

func TestDatabaseTrashAndOrphanRestoreInvariants(t *testing.T) {
	authSvc, docRepo, dbRepo := setupRepos(t)
	ctx := context.Background()

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	wsID := alice.DefaultWorkspaceID

	hostDoc, err := docRepo.Create(ctx, alice.User.ID, wsID, alice.DefaultDocumentID, "Tasks Host")
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	detail, err := dbRepo.Create(ctx, alice.User.ID, wsID, databases.CreateInput{
		DocumentID: hostDoc.ID,
		Title:      "Tasks",
	})
	if err != nil {
		t.Fatalf("create db: %v", err)
	}
	row, err := dbRepo.CreateRow(ctx, alice.User.ID, wsID, detail.Database.ID, databases.CreateRowInput{
		Title: "Buy milk",
	})
	if err != nil {
		t.Fatalf("create row: %v", err)
	}

	// 1. Delete & restore a single row while database is active -> stays in database.
	if err := docRepo.Delete(ctx, alice.User.ID, wsID, row.ID); err != nil {
		t.Fatalf("delete row: %v", err)
	}
	restoredRow, err := docRepo.Restore(ctx, alice.User.ID, wsID, row.ID)
	if err != nil {
		t.Fatalf("restore row: %v", err)
	}
	if restoredRow.DatabaseID == nil || *restoredRow.DatabaseID != detail.Database.ID {
		t.Fatalf("expected restored row to remain in database, got %+v", restoredRow)
	}

	// 2. Delete host page -> trashes database and row; restore host page -> restores both.
	if err := docRepo.Delete(ctx, alice.User.ID, wsID, hostDoc.ID); err != nil {
		t.Fatalf("delete host: %v", err)
	}
	if _, err := dbRepo.Get(ctx, alice.User.ID, wsID, detail.Database.ID); !errors.Is(err, databases.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for trashed host database, got %v", err)
	}
	if _, err := docRepo.Restore(ctx, alice.User.ID, wsID, hostDoc.ID); err != nil {
		t.Fatalf("restore host: %v", err)
	}
	restoredDetail, err := dbRepo.Get(ctx, alice.User.ID, wsID, detail.Database.ID)
	if err != nil || len(restoredDetail.Rows) != 1 {
		t.Fatalf("expected restored database with 1 row, got %+v err=%v", restoredDetail, err)
	}

	// 3. Delete database directly -> moves row to trash; restoring row detaches it into a normal page under root.
	if err := dbRepo.Delete(ctx, alice.User.ID, wsID, detail.Database.ID); err != nil {
		t.Fatalf("delete database: %v", err)
	}
	detached, err := docRepo.Restore(ctx, alice.User.ID, wsID, row.ID)
	if err != nil {
		t.Fatalf("restore orphaned row: %v", err)
	}
	if detached.DatabaseID != nil {
		t.Fatalf("expected orphaned row to detach from deleted database, got %+v", detached.DatabaseID)
	}
	if detached.ParentID == nil || *detached.ParentID != alice.DefaultDocumentID {
		t.Fatalf("expected orphaned row reparented to workspace root, got %+v", detached.ParentID)
	}
}
