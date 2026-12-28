package uploads_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"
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

func TestIconUploadsListAndOrphanPreservation(t *testing.T) {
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
	alice, err := authSvc.Signup(ctx, "alice_icon", "password123")
	if err != nil {
		t.Fatalf("signup alice: %v", err)
	}
	bob, err := authSvc.Signup(ctx, "bob_icon", "password123")
	if err != nil {
		t.Fatalf("signup bob: %v", err)
	}

	uploadsDir := t.TempDir()
	store := uploads.NewLocalFSStore(uploadsDir)
	repo := uploads.NewRepository(conn, store)
	docRepo := documents.NewRepository(conn)

	// Icon upload rejects non-image / unsafe files without writing to disk.
	for _, bad := range []struct {
		name  string
		bytes []byte
	}{
		{"doc.pdf", samplePDF},
		{"evil.svg", sampleSVG},
		{"page.html", sampleHTML},
	} {
		if _, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, bad.name, bytes.NewReader(bad.bytes), 1024*1024); err != uploads.ErrInvalidImage {
			t.Fatalf("expected ErrInvalidImage for %s, got %v", bad.name, err)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(uploadsDir, alice.DefaultWorkspaceID)); len(entries) != 0 {
		t.Fatalf("expected 0 files on disk after rejected icon uploads, found %d", len(entries))
	}

	// Upload one media image and four icon images:
	// 1. wsIcon: referenced by workspaces.icon
	// 2. docIcon: referenced by documents.icon
	// 3. revIcon: referenced ONLY by document_revisions.icon
	// 4. orphanIcon: unreferenced -> should be purged after grace period
	if _, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindMedia, "photo.png", bytes.NewReader(samplePNG), 1024*1024); err != nil {
		t.Fatalf("create media upload: %v", err)
	}
	wsIcon, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, "ws.png", bytes.NewReader(samplePNG), 1024*1024)
	if err != nil {
		t.Fatalf("create wsIcon: %v", err)
	}
	docIcon, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, "doc.jpg", bytes.NewReader(sampleJPEG), 1024*1024)
	if err != nil {
		t.Fatalf("create docIcon: %v", err)
	}
	revIcon, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, "rev.avif", bytes.NewReader(sampleAVIF), 1024*1024)
	if err != nil {
		t.Fatalf("create revIcon: %v", err)
	}
	orphanIcon, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, "orphan.png", bytes.NewReader(samplePNG), 1024*1024)
	if err != nil {
		t.Fatalf("create orphanIcon: %v", err)
	}

	// ListByKind("icon") returns only the 4 icon uploads, excluding the media upload.
	listed, err := repo.ListByKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, 50)
	if err != nil {
		t.Fatalf("ListByKind: %v", err)
	}
	if len(listed) != 4 {
		t.Fatalf("expected 4 icon uploads, got %d", len(listed))
	}
	for _, item := range listed {
		if item.Kind != uploads.KindIcon {
			t.Fatalf("expected kind=icon, got %q", item.Kind)
		}
	}

	// Bob cannot list Alice's workspace icons.
	if _, err := repo.ListByKind(ctx, bob.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, 50); err != uploads.ErrNotFound {
		t.Fatalf("expected ErrNotFound for Bob listing Alice icons, got %v", err)
	}

	// Attach wsIcon to workspace, revIcon to a saved revision, and docIcon to active document.
	if _, err := conn.ExecContext(ctx, `UPDATE workspaces SET icon = ? WHERE id = ?`, "upload:"+wsIcon.ID, alice.DefaultWorkspaceID); err != nil {
		t.Fatalf("set workspace icon: %v", err)
	}
	revIconToken := "upload:" + revIcon.ID
	if _, err := docRepo.Update(ctx, alice.User.ID, alice.DefaultWorkspaceID, alice.DefaultDocumentID, documents.UpdateInput{
		Icon: &revIconToken,
	}); err != nil {
		t.Fatalf("set doc icon to revIcon: %v", err)
	}
	if _, err := docRepo.CreateRevision(ctx, alice.User.ID, alice.DefaultWorkspaceID, alice.DefaultDocumentID); err != nil {
		t.Fatalf("snapshot revision with revIcon: %v", err)
	}
	docIconToken := "upload:" + docIcon.ID
	if _, err := docRepo.Update(ctx, alice.User.ID, alice.DefaultWorkspaceID, alice.DefaultDocumentID, documents.UpdateInput{
		Icon: &docIconToken,
	}); err != nil {
		t.Fatalf("set doc icon to docIcon: %v", err)
	}

	// Backdate all 4 icon uploads by 48h and purge orphans.
	oldTime := time.Now().UTC().Add(-48 * time.Hour).Format("2006-01-02 15:04:05")
	for _, id := range []string{wsIcon.ID, docIcon.ID, revIcon.ID, orphanIcon.ID} {
		if _, err := conn.ExecContext(ctx, `UPDATE uploads SET created_at = ? WHERE id = ?`, oldTime, id); err != nil {
			t.Fatalf("backdate %s: %v", id, err)
		}
	}

	purged, err := repo.PurgeOrphans(ctx, 24*time.Hour)
	if err != nil {
		t.Fatalf("PurgeOrphans: %v", err)
	}
	if purged != 1 {
		t.Fatalf("expected exactly 1 orphan icon purged, got %d", purged)
	}

	// orphanIcon is deleted; wsIcon, docIcon, and revIcon must survive.
	if _, err := repo.GetByIDForOwner(ctx, alice.User.ID, orphanIcon.ID); err != uploads.ErrNotFound {
		t.Fatalf("expected orphanIcon purged, got %v", err)
	}
	for _, kept := range []uploads.Upload{wsIcon, docIcon, revIcon} {
		if _, err := repo.GetByIDForOwner(ctx, alice.User.ID, kept.ID); err != nil {
			t.Fatalf("expected %s to survive orphan purge, got %v", kept.Filename, err)
		}
	}
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatalf("encode %dx%d png: %v", w, h, err)
	}
	return buf.Bytes()
}

func TestIconDimensionCapAndHeaderDetection(t *testing.T) {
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
	alice, err := authSvc.Signup(ctx, "alice_dim", "password123")
	if err != nil {
		t.Fatalf("signup alice: %v", err)
	}

	uploadsDir := t.TempDir()
	store := uploads.NewLocalFSStore(uploadsDir)
	repo := uploads.NewRepository(conn, store)

	// 512x512 PNG succeeds as an icon.
	okPNG := makeTestPNG(t, 512, 512)
	if _, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, "ok.png", bytes.NewReader(okPNG), 5*1024*1024); err != nil {
		t.Fatalf("expected 512x512 icon to succeed, got %v", err)
	}

	// 513x512 PNG is rejected for kind=icon and leaves no extra file on disk.
	oversizePNG := makeTestPNG(t, 513, 512)
	if _, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindIcon, "big.png", bytes.NewReader(oversizePNG), 5*1024*1024); err != uploads.ErrIconDimensionsTooLarge {
		t.Fatalf("expected ErrIconDimensionsTooLarge for 513x512 icon, got %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(uploadsDir, alice.DefaultWorkspaceID))
	if len(entries) != 1 {
		t.Fatalf("expected only 1 file on disk after rejected oversize icon, found %d", len(entries))
	}

	// Regular media upload still allows >512x512 images.
	if _, err := repo.CreateWithKind(ctx, alice.User.ID, alice.DefaultWorkspaceID, uploads.KindMedia, "big-media.png", bytes.NewReader(oversizePNG), 5*1024*1024); err != nil {
		t.Fatalf("expected 513x512 media upload to succeed, got %v", err)
	}

	// Verify WebP VP8X dimension detection.
	webpVP8X := make([]byte, 30)
	copy(webpVP8X[0:4], "RIFF")
	copy(webpVP8X[8:12], "WEBP")
	copy(webpVP8X[12:16], "VP8X")
	// 600x400 -> stored as (w-1, h-1) in 24-bit LE.
	webpVP8X[24], webpVP8X[25], webpVP8X[26] = byte(599&0xff), byte((599>>8)&0xff), byte((599>>16)&0xff)
	webpVP8X[27], webpVP8X[28], webpVP8X[29] = byte(399&0xff), byte((399>>8)&0xff), byte((399>>16)&0xff)
	if w, h, ok := uploads.DetectImageDimensions(bytes.NewReader(webpVP8X), "image/webp"); !ok || w != 600 || h != 400 {
		t.Fatalf("expected WebP VP8X 600x400, got %dx%d ok=%v", w, h, ok)
	}

	// Verify AVIF ispe box dimension detection.
	avifBuf := append([]byte{}, sampleAVIF...)
	ispe := make([]byte, 20)
	binary.BigEndian.PutUint32(ispe[0:4], 20)
	copy(ispe[4:8], "ispe")
	binary.BigEndian.PutUint32(ispe[12:16], 720)
	binary.BigEndian.PutUint32(ispe[16:20], 480)
	avifBuf = append(avifBuf, ispe...)
	if w, h, ok := uploads.DetectImageDimensions(bytes.NewReader(avifBuf), "image/avif"); !ok || w != 720 || h != 480 {
		t.Fatalf("expected AVIF ispe 720x480, got %dx%d ok=%v", w, h, ok)
	}
}
