# Product Behavior & UX

## 1. Authentication & Accounts

- **Credentials:** Username + password (`POST /api/auth/signup`, `POST /api/auth/login`, `POST /api/auth/logout`, `GET /api/auth/me`, `PATCH /api/auth/password`, `DELETE /api/auth/me`).
- **Sign-up:** Open by default (`ALLOW_SIGNUP=true`); set `ALLOW_SIGNUP=false` to disable public registration (`POST /api/auth/signup` returns `403`, `/login` hides the registration link, and `/signup` shows a disabled notice). No email field, email verification, password reset, or SMTP dependency.
- **Username rules:** Trimmed, case-insensitive uniqueness (`COLLATE NOCASE`), 3–32 characters (`[a-zA-Z0-9_-]`).
- **Password rules:** 8–72 characters, hashed with `bcrypt` (`golang.org/x/crypto/bcrypt`).
- **Sessions:** 32-byte random token, SHA-256 hashed in SQLite `sessions` (30-day TTL), delivered via `kibinotes_session` `HttpOnly`, `SameSite=Lax` cookie (`Secure` when `COOKIE_SECURE=true`).
- **Onboarding:** Successful sign-up atomically provisions the user, a default workspace (`Personal`), and its single root document (`Home` with a short welcome guide), then signs the user in.
- **Account deletion:** Users can permanently delete their account, all owned workspaces, documents, FTS entries, and sessions from **User settings** after typing their username to confirm.

---

## 2. Workspaces & Collaboration

- Users can own personal workspaces and collaborate in shared workspaces via workspace-level roles (`admin` or `editor`; no per-document permissions).
- **Roles:**
  - **`admin`:** Full document/database/media/Trash/history CRUD plus workspace settings (rename, icon/color), member role management, creating/revoking invite links, removing members, and deleting the workspace.
  - **`editor`:** Full document/database/media/Trash/history CRUD and **Leave workspace** — cannot change workspace settings (name, icon, color), manage members/invites, or delete the workspace.
- **Shareable Invite Links (`/invite/:token`):**
  - Admins create single-use, 7-day expiring invite links scoped to `editor` or `admin` from **Workspace settings → Members** (only the SHA-256 hash is stored in SQLite; the shareable link is shown once with a 1-click Copy button and can be revoked anytime before use).
  - Opening `/invite/:token` shows a preview card (workspace badge, name, role, inviter, expiry). Signed-in users click **Join workspace**; signed-out recipients can **Sign in & join** or **Create account & join** (invite-based registration works even when `ALLOW_SIGNUP=false`, provisioning their own `Personal` workspace alongside joining the shared workspace).
- **Switcher & Settings:** Users switch or create workspaces from the sidebar header dropdown (shared workspaces show a subtle member count indicator). A tabbed **Workspace settings** dialog manages:
  - **General:** For admins — icon & badge color, rename (1–80 chars), and 2-step **Delete workspace** confirmation. For editors — read-only workspace summary and **Leave workspace**.
  - **Members:** Member list with `@username`, role badges / admin role dropdowns, **Remove** / **Leave**, and (for admins) **Invite via link** generator + active pending invites with **Revoke**.
- **Invariants & Isolation:**
  - Every workspace always has exactly one active root document (`is_root = 1`, `parent_id = NULL`) and at least **one `admin`**.
  - Users cannot leave or delete their last remaining workspace; if an admin deletes a shared workspace or removes a member whose only workspace was that one, kibinotes auto-provisions a fresh `Personal` workspace for them.
  - Deleting an account deletes solo workspaces while preserving shared workspaces (transferring ownership/uploads to another admin; blocked if the user is the sole admin of a shared workspace).
  - Every workspace, document, database, upload, search, SSE, and Trash endpoint enforces `workspace_members` membership for the authenticated user. Version History records `@username` attribution on collaborative browser edits.

---

## 3. Document Tree & Left Sidebar

- **Single root per workspace:** Every workspace has exactly one root document (`parent_id IS NULL`, `is_root = 1`). All other documents are descendants under that root.
- **Root document rules:** Editable and renamable like any page, but cannot be moved or trashed/deleted.
- **Creating pages:** Add a child page under any active document (including root) from the sidebar tree hover `+` action or the sidebar **New page** button.
- **Compact Notion-style tree:**
  - Branches start **collapsed by default**, with the workspace root expanded so top-level sections are visible immediately.
  - For pages with children, hovering a row swaps its page icon for an expand/collapse chevron; leaf pages display only their icon without reserving an empty chevron column.
  - Hover action buttons (`+`, Trash) occupy space only on row hover/focus.
  - Expand/collapse state persists per browser in `localStorage` (`kibinotes:expanded:<workspaceId>`).
  - Navigating directly to any nested document (URL, reload, `Cmd/Ctrl+K`, or internal page link) automatically expands its ancestor chain and scrolls it into view without fighting subsequent manual collapses.
- **Drag & Drop:** Dragging directly on any non-root page name (5px activation threshold) uses pointer-position drop zones on each row — top/bottom ~28% shows a depth-indented blue landing line with endpoint dot to reorder before/after siblings (including between an expanded parent and its first child), and the middle ~44% highlights the row to nest inside it (auto-expanding collapsed folders after 600ms hover). Server validates same workspace, non-root source, and cycle prevention, then re-indexes sibling positions transactionally.
- **Trash (Soft Delete & 30-Day Retention):**
  - Deleting a non-root page moves it and its active subtree into Trash (`deleted_at` timestamp set), removes them from the active tree and FTS5 search, and re-indexes remaining siblings.
  - Deleting a page with children prompts for confirmation before moving the subtree to Trash. If the currently open document (or an ancestor) is trashed, kibinotes navigates to its parent or the workspace root.
  - The sidebar **Trash** button (with live item count badge) opens a searchable Trash modal listing trashed pages, subpage counts, and days remaining before automatic deletion.
  - **Restore:** Moves a trashed page and its trashed descendants back into the active tree and FTS5 index. If its original parent is still trashed or missing, it is reparented under the workspace root.
  - **Permanent delete & Empty trash:** Users can permanently delete individual trashed items or empty the entire workspace Trash.
  - **Auto-purge:** Trashed pages older than **30 days** are permanently deleted automatically (on server startup, every 6 hours, and whenever Trash is listed).

---

## 4. Document Editor, Icons & Persistence

- **Title & Icon:** Auto-wrapping page title above the BlockNote editor (aligned flush with the document icon and content column, with hover-revealed **Add icon** when unset), paired with a 5-tab searchable offline icon picker (shared with **Workspace settings**):
  1. **Emoji** — Classic native Unicode emojis (`emoji:<hex-codepoints>`) organized by standard Unicode categories with keyword search (`unicode-emoji-json` + `emojilib`) and synchronous native emoji rendering.
  2. **Fluent** — Microsoft Fluent flat color emoji (`fluent:*`, skin-tone duplicates filtered out).
  3. **Simple** — Lucide vector icons (`lucide:*[:color]`) with 8 color swatches (Default, Gray, Red, Orange, Yellow, Green, Blue, Purple).
  4. **Tech** — Colored computer hardware/networking/infrastructure icons from Streamline Ultimate Color (`streamline:*`, with search aliases for `motherboard`, `cpu`, `ram`, `ssd`, `hdd`, `ethernet`, `rj45`, `lan`, `firewall`, `ups`, `nas`) followed by SVG brand/software logos (`logos:*`).
  5. **Custom** — Upload your own page or workspace icon (`upload:<upload-uuid>`) via click, drag-and-drop, or clipboard paste (capped at `512×512` and 5 MB; supports PNG, JPG, WebP, GIF, AVIF, plus client-side `512×512` PNG rasterization for SVG and ICO and automatic client-side downscaling to `512×512` for oversized static images). Previously uploaded workspace icons appear in a reusable **Uploaded in this workspace** grid; workspace uploaded icons default to edge-to-edge transparent framing (`color: "none"`) and render publicly on valid `/invite/:token` preview cards via a token-scoped icon endpoint.
  - Title and icon updates sync live to the sidebar tree, breadcrumbs, quick search, and browser `<title>`.
- **Block Editor:** [BlockNote](https://github.com/TypeCellOS/BlockNote) via `@blocknote/shadcn` + `@blocknote/code-block` (Shiki syntax highlighting), styled with an editorial Notion/Capacities-inspired reading canvas (`max-w-[900px]` centered container with balanced horizontal gutters, self-hosted `Inter Variable` optical-sizing sans with true italics and `JetBrains Mono Variable` monospace, warm paper light & graphite dark palettes, and calibrated heading scale).
  - **Enabled blocks (v1):** Paragraphs, headings (H1–H6 scaled cleanly beneath the page title), bullet/numbered/check lists (custom checkboxes and subtle nesting guides), blockquotes, subtle theme-aware code blocks (soft light surface with `github-light` Shiki tokens in light mode, warm graphite surface with `github-dark` tokens in dark mode, scaled to `0.825rem`), tables (aligned header tint and subtle borders), icon-less **Callout** container blocks (`/callout` with hover-revealed background color picker across 10 light/dark-aware tones; emptying or deleting a Callout's contents keeps the Callout intact with an empty paragraph until the Callout block itself is deleted), multi-column layouts (2- and 3-column layouts via `/columns` / `/2col` / `/3col` slash commands or dragging blocks side-by-side, with resizable column dividers and vertical stacking on narrow screens), dividers, and inline formatting (bold, italic, underline, strikethrough, bordered inline code pills, themed links with pointer cursor; internal `/w/...` links navigate in-place via the SPA router while external links open in a new tab).
  - **Internal Page Links (`/link` / `/page`):** Typing `/link` or `/page` opens the **Link to page** slash command modal to search pages in the active workspace, optionally specify custom link text (or leave blank to stay synced with the target page's live title), and toggle whether to display the target page's live icon. Inserted as a custom `pageLink` inline pill with an on-hover edit button and same-tab SPA navigation.
  - **Child Pages Block (`/subpages` / `/children`):** Typing `/subpages` or `/children` inserts a live, content-width (`fit-content`) `childPages` block displaying direct child pages in sidebar order with live icons, titles, and same-tab SPA navigation (deleting the block never deletes pages). Its hover-revealed toolbar provides a quick `+` new-subpage action, a **Configure** popover (choose **This page** or any active workspace page as the source parent, and toggle individual subpages on/off via an opt-out exclusion list so newly created subpages appear automatically), and a **Background color** picker (`transparent` default with no box/border plus the 10 light/dark Callout tones). Empty, all-hidden, and missing-source states include inline actions.
  - **Inline Databases (`/database`, `/table`, `/board`, `/kanban`, `/list`):** Typing any database slash command creates a structured collection anchored to the current page and embeds a live `database` block.
    - **Views & Tabs:** Each database supports multiple saved view tabs across three layouts: **Table** (sticky Name column with inline editing + `Open` button, inline typed cell editors, column header configuration, `+` add column), **List** (compact icon + title rows with inline property badges), and **Board / Kanban** (`@dnd-kit` drag-and-drop across `select` property lanes and in-lane reordering, lane counts, per-lane `+ New`, and inline `+ Add group`).
    - **Properties & Row Pages:** Databases define typed columns (`text`, `number`, `checkbox`, `select` with colored options, `multi_select`, `date`, `url`). Every row is a full BlockNote document with `parent_id = host_document_id` and `database_id` set—excluded from the sidebar tree and `/subpages` to prevent clutter, yet searchable via `Cmd/Ctrl+K`, restorable from Trash, and navigable as a full page (`/w/:workspaceId/d/:docId`) with a Notion-style editable property bar below the title and breadcrumbs (`… / Host Page / Database / Row Title`) for 1-click return.
    - **Filtering, Sorting, Title Visibility & Deletion Guard:** Each view supports flat `AND` filter rules, multi-field sorting (including `Name`, `Created time`, `Updated time`), and per-view property visibility/ordering. The block `...` menu toggles **Hide/Show database title** (`databases.show_title`, keeping the `...` menu accessible in the view toolbar when hidden) and provides confirmed **Delete database** (soft-deleting the database and its rows into Trash; restoring an orphaned row whose database was deleted safely detaches it as a regular page under workspace root).
  - **Per-Page Full Width:** Any document can toggle between standard reading width (`max-w-[900px]`) and **Full width** from the top bar (`documents.full_width`), giving Tables and Kanban boards full horizontal space.
  - **Inline Media, Video Embeds & File Attachments (`/image`, `/video`, `/youtube`, `/vimeo`, `/audio`, `/file`, drag-and-drop, clipboard paste):** Upload images, videos, audio clips, PDFs, or any arbitrary file attachment up to `MAX_UPLOAD_MB` (default `25 MB`) stored locally on disk under `<UPLOADS_DIR>/<workspaceId>/<uuid><ext>`. Pasting a standalone YouTube or Vimeo link on an empty line—or using `/video` (`/youtube` / `/vimeo`) → **Embed**—renders a responsive 16:9 privacy-enhanced iframe (`youtube-nocookie.com` / `player.vimeo.com?dnt=1`) with resize handles and captions. Magic-byte MIME sniffing enforces a strict inline rendering allowlist (`png`, `jpeg`, `webp`, `gif`, `avif`, `mp4`, `webm`, `ogg`, `mov`, `mp3`, `wav`, `m4a`/`aac`, `flac`, `pdf` opening inline in a new tab); any other file (such as `.svg`, `.html`, `.zip`, `.yaml`, office docs) is coerced to a `file` attachment block and served strictly with `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: sandbox; default-src 'none'`. Double-clicking a file attachment block (or clicking its toolbar download button) opens it in a new tab. Attachment filenames and captions are indexed in FTS5 for `Cmd/Ctrl+K` search, and orphaned uploads older than 24h not referenced by any document (including Trash) or document revision are cleaned up automatically.
- **Autosave, Optimistic Concurrency & Multi-Device Sync:**
  - Debounced `PATCH` (~600ms) for title and block edits; immediate save for icon changes; inline status indicator (`Saving…`, `Saved`, `Conflict`, `Error — Retry`); flushes pending edits on document switch and `beforeunload` (`keepalive`).
  - **Version conflict protection:** Every document carries a monotonically increasing integer `version` (`documents.version`). Browser saves send `expectedVersion`; if another device (or API/MCP client) already modified the document, the server rejects the write with `409 Conflict` (returning the latest server document), autosave pauses, and an inline conflict banner offers **Load latest**, **Save my edits as a copy** (`<Title> (conflict copy)`), or **Overwrite with mine**.
  - **Automatic cross-device refresh:** Open workspaces subscribe to a live SSE stream (`GET /api/workspaces/:workspaceId/events`) and also run throttled catch-up sync on `visibilitychange` (tab becoming visible), `window.focus`, `online` reconnect, and SSE reconnect. Idle open documents, sidebar trees, Trash counts, and inline databases update automatically without losing scroll position; if an open page already has unsaved local edits when a remote change or Trash deletion arrives, the conflict banner surfaces immediately instead of silently overwriting.
- **Version History:**
  - Automatically snapshots the prior content state into `document_revisions` every **10 minutes** during continuous editing (`auto`), immediately on **device/tab switch** (`device_switch`) or **API/MCP writes** (`api_mcp`, attributed with the key name, 2-minute throttle per key), and unconditionally before conflict **Overwrite with mine** (`before_overwrite`) or **Restore version** (`before_restore`). Metadata-only changes (like **Full width**) and blank `"Untitled"` starter pages do not create noise snapshots.
  - Opened from the top bar **History** button: split-pane modal with a **Save snapshot** (`manual`) action, chronological revision timeline with reason badges, **Preview** (read-only BlockNote render) and **Diff vs current** (line-level diff) modes, plus **Restore version** (auto-snapshotting current state first and broadcasting via SSE) and **Save as new page**.
  - Automatic pruning (alongside the 6-hour Trash worker) removes revisions older than **30 days** while always retaining at least the newest **30 revisions** per document.
- **Storage format:** Native BlockNote `Block[]` JSON stored in `content_json`, alongside extracted plain text in `content_text` for FTS5 indexing.

---

## 5. Quick Search (`Cmd/Ctrl+K`)

- Opened via `Cmd+K` / `Ctrl+K` or the sidebar **Search** button.
- Searches active documents in the current workspace by title (5x BM25 weight) and `content_text` using SQLite FTS5.
- Displays document icon, title, breadcrumb path, and text snippet; when the query is empty, acts as a recent-pages quick switcher.

---

## 6. User Settings & Layout

- **User settings dialog:** Opened by clicking `@username` in the sidebar footer, organized into three tabs:
  - **General:**
    - **Appearance:** Segmented **Light / Dark / System** theme preference stored per browser in `localStorage` (`kibinotes:theme`), tracking OS `prefers-color-scheme` changes live and synced to BlockNote.
    - **Password:** Update account password (requires current password + confirmed new password of 8–72 characters); revokes all other browser sessions and rotates the current session cookie.
    - **Session:** Log out (flushes pending editor saves first).
    - **Version:** Displays the running kibinotes version tag (e.g. `v0.9.2` or `dev`) and offers an inline **Reload** action whenever a newer server build is available.
  - **API & MCP:**
    - **Endpoints & MCP client config:** Copyable Streamable HTTP MCP URL (`/mcp`), REST API base URL (`/api`), Block JSON Schema URL (`/api/schema/blocks`), Agent Skill URL (`/skill.md`), and a ready-to-paste MCP client JSON snippet.
    - **Scoped access keys:** Create and revoke `kbn_...` Bearer keys scoped by service (**Both**, **API**, or **MCP**), permission (**Read-only** or **Read & write**), and workspaces (**All workspaces including future** or **Selected workspaces**). Secrets are revealed once at creation time and stored only as SHA-256 hashes.
  - **Danger zone:** Delete everything (requires typing username to confirm).
- **Live version update prompt:** Production builds embed the git version tag (`-ldflags`) and a deterministic build fingerprint (`version + commit + index.html`) exposed via `<meta>` tags, `X-Kibinotes-Version` / `X-Kibinotes-Build` API headers, `GET /api/health`, and SSE `connected` events. When a newer server build is deployed (or a dynamic chunk preload fails), open tabs surface a non-blocking bottom-right toast prompting the user to **Reload** (flushing pending editor saves first) with `no-store` HTML caching so reload always loads the new bundle.
- **Routes:**
  - `/` — Redirects authenticated users to their last visited workspace/document (`kibinotes:lastLocation`) or first workspace root, and unauthenticated users to `/login`.
  - `/login`, `/signup` — Auth screens.
  - `/w/:workspaceId` and `/w/:workspaceId/d/:docId` — Main app shell (collapsible sidebar, top bar with clickable breadcrumbs & save state, centered document canvas).
