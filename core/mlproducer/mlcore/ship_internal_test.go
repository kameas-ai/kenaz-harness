package mlcore

// Internal tests for the shipper's unexported helpers (moved from
// core/mlproducer with the shipper).

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

func TestPrepareBatch_WithholdsRev2KindsOnly(t *testing.T) {
	body := func(kind string) []byte {
		b, _ := EncodeEvent(1, kind, EventSource, 1, map[string]any{"task": "agent-0123456789abcdef"})
		return b
	}
	var window []mlstore.Record
	for i, k := range []string{KindFile, KindTurn, KindTool, KindTurn} {
		window = append(window, mlstore.Record{Seq: int64(i + 1), Table: mlstore.TableEvents, Op: mlstore.OpInsert,
			RowID: fmt.Sprint(i + 1), Body: body(k)})
	}
	window = append(window, mlstore.Record{Seq: 5, Table: mlstore.TableTasks, Op: mlstore.OpUpsert,
		RowID: "agent-0123456789abcdef", Body: []byte(`{"id":"agent-0123456789abcdef"}`)})
	send, oversize, withheld := prepareBatch(window, false)
	if len(send) != 2 || oversize != 0 || withheld != 3 {
		t.Fatalf("aiUsage=false: send %d, oversize %d, withheld %d; want 2/0/3 (file + task ship; agent.tool and both agent.turn withheld)", len(send), oversize, withheld)
	}
	send, _, withheld = prepareBatch(window, true)
	if len(send) != 5 || withheld != 0 {
		t.Fatalf("aiUsage=true: send %d, withheld %d; want 5/0", len(send), withheld)
	}
}

func TestParseRetryAfter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		v    string
		want time.Duration
		ok   bool
	}{
		{"30", 30 * time.Second, true},
		{now.Add(90 * time.Second).Format(http.TimeFormat), 90 * time.Second, true},
		{"999999", maxRetryAfter, true},
		{"", 0, false},
		{"soon", 0, false},
	} {
		got, ok := parseRetryAfter(tc.v, now)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseRetryAfter(%q) = %v,%v want %v,%v", tc.v, got, ok, tc.want, tc.ok)
		}
	}
}
