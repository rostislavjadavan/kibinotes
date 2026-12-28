---
name: kibinotes
description: How to read, organize, edit, and automate notes, page trees, BlockNote blocks, and inline databases in kibinotes via MCP or the REST API. Use whenever working with a kibinotes MCP server or kibinotes HTTP API.
---

# kibinotes Agent Guide

**kibinotes** is a self-hosted, early-Notion-style personal notes application storing workspaces, hierarchical pages, BlockNote `Block[]` content, and inline databases in SQLite.

---

## 1. Mental Model & Invariants

1. **Workspaces:** Every user owns one or more personal workspaces. Each workspace has **exactly one root document** (`isRoot: true`, `parentId: null`).
   - Root documents can be renamed and edited, but **cannot be moved or deleted**.
   - A user's **last remaining workspace cannot be deleted**.
   - Always start a session with `list_workspaces` (`GET /api/workspaces`) to discover accessible workspace IDs and each workspace's `rootDocumentId`.
2. **Page Tree (`list_documents`):**
   - Regular pages form a tree anchored under `rootDocumentId`.
   - Top-level pages are created with `parentId = workspace.rootDocumentId`.
   - **Database row pages are excluded from `list_documents`** so large collections do not clutter the sidebar tree. Find them via `list_databases` → `get_database` or via full-text `search_documents`.
3. **Documents & Blocks (`Block[]` JSON):**
   - Document bodies are canonical BlockNote `Block[]` JSON arrays with stable UUID `id`s per block.
   - Plain text for SQLite FTS5 search (`contentText`) is extracted automatically on the server whenever blocks are written.
   - **Call `get_block_schema`** (or read `kibinotes://schema/blocks` / `GET /api/schema/blocks`) before authoring complex blocks.
   - **Always prefer `mutate_blocks`** (`append`, `insert` before/after/inside `blockId`, `update` by `blockId`, `delete` by `blockId`) when editing an existing document so untouched blocks and custom elements (`pageLink`, `callout`, `childPages`, `database`, `columnList`) are preserved losslessly.
   - Use full-replacement `update_document` only when replacing an entire page intentionally, or when updating metadata (`title`, `icon`, `fullWidth`, or row `properties`).
4. **Inline Databases & Row Pages:**
   - Databases are always **inline**, anchored to a host document (`documentId`) and rendered by a `{ "type": "database", "props": { "databaseId": "<uuid>" } }` block.
   - Every database row is a **real document** (`parentId = hostDocumentId`, `databaseId = database.id`) with both structured `properties` and a full BlockNote page body.
   - You can read a row's full content and schema with `get_document` (which returns `databaseId`, `properties`, `databaseContext`, and `blocks`) and edit its page body with `mutate_blocks`.
   - Database rows **cannot be moved** in the page tree (`move_document` rejects them); reorder them via `update_database_row` (`position`).
   - Views support three layouts: **`table`**, **`board`** (Kanban grouped by a `select` property), and **`list`**. Every database keeps at least one view (deleting the last view is rejected).
5. **Trash (Soft Delete & 30-Day Retention):**
   - `delete_document`, `delete_database`, and `delete_database_row` **soft-delete** items into Trash (auto-purged after 30 days) and remove them from FTS5 search.
   - `restore_document` restores a trashed page and its descendants. If a restored row's database was deleted, it safely detaches into a regular page under `rootDocumentId`.

---

## 2. Working with Inline Databases

### Property Types & Value Shapes
Row values live in a flat `properties` map keyed by **`propertyId`** (never by property name!). Always inspect `get_database` first to read property IDs and select option IDs:

| Property `type` | Value Shape in `properties[propertyId]` | Config Shape (`config`) |
|---|---|---|
| `text` | `"string"` | `{}` |
| `number` | `42` or `3.5` (JSON number) | `{}` |
| `checkbox` | `true` or `false` | `{}` |
| `select` | `"<option-id>"` | `{ "options": [{ "id", "label", "color" }] }` |
| `multi_select` | `["<option-id>", ...]` | `{ "options": [{ "id", "label", "color" }] }` |
| `date` | `"YYYY-MM-DD"` | `{}` |
| `url` | `"https://..."` | `{}` |

- **Clearing a property:** Pass `null` for that `propertyId` in `update_database_row` or `update_document` (`{ "properties": { "<propId>": null } }`). Omitted keys remain untouched.
- **Select / Multi-select colors:** `gray`, `brown`, `red`, `orange`, `yellow`, `green`, `blue`, `purple`, `pink`.
- **Creating a database via MCP:** `create_database` creates starter `Status` (`To Do` / `In Progress` / `Done`) and `Tags` properties, an initial view (`table`, `board`, or `list`), and **automatically appends** a `database` block to `documentId` unless `embedInDocument: false` is passed.
  - Via REST `POST /api/workspaces/:workspaceId/databases`, `embedInDocument` defaults to `false` (pass `"embedInDocument": true` if you want the server to append the block automatically).

---

## 3. Common Workflows

### A. Find & Read Notes
1. `list_workspaces` → pick `workspaceId` (and note `rootDocumentId`).
2. `search_documents(workspaceId, query)` for keyword lookup (matches both regular pages and database rows), OR `list_documents(workspaceId)` to inspect the full page tree.
3. `get_document(workspaceId, documentId)` to read blocks with their stable `id`s.

### B. Edit an Existing Page Safely
1. Call `get_document` to inspect current block `id`s.
2. Call `mutate_blocks`:
   - Add content to the end: `action: "append"`, `blocks: [...]`.
   - Insert relative to an existing block: `action: "insert"`, `blockId: "<id>"`, `placement: "before" | "after" | "inside"`, `blocks: [...]`.
   - Update one block in place: `action: "update"`, `blockId: "<id>"`, `block: { ... }` (omitting `children` preserves existing child blocks).
   - Remove one block: `action: "delete"`, `blockId: "<id>"`.

### C. Add or Update a Task in an Existing Database
1. `list_databases(workspaceId)` (optionally filtered by `documentId`) → get `databaseId`.
2. `get_database(workspaceId, databaseId)` → read `properties` to map column names (e.g., `Status`, `Priority`, `Due`) to their `propertyId` and `config.options[].id`.
3. `create_database_row(workspaceId, databaseId, { title, icon, properties, blocks })` to add a new item with both structured properties and rich page content in one call.
4. `update_database_row(workspaceId, databaseId, rowId, { title, properties, position })` to update status, fields, or Kanban/table order.

### D. Link Between Pages & Use Icons
- **Internal page link pill** inside any paragraph/list `content` array:
  ```json
  { "type": "pageLink", "props": { "docId": "<target-doc-uuid>", "label": "", "showIcon": true, "fallbackTitle": "Target Title" } }
  ```
- **Icon tokens** (`icon` on documents, database rows, or workspaces):
  - Native emoji: `emoji:<hex-codepoints>` (e.g. `emoji:1f680` for 🚀)
  - Lucide vector: `lucide:<name>` or `lucide:<name>:<color>` (e.g. `lucide:server:blue`)
  - Fluent color emoji: `fluent:<name>`
  - Tech/hardware/logos: `streamline:<name>`, `logos:<name>`
  - Custom uploaded image: `upload:<upload-uuid>` (must reference an inline-safe image uploaded to the same workspace via `POST /api/workspaces/:workspaceId/uploads?kind=icon`)

---

## 4. Access Scoping & Permissions

API/MCP keys (`Authorization: Bearer kbn_...`) are scoped by:
- **Service:** `allowApi` (REST `/api/*`), `allowMcp` (MCP `/mcp`), or both.
- **Permission:** `read` (read-only; write tools are hidden from `tools/list` and write REST methods return `403`) or `write`.
- **Workspaces:** either specific `workspaceIds` or `allWorkspaces: true` (required for `create_workspace`).
- **Session-only actions:** Password changes, API key management, and account deletion are browser-session-only and unavailable to Bearer keys.
