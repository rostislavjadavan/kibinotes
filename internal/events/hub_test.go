package events_test

import (
	"context"
	"testing"
	"time"

	"kibinotes/internal/events"
)

func TestHubPubSubIsolationAndClientFiltering(t *testing.T) {
	hub := events.NewHub()

	chA1, unsubA1 := hub.Subscribe("ws-1", "tab-a")
	defer unsubA1()
	chA2, unsubA2 := hub.Subscribe("ws-1", "tab-b")
	defer unsubA2()
	chB, unsubB := hub.Subscribe("ws-2", "tab-c")
	defer unsubB()

	// Publish from tab-a in ws-1: tab-b receives it, tab-a (origin) and ws-2 do not.
	ctxFromA := events.WithClientID(context.Background(), "tab-a")
	hub.Publish(ctxFromA, events.Event{
		Type:        events.TypeDocumentUpdated,
		WorkspaceID: "ws-1",
		DocumentID:  "doc-1",
		Version:     2,
	})

	select {
	case evt := <-chA2:
		if evt.Type != events.TypeDocumentUpdated || evt.DocumentID != "doc-1" || evt.Version != 2 {
			t.Fatalf("unexpected event for tab-b: %+v", evt)
		}
		if evt.Timestamp == "" {
			t.Fatal("expected timestamp to be populated")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tab-b event")
	}

	select {
	case evt := <-chA1:
		t.Fatalf("did not expect tab-a to receive its own event: %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}

	select {
	case evt := <-chB:
		t.Fatalf("did not expect ws-2 to receive ws-1 event: %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}

	// Publish without clientID (e.g. MCP/API caller): both tab-a and tab-b receive it.
	hub.Publish(context.Background(), events.Event{
		Type:        events.TypeDocumentUpdated,
		WorkspaceID: "ws-1",
		DocumentID:  "doc-1",
		Version:     3,
	})

	for name, ch := range map[string]<-chan events.Event{"tab-a": chA1, "tab-b": chA2} {
		select {
		case evt := <-ch:
			if evt.Version != 3 {
				t.Fatalf("expected version 3 for %s, got %+v", name, evt)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for %s event", name)
		}
	}

	// Unsubscribe stops delivery cleanly.
	unsubA1()
	unsubA1() // idempotent
	hub.Publish(context.Background(), events.Event{
		Type:        events.TypeDocumentDeleted,
		WorkspaceID: "ws-1",
		DocumentID:  "doc-1",
	})
	select {
	case evt := <-chA1:
		t.Fatalf("unexpected event after unsubscribe: %+v", evt)
	case <-time.After(50 * time.Millisecond):
	}
}
