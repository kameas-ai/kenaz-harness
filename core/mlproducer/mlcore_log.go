package mlproducer

import (
	"context"
	"log/slog"

	"github.com/kameas-ai/kenaz-harness/core/logging"
	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlcore"
)

// The harness keeps mlcore's log lines in its own log: mlcore discards by
// default (it must not open the harness log when another producer imports
// it), so this package hands it a logger that forwards each record to
// logging.L() at the time it is written. Forwarding late, rather than
// passing logging.L() once, follows logging.Configure and the OTel bridge
// that replace the process logger after start-up.
func init() {
	mlcore.SetLogger(slog.New(harnessLogHandler{}))
}

// harnessLogHandler forwards to logging.L()'s current handler, replaying
// any WithAttrs/WithGroup calls made on it.
type harnessLogHandler struct {
	with []func(slog.Handler) slog.Handler
}

func (h harnessLogHandler) target() slog.Handler {
	t := logging.L().Handler()
	for _, w := range h.with {
		t = w(t)
	}
	return t
}

func (h harnessLogHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.target().Enabled(ctx, l)
}

func (h harnessLogHandler) Handle(ctx context.Context, r slog.Record) error {
	return h.target().Handle(ctx, r)
}

func (h harnessLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.extend(func(t slog.Handler) slog.Handler { return t.WithAttrs(attrs) })
}

func (h harnessLogHandler) WithGroup(name string) slog.Handler {
	return h.extend(func(t slog.Handler) slog.Handler { return t.WithGroup(name) })
}

func (h harnessLogHandler) extend(f func(slog.Handler) slog.Handler) harnessLogHandler {
	with := make([]func(slog.Handler) slog.Handler, len(h.with), len(h.with)+1)
	copy(with, h.with)
	return harnessLogHandler{with: append(with, f)}
}
