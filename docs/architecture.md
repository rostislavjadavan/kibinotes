# Architecture & Tech Stack

## 1. Deployment Contract

Bootstrapped from `../mosaic-stack-starter`, kibinotes keeps a self-contained single-binary architecture:

- **One Go binary** (`./kibinotes`) serving `/api/*`, `/mcp`, and the embedded React SPA (`web/dist` via `web/embed.go`).
- **One SQLite database** (`./kibinotes.db`, overridable via `DATABASE_PATH`). No CGO or runtime Node dependency.
- **Single-origin development (`make dev`):** Air reloads Go with `VITE_DEV_URL=http://localhost:5173`, and Go reverse-proxies non-`/api/*`, non-`/mcp` requests to Vite so HMR works behind `http://localhost:8080` without CORS.
- **Production static base & caching:** Vite builds with `base: '/static/app/'` (cleaning stale `web/dist/assets` before each production build while keeping `web/dist/.gitkeep`), served by Go under `/static/app/*` with `Cache-Control: public, max-age=31536000, immutable` on content-hashed `/static/app/assets/*` files and `Cache-Control: no-cache` on unhashed static files. All other non-API routes serve `index.html` with `Cache-Control: no-cache, no-store, must-revalidate` and injected `<meta name="kibinotes-version">` / `<meta name="kibinotes-build">` tags for cache-safe SPA reloads.
- **Release CI (`.github/workflows/release.yml`):** Pushing a semver tag (`v*.*.*`) builds `web/dist` via `npm ci && npm run build`, compiles a static `CGO_ENABLED=0` `linux/amd64` binary (`kibinotes-linux-amd64`, injecting `internal/version.Version` and `Commit` via `-ldflags`) plus its `.sha256` checksum, and attaches both to a GitHub Release.

### Runtime Configuration

| Env Variable | Default | Purpose |
|---|---|---|
| `APP_ADDRESS` | `:8080` | HTTP listen address (e.g. `:8080` or `<tailscale-ip>:8080`) |
| `DATABASE_PATH` | `./kibinotes.db` | SQLite database file path |
| `UPLOADS_DIR` | `./uploads` | Local directory for workspace media/file uploads (`<UPLOADS_DIR>/<workspaceId>/<uuid><ext>`) |
| `MAX_UPLOAD_MB` | `25` | Maximum single file upload size in MiB (`1`–`512`) |
| `COOKIE_SECURE` | `false` | Set `true` when serving behind HTTPS |
| `ALLOW_SIGNUP` | `true` | Set `false` to disable new account registration while keeping login enabled |

---

## 2. Backend (`cmd/`, `internal/`)

- **Language & HTTP:** Go 1.25+ and [Echo v4](https://echo.labstack.com/) (`Recover`, `RequestID`, `BodyLimit("4M")` for JSON/MCP routes with a dedicated `MAX_UPLOAD_MB` limit on multipart upload routes, `Logger`).
- **Database driver:** Pure-Go `modernc.org/sqlite` with `PRAGMA foreign_keys = ON`, `PRAGMA busy_timeout = 5000`, `PRAGMA journal_mode = WAL` (for file DBs), and a single open connection.
- **Packages:**
  - `cmd/kibinotes/main.go` — Composition root: loads config, opens SQLite, runs migrations, starts the background 6-hour maintenance worker (30-day Trash purge, 30-day / min-30 revision pruning, and 24-hour orphan upload cleanup), wires repositories/services/server, and starts Echo.
  - `internal/config` — Environment config loader and validation.
  - `internal/db` — SQLite connection setup and ordered, immutable startup migrations (`schema_migrations`).
  - `internal/auth` — User registration (with atomic default workspace + root doc provisioning), bcrypt password hashing, SHA-256 hashed SQLite sessions, authentication, logout, and full account deletion.
  - `internal/apikeys` — Scoped personal API/MCP key management (`kbn_...` generation, SHA-256 hashing, service scope, read/write permission, workspace scoping with `allWorkspaces` future coverage, `last_used_at` tracking).
  - `internal/blocks` — Canonical BlockNote `Block[]` JSON Schema (`kibinotes://schema/blocks`), block validation & UUID normalization, server-side plain-text extraction for FTS5 (including media block filenames/captions), and surgical block mutations (`append`, `insert`, `update`, `delete`).
  - `internal/workspaces` — Membership-scoped workspace CRUD (`admin` / `editor` roles), shareable single-use invite links (`collaboration.go`), transactional root-doc creation, icon/color validation, last-admin and last-workspace guards, and `workspace.updated` SSE publishing.
  - `internal/documents` — Owner-scoped document CRUD with optimistic concurrency (`version` / `expectedVersion` → `409 Conflict`), coalesced document version history (`document_revisions` snapshots, restore, and retention pruning), per-page `full_width` persistence, database row property/context attachment, surgical block mutations, tree listing (excluding `database_id IS NOT NULL` rows), transactional move/reorder with recursive-CTE cycle detection, soft-delete into Trash, restore (with safe root fallback & orphaned row detachment), permanent delete, empty Trash, 30-day purge, and FTS5 search.
  - `internal/databases` — Owner-scoped inline database CRUD (including `show_title` visibility toggle), typed property schema & reordering (`text`, `number`, `checkbox`, `select`, `multi_select`, `date`, `url`), multi-view configuration (`table`, `list`, `board`) with last-view delete guard, and transactional row creation/property updates/reordering.
  - `internal/uploads` — Local filesystem binary `Store` interface + `LocalFSStore` (`<UPLOADS_DIR>/<workspaceId>/<uuid><ext>`), magic-byte MIME sniffing (`DetectMIME`), strict inline rendering allowlist (`IsInlineSafe`), owner-scoped upload metadata repository, workspace/account file cleanup, and revision-aware orphan purging.
  - `internal/version` — Build-time version/commit metadata (`-ldflags`) and deterministic SHA-256 build ID fingerprinting (`version + commit + embedded index.html`) powering `X-Kibinotes-Version` / `X-Kibinotes-Build` headers and live update detection.
  - `internal/events` — Thread-safe in-memory per-workspace event hub (`Publish` / `Subscribe`) with `X-Kibinotes-Client-ID` origin filtering, powering real-time SSE sync across devices, tabs, and MCP/REST edits.
  - `internal/mcp` — Streamable HTTP MCP server (`POST /mcp`) exposing the block JSON Schema resource and workspace/document/block/database tools scoped by Bearer key permissions.
  - `internal/server` — Echo router, dual session/Bearer auth & scoping middleware, client-ID & user-actor context middleware, domain-split HTTP handlers (`auth.go`, `keys.go`, `workspaces.go`, `collaboration.go`, `documents.go`, `databases.go`, `uploads.go`, `events.go`), `/mcp` mount, embedded SPA delivery, and Vite dev proxy (`frontend.go`).

---

## 3. Frontend (`web/`)

- **Core:** React 19, TypeScript, Vite 8 (`web/src/`).
- **Styling & UI:** Tailwind CSS v4 (`@tailwindcss/vite`), self-hosted variable fonts (`@fontsource-variable/inter` with optical sizing and true italics + `@fontsource-variable/jetbrains-mono`), shadcn/ui theme tokens and primitives (`components/ui/button.tsx`, `input.tsx`, `dialog.tsx` rendered via `createPortal(..., document.body)` so modals always overlay the full viewport), and `lucide-react` UI icons.
- **Block Editor:** `@blocknote/core`, `@blocknote/react`, `@blocknote/shadcn`, `@blocknote/code-block` (Shiki), and `@blocknote/xl-multi-column` (`columnList`/`column` layouts, side-drop cursor, and 2/3-column slash commands), configured with `kibinotesSchema` in `web/src/lib/blocks.ts` including media & file blocks (`image`, `video`, `audio`, `file`) wired to `POST /api/workspaces/:workspaceId/uploads`.
- **Offline Icon System (`web/src/components/DocumentIcon.tsx`):** Native Unicode emojis (`emoji:<hex-codepoints>`, lazily loaded picker data from `unicode-emoji-json` + `emojilib`) plus `@iconify/react/offline` (`addCollection`, zero external CDN requests) with dynamic `import()` code-splitting for:
  - `@iconify-json/fluent-emoji-flat`
  - `@iconify-json/lucide`
  - `@iconify-json/streamline-ultimate-color`
  - `@iconify-json/logos`
- **Routing:** `react-router` (`BrowserRouter`) for `/login`, `/signup`, `/w/:workspaceId`, `/w/:workspaceId/d/:docId`.
- **Drag & Drop:** `@dnd-kit/core` (`PointerSensor` with 5px distance threshold) with `before`, `inside`, and `after` droppable targets and client-side descendant cycle blocking.
- **API Client:** Typed `fetch` wrapper in `web/src/api/client.ts` calling relative `/api/...` URLs with `credentials: 'same-origin'`.
