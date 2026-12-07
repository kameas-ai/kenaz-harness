package rpc

import (
	"context"
	"reflect"
	"testing"
)

// TestContextBootstrapSources_OnlyRunningConnectors pins HARNESSUI-016:
// the onboarding consent step must list the connectors a run could
// actually read — recipe connectors whose MCP server is running — and
// nothing else. The old step offered gmail, slack and github to every
// user whether or not they had connected them.
func TestContextBootstrapSources_OnlyRunningConnectors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("lists only connectors whose MCP is running", func(t *testing.T) {
		impl := &contextBootstrapImpl{
			recipe: newBootstrapRecipeSource(nil), // embedded local recipe
			pool:   &fakeBootstrapPool{running: map[string]bool{"github": true, "notion": true}},
		}
		got, err := impl.Sources(ctx)
		if err != nil {
			t.Fatalf("Sources: %v", err)
		}
		want := []BootstrapSource{{ID: "github", Label: "GitHub"}, {ID: "notion", Label: "Notion"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Sources = %+v, want %+v", got, want)
		}
	})

	t.Run("nothing connected lists nothing", func(t *testing.T) {
		impl := &contextBootstrapImpl{
			recipe: newBootstrapRecipeSource(nil),
			pool:   &fakeBootstrapPool{running: map[string]bool{}},
		}
		got, err := impl.Sources(ctx)
		if err != nil || len(got) != 0 {
			t.Fatalf("Sources = %+v, %v; want empty", got, err)
		}
	})

	t.Run("no pool wired lists nothing", func(t *testing.T) {
		impl := &contextBootstrapImpl{recipe: newBootstrapRecipeSource(nil)}
		got, err := impl.Sources(ctx)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("Sources = %#v, %v; want empty non-nil", got, err)
		}
	})

	t.Run("null API lists nothing", func(t *testing.T) {
		got, err := nullContextBootstrapAPI{}.Sources(ctx)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("Sources = %#v, %v; want empty non-nil", got, err)
		}
	})
}
