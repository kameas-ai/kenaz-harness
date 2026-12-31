package cedar

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestRegistry_ExtendPushesTheDeadlineBack is the backend half of the
// permission modal's "I need more time" (WCAG 2.2 SC 2.2.1 Timing
// Adjustable, HARNESSUI-006): an extended prompt outlives its original
// timeout, reports the new deadline in ListPending, and still fails
// closed once the extended deadline passes.
func TestRegistry_ExtendPushesTheDeadlineBack(t *testing.T) {
	t.Parallel()
	disp := newRecordingDispatcher()
	const timeout = 300 * time.Millisecond
	r := NewRegistry(WithDispatcher(disp), WithTimeout(timeout))

	done := make(chan Resolution, 1)
	start := time.Now()
	go func() {
		res, err := r.RequestInteractive(context.Background(), makeBashSurface("make test"))
		if err != nil {
			t.Errorf("RequestInteractive: %v", err)
		}
		done <- res
	}()
	select {
	case <-disp.emitted:
	case <-time.After(time.Second):
		t.Fatal("dispatcher never received the prompt")
	}
	id := disp.snapshot()[0].payload.RequestID
	first := disp.snapshot()[0].payload.DeadlineAt

	time.Sleep(timeout * 2 / 3)
	deadline, err := r.Extend(id)
	if err != nil {
		t.Fatalf("Extend: %v", err)
	}
	if !deadline.After(first) {
		t.Fatalf("new deadline %v not after first %v", deadline, first)
	}
	if got := r.ListPending(); len(got) != 1 || !got[0].DeadlineAt.Equal(deadline) {
		t.Fatalf("ListPending deadline = %+v, want %v", got, deadline)
	}

	// Past the ORIGINAL deadline the prompt is still parked.
	time.Sleep(timeout/3 + 100*time.Millisecond)
	select {
	case res := <-done:
		t.Fatalf("resolved before the extended deadline: %+v", res)
	default:
	}

	// And it still fails closed at the extended one.
	select {
	case res := <-done:
		if res.Decision != DecisionDeny || res.Reason != "timeout" {
			t.Fatalf("res = %+v, want deny/timeout", res)
		}
		if elapsed := time.Since(start); elapsed < timeout*3/2 {
			t.Fatalf("resolved after %v, before the extended deadline", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("extended prompt never timed out")
	}
	if r.PendingCount() != 0 {
		t.Fatalf("pending count = %d, want 0", r.PendingCount())
	}
}

func TestRegistry_ExtendUnknownRequest(t *testing.T) {
	t.Parallel()
	r := NewRegistry()
	if _, err := r.Extend("nope"); !errors.Is(err, ErrUnknownRequest) {
		t.Fatalf("err = %v, want ErrUnknownRequest", err)
	}
}
