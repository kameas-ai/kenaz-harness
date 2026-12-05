package serve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
	"github.com/kameas-ai/kenaz-harness/core/rpc"
)

// TestServedBash_PromptRoundTrip drives the full served-mode prompt path
// a fleet-enabled bash command with no matching run_bash_command rule
// takes: the shared PromptRegistry raises `bash:permission-pending`, the
// WS pump forwards it to the session's socket, the browser answers with
// Permissions_Resolve over /rpc, and the blocked gate resumes with that
// decision. Without every hop the bash call would hang until
// PromptTimeout inside the workbench.
func TestServedBash_PromptRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		answer string
		want   cedar.PromptDecision
	}{
		{"allow_once", cedar.DecisionAllowOnce},
		{"deny", cedar.DecisionDeny},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			api, baseURL, cancel := newChatHarness(t)
			defer cancel()

			const sessionID = "sess-bash-prompt"
			ws := dialChatWS(t, baseURL, sessionID)
			defer ws.Close() //nolint:errcheck

			ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			type result struct {
				res cedar.Resolution
				err error
			}
			done := make(chan result, 1)
			go func() {
				res, err := api.PromptRegistry().RequestInteractive(ctx, cedar.PromptSurface{
					Bash: &cedar.BashPromptSurface{
						Pattern: "uname",
						Argv:    []string{"uname", "-a"},
					},
					SessionID: sessionID,
				})
				done <- result{res, err}
			}()

			f := readUntil(t, ws, rpc.TopicBashPermissionPending, 5*time.Second)
			var pending struct {
				RequestID string `json:"request_id"`
				SessionID string `json:"session_id"`
			}
			if err := json.Unmarshal(f.Data, &pending); err != nil {
				t.Fatalf("decode pending: %v (%s)", err, f.Data)
			}
			if pending.RequestID == "" || pending.SessionID != sessionID {
				t.Fatalf("pending frame missing request/session id: %s", f.Data)
			}

			resp := authedPost(t, baseURL, "tok", fmt.Sprintf(
				`{"method":"Permissions_Resolve","params":{"requestId":%q,"decision":%q}}`,
				pending.RequestID, tc.answer))
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close() //nolint:errcheck
			if resp.StatusCode != 200 {
				t.Fatalf("Permissions_Resolve: %d %s", resp.StatusCode, body)
			}

			select {
			case r := <-done:
				if r.err != nil {
					t.Fatalf("RequestInteractive: %v", r.err)
				}
				if r.res.Decision != tc.want {
					t.Fatalf("decision = %q, want %q", r.res.Decision, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("gate still blocked after Permissions_Resolve")
			}
		})
	}
}

// TestServedPermissions_Extend: the workbench modal's "I need more time"
// (WCAG 2.2 SC 2.2.1, HARNESSUI-006) reaches the shared registry over
// /rpc and returns a deadline later than the one the prompt was raised
// with. The prompt stays answerable afterwards.
func TestServedPermissions_Extend(t *testing.T) {
	api, baseURL, cancel := newChatHarness(t)
	defer cancel()

	const sessionID = "sess-bash-extend"
	ws := dialChatWS(t, baseURL, sessionID)
	defer ws.Close() //nolint:errcheck

	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	done := make(chan cedar.Resolution, 1)
	go func() {
		res, _ := api.PromptRegistry().RequestInteractive(ctx, cedar.PromptSurface{
			Bash:      &cedar.BashPromptSurface{Pattern: "uname", Argv: []string{"uname"}},
			SessionID: sessionID,
		})
		done <- res
	}()

	f := readUntil(t, ws, rpc.TopicBashPermissionPending, 5*time.Second)
	var pending struct {
		RequestID  string `json:"request_id"`
		DeadlineAt string `json:"deadline_at"`
	}
	if err := json.Unmarshal(f.Data, &pending); err != nil {
		t.Fatalf("decode pending: %v (%s)", err, f.Data)
	}
	first, err := time.Parse(time.RFC3339Nano, pending.DeadlineAt)
	if err != nil {
		t.Fatalf("deadline_at %q: %v", pending.DeadlineAt, err)
	}

	time.Sleep(20 * time.Millisecond)
	resp := authedPost(t, baseURL, "tok", fmt.Sprintf(
		`{"method":"Permissions_Extend","params":{"requestId":%q}}`, pending.RequestID))
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != 200 {
		t.Fatalf("Permissions_Extend: %d %s", resp.StatusCode, body)
	}
	var envelope struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode extend response: %v (%s)", err, body)
	}
	next, err := time.Parse(time.RFC3339Nano, envelope.Result)
	if err != nil {
		t.Fatalf("extend result %q: %v (%s)", envelope.Result, err, body)
	}
	if !next.After(first) {
		t.Fatalf("extended deadline %v not after %v", next, first)
	}

	resp = authedPost(t, baseURL, "tok", fmt.Sprintf(
		`{"method":"Permissions_Resolve","params":{"requestId":%q,"decision":"deny"}}`, pending.RequestID))
	resp.Body.Close() //nolint:errcheck
	select {
	case r := <-done:
		if r.Decision != cedar.DecisionDeny {
			t.Fatalf("decision = %q, want deny", r.Decision)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("gate still blocked after resolve")
	}
}
