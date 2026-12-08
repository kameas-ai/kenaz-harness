package main

// Task liveness: a task is cancelled when the connection that started it
// closes (reason host_disconnected on the ledger), a running task sends an
// empty-text task.running keep-alive on a fixed period and never after its
// terminal frame, and task.cancel is task-scoped when it carries a task_id.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// --- helpers -----------------------------------------------------------------

// withTestKeepAlive shortens the keep-alive period so the behaviour is
// observable in milliseconds. Defined here, in a _test.go file: production
// always runs with keepAliveInterval.
func withTestKeepAlive(d time.Duration) connOption {
	return func(c *connConfig) { c.keepAlive = d }
}

// startLivenessServer runs the accept loop with an explicit executor, ledger,
// connection options and an optional conn wrapper (to inject write failures).
func startLivenessServer(t *testing.T, exec agentExecutor, le *ledgerEmitter, wrap func(net.Conn) net.Conn, opts ...connOption) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	log := newTestLogger()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if wrap != nil {
				conn = wrap(conn)
			}
			go handleConn(log, conn, "", exec, le, nil, &readService{log: log}, opts...)
		}
	}()
	return ln.Addr().String()
}

// gateExecutor blocks each Generate until the task's context is cancelled or
// the gate is released. It records, race-safely, how many calls started and
// the cancellation cause each cancelled call observed.
type gateExecutor struct {
	release chan struct{} // closed ⇒ every blocked and future call returns

	mu      sync.Mutex
	started int
	causes  []error
	startC  chan struct{} // one send per started call (buffered)
}

func newGateExecutor() *gateExecutor {
	return &gateExecutor{release: make(chan struct{}), startC: make(chan struct{}, 64)}
}

func (g *gateExecutor) Generate(ctx context.Context, _ string, input string) (string, error) {
	g.mu.Lock()
	g.started++
	g.mu.Unlock()
	g.startC <- struct{}{}
	select {
	case <-ctx.Done():
		g.mu.Lock()
		g.causes = append(g.causes, context.Cause(ctx))
		g.mu.Unlock()
		return "", ctx.Err()
	case <-g.release:
		return "out:" + input, nil
	}
}

// snapshot returns copies of the recorded state.
func (g *gateExecutor) snapshot() (started int, causes []error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]error, len(g.causes))
	copy(out, g.causes)
	return g.started, out
}

func (g *gateExecutor) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-g.startC:
	case <-time.After(3 * time.Second):
		t.Fatal("executor never started")
	}
}

// waitCauses waits until n cancelled calls have been recorded.
func (g *gateExecutor) waitCauses(t *testing.T, n int) []error {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, c := g.snapshot()
		if len(c) >= n {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected %d cancelled executor calls; got %d", n, len(c))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// snapshotMsgs copies the readMessages slice under its mutex.
func snapshotMsgs(msgs *[]map[string]any, mu *sync.Mutex) []map[string]any {
	mu.Lock()
	defer mu.Unlock()
	out := make([]map[string]any, len(*msgs))
	copy(out, *msgs)
	return out
}

func isKeepAlive(m map[string]any) bool {
	text, ok := m["text"].(string)
	return m["kind"] == "task.running" && ok && text == ""
}

func isTerminalKind(k any) bool {
	return k == "task.complete" || k == "task.cancelled" || k == "task.error"
}

// ledgerTerminals returns the terminal ledger records for taskID.
func ledgerTerminals(recs []ledgerRecord, taskID string) []ledgerRecord {
	var out []ledgerRecord
	for _, r := range recs {
		if r.Payload["task_id"] != taskID {
			continue
		}
		if p := r.Payload["phase"]; p == phaseTaskComplete || p == phaseTaskCancelled {
			out = append(out, r)
		}
	}
	return out
}

// waitLedgerTerminal waits for a terminal ledger record for taskID, then
// lingers briefly so a (forbidden) second terminal record would be collected.
func waitLedgerTerminal(t *testing.T, ingest *fakeIngest, taskID string) []ledgerRecord {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for len(ledgerTerminals(ingest.snapshot(), taskID)) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no terminal ledger record for %s; saw %v", taskID, ingest.snapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	return ledgerTerminals(ingest.snapshot(), taskID)
}

// --- Change 1: cancel on disconnect ------------------------------------------

// A task whose host goes away is cancelled through its context, recorded as
// task.cancelled with reason host_disconnected (exactly once, never as
// complete), and the harness takes the next task on a new connection at once.
func TestDisconnectCancelsRunningTask(t *testing.T) {
	ingest := newFakeIngest(t)
	defer ingest.close()
	g := newGateExecutor()
	addr := startLivenessServer(t, g, newTCPEmitter(ingest.addr(), "wb"), nil)

	conn := dialAndAuth(t, addr, "")
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "orphan", "prompt": "p"})
	g.waitStarted(t)
	_ = conn.Close() // the host goes away mid-run

	causes := g.waitCauses(t, 1)
	if !errors.Is(causes[0], errHostDisconnected) {
		t.Fatalf("executor cancel cause = %v; want errHostDisconnected", causes[0])
	}
	terms := waitLedgerTerminal(t, ingest, "orphan")
	if len(terms) != 1 {
		t.Fatalf("want exactly one terminal ledger record; got %v", terms)
	}
	if terms[0].Payload["phase"] != phaseTaskCancelled || terms[0].Payload["reason"] != cancelReasonHostDisconnected {
		t.Fatalf("terminal record = %v; want task.cancelled reason=%s", terms[0].Payload, cancelReasonHostDisconnected)
	}

	// The harness is free for the next task.start on a new connection.
	close(g.release)
	conn2 := dialAndAuth(t, addr, "")
	defer conn2.Close()
	msgs, mu, stop := readMessages(t, conn2)
	defer stop()
	sendMsg(t, conn2, map[string]any{"kind": "task.start", "task_id": "next", "prompt": "p"})
	if m := waitForKind(t, msgs, mu, "task.complete", 3*time.Second); m["task_id"] != "next" {
		t.Fatalf("task.complete for wrong task: %v", m)
	}
}

// An explicit task.cancel is recorded with reason cancel_requested.
func TestExplicitCancelRecordsRequestedReason(t *testing.T) {
	ingest := newFakeIngest(t)
	defer ingest.close()
	g := newGateExecutor()
	addr := startLivenessServer(t, g, newTCPEmitter(ingest.addr(), "wb"), nil)

	conn := dialAndAuth(t, addr, "")
	defer conn.Close()
	msgs, mu, stop := readMessages(t, conn)
	defer stop()
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "t1", "prompt": "p"})
	g.waitStarted(t)
	sendMsg(t, conn, map[string]any{"kind": "task.cancel", "task_id": "t1"})
	waitForKind(t, msgs, mu, "task.cancelled", 3*time.Second)

	terms := waitLedgerTerminal(t, ingest, "t1")
	if len(terms) != 1 || terms[0].Payload["reason"] != cancelReasonRequested {
		t.Fatalf("terminal records = %v; want one task.cancelled reason=%s", terms, cancelReasonRequested)
	}
}

// Double cancel: two task.cancel frames, then a disconnect. The first cause
// wins (a requested cancel), and there is exactly one task.cancelled frame and
// one terminal ledger record.
func TestDoubleCancelThenDisconnect(t *testing.T) {
	ingest := newFakeIngest(t)
	defer ingest.close()
	g := newGateExecutor()
	addr := startLivenessServer(t, g, newTCPEmitter(ingest.addr(), "wb"), nil)

	conn := dialAndAuth(t, addr, "")
	msgs, mu, stop := readMessages(t, conn)
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "t2", "prompt": "p"})
	g.waitStarted(t)
	sendMsg(t, conn, map[string]any{"kind": "task.cancel", "task_id": "t2"})
	sendMsg(t, conn, map[string]any{"kind": "task.cancel"})
	waitForKind(t, msgs, mu, "task.cancelled", 3*time.Second)
	time.Sleep(50 * time.Millisecond)
	n := 0
	for _, m := range snapshotMsgs(msgs, mu) {
		if m["kind"] == "task.cancelled" {
			n++
		}
	}
	stop() // disconnect after the cancel

	if n != 1 {
		t.Fatalf("want exactly one task.cancelled frame; got %d", n)
	}
	terms := waitLedgerTerminal(t, ingest, "t2")
	if len(terms) != 1 || terms[0].Payload["reason"] != cancelReasonRequested {
		t.Fatalf("terminal records = %v; want one task.cancelled reason=%s", terms, cancelReasonRequested)
	}
	if _, causes := g.snapshot(); len(causes) != 1 || !errors.Is(causes[0], errCancelRequested) {
		t.Fatalf("executor causes = %v; want one errCancelRequested", causes)
	}
}

// Disconnect during task.start handling: the host writes task.start and closes
// at once. The task is accepted, cancelled as host_disconnected, recorded
// exactly once, and never completes.
func TestDisconnectDuringTaskStart(t *testing.T) {
	ingest := newFakeIngest(t)
	defer ingest.close()
	g := newGateExecutor()
	addr := startLivenessServer(t, g, newTCPEmitter(ingest.addr(), "wb"), nil)

	conn := dialAndAuth(t, addr, "")
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "t3", "prompt": "p"})
	_ = conn.Close()

	terms := waitLedgerTerminal(t, ingest, "t3")
	if len(terms) != 1 {
		t.Fatalf("want exactly one terminal ledger record; got %v", terms)
	}
	if terms[0].Payload["phase"] != phaseTaskCancelled || terms[0].Payload["reason"] != cancelReasonHostDisconnected {
		t.Fatalf("terminal record = %v; want task.cancelled reason=%s", terms[0].Payload, cancelReasonHostDisconnected)
	}
}

// Disconnect at the moment of completion: the executor is released and the
// connection closed concurrently. Whichever wins, each task has exactly one
// terminal ledger record, and a cancelled one carries host_disconnected.
func TestDisconnectAtCompletionExactlyOneTerminal(t *testing.T) {
	ingest := newFakeIngest(t)
	defer ingest.close()
	le := newTCPEmitter(ingest.addr(), "wb")

	const rounds = 20
	for i := 0; i < rounds; i++ {
		g := newGateExecutor()
		addr := startLivenessServer(t, g, le, nil)
		id := fmt.Sprintf("race-%d", i)
		conn := dialAndAuth(t, addr, "")
		sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": id, "prompt": "p"})
		g.waitStarted(t)

		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); close(g.release) }()
		go func() { defer wg.Done(); _ = conn.Close() }()
		wg.Wait()

		terms := waitLedgerTerminal(t, ingest, id)
		if len(terms) != 1 {
			t.Fatalf("%s: want exactly one terminal ledger record; got %v", id, terms)
		}
		if terms[0].Payload["phase"] == phaseTaskCancelled && terms[0].Payload["reason"] != cancelReasonHostDisconnected {
			t.Fatalf("%s: cancelled record reason = %v; want %s", id, terms[0].Payload["reason"], cancelReasonHostDisconnected)
		}
	}
}

// failingConn wraps a server-side connection so a test can make every later
// write fail, as a dead or black-holed host would.
type failingConn struct {
	net.Conn
	fail *atomic.Bool
}

func (c failingConn) Write(p []byte) (int, error) {
	if c.fail.Load() {
		return 0, errors.New("injected write failure")
	}
	return c.Conn.Write(p)
}

// A failed keep-alive write is a disconnect: the connection is closed and the
// task is cancelled with reason host_disconnected.
func TestKeepAliveWriteFailureIsDisconnect(t *testing.T) {
	ingest := newFakeIngest(t)
	defer ingest.close()
	g := newGateExecutor()
	var fail atomic.Bool
	wrap := func(c net.Conn) net.Conn { return failingConn{Conn: c, fail: &fail} }
	addr := startLivenessServer(t, g, newTCPEmitter(ingest.addr(), "wb"), wrap, withTestKeepAlive(15*time.Millisecond))

	conn := dialAndAuth(t, addr, "")
	defer conn.Close()
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "t4", "prompt": "p"})
	g.waitStarted(t)
	fail.Store(true) // the next keep-alive write fails

	causes := g.waitCauses(t, 1)
	if !errors.Is(causes[0], errHostDisconnected) {
		t.Fatalf("executor cancel cause = %v; want errHostDisconnected", causes[0])
	}
	terms := waitLedgerTerminal(t, ingest, "t4")
	if len(terms) != 1 || terms[0].Payload["reason"] != cancelReasonHostDisconnected {
		t.Fatalf("terminal records = %v; want one task.cancelled reason=%s", terms, cancelReasonHostDisconnected)
	}
	// The server closed the connection: the client reads EOF.
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("expected EOF from a closed server connection; got %v", err)
	}
}

// After a failed write the writer never writes again (no frame after a torn
// one), and the underlying connection is closed.
func TestConnWriterBrokenAfterFailedWrite(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	var fail atomic.Bool
	fail.Store(true)
	w := &connWriter{conn: failingConn{Conn: server, fail: &fail}}
	if err := w.send(msg{"kind": "task.running"}); err == nil {
		t.Fatal("first send should fail")
	}
	fail.Store(false)
	if err := w.send(msg{"kind": "task.running"}); !errors.Is(err, errConnBroken) {
		t.Fatalf("second send err = %v; want errConnBroken", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := client.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("read err = %v; want io.EOF (the writer closes the connection after a failed write)", err)
	}
}

// --- Change 2: keep-alive -----------------------------------------------------

// A running task sends empty-text task.running keep-alives, keeps sending
// them for as long as it runs, and nothing follows its terminal frame.
func TestKeepAliveWhileTaskRuns(t *testing.T) {
	g := newGateExecutor()
	addr := startLivenessServer(t, g, nil, nil, withTestKeepAlive(15*time.Millisecond))

	conn := dialAndAuth(t, addr, "")
	defer conn.Close()
	msgs, mu, stop := readMessages(t, conn)
	defer stop()
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "ka", "prompt": "p"})
	g.waitStarted(t)

	deadline := time.Now().Add(3 * time.Second)
	for {
		n := 0
		for _, m := range snapshotMsgs(msgs, mu) {
			if isKeepAlive(m) {
				if m["task_id"] != "ka" {
					t.Fatalf("keep-alive for wrong task: %v", m)
				}
				n++
			}
		}
		if n >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected >=3 keep-alives while running; got %d", n)
		}
		time.Sleep(5 * time.Millisecond)
	}

	close(g.release)
	waitForKind(t, msgs, mu, "task.complete", 3*time.Second)
	time.Sleep(80 * time.Millisecond) // > 5 keep-alive periods

	got := snapshotMsgs(msgs, mu)
	last := got[len(got)-1]
	if last["kind"] != "task.complete" {
		t.Fatalf("a frame followed the terminal frame: %v", got)
	}
	// The real node outputs are still delivered (with content) alongside.
	sawContent := false
	for _, m := range got {
		if m["kind"] == "task.running" && !isKeepAlive(m) {
			sawContent = true
		}
	}
	if !sawContent {
		t.Fatalf("node output frames missing: %v", got)
	}
}

// Many short tasks with a very short keep-alive period: for every task, its
// terminal frame is the last frame carrying its task_id (the keep-alive is
// stopped and joined before the terminal write), and every frame parses (no
// interleaving mid-frame).
func TestNoKeepAliveAfterTerminal(t *testing.T) {
	addr := startLivenessServer(t, stubExecutor{}, nil, nil, withTestKeepAlive(time.Millisecond))
	conn := dialAndAuth(t, addr, "")
	defer conn.Close()

	var mu sync.Mutex
	var frames []map[string]any
	var bad atomic.Int32
	go func() {
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				bad.Add(1)
				continue
			}
			mu.Lock()
			frames = append(frames, m)
			mu.Unlock()
		}
	}()

	const n = 10
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("short-%d", i)
		sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": id, "prompt": "p"})
		deadline := time.Now().Add(3 * time.Second)
		for {
			mu.Lock()
			done := false
			for _, m := range frames {
				if m["task_id"] == id && m["kind"] == "task.complete" {
					done = true
				}
			}
			mu.Unlock()
			if done {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s never completed", id)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	time.Sleep(30 * time.Millisecond)

	if bad.Load() != 0 {
		t.Fatalf("%d frames failed to parse (interleaved writes)", bad.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	terminalAt := map[any]int{}
	sawKeepAlive := false
	for i, m := range frames {
		if isKeepAlive(m) {
			sawKeepAlive = true
		}
		if isTerminalKind(m["kind"]) {
			terminalAt[m["task_id"]] = i
		}
	}
	if !sawKeepAlive {
		t.Fatal("expected at least one keep-alive with a 1ms period")
	}
	for i, m := range frames {
		if at, ok := terminalAt[m["task_id"]]; ok && i > at {
			t.Fatalf("frame %v at %d follows its task's terminal frame at %d", m, i, at)
		}
	}
}

// A host that reads nothing while the task runs (keep-alives queue in the
// socket) still gets an ordinary completion when it does read.
func TestHostThatIgnoresKeepAlivesStillCompletes(t *testing.T) {
	g := newGateExecutor()
	addr := startLivenessServer(t, g, nil, nil, withTestKeepAlive(5*time.Millisecond))
	conn := dialAndAuth(t, addr, "")
	defer conn.Close()

	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "deaf", "prompt": "p"})
	g.waitStarted(t)
	time.Sleep(100 * time.Millisecond) // ~20 keep-alives, unread
	close(g.release)

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	sc := bufio.NewScanner(conn)
	var kinds []string
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("bad frame: %q", sc.Text())
		}
		kinds = append(kinds, m["kind"].(string))
		if m["kind"] == "task.complete" {
			return
		}
		if isTerminalKind(m["kind"]) {
			t.Fatalf("unexpected terminal %v; frames %v", m, kinds)
		}
	}
	t.Fatalf("no task.complete; frames %v err %v", kinds, sc.Err())
}

// An old host: never sends task_id on task.cancel and runs tasks far shorter
// than the 10 s production keep-alive. It sees exactly the frames it saw
// before this change — content task.running frames then task.complete, no
// empty-text frame — and a task_id-less cancel cancels the running task.
func TestOldHostSeesOldBehaviour(t *testing.T) {
	srv, addr := startTestServer(t, "") // production keep-alive period
	defer srv.Close()
	conn := dialAndAuth(t, addr, "")
	defer conn.Close()
	msgs, mu, stop := readMessages(t, conn)
	defer stop()

	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "old-1", "prompt": "hello"})
	waitForKind(t, msgs, mu, "task.complete", 3*time.Second)
	got := snapshotMsgs(msgs, mu)
	want := []string{"task.running", "task.running", "task.complete"}
	if len(got) != len(want) {
		t.Fatalf("frames = %v; want kinds %v", got, want)
	}
	for i, m := range got {
		if m["kind"] != want[i] || m["task_id"] != "old-1" {
			t.Fatalf("frame %d = %v; want kind %s", i, m, want[i])
		}
		if m["kind"] == "task.running" && m["text"] != "hello" {
			t.Fatalf("frame %d text = %v; want hello", i, m["text"])
		}
	}

	// task_id-less cancel, as the brief's "old host" would send it.
	g := newGateExecutor()
	addr2 := startLivenessServer(t, g, nil, nil)
	conn2 := dialAndAuth(t, addr2, "")
	defer conn2.Close()
	msgs2, mu2, stop2 := readMessages(t, conn2)
	defer stop2()
	sendMsg(t, conn2, map[string]any{"kind": "task.start", "task_id": "old-2", "prompt": "p"})
	g.waitStarted(t)
	sendMsg(t, conn2, map[string]any{"kind": "task.cancel"})
	if m := waitForKind(t, msgs2, mu2, "task.cancelled", 3*time.Second); m["task_id"] != "old-2" {
		t.Fatalf("task.cancelled for wrong task: %v", m)
	}
}

// --- Change 3: task-scoped cancel ---------------------------------------------

// fastPromptExecutor returns at once for the prompt "fast" and otherwise
// defers to the gate, so one connection can finish task A and then hold B.
type fastPromptExecutor struct{ *gateExecutor }

func (f fastPromptExecutor) Generate(ctx context.Context, step, input string) (string, error) {
	if input == "fast" {
		return "out:fast", nil
	}
	return f.gateExecutor.Generate(ctx, step, input)
}

// waitForTaskKind waits for a frame of kind k for taskID.
func waitForTaskKind(t *testing.T, msgs *[]map[string]any, mu *sync.Mutex, k, taskID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range snapshotMsgs(msgs, mu) {
			if m["kind"] == k && m["task_id"] == taskID {
				return m
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %s frame for %s; got %v", k, taskID, snapshotMsgs(msgs, mu))
	return nil
}

// A task.cancel naming a task this connection ran and that has ended (A
// finished, B started, then A's Stop arrived) is ignored: B keeps running and
// nothing is sent in reply.
func TestCancelForEndedTaskIsIgnored(t *testing.T) {
	g := newGateExecutor()
	addr := startLivenessServer(t, fastPromptExecutor{g}, nil, nil)
	conn := dialAndAuth(t, addr, "")
	defer conn.Close()
	msgs, mu, stop := readMessages(t, conn)
	defer stop()

	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "task-A", "prompt": "fast"})
	waitForTaskKind(t, msgs, mu, "task.complete", "task-A")
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "task-B", "prompt": "p"})
	g.waitStarted(t)
	before := len(snapshotMsgs(msgs, mu))
	sendMsg(t, conn, map[string]any{"kind": "task.cancel", "task_id": "task-A"}) // a Stop for the finished task
	time.Sleep(150 * time.Millisecond)

	if _, causes := g.snapshot(); len(causes) != 0 {
		t.Fatalf("running task was cancelled by a cancel for an ended task: %v", causes)
	}
	for _, m := range snapshotMsgs(msgs, mu)[before:] {
		if m["kind"] != "task.running" {
			t.Fatalf("unexpected reply to a cancel for an ended task: %v", m)
		}
	}
	close(g.release)
	waitForTaskKind(t, msgs, mu, "task.complete", "task-B")
}

// Shipped hosts up to kenaz v1.50.3 echo the id of their most recent
// DISPATCH in task.cancel. When a second task.start (B) was refused with
// task_conflict while A ran, the user's Stop for A carries B's id. It must
// still cancel A: an id this connection never accepted is not a stale Stop.
func TestCancelWithRefusedTaskIDCancelsRunningTask(t *testing.T) {
	g := newGateExecutor()
	addr := startLivenessServer(t, g, nil, nil)
	conn := dialAndAuth(t, addr, "")
	defer conn.Close()
	msgs, mu, stop := readMessages(t, conn)
	defer stop()

	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "task-A", "prompt": "p"})
	g.waitStarted(t)
	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "task-B", "prompt": "p"})
	if m := waitForTaskKind(t, msgs, mu, "task.error", "task-B"); m["code"] != "task_conflict" {
		t.Fatalf("second start: want task_conflict, got %v", m)
	}
	sendMsg(t, conn, map[string]any{"kind": "task.cancel", "task_id": "task-B"})
	waitForTaskKind(t, msgs, mu, "task.cancelled", "task-A")
	if causes := g.waitCauses(t, 1); !errors.Is(causes[0], errCancelRequested) {
		t.Fatalf("cause = %v, want errCancelRequested", causes[0])
	}
}

// An id that never ran on this connection (for example from an earlier
// connection) cancels the running task, as before task-scoped cancel.
func TestCancelWithUnknownTaskIDCancels(t *testing.T) {
	g := newGateExecutor()
	addr := startLivenessServer(t, g, nil, nil)
	conn := dialAndAuth(t, addr, "")
	defer conn.Close()
	msgs, mu, stop := readMessages(t, conn)
	defer stop()

	sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "task-M", "prompt": "p"})
	g.waitStarted(t)
	sendMsg(t, conn, map[string]any{"kind": "task.cancel", "task_id": "never-started"})
	waitForTaskKind(t, msgs, mu, "task.cancelled", "task-M")
}

func TestEndedTaskIDsIsBounded(t *testing.T) {
	var e endedTaskIDs
	for i := 0; i < maxEndedTaskIDs+10; i++ {
		e.add(fmt.Sprintf("t-%d", i))
	}
	if len(e.ids) != maxEndedTaskIDs || len(e.ring) != maxEndedTaskIDs {
		t.Fatalf("size = %d/%d, want %d", len(e.ids), len(e.ring), maxEndedTaskIDs)
	}
	if e.has("t-0") || !e.has(fmt.Sprintf("t-%d", maxEndedTaskIDs+9)) {
		t.Fatal("oldest id kept or newest id dropped")
	}
}

// A task.cancel with a matching task_id, or with an empty one, cancels the
// running task.
func TestCancelMatchingOrEmptyTaskIDCancels(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   any
	}{{"matching", "task-M"}, {"empty", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGateExecutor()
			addr := startLivenessServer(t, g, nil, nil)
			conn := dialAndAuth(t, addr, "")
			defer conn.Close()
			msgs, mu, stop := readMessages(t, conn)
			defer stop()

			sendMsg(t, conn, map[string]any{"kind": "task.start", "task_id": "task-M", "prompt": "p"})
			g.waitStarted(t)
			sendMsg(t, conn, map[string]any{"kind": "task.cancel", "task_id": tc.id})
			if m := waitForKind(t, msgs, mu, "task.cancelled", 3*time.Second); m["task_id"] != "task-M" {
				t.Fatalf("task.cancelled for wrong task: %v", m)
			}
		})
	}
}
