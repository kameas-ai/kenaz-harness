package mlproducer

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/logging"
)

// The harness must still see mlcore's lines: they forward to whatever
// logging.L() is when they are written, including With* context.
func TestHarnessLogHandler_ForwardsToCurrentProcessLogger(t *testing.T) {
	var buf bytes.Buffer
	prev := logging.Handler()
	logging.Replace(slog.NewJSONHandler(&buf, nil))
	defer logging.Replace(prev)
	slog.New(harnessLogHandler{}).With("lane", "ml").WithGroup("g").Info("mlproducer.test.fwd", "k", "v")
	out := buf.String()
	for _, want := range []string{`"msg":"mlproducer.test.fwd"`, `"lane":"ml"`, `"g":{"k":"v"}`} {
		if !strings.Contains(out, want) {
			t.Fatalf("forwarded line %q lacks %s", out, want)
		}
	}
}
