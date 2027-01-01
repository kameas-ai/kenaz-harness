package mlproducer

// test_shims_test.go — names only the tests read, kept out of the
// production files (the unwired sweep's zero-call-site rule).

import "github.com/kameas-ai/kenaz-harness/core/mlproducer/mlcore"

// eventBody is the wire event body (mlcore.EventBody).
type eventBody = mlcore.EventBody

// looksCredential is mlcore.LooksCredential under its historical name.
func looksCredential(tok string) bool { return mlcore.LooksCredential(tok) }
