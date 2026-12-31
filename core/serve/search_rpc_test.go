package serve_test

import (
	"testing"
)

// TestServedSearch_Sessions: Cmd+F in a workbench reached
// Search_Sessions, which the served dispatch did not route, and the modal
// swallowed the rejection as "No results" for every query
// (HARNESSUI-011). It is now served and finds a message written through
// the same served surface.
func TestServedSearch_Sessions(t *testing.T) {
	_, baseURL, cancel := newChatHarness(t)
	defer cancel()

	var created struct {
		ID string `json:"id"`
	}
	rpcCall(t, baseURL, "Sessions_Create", map[string]any{"name": "searchable"}, &created)
	var msg struct {
		ID string `json:"id"`
	}
	rpcCall(t, baseURL, "Sessions_AppendMessage", map[string]any{
		"id": created.ID, "role": "user", "content": "the quarterly zephyrine forecast",
	}, &msg)

	var hits []struct {
		SessionID string `json:"sessionId"`
		MessageID string `json:"messageId"`
	}
	rpcCall(t, baseURL, "Search_Sessions", map[string]any{
		"query": "zephyrine", "filters": map[string]any{},
	}, &hits)
	found := false
	for _, h := range hits {
		if h.SessionID == created.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("Search_Sessions did not find the message: %+v", hits)
	}
}
