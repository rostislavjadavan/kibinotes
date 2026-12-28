# HTTP API & MCP Specification

All JSON endpoints live under `/api`, and the Streamable HTTP MCP server lives at `/mcp`.

## Authentication & Scoping

- **Browser session (`kibinotes_session` cookie):** Grants full access to all `/api/*` endpoints owned by the user, including account deletion and API/MCP key management.
- **Bearer API keys (`Authorization: Bearer kbn_...`):**
  - Stored as SHA-256 hashes in `api_keys`; plaintext secret is shown once at creation time.
  - **Service scope:** Each key allows `allowApi` (REST `/api/*`), `allowMcp` (MCP `/mcp`), or both. Using a key on a disallowed surface returns `403 Forbidden`.
  - **Permission level:** `read` (read-only; mutating methods return `403`) or `write` (read & write).
  - **Workspace scope:** `allWorkspaces: true` grants dynamic access to all current **and future** workspaces owned by the user; `allWorkspaces: false` restricts access strictly to `workspaceIds` (unscoped workspace calls return `403`, and `GET /api/workspaces` filters to scoped workspaces).
  - **Session-only endpoints:** Key management (`/api/keys*`), password changes (`PATCH /api/auth/password`), and full account deletion (`DELETE /api/auth/me`) require a browser session cookie and reject Bearer keys with `403`.

---

## Health & Auth

| Method & Path | Request Body | Response / Notes |
|---|---|---|
| `GET /api/health` | — | `200` `{"status":"ok","version":"...","buildId":"..."}` (`Cache-Control: no-store`, public). All `/api/*` responses also carry `X-Kibinotes-Version` and (in production builds) `X-Kibinotes-Build` headers |
| `GET /skill.md` | — | `200` `text/markdown; charset=utf-8` (public) — canonical kibinotes Agent Guide (`skills/kibinotes/SKILL.md`) for local agent skills (`curl` / `npx skills add`) and web agents |
| `GET /api/auth/config` | — | `200` `{"allowSignup":true|false}` (public) |
| `POST /api/auth/signup` | `{ username, password }` | `201` Creates user + default `Personal` workspace + `Home` root doc, sets session cookie, returns `{ user, defaultWorkspaceId, defaultDocumentId }` (`403` when `ALLOW_SIGNUP=false`) |
| `POST /api/auth/login` | `{ username, password }` | `200` Sets session cookie, returns `{ user }` |
| `POST /api/auth/logout` | — | `204` Deletes session row and clears cookie |
| `GET /api/auth/me` | — | `200` `{ user, apiKey? }` (`apiKey` included when authenticated with a Bearer key) |
| `PATCH /api/auth/password` | `{ currentPassword, newPassword }` | `204` Session-only. Verifies current password, updates bcrypt hash (8–72 chars, must differ), revokes all other sessions, and sets a rotated session cookie (`400` on invalid/incorrect/unchanged password) |
| `DELETE /api/auth/me` | — | `204` Session-only. Deletes user, all owned workspaces, API keys, documents, FTS entries, and sessions; clears cookie |
| `GET /api/schema/blocks` | — | `200` Canonical JSON Schema (`kibinotes://schema/blocks`) and examples for kibinotes' BlockNote `Block[]` JSON format |

---

## API & MCP Keys (Session-only)

| Method & Path | Request Body | Response / Notes |
|---|---|---|
| `GET /api/keys` | — | `200` `{ keys: [{ id, name, keyPrefix, allowApi, allowMcp, permission, allWorkspaces, workspaceIds, lastUsedAt?, createdAt }] }` |
| `POST /api/keys` | `{ name, allowApi, allowMcp, permission, allWorkspaces, workspaceIds? }` | `201` `{ key, secret }` — returns full `kbn_...` secret once |
| `DELETE /api/keys/:keyId` | — | `204` Immediately revokes and deletes the key |

---

## Workspaces & Collaboration

| Method & Path | Request Body | Response / Notes |
|---|---|---|
| `GET /api/workspaces` | — | `200` `{ workspaces: [{ id, ownerId, name, icon, color, rootDocumentId, role, memberCount, createdAt, updatedAt }] }` — workspaces the user belongs to via `workspace_members` |
| `POST /api/workspaces` | `{ name }` | `201` Creates workspace, adds creator as `admin`, and creates root document transactionally |
| `PATCH /api/workspaces/:workspaceId` | `{ name?, icon?, color? }` | `200` Admin-only (`403` for `editor`). Updates workspace name (1–80 chars), icon, or color and broadcasts `workspace.updated` |
| `DELETE /api/workspaces/:workspaceId` | — | `204` Admin-only (`403` for `editor`). Deletes workspace, FTS entries, and upload directory on disk (`400` if last remaining workspace; auto-provisions `Personal` for any stranded member) |
| `GET /api/workspaces/:workspaceId/members` | — | `200` `{ members: [{ userId, username, role, createdAt }] }` — accessible to any workspace member |
| `PATCH /api/workspaces/:workspaceId/members/:userId` | `{ role }` | `200` Session-only, admin-only (`403` for `editor`). Changes role (`admin` or `editor`); `400` if demoting the last admin |
| `DELETE /api/workspaces/:workspaceId/members/:userId` | — | `204` Session-only. Admin removes another member or member leaves self (`403` if `editor` targets someone else; `400` on last admin or leaving own last workspace) |
| `GET /api/workspaces/:workspaceId/invites` | — | `200` Session-only, admin-only. Lists active unused, unexpired invite links |
| `POST /api/workspaces/:workspaceId/invites` | `{ role? }` | `201` Session-only, admin-only. Generates a single-use 7-day invite link (`role` defaults to `editor`), returns `{ invite, token, path: "/invite/<token>" }` |
| `DELETE /api/workspaces/:workspaceId/invites/:inviteId` | — | `204` Session-only, admin-only. Revokes an invite link |
| `GET /api/invites/:token` | — | `200` Public preview (`{ workspaceId, workspaceName, workspaceIcon, workspaceColor, role, invitedBy, expiresAt, alreadyMember }`; `404` if invalid/expired/used) |
| `GET /api/invites/:token/icon` | — | `200` Public workspace custom icon stream when `workspaceIcon` is `upload:<id>` for a valid, unused, unexpired invite (`404` otherwise; serves only that single inline-safe raster image) |
| `POST /api/invites/:token/accept` | — | `200` Session-only. Joins authenticated user to workspace and consumes invite (returns `{ workspace }`; does not consume if already a member) |
| `POST /api/invites/:token/signup` | `{ username, password }` | `201` Public (allowed even when `ALLOW_SIGNUP=false`). Atomically creates account + `Personal` workspace, joins invited workspace, consumes invite, sets session cookie |
| `GET /api/workspaces/:workspaceId/events` | Optional `?clientId=...` | `200` `text/event-stream` SSE stream emitting workspace mutations (`connected` with `{ workspaceId, version, buildId? }`, `document.created`, `document.updated`, `document.moved`, `document.deleted`, `document.restored`, `trash.changed`, `database.updated`, `workspace.updated`) with 25s heartbeats; suppresses echo back to the originating `clientId` (`X-Kibinotes-Client-ID` header) |

---

## Media & File Uploads

| Method & Path | Request Body | Response / Notes |
|---|---|---|
| `GET /api/workspaces/:workspaceId/uploads` | Optional `?kind=media\|icon` | `200` Lists workspace uploads newest-first (up to 100), optionally filtered by `kind` (e.g. `?kind=icon` for reusable custom icons) |
| `POST /api/workspaces/:workspaceId/uploads` | `multipart/form-data` with `file` field; optional `?kind=media\|icon` | `201` Stores file under `<UPLOADS_DIR>/<workspaceId>/<uuid><ext>` (up to `MAX_UPLOAD_MB`, default `25 MB`, or `5 MB` max when `kind=icon`; `413` if exceeded), sniffs MIME type from magic bytes (`kind=icon` requires an inline-safe raster image: `png`, `jpeg`, `webp`, `gif`, `avif` with dimensions `<= 512×512`, returning `400` otherwise), and returns `{ id, workspaceId, kind, filename, mimeType, sizeBytes, url: "/api/uploads/<id>", inline, createdAt }` |
| `GET /api/uploads/:uploadId` | — | `200` / `206` Authenticated, owner- & workspace-scoped binary stream via `http.ServeContent` (supports HTTP `Range` seeking) with `X-Content-Type-Options: nosniff` and immutable private caching. Inline-safe types (`png`, `jpeg`, `webp`, `gif`, `avif`, `mp4`, `webm`, `ogg`, `mov`, `mp3`, `wav`, `m4a`/`aac`, `flac`, `pdf`) serve with `Content-Disposition: inline`; all other types (including `.svg`, `.html`, archives, configs) serve strictly as `application/octet-stream` with `Content-Disposition: attachment` and `Content-Security-Policy: sandbox; default-src 'none'` |

---

## Documents & Search

| Method & Path | Request Body / Query | Response / Notes |
|---|---|---|
| `GET /api/workspaces/:workspaceId/documents` | — | `200` `{ documents: [{ id, workspaceId, parentId, isRoot, title, icon, position, version, updatedAt }] }` — active non-database documents (`database_id IS NULL`), ordered for tree rendering |
| `POST /api/workspaces/:workspaceId/documents` | `{ parentId, title?, icon?, blocks?, contentJson?, contentText? }` | `201` Creates active child document appended under `parentId` (`400` if `parentId` missing/trashed or invalid blocks). Auto-assigns missing block IDs and auto-extracts `contentText` when omitted |
| `GET /api/workspaces/:workspaceId/documents/:docId` | — | `200` Full active document including `version`, `fullWidth`, `contentJson`, `contentText`, `icon`, plus `databaseId`, `properties`, and `databaseContext` when the page is a database row (`404` if missing or in Trash) |
| `PATCH /api/workspaces/:workspaceId/documents/:docId` | `{ title?, icon?, fullWidth?, properties?, blocks?, contentJson?, contentText?, expectedVersion?, snapshotReason? }` | `200` Autosave / update (`400` if invalid blocks JSON, invalid icon, `expectedVersion < 1`, setting `properties` on a non-database page, or in Trash; `409 Conflict` with `{ message, code: "version_conflict", current }` when `expectedVersion` does not match the current `version`). Records coalesced version history snapshots (always on `snapshotReason: "before_overwrite"`), increments `version`, auto-assigns missing block IDs, and auto-extracts `contentText` when omitted |
| `POST /api/workspaces/:workspaceId/documents/:docId/blocks` | `{ action, blocks?, block?, blockId?, parentBlockId?, placement? }` | `200` Surgical block edit (`action`: `append`, `insert` with `placement` `before`/`after`/`inside`, `update`, `delete`). Preserves untouched blocks and custom elements; records coalesced revision snapshot, auto-updates `contentText` and FTS5 (`404` if `blockId` not found) |
| `POST /api/workspaces/:workspaceId/documents/:docId/move` | `{ parentId, position }` | `204` Transactional reparent/reorder (`400` on root doc, trashed doc, or cycle into self/descendant) |
| `DELETE /api/workspaces/:workspaceId/documents/:docId` | — | `204` Soft-deletes non-root document and active subtree into Trash & removes from FTS5 (`400` if `is_root = 1`) |
| `GET /api/workspaces/:workspaceId/documents/:docId/revisions` | — | `200` `{ revisions: [{ id, documentId, workspaceId, version, title, icon, reason, actor?, createdAt }] }` — newest-first revision history (up to 200) |
| `POST /api/workspaces/:workspaceId/documents/:docId/revisions` | — | `201` Creates a manual checkpoint snapshot (`reason: "manual"`) of the current document |
| `GET /api/workspaces/:workspaceId/documents/:docId/revisions/:revisionId` | — | `200` Full revision snapshot including `contentJson` and `contentText` (`404` if missing) |
| `POST /api/workspaces/:workspaceId/documents/:docId/revisions/:revisionId/restore` | — | `200` Snapshots current state as `before_restore`, restores title/icon/blocks from the revision, bumps `version`, updates FTS5, and broadcasts SSE `document.updated` |
| `GET /api/workspaces/:workspaceId/search?q=...` | `q` query param | `200` `{ results: [{ id, parentId, title, icon, snippet }] }` — BM25-ranked FTS5 search over active documents |

---

## Trash

| Method & Path | Request Body | Response / Notes |
|---|---|---|
| `GET /api/workspaces/:workspaceId/trash` | — | `200` Purges >30-day expired items and returns `{ documents: [{ id, workspaceId, parentId, title, icon, deletedAt, expiresAt, descendantCount }] }` |
| `POST /api/workspaces/:workspaceId/trash/:docId/restore` | — | `200` Restores document and trashed descendants (reparenting to workspace root if original parent is trashed) and re-indexes FTS5 |
| `DELETE /api/workspaces/:workspaceId/trash/:docId` | — | `204` Permanently deletes trashed document and its subtree |
| `DELETE /api/workspaces/:workspaceId/trash` | — | `204` Permanently empties all trashed documents in the workspace |

---

## Inline Databases

| Method & Path | Request Body | Response / Notes |
|---|---|---|
| `GET /api/workspaces/:workspaceId/databases` | Optional `?documentId=...` | `200` `{ databases: [{ id, workspaceId, documentId, title, showTitle, rowCount, createdAt, updatedAt }] }` — active databases in workspace (optionally filtered to one host document) |
| `POST /api/workspaces/:workspaceId/databases` | `{ documentId, title?, initialViewType?, showTitle?, embedInDocument? }` | `201` Creates inline database anchored to `documentId` with starter `Status`/`Tags` properties and initial view (`table`, `list`, or `board`). When `embedInDocument: true`, also appends `{ type: "database", props: { databaseId } }` to `documentId`. Returns `{ database, properties, views, rows }` |
| `GET /api/workspaces/:workspaceId/databases/:databaseId` | — | `200` `{ database, properties, views, rows }` (`404` if missing or trashed) |
| `PATCH /api/workspaces/:workspaceId/databases/:databaseId` | `{ title?, showTitle? }` | `200` Updates database title and/or header title visibility |
| `DELETE /api/workspaces/:workspaceId/databases/:databaseId` | — | `204` Soft-deletes the database and moves all its active rows to Trash (removing them from FTS5) |
| `POST /api/workspaces/:workspaceId/databases/:databaseId/properties` | `{ name, type, config? }` | `201` Adds typed property (`text`, `number`, `checkbox`, `select`, `multi_select`, `date`, `url`) and adds it to existing views' visible properties |
| `PATCH /api/workspaces/:workspaceId/databases/:databaseId/properties/:propertyId` | `{ name?, type?, config? }` | `200` Updates property name, type, or option config |
| `DELETE /api/workspaces/:workspaceId/databases/:databaseId/properties/:propertyId` | — | `204` Deletes property and re-indexes remaining positions |
| `POST /api/workspaces/:workspaceId/databases/:databaseId/properties/reorder` | `{ propertyIds }` | `204` Transactionally reorders database properties |
| `POST /api/workspaces/:workspaceId/databases/:databaseId/views` | `{ name?, type, config? }` | `201` Creates a saved view (`table`, `list`, `board`) |
| `PATCH /api/workspaces/:workspaceId/databases/:databaseId/views/:viewId` | `{ name?, type?, config? }` | `200` Updates view name, layout, or filters/sorts/visibility/grouping config |
| `DELETE /api/workspaces/:workspaceId/databases/:databaseId/views/:viewId` | — | `204` Deletes a view (`400` if last remaining view) |
| `POST /api/workspaces/:workspaceId/databases/:databaseId/rows` | `{ title?, icon?, properties?, blocks?, contentJson?, contentText? }` | `201` Creates a new database row document (`parent_id = host_document_id`, `database_id = databaseId`) with optional property values and initial BlockNote blocks |
| `PATCH /api/workspaces/:workspaceId/databases/:databaseId/rows/:rowId` | `{ title?, icon?, properties?, position? }` | `200` Updates row title/icon/properties and optionally reorders within the database transactionally |
| `DELETE /api/workspaces/:workspaceId/databases/:databaseId/rows/:rowId` | — | `204` Soft-deletes a single row into Trash, removes it from FTS5, and re-indexes remaining rows |

---

## MCP Server (Streamable HTTP)

- **Endpoint:** `POST /mcp` (`GET /mcp` returns `405`, `DELETE /mcp` returns `204`).
- **Auth:** `Authorization: Bearer kbn_...` required; key must have `allowMcp = true` (`401` if invalid, `403` if MCP not enabled).
- **Protocol:** JSON-RPC 2.0 Streamable HTTP supporting protocol versions `2025-06-18`, `2025-03-26`, and `2024-11-05` (`initialize`, `notifications/initialized`, `ping`, `resources/list`, `resources/read`, `tools/list`, `tools/call`).
- **Resources:**
  - `kibinotes://guide` (`text/markdown`) — Canonical kibinotes Agent Guide (`skills/kibinotes/SKILL.md`) describing workspaces, page trees, BlockNote blocks, inline databases, invariants, and MCP/API workflows.
  - `kibinotes://schema/blocks` (`application/json`) — Canonical JSON Schema and examples for kibinotes' BlockNote `Block[]` JSON format (including `pageLink` inline pills, `callout`, `childPages`, `database`, and multi-column blocks).
- **Tools (dynamically filtered by key `permission` and enforced per-workspace):**
  - **Read tools (`read` & `write` keys):** `get_guide`, `get_block_schema`, `list_workspaces`, `list_documents`, `search_documents`, `get_document` (returns parsed `blocks` JSON array with stable block `id`s, `fullWidth`, plus `databaseId`, `properties`, and `databaseContext` on row pages), `list_trash`, `list_databases`, `get_database`.
  - **Write tools (`write` keys only):** `create_workspace` (requires `allWorkspaces: true`), `update_workspace`, `delete_workspace` (enforces last-workspace guard), `create_document`, `update_document` (supports `title`, `icon`, `fullWidth`, `properties`, `blocks`, optional `expectedVersion`), `mutate_blocks` (`append` / `insert` / `update` / `delete` by `blockId`), `move_document`, `delete_document`, `restore_document`, `create_database` (auto-embeds a `database` block in the host document unless `embedInDocument: false`), `update_database`, `delete_database`, `create_database_property`, `update_database_property`, `delete_database_property`, `create_database_view`, `update_database_view`, `delete_database_view`, `create_database_row` (supports `title`, `icon`, `properties`, `blocks`), `update_database_row`, `delete_database_row`.
