//go:build !linux

package serve

// platformPeerUID is nil where there is no /proc/net: a local peer cannot be
// identified, so it is never handed the token unless EnvTrustLoopback is set
// (local development).
var platformPeerUID peerUIDFunc

// hardenProcess is a no-op off Linux. Served mode ships only in the Linux
// workbench guest; a desktop `--serve` run is local development.
func hardenProcess() error { return nil }
