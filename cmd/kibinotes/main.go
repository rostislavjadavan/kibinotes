package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"kibinotes/internal/apikeys"
	"kibinotes/internal/auth"
	"kibinotes/internal/config"
	"kibinotes/internal/databases"
	"kibinotes/internal/db"
	"kibinotes/internal/documents"
	"kibinotes/internal/server"
	"kibinotes/internal/uploads"
	"kibinotes/internal/version"
	"kibinotes/internal/workspaces"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	conn, err := db.Open(cfg.DatabasePath)
	if err != nil {
		slog.Error("open database", "path", cfg.DatabasePath, "error", err)
		os.Exit(1)
	}
	defer conn.Close()

	if err := db.Migrate(context.Background(), conn); err != nil {
		slog.Error("migrate database", "error", err)
		os.Exit(1)
	}

	docRepo := documents.NewRepository(conn)
	uploadsRepo := uploads.NewRepository(conn, uploads.NewLocalFSStore(cfg.UploadsDir))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Periodically purge trashed documents (>30d), expired revisions (>30d, keeping >=30 per doc),
	// and unreferenced orphan uploads (>24h).
	go func() {
		runPurge := func() {
			n, err := docRepo.PurgeExpired(ctx)
			if err != nil {
				slog.Error("purge expired trash", "error", err)
			} else if n > 0 {
				slog.Info("purged expired trash documents", "count", n)
			}
			revPurged, err := docRepo.PurgeExpiredRevisions(ctx)
			if err != nil {
				slog.Error("purge expired revisions", "error", err)
			} else if revPurged > 0 {
				slog.Info("purged expired document revisions", "count", revPurged)
			}
			uploadsPurged, err := uploadsRepo.PurgeOrphans(ctx, 24*time.Hour)
			if err != nil {
				slog.Error("purge orphan uploads", "error", err)
			} else if uploadsPurged > 0 {
				slog.Info("purged orphan uploads", "count", uploadsPurged)
			}
		}
		runPurge()
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runPurge()
			}
		}
	}()

	slog.Info("kibinotes starting", "version", version.Display(), "commit", version.ShortCommit())
	app := server.New(
		auth.NewService(conn),
		workspaces.NewRepository(conn),
		docRepo,
		databases.NewRepository(conn),
		apikeys.NewRepository(conn),
		uploadsRepo,
		server.Options{
			CookieSecure:   cfg.CookieSecure,
			DisableSignup:  !cfg.AllowSignup,
			MaxUploadBytes: cfg.MaxUploadBytes,
		},
	)
	if err := app.Start(cfg.Address); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
