package databases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"kibinotes/internal/blocks"
	"kibinotes/internal/events"
	"kibinotes/internal/uploads"

	"github.com/google/uuid"
)

var (
	ErrWorkspaceNotFound = errors.New("workspace not found")
	ErrDocumentNotFound  = errors.New("host document not found")
	ErrNotFound          = errors.New("database not found")
	ErrPropertyNotFound  = errors.New("property not found")
	ErrViewNotFound      = errors.New("view not found")
	ErrRowNotFound       = errors.New("row not found")
	ErrLastView          = errors.New("cannot delete the last remaining view")
	ErrInvalidInput      = errors.New("invalid database input")
)

var validPropertyTypes = map[string]bool{
	"text":         true,
	"number":       true,
	"checkbox":     true,
	"select":       true,
	"multi_select": true,
	"date":         true,
	"url":          true,
}

var validViewTypes = map[string]bool{
	"table": true,
	"list":  true,
	"board": true,
}

type Database struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	DocumentID  string `json:"documentId"`
	Title       string `json:"title"`
	ShowTitle   bool   `json:"showTitle"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type DatabaseSummary struct {
	Database
	RowCount int `json:"rowCount"`
}

type Property struct {
	ID         string          `json:"id"`
	DatabaseID string          `json:"databaseId"`
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Config     json.RawMessage `json:"config"`
	Position   int             `json:"position"`
	CreatedAt  string          `json:"createdAt"`
	UpdatedAt  string          `json:"updatedAt"`
}

type View struct {
	ID         string          `json:"id"`
	DatabaseID string          `json:"databaseId"`
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Config     json.RawMessage `json:"config"`
	Position   int             `json:"position"`
	CreatedAt  string          `json:"createdAt"`
	UpdatedAt  string          `json:"updatedAt"`
}

type Row struct {
	ID         string         `json:"id"`
	DatabaseID string         `json:"databaseId"`
	Title      string         `json:"title"`
	Icon       string         `json:"icon"`
	Position   int            `json:"position"`
	Properties map[string]any `json:"properties"`
	CreatedAt  string         `json:"createdAt"`
	UpdatedAt  string         `json:"updatedAt"`
}

type Detail struct {
	Database   Database   `json:"database"`
	Properties []Property `json:"properties"`
	Views      []View     `json:"views"`
	Rows       []Row      `json:"rows"`
}

type CreateInput struct {
	DocumentID      string
	Title           string
	InitialViewType string
	ShowTitle       *bool
}

type UpdateInput struct {
	Title     *string
	ShowTitle *bool
}

type CreatePropertyInput struct {
	Name   string
	Type   string
	Config json.RawMessage
}

type UpdatePropertyInput struct {
	Name   *string
	Type   *string
	Config json.RawMessage
}

type CreateViewInput struct {
	Name   string
	Type   string
	Config json.RawMessage
}

type UpdateViewInput struct {
	Name   *string
	Type   *string
	Config json.RawMessage
}

type CreateRowInput struct {
	Title       string
	Icon        string
	Properties  map[string]any
	ContentJSON string
	ContentText *string
}

type UpdateRowInput struct {
	Title      *string
	Icon       *string
	Properties map[string]any
	Position   *int
}

type Repository struct {
	db     *sql.DB
	events events.Publisher
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) SetEventPublisher(pub events.Publisher) {
	r.events = pub
}

func (r *Repository) publish(ctx context.Context, evt events.Event) {
	if r.events != nil {
		r.events.Publish(ctx, evt)
	}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func verifyWorkspaceOwner(ctx context.Context, q querier, userID, workspaceID string) error {
	var exists int
	err := q.QueryRowContext(
		ctx,
		`SELECT 1 FROM workspace_members WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, userID,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWorkspaceNotFound
	}
	return err
}

func verifyActiveDatabase(ctx context.Context, q querier, workspaceID, databaseID string) (Database, error) {
	var d Database
	var showTitle int
	err := q.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, document_id, title, show_title, created_at, updated_at
		 FROM databases
		 WHERE id = ? AND workspace_id = ? AND deleted_at IS NULL`,
		databaseID, workspaceID,
	).Scan(&d.ID, &d.WorkspaceID, &d.DocumentID, &d.Title, &showTitle, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Database{}, ErrNotFound
	}
	if err != nil {
		return Database{}, fmt.Errorf("load database: %w", err)
	}
	d.ShowTitle = showTitle == 1
	return d, nil
}

func (r *Repository) Create(ctx context.Context, ownerID, workspaceID string, input CreateInput) (Detail, error) {
	docID := strings.TrimSpace(input.DocumentID)
	if docID == "" {
		return Detail{}, fmt.Errorf("%w: documentId is required", ErrInvalidInput)
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = "Untitled database"
	}
	if len(title) > 120 {
		return Detail{}, fmt.Errorf("%w: title is too long", ErrInvalidInput)
	}
	viewType := strings.ToLower(strings.TrimSpace(input.InitialViewType))
	if viewType == "" {
		viewType = "table"
	}
	if !validViewTypes[viewType] {
		return Detail{}, fmt.Errorf("%w: unsupported view type %q", ErrInvalidInput, viewType)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Detail{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return Detail{}, err
	}

	var hostExists int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT 1 FROM documents WHERE id = ? AND workspace_id = ? AND deleted_at IS NULL`,
		docID, workspaceID,
	).Scan(&hostExists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Detail{}, ErrDocumentNotFound
		}
		return Detail{}, err
	}

	showTitleInt := 1
	if input.ShowTitle != nil && !*input.ShowTitle {
		showTitleInt = 0
	}

	dbID := uuid.NewString()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO databases (id, workspace_id, document_id, title, show_title) VALUES (?, ?, ?, ?, ?)`,
		dbID, workspaceID, docID, title, showTitleInt,
	); err != nil {
		return Detail{}, fmt.Errorf("insert database: %w", err)
	}

	statusPropID := uuid.NewString()
	statusCfg, _ := json.Marshal(map[string]any{
		"options": []map[string]string{
			{"id": uuid.NewString(), "label": "To Do", "color": "gray"},
			{"id": uuid.NewString(), "label": "In Progress", "color": "blue"},
			{"id": uuid.NewString(), "label": "Done", "color": "green"},
		},
	})
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO database_properties (id, database_id, name, type, config_json, position)
		 VALUES (?, ?, 'Status', 'select', ?, 0)`,
		statusPropID, dbID, string(statusCfg),
	); err != nil {
		return Detail{}, fmt.Errorf("insert default status property: %w", err)
	}

	tagsPropID := uuid.NewString()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO database_properties (id, database_id, name, type, config_json, position)
		 VALUES (?, ?, 'Tags', 'multi_select', '{"options":[]}', 1)`,
		tagsPropID, dbID,
	); err != nil {
		return Detail{}, fmt.Errorf("insert default tags property: %w", err)
	}

	viewID := uuid.NewString()
	viewName := defaultViewName(viewType)
	viewCfg, _ := json.Marshal(map[string]any{
		"visiblePropertyIds": []string{statusPropID, tagsPropID},
		"filters":            []any{},
		"sorts":              []any{},
		"groupByPropertyId":  statusPropID,
	})
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO database_views (id, database_id, name, type, config_json, position)
		 VALUES (?, ?, ?, ?, ?, 0)`,
		viewID, dbID, viewName, viewType, string(viewCfg),
	); err != nil {
		return Detail{}, fmt.Errorf("insert default view: %w", err)
	}

	detail, err := loadDetail(ctx, tx, workspaceID, dbID)
	if err != nil {
		return Detail{}, err
	}
	if err := tx.Commit(); err != nil {
		return Detail{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  dbID,
		DocumentID:  docID,
	})
	return detail, nil
}

func (r *Repository) List(ctx context.Context, ownerID, workspaceID, documentID string) ([]DatabaseSummary, error) {
	if err := verifyWorkspaceOwner(ctx, r.db, ownerID, workspaceID); err != nil {
		return nil, err
	}

	docFilter := strings.TrimSpace(documentID)
	var (
		rows *sql.Rows
		err  error
	)
	if docFilter != "" {
		rows, err = r.db.QueryContext(
			ctx,
			`SELECT d.id, d.workspace_id, d.document_id, d.title, d.show_title, d.created_at, d.updated_at,
			        (SELECT COUNT(*) FROM documents r WHERE r.workspace_id = d.workspace_id AND r.database_id = d.id AND r.deleted_at IS NULL)
			 FROM databases d
			 JOIN documents host ON host.id = d.document_id AND host.workspace_id = d.workspace_id
			 WHERE d.workspace_id = ? AND d.document_id = ? AND d.deleted_at IS NULL AND host.deleted_at IS NULL
			 ORDER BY d.created_at ASC, d.id ASC`,
			workspaceID, docFilter,
		)
	} else {
		rows, err = r.db.QueryContext(
			ctx,
			`SELECT d.id, d.workspace_id, d.document_id, d.title, d.show_title, d.created_at, d.updated_at,
			        (SELECT COUNT(*) FROM documents r WHERE r.workspace_id = d.workspace_id AND r.database_id = d.id AND r.deleted_at IS NULL)
			 FROM databases d
			 JOIN documents host ON host.id = d.document_id AND host.workspace_id = d.workspace_id
			 WHERE d.workspace_id = ? AND d.deleted_at IS NULL AND host.deleted_at IS NULL
			 ORDER BY d.created_at ASC, d.id ASC`,
			workspaceID,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	defer rows.Close()

	out := make([]DatabaseSummary, 0)
	for rows.Next() {
		var item DatabaseSummary
		var showTitle int
		if err := rows.Scan(
			&item.ID, &item.WorkspaceID, &item.DocumentID, &item.Title,
			&showTitle, &item.CreatedAt, &item.UpdatedAt, &item.RowCount,
		); err != nil {
			return nil, fmt.Errorf("scan database summary: %w", err)
		}
		item.ShowTitle = showTitle == 1
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) Get(ctx context.Context, ownerID, workspaceID, databaseID string) (Detail, error) {
	if err := verifyWorkspaceOwner(ctx, r.db, ownerID, workspaceID); err != nil {
		return Detail{}, err
	}
	return loadDetail(ctx, r.db, workspaceID, databaseID)
}

func (r *Repository) Update(ctx context.Context, ownerID, workspaceID, databaseID string, input UpdateInput) (Database, error) {
	if input.Title == nil && input.ShowTitle == nil {
		return Database{}, ErrInvalidInput
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Database{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return Database{}, err
	}
	current, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID)
	if err != nil {
		return Database{}, err
	}

	title := current.Title
	if input.Title != nil {
		trimmed := strings.TrimSpace(*input.Title)
		if trimmed == "" {
			trimmed = "Untitled database"
		}
		if len(trimmed) > 120 {
			return Database{}, fmt.Errorf("%w: title is too long", ErrInvalidInput)
		}
		title = trimmed
	}

	showTitle := current.ShowTitle
	if input.ShowTitle != nil {
		showTitle = *input.ShowTitle
	}
	showTitleInt := 0
	if showTitle {
		showTitleInt = 1
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE databases SET title = ?, show_title = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND workspace_id = ?`,
		title, showTitleInt, databaseID, workspaceID,
	); err != nil {
		return Database{}, fmt.Errorf("update database: %w", err)
	}

	updated, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID)
	if err != nil {
		return Database{}, err
	}
	if err := tx.Commit(); err != nil {
		return Database{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
		DocumentID:  updated.DocumentID,
	})
	return updated, nil
}

// Delete soft-deletes a database and moves all its active rows into Trash.
func (r *Repository) Delete(ctx context.Context, ownerID, workspaceID, databaseID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339)

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM documents_fts WHERE doc_id IN (
			SELECT id FROM documents WHERE workspace_id = ? AND database_id = ?
		)`,
		workspaceID, databaseID,
	); err != nil {
		return fmt.Errorf("remove database rows from fts: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE documents SET deleted_at = ?, version = version + 1, updated_at = CURRENT_TIMESTAMP
		 WHERE workspace_id = ? AND database_id = ? AND deleted_at IS NULL`,
		now, workspaceID, databaseID,
	); err != nil {
		return fmt.Errorf("soft delete database rows: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE databases SET deleted_at = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND workspace_id = ?`,
		now, databaseID, workspaceID,
	); err != nil {
		return fmt.Errorf("soft delete database: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	r.publish(ctx, events.Event{
		Type:        events.TypeTrashChanged,
		WorkspaceID: workspaceID,
	})
	return nil
}

func (r *Repository) CreateProperty(ctx context.Context, ownerID, workspaceID, databaseID string, input CreatePropertyInput) (Property, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 80 {
		return Property{}, fmt.Errorf("%w: property name must be 1-80 characters", ErrInvalidInput)
	}
	propType := strings.ToLower(strings.TrimSpace(input.Type))
	if !validPropertyTypes[propType] {
		return Property{}, fmt.Errorf("%w: unsupported property type %q", ErrInvalidInput, propType)
	}
	cfgStr, err := normalizeConfigJSON(input.Config, defaultPropertyConfig(propType))
	if err != nil {
		return Property{}, err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Property{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return Property{}, err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return Property{}, err
	}

	var nextPos int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(position), -1) + 1 FROM database_properties WHERE database_id = ?`,
		databaseID,
	).Scan(&nextPos); err != nil {
		return Property{}, err
	}

	propID := uuid.NewString()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO database_properties (id, database_id, name, type, config_json, position)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		propID, databaseID, name, propType, cfgStr, nextPos,
	); err != nil {
		return Property{}, fmt.Errorf("insert property: %w", err)
	}

	// Make the new property visible by default in existing views of this database.
	views, err := loadViews(ctx, tx, databaseID)
	if err != nil {
		return Property{}, err
	}
	for _, v := range views {
		var cfg map[string]any
		if err := json.Unmarshal(v.Config, &cfg); err != nil || cfg == nil {
			cfg = map[string]any{}
		}
		var vis []string
		if raw, ok := cfg["visiblePropertyIds"].([]any); ok {
			for _, item := range raw {
				if s, ok := item.(string); ok {
					vis = append(vis, s)
				}
			}
		}
		vis = append(vis, propID)
		cfg["visiblePropertyIds"] = vis
		if propType == "select" {
			if gb, _ := cfg["groupByPropertyId"].(string); strings.TrimSpace(gb) == "" {
				cfg["groupByPropertyId"] = propID
			}
		}
		updatedCfg, err := json.Marshal(cfg)
		if err != nil {
			continue
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE database_views SET config_json = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			string(updatedCfg), v.ID,
		); err != nil {
			return Property{}, fmt.Errorf("update view visibility for new property: %w", err)
		}
	}

	prop, err := loadProperty(ctx, tx, databaseID, propID)
	if err != nil {
		return Property{}, err
	}
	if err := tx.Commit(); err != nil {
		return Property{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	return prop, nil
}

func (r *Repository) UpdateProperty(ctx context.Context, ownerID, workspaceID, databaseID, propertyID string, input UpdatePropertyInput) (Property, error) {
	if input.Name == nil && input.Type == nil && len(strings.TrimSpace(string(input.Config))) == 0 {
		return Property{}, ErrInvalidInput
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Property{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return Property{}, err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return Property{}, err
	}

	current, err := loadProperty(ctx, tx, databaseID, propertyID)
	if err != nil {
		return Property{}, err
	}

	name := current.Name
	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if trimmed == "" || len(trimmed) > 80 {
			return Property{}, fmt.Errorf("%w: property name must be 1-80 characters", ErrInvalidInput)
		}
		name = trimmed
	}

	propType := current.Type
	if input.Type != nil {
		nextType := strings.ToLower(strings.TrimSpace(*input.Type))
		if !validPropertyTypes[nextType] {
			return Property{}, fmt.Errorf("%w: unsupported property type %q", ErrInvalidInput, nextType)
		}
		propType = nextType
	}

	cfgStr := string(current.Config)
	if len(strings.TrimSpace(string(input.Config))) > 0 {
		normalized, err := normalizeConfigJSON(input.Config, defaultPropertyConfig(propType))
		if err != nil {
			return Property{}, err
		}
		cfgStr = normalized
	} else if propType != current.Type {
		cfgStr = defaultPropertyConfig(propType)
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE database_properties
		 SET name = ?, type = ?, config_json = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND database_id = ?`,
		name, propType, cfgStr, propertyID, databaseID,
	); err != nil {
		return Property{}, fmt.Errorf("update property: %w", err)
	}

	updated, err := loadProperty(ctx, tx, databaseID, propertyID)
	if err != nil {
		return Property{}, err
	}
	if err := tx.Commit(); err != nil {
		return Property{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	return updated, nil
}

func (r *Repository) DeleteProperty(ctx context.Context, ownerID, workspaceID, databaseID, propertyID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return err
	}

	res, err := tx.ExecContext(
		ctx,
		`DELETE FROM database_properties WHERE id = ? AND database_id = ?`,
		propertyID, databaseID,
	)
	if err != nil {
		return fmt.Errorf("delete property: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrPropertyNotFound
	}

	remaining, err := loadProperties(ctx, tx, databaseID)
	if err != nil {
		return err
	}
	for idx, p := range remaining {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE database_properties SET position = ? WHERE id = ?`,
			idx, p.ID,
		); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	return nil
}

func (r *Repository) ReorderProperties(ctx context.Context, ownerID, workspaceID, databaseID string, orderedIDs []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return err
	}

	existing, err := loadProperties(ctx, tx, databaseID)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(existing))
	existingSet := make(map[string]bool, len(existing))
	for _, p := range existing {
		existingSet[p.ID] = true
	}

	finalOrder := make([]string, 0, len(existing))
	for _, id := range orderedIDs {
		if existingSet[id] && !seen[id] {
			seen[id] = true
			finalOrder = append(finalOrder, id)
		}
	}
	for _, p := range existing {
		if !seen[p.ID] {
			finalOrder = append(finalOrder, p.ID)
		}
	}

	for idx, id := range finalOrder {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE database_properties SET position = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND database_id = ?`,
			idx, id, databaseID,
		); err != nil {
			return fmt.Errorf("reorder property: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	return nil
}

func (r *Repository) CreateView(ctx context.Context, ownerID, workspaceID, databaseID string, input CreateViewInput) (View, error) {
	viewType := strings.ToLower(strings.TrimSpace(input.Type))
	if !validViewTypes[viewType] {
		return View{}, fmt.Errorf("%w: unsupported view type %q", ErrInvalidInput, viewType)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = defaultViewName(viewType)
	}
	if len(name) > 80 {
		return View{}, fmt.Errorf("%w: view name is too long", ErrInvalidInput)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return View{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return View{}, err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return View{}, err
	}

	props, err := loadProperties(ctx, tx, databaseID)
	if err != nil {
		return View{}, err
	}
	vis := make([]string, 0, len(props))
	firstSelectID := ""
	for _, p := range props {
		vis = append(vis, p.ID)
		if firstSelectID == "" && p.Type == "select" {
			firstSelectID = p.ID
		}
	}
	defaultCfgBytes, _ := json.Marshal(map[string]any{
		"visiblePropertyIds": vis,
		"filters":            []any{},
		"sorts":              []any{},
		"groupByPropertyId":  firstSelectID,
	})

	cfgStr, err := normalizeConfigJSON(input.Config, string(defaultCfgBytes))
	if err != nil {
		return View{}, err
	}

	var nextPos int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(position), -1) + 1 FROM database_views WHERE database_id = ?`,
		databaseID,
	).Scan(&nextPos); err != nil {
		return View{}, err
	}

	viewID := uuid.NewString()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO database_views (id, database_id, name, type, config_json, position)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		viewID, databaseID, name, viewType, cfgStr, nextPos,
	); err != nil {
		return View{}, fmt.Errorf("insert view: %w", err)
	}

	view, err := loadView(ctx, tx, databaseID, viewID)
	if err != nil {
		return View{}, err
	}
	if err := tx.Commit(); err != nil {
		return View{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	return view, nil
}

func (r *Repository) UpdateView(ctx context.Context, ownerID, workspaceID, databaseID, viewID string, input UpdateViewInput) (View, error) {
	if input.Name == nil && input.Type == nil && len(strings.TrimSpace(string(input.Config))) == 0 {
		return View{}, ErrInvalidInput
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return View{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return View{}, err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return View{}, err
	}

	current, err := loadView(ctx, tx, databaseID, viewID)
	if err != nil {
		return View{}, err
	}

	name := current.Name
	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if trimmed == "" || len(trimmed) > 80 {
			return View{}, fmt.Errorf("%w: view name must be 1-80 characters", ErrInvalidInput)
		}
		name = trimmed
	}

	viewType := current.Type
	if input.Type != nil {
		nextType := strings.ToLower(strings.TrimSpace(*input.Type))
		if !validViewTypes[nextType] {
			return View{}, fmt.Errorf("%w: unsupported view type %q", ErrInvalidInput, nextType)
		}
		viewType = nextType
	}

	cfgStr := string(current.Config)
	if len(strings.TrimSpace(string(input.Config))) > 0 {
		normalized, err := normalizeConfigJSON(input.Config, "{}")
		if err != nil {
			return View{}, err
		}
		cfgStr = normalized
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE database_views
		 SET name = ?, type = ?, config_json = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND database_id = ?`,
		name, viewType, cfgStr, viewID, databaseID,
	); err != nil {
		return View{}, fmt.Errorf("update view: %w", err)
	}

	updated, err := loadView(ctx, tx, databaseID, viewID)
	if err != nil {
		return View{}, err
	}
	if err := tx.Commit(); err != nil {
		return View{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	return updated, nil
}

func (r *Repository) DeleteView(ctx context.Context, ownerID, workspaceID, databaseID, viewID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return err
	}

	var count int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM database_views WHERE database_id = ?`,
		databaseID,
	).Scan(&count); err != nil {
		return err
	}
	if count <= 1 {
		return ErrLastView
	}

	res, err := tx.ExecContext(
		ctx,
		`DELETE FROM database_views WHERE id = ? AND database_id = ?`,
		viewID, databaseID,
	)
	if err != nil {
		return fmt.Errorf("delete view: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrViewNotFound
	}

	remaining, err := loadViews(ctx, tx, databaseID)
	if err != nil {
		return err
	}
	for idx, v := range remaining {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE database_views SET position = ? WHERE id = ?`,
			idx, v.ID,
		); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
	})
	return nil
}

func (r *Repository) CreateRow(ctx context.Context, ownerID, workspaceID, databaseID string, input CreateRowInput) (Row, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = "Untitled"
	}
	if len(title) > 200 {
		return Row{}, fmt.Errorf("%w: title is too long", ErrInvalidInput)
	}
	icon := strings.TrimSpace(input.Icon)
	if !isValidIconName(icon) {
		return Row{}, fmt.Errorf("%w: invalid icon", ErrInvalidInput)
	}

	propsMap := make(map[string]any)
	for k, v := range input.Properties {
		if v != nil {
			propsMap[k] = v
		}
	}
	propsBytes, err := json.Marshal(propsMap)
	if err != nil {
		return Row{}, fmt.Errorf("%w: invalid properties", ErrInvalidInput)
	}

	contentJSON := "[]"
	contentText := ""
	if strings.TrimSpace(input.ContentJSON) != "" {
		normalized, extracted, err := blocks.Normalize([]byte(input.ContentJSON))
		if err != nil {
			return Row{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		contentJSON = normalized
		contentText = extracted
	}
	if input.ContentText != nil {
		contentText = *input.ContentText
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Row{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return Row{}, err
	}
	if err := uploads.ValidateWorkspaceIconReference(ctx, tx, workspaceID, icon); err != nil {
		if errors.Is(err, uploads.ErrNotFound) || errors.Is(err, uploads.ErrInvalidImage) {
			return Row{}, fmt.Errorf("%w: invalid icon", ErrInvalidInput)
		}
		return Row{}, err
	}
	d, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID)
	if err != nil {
		return Row{}, err
	}

	var nextPos int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(position), -1) + 1 FROM documents WHERE workspace_id = ? AND database_id = ? AND deleted_at IS NULL`,
		workspaceID, databaseID,
	).Scan(&nextPos); err != nil {
		return Row{}, err
	}

	rowID := uuid.NewString()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO documents (id, workspace_id, parent_id, is_root, title, icon, database_id, properties_json, content_json, content_text, position)
		 VALUES (?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?)`,
		rowID, workspaceID, d.DocumentID, title, icon, databaseID, string(propsBytes), contentJSON, contentText, nextPos,
	); err != nil {
		return Row{}, fmt.Errorf("insert database row: %w", err)
	}

	row, err := loadRow(ctx, tx, workspaceID, databaseID, rowID)
	if err != nil {
		return Row{}, err
	}
	if err := tx.Commit(); err != nil {
		return Row{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
		DocumentID:  row.ID,
	})
	return row, nil
}

func (r *Repository) UpdateRow(ctx context.Context, ownerID, workspaceID, databaseID, rowID string, input UpdateRowInput) (Row, error) {
	if input.Title == nil && input.Icon == nil && input.Properties == nil && input.Position == nil {
		return Row{}, ErrInvalidInput
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Row{}, err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return Row{}, err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return Row{}, err
	}

	current, err := loadRow(ctx, tx, workspaceID, databaseID, rowID)
	if err != nil {
		return Row{}, err
	}

	title := current.Title
	if input.Title != nil {
		trimmed := strings.TrimSpace(*input.Title)
		if len(trimmed) > 200 {
			return Row{}, fmt.Errorf("%w: title is too long", ErrInvalidInput)
		}
		if trimmed == "" {
			trimmed = "Untitled"
		}
		title = trimmed
	}

	icon := current.Icon
	if input.Icon != nil {
		trimmed := strings.TrimSpace(*input.Icon)
		if !isValidIconName(trimmed) {
			return Row{}, fmt.Errorf("%w: invalid icon", ErrInvalidInput)
		}
		if err := uploads.ValidateWorkspaceIconReference(ctx, tx, workspaceID, trimmed); err != nil {
			if errors.Is(err, uploads.ErrNotFound) || errors.Is(err, uploads.ErrInvalidImage) {
				return Row{}, fmt.Errorf("%w: invalid icon", ErrInvalidInput)
			}
			return Row{}, err
		}
		icon = trimmed
	}

	propsMap := make(map[string]any, len(current.Properties))
	for k, v := range current.Properties {
		propsMap[k] = v
	}
	if input.Properties != nil {
		for k, v := range input.Properties {
			if v == nil {
				delete(propsMap, k)
			} else {
				propsMap[k] = v
			}
		}
	}
	propsBytes, err := json.Marshal(propsMap)
	if err != nil {
		return Row{}, fmt.Errorf("%w: invalid properties", ErrInvalidInput)
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE documents
		 SET title = ?, icon = ?, properties_json = ?, version = version + 1, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND workspace_id = ? AND database_id = ?`,
		title, icon, string(propsBytes), rowID, workspaceID, databaseID,
	); err != nil {
		return Row{}, fmt.Errorf("update database row: %w", err)
	}

	if input.Position != nil {
		otherRows, err := listActiveRowIDsExcluding(ctx, tx, workspaceID, databaseID, rowID)
		if err != nil {
			return Row{}, err
		}
		pos := *input.Position
		if pos < 0 {
			pos = 0
		}
		if pos > len(otherRows) {
			pos = len(otherRows)
		}
		reordered := make([]string, 0, len(otherRows)+1)
		reordered = append(reordered, otherRows[:pos]...)
		reordered = append(reordered, rowID)
		reordered = append(reordered, otherRows[pos:]...)
		for idx, id := range reordered {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE documents SET position = ? WHERE id = ? AND workspace_id = ?`,
				idx, id, workspaceID,
			); err != nil {
				return Row{}, fmt.Errorf("reorder database rows: %w", err)
			}
		}
	}

	updated, err := loadRow(ctx, tx, workspaceID, databaseID, rowID)
	if err != nil {
		return Row{}, err
	}
	var rowVersion int
	_ = tx.QueryRowContext(ctx, `SELECT version FROM documents WHERE id = ? AND workspace_id = ?`, rowID, workspaceID).Scan(&rowVersion)

	if err := tx.Commit(); err != nil {
		return Row{}, err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
		DocumentID:  rowID,
		Version:     rowVersion,
	})
	r.publish(ctx, events.Event{
		Type:        events.TypeDocumentUpdated,
		WorkspaceID: workspaceID,
		DocumentID:  rowID,
		Version:     rowVersion,
	})
	return updated, nil
}

// DeleteRow soft-deletes a single row document inside a database into Trash and re-indexes remaining rows.
func (r *Repository) DeleteRow(ctx context.Context, ownerID, workspaceID, databaseID, rowID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := verifyWorkspaceOwner(ctx, tx, ownerID, workspaceID); err != nil {
		return err
	}
	if _, err := verifyActiveDatabase(ctx, tx, workspaceID, databaseID); err != nil {
		return err
	}
	if _, err := loadRow(ctx, tx, workspaceID, databaseID, rowID); err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339)

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM documents_fts WHERE doc_id = ?`,
		rowID,
	); err != nil {
		return fmt.Errorf("remove deleted row from fts: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE documents SET deleted_at = ?, version = version + 1, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND workspace_id = ? AND database_id = ? AND deleted_at IS NULL`,
		now, rowID, workspaceID, databaseID,
	); err != nil {
		return fmt.Errorf("soft delete row: %w", err)
	}

	remaining, err := listActiveRowIDsExcluding(ctx, tx, workspaceID, databaseID, "")
	if err != nil {
		return err
	}
	for idx, id := range remaining {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE documents SET position = ? WHERE id = ? AND workspace_id = ?`,
			idx, id, workspaceID,
		); err != nil {
			return fmt.Errorf("reindex remaining rows: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.publish(ctx, events.Event{
		Type:        events.TypeDatabaseUpdated,
		WorkspaceID: workspaceID,
		DatabaseID:  databaseID,
		DocumentID:  rowID,
	})
	r.publish(ctx, events.Event{
		Type:        events.TypeDocumentDeleted,
		WorkspaceID: workspaceID,
		DocumentID:  rowID,
	})
	return nil
}

func loadDetail(ctx context.Context, q querier, workspaceID, databaseID string) (Detail, error) {
	d, err := verifyActiveDatabase(ctx, q, workspaceID, databaseID)
	if err != nil {
		return Detail{}, err
	}
	props, err := loadProperties(ctx, q, databaseID)
	if err != nil {
		return Detail{}, err
	}
	views, err := loadViews(ctx, q, databaseID)
	if err != nil {
		return Detail{}, err
	}
	rows, err := loadRows(ctx, q, workspaceID, databaseID)
	if err != nil {
		return Detail{}, err
	}
	return Detail{
		Database:   d,
		Properties: props,
		Views:      views,
		Rows:       rows,
	}, nil
}

func loadProperties(ctx context.Context, q querier, databaseID string) ([]Property, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT id, database_id, name, type, config_json, position, created_at, updated_at
		 FROM database_properties
		 WHERE database_id = ?
		 ORDER BY position ASC, created_at ASC, id ASC`,
		databaseID,
	)
	if err != nil {
		return nil, fmt.Errorf("list database properties: %w", err)
	}
	defer rows.Close()

	out := make([]Property, 0)
	for rows.Next() {
		var p Property
		var cfg string
		if err := rows.Scan(&p.ID, &p.DatabaseID, &p.Name, &p.Type, &cfg, &p.Position, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan property: %w", err)
		}
		if strings.TrimSpace(cfg) == "" {
			cfg = "{}"
		}
		p.Config = json.RawMessage(cfg)
		out = append(out, p)
	}
	return out, rows.Err()
}

func loadProperty(ctx context.Context, q querier, databaseID, propertyID string) (Property, error) {
	var p Property
	var cfg string
	err := q.QueryRowContext(
		ctx,
		`SELECT id, database_id, name, type, config_json, position, created_at, updated_at
		 FROM database_properties
		 WHERE id = ? AND database_id = ?`,
		propertyID, databaseID,
	).Scan(&p.ID, &p.DatabaseID, &p.Name, &p.Type, &cfg, &p.Position, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Property{}, ErrPropertyNotFound
	}
	if err != nil {
		return Property{}, fmt.Errorf("load property: %w", err)
	}
	if strings.TrimSpace(cfg) == "" {
		cfg = "{}"
	}
	p.Config = json.RawMessage(cfg)
	return p, nil
}

func loadViews(ctx context.Context, q querier, databaseID string) ([]View, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT id, database_id, name, type, config_json, position, created_at, updated_at
		 FROM database_views
		 WHERE database_id = ?
		 ORDER BY position ASC, created_at ASC, id ASC`,
		databaseID,
	)
	if err != nil {
		return nil, fmt.Errorf("list database views: %w", err)
	}
	defer rows.Close()

	out := make([]View, 0)
	for rows.Next() {
		var v View
		var cfg string
		if err := rows.Scan(&v.ID, &v.DatabaseID, &v.Name, &v.Type, &cfg, &v.Position, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan view: %w", err)
		}
		if strings.TrimSpace(cfg) == "" {
			cfg = "{}"
		}
		v.Config = json.RawMessage(cfg)
		out = append(out, v)
	}
	return out, rows.Err()
}

func loadView(ctx context.Context, q querier, databaseID, viewID string) (View, error) {
	var v View
	var cfg string
	err := q.QueryRowContext(
		ctx,
		`SELECT id, database_id, name, type, config_json, position, created_at, updated_at
		 FROM database_views
		 WHERE id = ? AND database_id = ?`,
		viewID, databaseID,
	).Scan(&v.ID, &v.DatabaseID, &v.Name, &v.Type, &cfg, &v.Position, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return View{}, ErrViewNotFound
	}
	if err != nil {
		return View{}, fmt.Errorf("load view: %w", err)
	}
	if strings.TrimSpace(cfg) == "" {
		cfg = "{}"
	}
	v.Config = json.RawMessage(cfg)
	return v, nil
}

func loadRows(ctx context.Context, q querier, workspaceID, databaseID string) ([]Row, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT id, database_id, title, icon, position, properties_json, created_at, updated_at
		 FROM documents
		 WHERE workspace_id = ? AND database_id = ? AND deleted_at IS NULL
		 ORDER BY position ASC, created_at ASC, id ASC`,
		workspaceID, databaseID,
	)
	if err != nil {
		return nil, fmt.Errorf("list database rows: %w", err)
	}
	defer rows.Close()

	out := make([]Row, 0)
	for rows.Next() {
		var r Row
		var propsJSON string
		if err := rows.Scan(&r.ID, &r.DatabaseID, &r.Title, &r.Icon, &r.Position, &propsJSON, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan database row: %w", err)
		}
		r.Properties = parsePropertiesJSON(propsJSON)
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadRow(ctx context.Context, q querier, workspaceID, databaseID, rowID string) (Row, error) {
	var r Row
	var propsJSON string
	err := q.QueryRowContext(
		ctx,
		`SELECT id, database_id, title, icon, position, properties_json, created_at, updated_at
		 FROM documents
		 WHERE id = ? AND workspace_id = ? AND database_id = ? AND deleted_at IS NULL`,
		rowID, workspaceID, databaseID,
	).Scan(&r.ID, &r.DatabaseID, &r.Title, &r.Icon, &r.Position, &propsJSON, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, ErrRowNotFound
	}
	if err != nil {
		return Row{}, fmt.Errorf("load database row: %w", err)
	}
	r.Properties = parsePropertiesJSON(propsJSON)
	return r, nil
}

func listActiveRowIDsExcluding(ctx context.Context, tx *sql.Tx, workspaceID, databaseID, excludeID string) ([]string, error) {
	rows, err := tx.QueryContext(
		ctx,
		`SELECT id FROM documents
		 WHERE workspace_id = ? AND database_id = ? AND id != ? AND deleted_at IS NULL
		 ORDER BY position ASC, created_at ASC, id ASC`,
		workspaceID, databaseID, excludeID,
	)
	if err != nil {
		return nil, fmt.Errorf("list active row ids: %w", err)
	}
	defer rows.Close()

	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func parsePropertiesJSON(raw string) map[string]any {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed == nil {
		return map[string]any{}
	}
	return parsed
}

func normalizeConfigJSON(raw json.RawMessage, fallback string) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return fallback, nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		return "", fmt.Errorf("%w: config must be a JSON object", ErrInvalidInput)
	}
	encoded, err := json.Marshal(obj)
	if err != nil {
		return "", fmt.Errorf("%w: invalid config JSON", ErrInvalidInput)
	}
	return string(encoded), nil
}

func defaultPropertyConfig(propType string) string {
	if propType == "select" || propType == "multi_select" {
		return `{"options":[]}`
	}
	return `{}`
}

func defaultViewName(viewType string) string {
	switch viewType {
	case "board":
		return "Board"
	case "list":
		return "List"
	default:
		return "Table"
	}
}

func isValidIconName(icon string) bool {
	if len(icon) > 96 {
		return false
	}
	for _, r := range icon {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != ':' {
			return false
		}
	}
	return true
}
