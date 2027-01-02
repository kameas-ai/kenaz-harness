//go:build !darwin

package fs

// onDiskCase is the on-disk spelling of p where the filesystem folds case.
// Only macOS is handled (ondisk_darwin.go); elsewhere p is returned as is.
func onDiskCase(p string) string { return p }
