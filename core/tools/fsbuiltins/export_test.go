package fsbuiltins

// SetGrepLinkHook installs grepLinkHook for a test and returns the restore.
func SetGrepLinkHook(fn func(stage, path string)) (restore func()) {
	old := grepLinkHook
	grepLinkHook = fn
	return func() { grepLinkHook = old }
}
