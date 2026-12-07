package settings

import (
	"context"
	"testing"
)

// TestSet_KeepsDedicatedSetterFields pins HARNESSUI-017. Settings ›
// General loads one record snapshot and writes some toggles through
// their own setters (auto-title, token meter, multimodal input, …) and
// others by saving the whole snapshot back. Before this, the whole-record
// save carried the load-time value of every dedicated-setter field and
// reverted it: turn Auto-title off, then change Markdown extensions, and
// Auto-title was back on while its toggle still showed off.
func TestSet_KeepsDedicatedSetterFields(t *testing.T) {
	ctx := context.Background()
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := NewAPI(store)

	// The page loads its snapshot first…
	stale, err := a.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// …then the user flips every dedicated-setter field.
	if err := Update(store, func(s *Settings) error {
		s.AutoTitleDisabled = true
		s.ChatCustomInstructions = "Answer briefly."
		s.EmbedderProviderProfileID = "profile-1"
		s.EmbedderModelOverride = "embed-small"
		s.ShowPerMessageTokenMeter = true
		s.MultimodalInputDisabled = true
		s.AutoCaptureGeneratedImagesDisabled = true
		s.MaxGeneratedImageBytes = 1 << 20
		s.AutoResumeOnKeyRotationDisabled = true
		s.MonthlyCostNotifyUSD = 25
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Another control saves the stale snapshot with its own change.
	stale.Theme = "dark"
	if err := a.Set(ctx, stale); err != nil {
		t.Fatal(err)
	}

	got, err := a.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "dark" {
		t.Errorf("the whole-record change was lost: theme = %q", got.Theme)
	}
	checks := []struct {
		name string
		ok   bool
	}{
		{"AutoTitleDisabled", got.AutoTitleDisabled},
		{"ChatCustomInstructions", got.ChatCustomInstructions == "Answer briefly."},
		{"EmbedderProviderProfileID", got.EmbedderProviderProfileID == "profile-1"},
		{"EmbedderModelOverride", got.EmbedderModelOverride == "embed-small"},
		{"ShowPerMessageTokenMeter", got.ShowPerMessageTokenMeter},
		{"MultimodalInputDisabled", got.MultimodalInputDisabled},
		{"AutoCaptureGeneratedImagesDisabled", got.AutoCaptureGeneratedImagesDisabled},
		{"MaxGeneratedImageBytes", got.MaxGeneratedImageBytes == 1<<20},
		{"AutoResumeOnKeyRotationDisabled", got.AutoResumeOnKeyRotationDisabled},
		{"MonthlyCostNotifyUSD", got.MonthlyCostNotifyUSD == 25},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("%s reverted by a stale whole-record Set", c.name)
		}
	}
}
