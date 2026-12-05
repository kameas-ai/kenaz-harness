package envprovider_test

import (
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/llm/capabilities"
	"github.com/kameas-ai/kenaz-harness/core/llm/envprovider"
	"github.com/kameas-ai/kenaz-harness/core/llm/fallback"
)

// TestDefaultModelsHaveCatalogRows guards HARNESSBE-005's class: a
// default model id the capabilities catalog does not know resolves to a
// context window of 0 ("unknown"), so compaction and the picker run
// blind, and a retired id goes unnoticed. Every env-detected default and
// every bundled fallback target must match a catalog row with a context
// window.
func TestDefaultModelsHaveCatalogRows(t *testing.T) {
	cat, err := capabilities.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	check := func(kind, model string) {
		t.Helper()
		if got := cat.ContextWindow(kind, model); got <= 0 {
			t.Errorf("%s default %q has no capabilities row with a context window", kind, model)
		}
	}
	for kind, model := range envprovider.DefaultModels {
		check(kind, model)
	}
	chains, err := fallback.LoadBundled()
	if err != nil {
		t.Fatalf("LoadBundled: %v", err)
	}
	for _, c := range chains {
		for _, e := range c.Entries {
			check(e.ProviderID, e.Model)
		}
	}
}
