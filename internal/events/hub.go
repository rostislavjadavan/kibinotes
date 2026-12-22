package events

import (
	"context"
	"sync"
	"time"
)

const (
	TypeDocumentCreated  = "document.created"
	TypeDocumentUpdated  = "document.updated"
	TypeDocumentMoved    = "document.moved"
	TypeDocumentDeleted  = "document.deleted"
	TypeDocumentRestored = "document.restored"
	TypeTrashChanged     = "trash.changed"
	TypeDatabaseUpdated  = "database.updated"
	TypeWorkspaceUpdated = "workspace.updated"
)

type Event struct {
	Type        string `json:"type"`
	WorkspaceID string `json:"workspaceId"`
	DocumentID  string `json:"documentId,omitempty"`
	DatabaseID  string `json:"databaseId,omitempty"`
	Version     int    `json:"version,omitempty"`
	ClientID    string `json:"clientId,omitempty"`
	Timestamp   string `json:"timestamp"`
}

type Publisher interface {
	Publish(ctx context.Context, evt Event)
}

type clientIDKey struct{}
type actorKey struct{}

// ActorInfo identifies the user or API/MCP key performing a write.
type ActorInfo struct {
	Name     string
	Source   string // e.g. "key:<keyId>" or "user:<userId>"
	IsAPIMCP bool
}

// WithClientID attaches an optional originating browser tab client ID to ctx so
// the SSE hub can skip echoing events back to the tab that triggered them.
func WithClientID(ctx context.Context, clientID string) context.Context {
	if clientID == "" {
		return ctx
	}
	return context.WithValue(ctx, clientIDKey{}, clientID)
}

// ClientIDFromContext returns the originating client ID from ctx, if present.
func ClientIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(clientIDKey{}).(string)
	return id
}

// WithActor attaches API/MCP key actor metadata to ctx for revision history attribution.
func WithActor(ctx context.Context, name, source string) context.Context {
	if name == "" && source == "" {
		return ctx
	}
	return context.WithValue(ctx, actorKey{}, ActorInfo{Name: name, Source: source, IsAPIMCP: true})
}

// WithUserActor attaches browser user actor metadata to ctx for collaborative revision attribution.
func WithUserActor(ctx context.Context, username, userID string) context.Context {
	if username == "" && userID == "" {
		return ctx
	}
	name := username
	if name != "" && name[0] != '@' {
		name = "@" + name
	}
	return context.WithValue(ctx, actorKey{}, ActorInfo{Name: name, Source: "user:" + userID, IsAPIMCP: false})
}

// ActorFromContext returns the API/MCP actor metadata from ctx, if present.
func ActorFromContext(ctx context.Context) (ActorInfo, bool) {
	if ctx == nil {
		return ActorInfo{}, false
	}
	info, ok := ctx.Value(actorKey{}).(ActorInfo)
	return info, ok
}

type subscriber struct {
	id       uint64
	clientID string
	ch       chan Event
}

// Hub fans out workspace-scoped mutation events to connected SSE clients.
type Hub struct {
	mu     sync.RWMutex
	nextID uint64
	subs   map[string]map[uint64]*subscriber
}

func NewHub() *Hub {
	return &Hub{
		subs: make(map[string]map[uint64]*subscriber),
	}
}

// Subscribe registers a listener for a workspace and returns a channel of events
// plus an idempotent cleanup function.
func (h *Hub) Subscribe(workspaceID, clientID string) (<-chan Event, func()) {
	h.mu.Lock()
	h.nextID++
	id := h.nextID
	sub := &subscriber{
		id:       id,
		clientID: clientID,
		ch:       make(chan Event, 32),
	}
	if h.subs[workspaceID] == nil {
		h.subs[workspaceID] = make(map[uint64]*subscriber)
	}
	h.subs[workspaceID][id] = sub
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			if wsSubs := h.subs[workspaceID]; wsSubs != nil {
				delete(wsSubs, id)
				if len(wsSubs) == 0 {
					delete(h.subs, workspaceID)
				}
			}
			h.mu.Unlock()
		})
	}
	return sub.ch, unsubscribe
}

// Publish broadcasts an event to all subscribers of evt.WorkspaceID except the
// originating clientID (when non-empty). Slow subscribers drop events rather
// than blocking writers.
func (h *Hub) Publish(ctx context.Context, evt Event) {
	if h == nil || evt.WorkspaceID == "" || evt.Type == "" {
		return
	}
	if evt.ClientID == "" {
		evt.ClientID = ClientIDFromContext(ctx)
	}
	if evt.Timestamp == "" {
		evt.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}

	h.mu.RLock()
	wsSubs := h.subs[evt.WorkspaceID]
	if len(wsSubs) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*subscriber, 0, len(wsSubs))
	for _, sub := range wsSubs {
		if evt.ClientID != "" && sub.clientID == evt.ClientID {
			continue
		}
		targets = append(targets, sub)
	}
	h.mu.RUnlock()

	for _, sub := range targets {
		select {
		case sub.ch <- evt:
		default:
			// Drop when subscriber buffer is full; client catches up on reconnect/focus.
		}
	}
}
