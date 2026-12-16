package documents_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"kibinotes/internal/auth"
	"kibinotes/internal/db"
	"kibinotes/internal/documents"
	"kibinotes/internal/events"
)

func strPtr(s string) *string { return &s }

func TestDocumentsTreeMoveCyclesDeleteAndSearch(t *testing.T) {
	ctx := context.Background()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	authSvc := auth.NewService(conn)
	docs := documents.NewRepository(conn)

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup alice: %v", err)
	}
	bob, err := authSvc.Signup(ctx, "bob", "password123")
	if err != nil {
		t.Fatalf("signup bob: %v", err)
	}

	wsID := alice.DefaultWorkspaceID
	rootID := alice.DefaultDocumentID

	// Reject creating non-root document with empty parent.
	if _, err := docs.Create(ctx, alice.User.ID, wsID, "", "Bad"); !errors.Is(err, documents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty parent, got %v", err)
	}

	// Bob cannot read or mutate Alice's workspace documents.
	if _, err := docs.ListTree(ctx, bob.User.ID, wsID); !errors.Is(err, documents.ErrWorkspaceNotFound) {
		t.Fatalf("expected ErrWorkspaceNotFound for Bob, got %v", err)
	}

	// Create tree: root -> [A, B], A -> [A1].
	docA, err := docs.Create(ctx, alice.User.ID, wsID, rootID, "Architecture")
	if err != nil {
		t.Fatalf("create A: %v", err)
	}
	docB, err := docs.Create(ctx, alice.User.ID, wsID, rootID, "Roadmap")
	if err != nil {
		t.Fatalf("create B: %v", err)
	}
	docA1, err := docs.Create(ctx, alice.User.ID, wsID, docA.ID, "SQLite Notes")
	if err != nil {
		t.Fatalf("create A1: %v", err)
	}

	// Root cannot be moved or deleted.
	if err := docs.Move(ctx, alice.User.ID, wsID, rootID, docA.ID, 0); !errors.Is(err, documents.ErrRootImmutable) {
		t.Fatalf("expected ErrRootImmutable on root move, got %v", err)
	}
	if err := docs.Delete(ctx, alice.User.ID, wsID, rootID); !errors.Is(err, documents.ErrRootImmutable) {
		t.Fatalf("expected ErrRootImmutable on root delete, got %v", err)
	}

	// Cycle detection: cannot move A into itself or into descendant A1.
	if err := docs.Move(ctx, alice.User.ID, wsID, docA.ID, docA.ID, 0); !errors.Is(err, documents.ErrCycle) {
		t.Fatalf("expected ErrCycle moving into self, got %v", err)
	}
	if err := docs.Move(ctx, alice.User.ID, wsID, docA.ID, docA1.ID, 0); !errors.Is(err, documents.ErrCycle) {
		t.Fatalf("expected ErrCycle moving into descendant, got %v", err)
	}

	// Reorder B before A under root.
	if err := docs.Move(ctx, alice.User.ID, wsID, docB.ID, rootID, 0); err != nil {
		t.Fatalf("reorder B before A: %v", err)
	}
	tree, err := docs.ListTree(ctx, alice.User.ID, wsID)
	if err != nil {
		t.Fatalf("list tree: %v", err)
	}
	// Check root children order: B at 0, A at 1.
	posByID := map[string]int{}
	for _, item := range tree {
		posByID[item.ID] = item.Position
	}
	if posByID[docB.ID] != 0 || posByID[docA.ID] != 1 {
		t.Fatalf("expected B=0, A=1, got B=%d A=%d", posByID[docB.ID], posByID[docA.ID])
	}

	// Update content, icon & test FTS5 search.
	updated, err := docs.Update(ctx, alice.User.ID, wsID, docA1.ID, documents.UpdateInput{
		Title:       strPtr("SQLite FTS5 Deep Dive"),
		Icon:        strPtr("lucide:database:blue"),
		ContentJSON: strPtr(`[{"type":"paragraph","content":[{"type":"text","text":"Pure Go embedded database."}]}]`),
		ContentText: strPtr("Pure Go embedded database with full text search."),
	})
	if err != nil {
		t.Fatalf("update A1: %v", err)
	}
	if updated.Title != "SQLite FTS5 Deep Dive" {
		t.Fatalf("unexpected title: %q", updated.Title)
	}
	if updated.Icon != "lucide:database:blue" {
		t.Fatalf("expected icon lucide:database:blue, got %q", updated.Icon)
	}

	// Reject invalid icon names.
	if _, err := docs.Update(ctx, alice.User.ID, wsID, docA1.ID, documents.UpdateInput{
		Icon: strPtr("<script>"),
	}); !errors.Is(err, documents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid icon, got %v", err)
	}

	// Reject invalid JSON.
	if _, err := docs.Update(ctx, alice.User.ID, wsID, docA1.ID, documents.UpdateInput{
		ContentJSON: strPtr("{not json"),
	}); !errors.Is(err, documents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid JSON, got %v", err)
	}

	results, err := docs.Search(ctx, alice.User.ID, wsID, "embedded database")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 1 || results[0].ID != docA1.ID {
		t.Fatalf("expected 1 search result for A1, got %+v", results)
	}

	// Special FTS characters must not cause syntax error.
	if _, err := docs.Search(ctx, alice.User.ID, wsID, `foo:bar - "baz" (test)*`); err != nil {
		t.Fatalf("search with special chars failed: %v", err)
	}

	// Delete A moves A and A1 to Trash and removes them from active tree and FTS search.
	if err := docs.Delete(ctx, alice.User.ID, wsID, docA.ID); err != nil {
		t.Fatalf("delete A: %v", err)
	}
	if _, err := docs.Get(ctx, alice.User.ID, wsID, docA1.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Fatalf("expected A1 hidden while in trash, got %v", err)
	}
	results, err = docs.Search(ctx, alice.User.ID, wsID, "embedded database")
	if err != nil {
		t.Fatalf("search after delete: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("expected 0 search results while in trash, got %+v", results)
	}

	trash, err := docs.ListTrash(ctx, alice.User.ID, wsID)
	if err != nil {
		t.Fatalf("list trash: %v", err)
	}
	if len(trash) != 2 {
		t.Fatalf("expected 2 items in trash (A and A1), got %d", len(trash))
	}

	// Restoring child A1 while parent A is still trashed reparents A1 under root and restores FTS.
	restoredA1, err := docs.Restore(ctx, alice.User.ID, wsID, docA1.ID)
	if err != nil {
		t.Fatalf("restore A1: %v", err)
	}
	if restoredA1.ParentID == nil || *restoredA1.ParentID != rootID {
		t.Fatalf("expected restored A1 parent to be root %s, got %v", rootID, restoredA1.ParentID)
	}
	results, err = docs.Search(ctx, alice.User.ID, wsID, "embedded database")
	if err != nil || len(results) != 1 || results[0].ID != docA1.ID {
		t.Fatalf("expected A1 searchable after restore, got %+v (err=%v)", results, err)
	}

	// EmptyTrash removes remaining trashed doc A without touching active docs.
	if err := docs.EmptyTrash(ctx, alice.User.ID, wsID); err != nil {
		t.Fatalf("empty trash: %v", err)
	}
	trash, err = docs.ListTrash(ctx, alice.User.ID, wsID)
	if err != nil || len(trash) != 0 {
		t.Fatalf("expected empty trash, got %d (err=%v)", len(trash), err)
	}
	if _, err := docs.Get(ctx, alice.User.ID, wsID, docA1.ID); err != nil {
		t.Fatalf("expected active A1 untouched after empty trash: %v", err)
	}

	// Verify 30-day automatic purge removes old trashed docs and keeps newer ones.
	docOld, err := docs.Create(ctx, alice.User.ID, wsID, rootID, "Old Trash")
	if err != nil {
		t.Fatalf("create docOld: %v", err)
	}
	docFresh, err := docs.Create(ctx, alice.User.ID, wsID, rootID, "Fresh Trash")
	if err != nil {
		t.Fatalf("create docFresh: %v", err)
	}
	if err := docs.Delete(ctx, alice.User.ID, wsID, docOld.ID); err != nil {
		t.Fatalf("trash docOld: %v", err)
	}
	if err := docs.Delete(ctx, alice.User.ID, wsID, docFresh.ID); err != nil {
		t.Fatalf("trash docFresh: %v", err)
	}
	// Backdate docOld to 31 days ago and docFresh to 10 days ago.
	oldTime := time.Now().UTC().Add(-31 * 24 * time.Hour).Format(time.RFC3339)
	freshTime := time.Now().UTC().Add(-10 * 24 * time.Hour).Format(time.RFC3339)
	if _, err := conn.ExecContext(ctx, `UPDATE documents SET deleted_at = ? WHERE id = ?`, oldTime, docOld.ID); err != nil {
		t.Fatalf("backdate old: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE documents SET deleted_at = ? WHERE id = ?`, freshTime, docFresh.ID); err != nil {
		t.Fatalf("backdate fresh: %v", err)
	}
	purged, err := docs.PurgeExpired(ctx)
	if err != nil {
		t.Fatalf("purge expired: %v", err)
	}
	if purged != 1 {
		t.Fatalf("expected 1 purged doc, got %d", purged)
	}
	trash, err = docs.ListTrash(ctx, alice.User.ID, wsID)
	if err != nil || len(trash) != 1 || trash[0].ID != docFresh.ID {
		t.Fatalf("expected only docFresh left in trash, got %+v (err=%v)", trash, err)
	}
}

func TestDocumentOptimisticConcurrency(t *testing.T) {
	ctx := context.Background()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	authSvc := auth.NewService(conn)
	docs := documents.NewRepository(conn)

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	wsID := alice.DefaultWorkspaceID
	rootID := alice.DefaultDocumentID

	doc, err := docs.Create(ctx, alice.User.ID, wsID, rootID, "Notes")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if doc.Version != 1 {
		t.Fatalf("expected initial version 1, got %d", doc.Version)
	}

	// Matching expectedVersion succeeds and increments version.
	v1 := 1
	homeTitle := "Home Edit"
	homeJSON := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"from home"}]}]`
	updated, err := docs.Update(ctx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		Title:           &homeTitle,
		ContentJSON:     &homeJSON,
		ExpectedVersion: &v1,
	})
	if err != nil {
		t.Fatalf("expected update with version 1 to succeed: %v", err)
	}
	if updated.Version != 2 {
		t.Fatalf("expected version 2 after update, got %d", updated.Version)
	}

	// Stale expectedVersion (still 1 from another computer) fails with ConflictError carrying latest doc.
	officeTitle := "Office Stale Edit"
	officeJSON := `[{"id":"b2","type":"paragraph","content":[{"type":"text","text":"from office"}]}]`
	_, err = docs.Update(ctx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		Title:           &officeTitle,
		ContentJSON:     &officeJSON,
		ExpectedVersion: &v1,
	})
	if !errors.Is(err, documents.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale version, got %v", err)
	}
	var conflictErr *documents.ConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("expected *documents.ConflictError, got %T", err)
	}
	if conflictErr.Current.Version != 2 || conflictErr.Current.Title != "Home Edit" {
		t.Fatalf("expected conflict current doc v2 'Home Edit', got %+v", conflictErr.Current)
	}

	// Confirm the DB row was NOT overwritten.
	reloaded, err := docs.Get(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Version != 2 || reloaded.Title != "Home Edit" {
		t.Fatalf("expected DB row untouched after conflict, got %+v", reloaded)
	}

	// Invalid expectedVersion (< 1) fails with ErrInvalidInput.
	badVersion := 0
	if _, err := docs.Update(ctx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		Title:           &officeTitle,
		ExpectedVersion: &badVersion,
	}); !errors.Is(err, documents.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for expectedVersion=0, got %v", err)
	}

	// Update without expectedVersion still succeeds and increments version (REST/MCP compatibility).
	agentTitle := "Agent Edit"
	updated3, err := docs.Update(ctx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		Title: &agentTitle,
	})
	if err != nil {
		t.Fatalf("update without expectedVersion: %v", err)
	}
	if updated3.Version != 3 {
		t.Fatalf("expected version 3, got %d", updated3.Version)
	}
}

func TestDocumentVersionHistoryAndPruning(t *testing.T) {
	ctx := context.Background()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	authSvc := auth.NewService(conn)
	docs := documents.NewRepository(conn)

	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	docs.SetClock(func() time.Time { return now })

	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	wsID := alice.DefaultWorkspaceID
	rootID := alice.DefaultDocumentID

	// Create blank untitled doc; first edit should NOT snapshot blank starter doc.
	doc, err := docs.Create(ctx, alice.User.ID, wsID, rootID, "Untitled")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	homeCtx := events.WithClientID(ctx, "tab-home")
	t1 := "Spec"
	c1 := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"v1 body"}]}]`
	if _, err := docs.Update(homeCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		Title:       &t1,
		ContentJSON: &c1,
	}); err != nil {
		t.Fatalf("first edit: %v", err)
	}
	revs, err := docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 0 {
		t.Fatalf("expected 0 revisions after initial edit of blank untitled doc, got %d (err=%v)", len(revs), err)
	}

	// Second edit from home records first auto snapshot (capturing v2 "Spec" / "v1 body").
	now = now.Add(1 * time.Minute)
	c2 := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"v2 body"}]}]`
	if _, err := docs.Update(homeCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		ContentJSON: &c2,
	}); err != nil {
		t.Fatalf("second edit: %v", err)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 1 || revs[0].Reason != documents.RevisionReasonAuto {
		t.Fatalf("expected 1 auto revision, got %+v (err=%v)", revs, err)
	}

	// Another rapid edit from same device 2m later is throttled (still 1 revision).
	now = now.Add(2 * time.Minute)
	c3 := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"v3 body"}]}]`
	if _, err := docs.Update(homeCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		ContentJSON: &c3,
	}); err != nil {
		t.Fatalf("third edit: %v", err)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 1 {
		t.Fatalf("expected throttled edit to keep 1 revision, got %d", len(revs))
	}

	// Toggling fullWidth (metadata only) does NOT create a revision even after 15m.
	now = now.Add(15 * time.Minute)
	fw := true
	if _, err := docs.Update(homeCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		FullWidth: &fw,
	}); err != nil {
		t.Fatalf("fullWidth toggle: %v", err)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 1 {
		t.Fatalf("expected fullWidth toggle not to add revision, got %d", len(revs))
	}

	// Content edit after >=10m creates a new auto revision.
	c4 := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"v4 body"}]}]`
	if _, err := docs.Update(homeCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		ContentJSON: &c4,
	}); err != nil {
		t.Fatalf("fourth edit: %v", err)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 2 || revs[0].Reason != documents.RevisionReasonAuto {
		t.Fatalf("expected 2 revisions after 15m gap, got %+v", revs)
	}

	// Switching to office device 1m later immediately captures a device_switch snapshot.
	now = now.Add(1 * time.Minute)
	officeCtx := events.WithClientID(ctx, "tab-office")
	c5 := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"office edit"}]}]`
	if _, err := docs.Update(officeCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		ContentJSON: &c5,
	}); err != nil {
		t.Fatalf("office edit: %v", err)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 3 || revs[0].Reason != documents.RevisionReasonDeviceSwitch {
		t.Fatalf("expected device_switch revision, got %+v", revs)
	}

	// API/MCP edit 30s later captures an api_mcp snapshot with actor attribution.
	now = now.Add(30 * time.Second)
	mcpCtx := events.WithActor(ctx, "Claude MCP", "key:k1")
	c6 := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"mcp edit"}]}]`
	if _, err := docs.Update(mcpCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		ContentJSON: &c6,
	}); err != nil {
		t.Fatalf("mcp edit: %v", err)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 4 || revs[0].Reason != documents.RevisionReasonAPIMCP || revs[0].Actor != "Claude MCP" {
		t.Fatalf("expected api_mcp revision with actor, got %+v", revs)
	}

	// Explicit before_overwrite snapshot always records even 5s later.
	now = now.Add(5 * time.Second)
	c7 := `[{"id":"b1","type":"paragraph","content":[{"type":"text","text":"forced overwrite"}]}]`
	if _, err := docs.Update(officeCtx, alice.User.ID, wsID, doc.ID, documents.UpdateInput{
		ContentJSON:    &c7,
		SnapshotReason: documents.RevisionReasonBeforeOverwrite,
	}); err != nil {
		t.Fatalf("overwrite edit: %v", err)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 5 || revs[0].Reason != documents.RevisionReasonBeforeOverwrite {
		t.Fatalf("expected before_overwrite revision, got %+v", revs)
	}

	// Restore the very first snapshot (oldest in list -> "v1 body").
	now = now.Add(1 * time.Minute)
	oldestID := revs[len(revs)-1].ID
	restored, err := docs.RestoreRevision(officeCtx, alice.User.ID, wsID, doc.ID, oldestID)
	if err != nil {
		t.Fatalf("restore revision: %v", err)
	}
	if restored.ContentText != "v1 body" {
		t.Fatalf("expected restored contentText 'v1 body', got %q", restored.ContentText)
	}
	// Restore must have recorded a before_restore snapshot of "forced overwrite".
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 6 || revs[0].Reason != documents.RevisionReasonBeforeRestore {
		t.Fatalf("expected before_restore snapshot (total 6), got %+v", revs)
	}
	latestRev, err := docs.GetRevision(ctx, alice.User.ID, wsID, doc.ID, revs[0].ID)
	if err != nil || latestRev.ContentText != "forced overwrite" {
		t.Fatalf("expected before_restore snapshot to hold 'forced overwrite', got %+v (err=%v)", latestRev, err)
	}

	// Manual snapshot works cleanly.
	now = now.Add(1 * time.Minute)
	manual, err := docs.CreateRevision(officeCtx, alice.User.ID, wsID, doc.ID)
	if err != nil || manual.Reason != documents.RevisionReasonManual {
		t.Fatalf("expected manual revision, got %+v (err=%v)", manual, err)
	}

	// Pruning: advance 40 days and prune with minKeep=3 -> deletes 4 oldest, keeps 3 newest.
	purged, err := docs.PurgeExpiredRevisionsBefore(ctx, now.Add(40*24*time.Hour), 3)
	if err != nil {
		t.Fatalf("purge revisions: %v", err)
	}
	if purged != 4 {
		t.Fatalf("expected 4 purged revisions (7 - 3 kept), got %d", purged)
	}
	revs, err = docs.ListRevisions(ctx, alice.User.ID, wsID, doc.ID)
	if err != nil || len(revs) != 3 {
		t.Fatalf("expected 3 remaining revisions after prune, got %d", len(revs))
	}
}
