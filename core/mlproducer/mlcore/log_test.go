package mlcore

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestSetLogger_DefaultDiscardsAndInjectedReceives(t *testing.T) {
	t.Cleanup(func() { SetLogger(nil) })
	SetLogger(nil)
	if log().Handler().Enabled(t.Context(), slog.LevelError) {
		t.Fatal("default mlcore logger is enabled; it must discard")
	}
	var buf bytes.Buffer
	SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	log().Info("mlproducer.test.line", "k", "v")
	if !strings.Contains(buf.String(), "mlproducer.test.line") {
		t.Fatalf("injected logger got %q", buf.String())
	}
	SetLogger(nil)
	buf.Reset()
	log().Info("mlproducer.test.after_reset")
	if buf.Len() != 0 {
		t.Fatalf("SetLogger(nil) did not restore the discard default: %q", buf.String())
	}
}
