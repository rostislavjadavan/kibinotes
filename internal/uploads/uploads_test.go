package uploads_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kibinotes/internal/auth"
	"kibinotes/internal/db"
	"kibinotes/internal/documents"
	"kibinotes/internal/uploads"
)

var (
	samplePNG  = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	sampleJPEG = []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	samplePDF  = []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	sampleMP4  = []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00}
	sampleAVIF = []byte{0x00, 0x00, 0x00, 0x1c, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f', 0x00, 0x00, 0x00, 0x00}
	sampleWebM = []byte{0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x82, 0x84, 'w', 'e', 'b', 'm', 0x00}
	sampleFLAC = []byte{'f', 'L', 'a', 'C', 0x00, 0x00, 0x00, 0x22}
	sampleHTML = []byte("<!doctype html><html><body><script>alert(1)</script></body></html>")
	sampleSVG  = []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
)

func TestDetectMIMEAndInlineSafety(t *testing.T) {
	cases := []struct {
		name       string
		bytes      []byte
		filename   string
		wantMIME   string
		wantInline bool
	}{
		{"png", samplePNG, "photo.png", "image/png", true},
		{"jpeg", sampleJPEG, "photo.jpg", "image/jpeg", true},
		{"pdf", samplePDF, "spec.pdf", "application/pdf", true},
		{"mp4", sampleMP4, "demo.mp4", "video/mp4", true},
		{"m4a", sampleMP4, "voice.m4a", "audio/mp4", true},
		{"avif", sampleAVIF, "banner.avif", "image/avif", true},
		{"webm", sampleWebM, "clip.webm", "video/webm", true},
		{"flac", sampleFLAC, "song.flac", "audio/flac", true},
		{"spoofed_html_as_png", sampleHTML, "evil.png", "text/html", false},
		{"svg_never_inline", sampleSVG, "icon.svg", "text/plain", false},
		{"svg_named_png_never_inline", sampleSVG, "icon.png", "text/plain", false},
		{"arbitrary_config", []byte("server:\n  port: 8080\n"), "config.yaml", "text/plain", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := uploads.DetectMIME(tc.bytes, tc.filename)
			if got != tc.wantMIME {
				t.Fatalf("DetectMIME(%s) = %q, want %q", tc.name, got, tc.wantMIME)
			}
			if uploads.IsInlineSafe(got) != tc.wantInline {
				t.Fatalf("IsInlineSafe(%q) = %v, want %v", got, uploads.IsInlineSafe(got), tc.wantInline)
			}
		})
	}
}

func TestLocalFSStoreLayoutAndTraversalGuard(t *testing.T) {
	baseDir := t.TempDir()
	store := uploads.NewLocalFSStore(baseDir)
	ctx := context.Background()

	// Valid key writes to <baseDir>/<workspaceId>/<file>.
	key := "ws-123/file-abc.png"
	n, err := store.Put(ctx, key, bytes.NewReader(samplePNG))
	if err != nil {
		t.Fatalf("Put valid key: %v", err)
	}
	if n != int64(len(samplePNG)) {
		t.Fatalf("expected %d bytes written, got %d", len(samplePNG), n)
	}
	diskPath := filepath.Join(baseDir, "ws-123", "file-abc.png")
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected file on disk at %s: %v", diskPath, err)
	}

	// Reject path traversal and malformed keys.
	for _, badKey := range []string{
		"",
		"../escape.png",
		"ws-123/../escape.png",
		"/etc/passwd",
		"ws-123/sub/file.png",
		"single-segment.png",
	} {
		if _, err := store.Put(ctx, badKey, bytes.NewReader(samplePNG)); err == nil {
			t.Fatalf("expected error for bad key %q", badKey)
		}
	}

	// DeleteWorkspace removes the workspace folder cleanly.
	if err := store.DeleteWorkspace(ctx, "ws-123"); err != nil {
		t.Fatalf("DeleteWorkspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "ws-123")); !os.IsNotExist(err) {
		t.Fatalf("expected workspace directory removed, stat err=%v", err)
	}
}

func TestRepositoryCreateIsolationLimitsAndOrphanPurge(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ctx := context.Background()
	authSvc := auth.NewService(conn)
	alice, err := authSvc.Signup(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("signup alice: %v", err)
	}
	bob, err := authSvc.Signup(ctx, "bob", "password123")
	if err != nil {
		t.Fatalf("signup bob: %v", err)
	}

	uploadsDir := t.TempDir()
	store := uploads.NewLocalFSStore(uploadsDir)
	repo := uploads.NewRepository(conn, store)
	docRepo := documents.NewRepository(conn)

	// Reject empty file.
	if _, err := repo.Create(ctx, alice.User.ID, alice.DefaultWorkspaceID, "empty.txt", bytes.NewReader(nil), 1024); err != uploads.ErrEmptyFile {
		t.Fatalf("expected ErrEmptyFile, got %v", err)
	}

	// Reject oversize file and leave no file on disk.
	oversize := bytes.Repeat([]byte("a"), 2000)
	if _, err := repo.Create(ctx, alice.User.ID, alice.DefaultWorkspaceID, "big.bin", bytes.NewReader(oversize), 1024); err != uploads.ErrFileTooLarge {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(uploadsDir, alice.DefaultWorkspaceID))
	if len(entries) != 0 {
		t.Fatalf("expected no files left on disk after oversize error, found %d", len(entries))
	}

	// Upload 4 files to test orphan purge nuances:
	// 1. activeUpload: referenced in active doc
	// 2. revOnlyUpload: referenced ONLY in a document revision
	// 3. freshOrphan: unreferenced, but within grace period
	// 4. staleOrphan: unreferenced and older than grace period -> should be purged
	activeUpload, err := repo.Create(ctx, alice.User.ID, alice.DefaultWorkspaceID, "active.png", bytes.NewReader(samplePNG), 1024*1024)
	if err != nil {
		t.Fatalf("create activeUpload: %v", err)
	}
	revOnlyUpload, err := repo.Create(ctx, alice.User.ID, alice.DefaultWorkspaceID, "rev.pdf", bytes.NewReader(samplePDF), 1024*1024)
	if err != nil {
		t.Fatalf("create revOnlyUpload: %v", err)
	}
	freshOrphan, err := repo.Create(ctx, alice.User.ID, alice.DefaultWorkspaceID, "fresh.txt", strings.NewReader("hello"), 1024*1024)
	if err != nil {
		t.Fatalf("create freshOrphan: %v", err)
	}
	staleOrphan, err := repo.Create(ctx, alice.User.ID, alice.DefaultWorkspaceID, "stale.txt", strings.NewReader("bye"), 1024*1024)
	if err != nil {
		t.Fatalf("create staleOrphan: %v", err)
	}

	// Verify workspace folder layout: <uploadsDir>/<workspaceId>/<id><ext>.
	wsEntries, err := os.ReadDir(filepath.Join(uploadsDir, alice.DefaultWorkspaceID))
	if err != nil || len(wsEntries) != 4 {
		t.Fatalf("expected 4 files inside workspace folder, err=%v count=%d", err, len(wsEntries))
	}

	// Cross-user isolation: Bob cannot read Alice's upload.
	if _, err := repo.GetByIDForOwner(ctx, bob.User.ID, activeUpload.ID); err != uploads.ErrNotFound {
		t.Fatalf("expected ErrNotFound for Bob reading Alice's upload, got %v", err)
	}

	// Reference revOnlyUpload in root doc, take a manual snapshot, then replace root doc with activeUpload.
	revJSON := `[{"type":"file","props":{"url":"` + revOnlyUpload.URL + `","name":"rev.pdf"}}]`
	if _, err := docRepo.Update(ctx, alice.User.ID, alice.DefaultWorkspaceID, alice.DefaultDocumentID, documents.UpdateInput{
		ContentJSON: &revJSON,
	}); err != nil {
		t.Fatalf("update doc with revOnlyUpload: %v", err)
	}
	if _, err := docRepo.CreateRevision(ctx, alice.User.ID, alice.DefaultWorkspaceID, alice.DefaultDocumentID); err != nil {
		t.Fatalf("create manual revision: %v", err)
	}
	activeJSON := `[{"type":"image","props":{"url":"` + activeUpload.URL + `","name":"active.png"}}]`
	if _, err := docRepo.Update(ctx, alice.User.ID, alice.DefaultWorkspaceID, alice.DefaultDocumentID, documents.UpdateInput{
		ContentJSON: &activeJSON,
	}); err != nil {
		t.Fatalf("update doc with activeUpload: %v", err)
	}

	// Backdate activeUpload, revOnlyUpload, and staleOrphan by 48 hours (leaving freshOrphan recent).
	oldTime := time.Now().UTC().Add(-48 * time.Hour).Format("2006-01-02 15:04:05")
	for _, id := range []string{activeUpload.ID, revOnlyUpload.ID, staleOrphan.ID} {
		if _, err := conn.ExecContext(ctx, `UPDATE uploads SET created_at = ? WHERE id = ?`, oldTime, id); err != nil {
			t.Fatalf("backdate upload %s: %v", id, err)
		}
	}

	purged, err := repo.PurgeOrphans(ctx, 24*time.Hour)
	if err != nil {
		t.Fatalf("PurgeOrphans: %v", err)
	}
	if purged != 1 {
		t.Fatalf("expected exactly 1 purged orphan, got %d", purged)
	}

	// staleOrphan is gone from DB and disk.
	if _, err := repo.GetByIDForOwner(ctx, alice.User.ID, staleOrphan.ID); err != uploads.ErrNotFound {
		t.Fatalf("expected staleOrphan deleted from DB, got %v", err)
	}
	if _, _, err := store.Open(ctx, staleOrphan.StorageKey); err != uploads.ErrFileNotFound {
		t.Fatalf("expected staleOrphan deleted from disk, got %v", err)
	}

	// activeUpload, revOnlyUpload, and freshOrphan must all survive.
	for _, kept := range []uploads.Upload{activeUpload, revOnlyUpload, freshOrphan} {
		if _, err := repo.GetByIDForOwner(ctx, alice.User.ID, kept.ID); err != nil {
			t.Fatalf("expected %s to survive purge, got %v", kept.Filename, err)
		}
	}
}
