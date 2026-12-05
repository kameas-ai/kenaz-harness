package settings

import (
	"context"
	"encoding/json"
	"testing"
)

// TestSet_PersistsMarkdownExtensions pins HARNESSUI-NEW-1: Settings ›
// General writes markdownExtensions with the whole record, and the Go
// struct had no such field, so the JSON key was dropped on every save
// and the dial reverted on relaunch. It also refuses values the
// frontend does not understand.
func TestSet_PersistsMarkdownExtensions(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := NewAPI(store)

	// The frontend's payload, decoded the way the binding decodes it.
	cur, err := a.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cur)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	m["markdownExtensions"] = "math"
	raw, _ = json.Marshal(m)
	var in Settings
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	if err := a.Set(ctx, in); err != nil {
		t.Fatal(err)
	}

	// A fresh store on the same directory: what a relaunch reads.
	store2, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := NewAPI(store2).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.MarkdownExtensions != "math" {
		t.Fatalf("after relaunch markdownExtensions = %q, want math", got.MarkdownExtensions)
	}

	got.MarkdownExtensions = "<script>"
	if err := a.Set(ctx, got); err != nil {
		t.Fatal(err)
	}
	got, _ = a.Get(ctx)
	if got.MarkdownExtensions != "" {
		t.Fatalf("an unknown value was stored: %q", got.MarkdownExtensions)
	}
}
