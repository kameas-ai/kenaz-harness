package mlcore

// identity_test.go — the producer identity seam: a non-harness producer
// sets kameas.ml.source, service.name, the scope name, the update hint and
// per-record attributes; the harness default is pinned byte-for-byte by
// core/mlproducer/ship_golden_test.go.

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	collogsv1 "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

func idRecords() []mlstore.Record {
	return []mlstore.Record{
		{Seq: 1, Table: mlstore.TableEvents, Op: mlstore.OpInsert, RowID: "1", Body: []byte(`{"id":1,"kind":"file"}`), CreatedAt: 10},
		{Seq: 2, Table: mlstore.TableEvents, Op: mlstore.OpInsert, RowID: "2", Body: []byte(`{"id":2,"kind":"terminal"}`), CreatedAt: 11},
	}
}

func decodeReq(t *testing.T, body []byte) *collogsv1.ExportLogsServiceRequest {
	t.Helper()
	var req collogsv1.ExportLogsServiceRequest
	if err := proto.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	return &req
}

func attrMap(kvs []*commonv1.KeyValue) map[string]string {
	m := map[string]string{}
	for _, kv := range kvs {
		if s, ok := kv.GetValue().GetValue().(*commonv1.AnyValue_StringValue); ok {
			m[kv.Key] = s.StringValue
		} else {
			m[kv.Key] = "<non-string>"
		}
	}
	return m
}

// The zero options are exactly the harness defaults.
func TestEncodeBatchWith_ZeroOptionsEqualsEncodeBatch(t *testing.T) {
	a, err := EncodeBatch("org", "node", idRecords())
	if err != nil {
		t.Fatal(err)
	}
	b, err := EncodeBatchWith("org", "node", idRecords(), EncodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("EncodeBatchWith(zero options) differs from EncodeBatch")
	}
	req := decodeReq(t, a)
	rl := req.ResourceLogs[0]
	if got := attrMap(rl.Resource.Attributes)["service.name"]; got != ServiceName {
		t.Errorf("service.name = %q, want %q", got, ServiceName)
	}
	if got := rl.ScopeLogs[0].Scope.Name; got != ScopeName {
		t.Errorf("scope = %q, want %q", got, ScopeName)
	}
	if got := attrMap(rl.ScopeLogs[0].LogRecords[0].Attributes)["kameas.ml.source"]; got != ProducerSource {
		t.Errorf("source = %q, want %q", got, ProducerSource)
	}
}

// A custom producer sets every identity field on the wire, and a
// RecordAttrs hook gives two records in one batch different hosts.
func TestEncodeBatchWith_CustomProducerIdentity(t *testing.T) {
	host := map[string]string{"1": "claude-code", "2": "codex"}
	body, err := EncodeBatchWith("org", "node", idRecords(), EncodeOptions{
		Source:      "kenaz-plugin",
		ServiceName: "kenaz-plugin",
		ScopeName:   "kenaz-plugin/ml",
		RecordAttrs: func(r mlstore.Record) []RecordAttr {
			return []RecordAttr{{Key: "kameas.ml.host", Value: host[r.RowID]}}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rl := decodeReq(t, body).ResourceLogs[0]
	res := attrMap(rl.Resource.Attributes)
	if res["service.name"] != "kenaz-plugin" || res["kameas.org.id"] != "org" || res["kameas.node.id"] != "node" {
		t.Errorf("resource = %v", res)
	}
	if rl.ScopeLogs[0].Scope.Name != "kenaz-plugin/ml" {
		t.Errorf("scope = %q", rl.ScopeLogs[0].Scope.Name)
	}
	lrs := rl.ScopeLogs[0].LogRecords
	if len(lrs) != 2 {
		t.Fatalf("%d records", len(lrs))
	}
	for i, want := range []string{"claude-code", "codex"} {
		a := attrMap(lrs[i].Attributes)
		if a["kameas.ml.source"] != "kenaz-plugin" {
			t.Errorf("record %d source = %q", i, a["kameas.ml.source"])
		}
		if a["kameas.ml.host"] != want {
			t.Errorf("record %d host = %q, want %q", i, a["kameas.ml.host"], want)
		}
		if len(lrs[i].Attributes) != 6 {
			t.Errorf("record %d has %d attributes, want the five kameas.ml.* plus host", i, len(lrs[i].Attributes))
		}
		if a["kameas.ml.schema_version"] != "<non-string>" {
			t.Errorf("record %d schema_version missing or not an int", i)
		}
	}
}

// The hook cannot override or duplicate an attribute the encoder sets
// (kameas.ml.source included), emit an empty key, or repeat a key: the
// batch is refused, not sent with an ambiguous attribute.
func TestEncodeBatchWith_RecordAttrsCannotOverrideReserved(t *testing.T) {
	bad := [][]RecordAttr{
		{{Key: "kameas.ml.source", Value: "harness"}},
		{{Key: "kameas.ml.table", Value: "tasks"}},
		{{Key: "kameas.ml.op", Value: "upsert"}},
		{{Key: "kameas.ml.row_id", Value: "9"}},
		{{Key: "kameas.ml.schema_version", Value: "2"}},
		{{Key: "", Value: "x"}},
		{{Key: "kameas.ml.host", Value: "codex"}, {Key: "kameas.ml.host", Value: "claude-code"}},
	}
	for _, attrs := range bad {
		attrs := attrs
		_, err := EncodeBatchWith("org", "node", idRecords(), EncodeOptions{
			RecordAttrs: func(mlstore.Record) []RecordAttr { return attrs },
		})
		if !errors.Is(err, ErrReservedRecordAttr) {
			t.Errorf("RecordAttrs %v: err = %v, want ErrReservedRecordAttr", attrs, err)
		}
	}
}

// ---- the Shipper carries the identity ----

type capPoster struct {
	mu     sync.Mutex
	bodies [][]byte
	res    PostResult
}

func (p *capPoster) PostLogs(_ context.Context, body []byte) (PostResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bodies = append(p.bodies, append([]byte(nil), body...))
	return p.res, nil
}

type openGate struct{}

func (openGate) Shipping(context.Context) Decision {
	return Decision{Open: true, ResourceOrgID: "org", NodeID: "node", AIUsageAllowed: true}
}
func (openGate) NotEffective(context.Context) {}

func newIdentityStore(t *testing.T) *mlstore.Store {
	t.Helper()
	db := openTestDB(t)
	s := mlstore.New(db)
	for i := 0; i < 2; i++ {
		i := i
		if _, err := s.Commit(context.Background(), mlstore.Write{Events: []mlstore.EventDraft{{CreatedAt: int64(10 + i),
			Body: func(seq int64) ([]byte, error) {
				return EncodeEvent(seq, KindFile, "plugin", int64(10+i), map[string]any{"task": "t"})
			}}}}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestShipper_CustomIdentityOnTheWire(t *testing.T) {
	p := &capPoster{res: PostResult{Status: 200, Body: []byte(`{"ml":{"accepted":2}}`)}}
	hosts := []string{"claude-code", "codex"}
	sh := NewShipper(ShipperConfig{
		Store: newIdentityStore(t), Poster: p, Gate: openGate{},
		Source: "kenaz-plugin", ServiceName: "kenaz-plugin", ScopeName: "kenaz-plugin/ml",
		RecordAttrs: func(r mlstore.Record) []RecordAttr {
			return []RecordAttr{{Key: "kameas.ml.host", Value: hosts[(r.Seq-1)%2]}}
		},
	})
	if out := sh.ShipOnce(context.Background()); !out.Progressed {
		t.Fatalf("ShipOnce = %+v, want progress", out)
	}
	if len(p.bodies) != 1 {
		t.Fatalf("%d posts", len(p.bodies))
	}
	rl := decodeReq(t, p.bodies[0]).ResourceLogs[0]
	if attrMap(rl.Resource.Attributes)["service.name"] != "kenaz-plugin" || rl.ScopeLogs[0].Scope.Name != "kenaz-plugin/ml" {
		t.Errorf("resource/scope not the custom identity")
	}
	for i, lr := range rl.ScopeLogs[0].LogRecords {
		a := attrMap(lr.Attributes)
		if a["kameas.ml.source"] != "kenaz-plugin" || a["kameas.ml.host"] != hosts[i] {
			t.Errorf("record %d attrs = %v", i, a)
		}
	}
}

// The update hint replaces "update the harness" in the latched stop
// reason; empty keeps today's text.
func TestShipper_UpdateHint(t *testing.T) {
	for _, tc := range []struct{ hint, want string }{
		{"", "update the harness (" + CodeUnsupportedSchema + ")"},
		{"update the Kenaz plugin", "update the Kenaz plugin (" + CodeUnsupportedSchema + ")"},
	} {
		p := &capPoster{res: PostResult{Status: http.StatusBadRequest, Body: []byte(`{"code":"` + CodeUnsupportedSchema + `"}`)}}
		sh := NewShipper(ShipperConfig{Store: newIdentityStore(t), Poster: p, Gate: openGate{}, UpdateHint: tc.hint})
		if out := sh.ShipOnce(context.Background()); !out.Latched {
			t.Fatalf("ShipOnce = %+v, want latched", out)
		}
		if got := sh.Status().StopReason; got != tc.want {
			t.Errorf("hint %q: stop reason = %q, want %q", tc.hint, got, tc.want)
		}
		if !strings.HasPrefix(sh.Status().StopReason, firstNonEmpty(tc.hint, StopUpdateHarness)) {
			t.Error("stop reason does not start with the hint")
		}
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
