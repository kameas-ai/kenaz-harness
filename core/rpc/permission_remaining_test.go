package rpc

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
)

// TestFlattenPendingRequest_RemainingMs pins the skew-safe countdown
// field. In a workbench the harness clock (VM) and the webview clock
// (Mac) differ; the client counts down from remaining_ms on its own
// clock instead of comparing deadline_at with Date.now().
func TestFlattenPendingRequest_RemainingMs(t *testing.T) {
	issued := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	deadline := issued.Add(5 * time.Minute)
	p := cedar.PendingRequest{
		RequestID:  "req-1",
		Family:     cedar.FamilyBash,
		IssuedAt:   issued,
		DeadlineAt: deadline,
	}

	cases := []struct {
		name string
		now  time.Time
		want int64
	}{
		{"at issue", issued, 300_000},
		{"two minutes in", issued.Add(2 * time.Minute), 180_000},
		{"past the deadline floors at zero", deadline.Add(time.Second), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := flattenPendingRequestAt(p, tc.now)
			if got.RemainingMs != tc.want {
				t.Fatalf("RemainingMs = %d, want %d", got.RemainingMs, tc.want)
			}
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			if _, ok := m["remaining_ms"]; !ok {
				t.Fatalf("remaining_ms missing from wire JSON: %s", raw)
			}
		})
	}

	if got := flattenPendingRequestAt(cedar.PendingRequest{RequestID: "x"}, issued); got.RemainingMs != 0 {
		t.Fatalf("zero deadline: RemainingMs = %d, want 0", got.RemainingMs)
	}
}
