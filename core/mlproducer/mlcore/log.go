package mlcore

import (
	"log/slog"
	"sync/atomic"
)

// logger is where mlcore writes its operational log lines (gate changes,
// ship outcomes). It never carries record bodies, raw arguments or tool
// output. The default discards everything, so a producer that never calls
// SetLogger gets no stray stderr or log file; mlcore imports no logging
// package of its own. The harness installs its process logger from
// core/mlproducer.
var logger atomic.Pointer[slog.Logger]

var discardLogger = slog.New(slog.DiscardHandler)

// SetLogger sets the logger mlcore writes to. nil restores the default,
// which discards. Safe to call at any time, from any goroutine.
func SetLogger(l *slog.Logger) {
	logger.Store(l)
}

func log() *slog.Logger {
	if l := logger.Load(); l != nil {
		return l
	}
	return discardLogger
}
