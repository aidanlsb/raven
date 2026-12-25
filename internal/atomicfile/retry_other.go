//go:build !windows

package atomicfile

// isShareViolation is always false outside Windows, where renaming over an
// open file and opening a file mid-rename both succeed.
func isShareViolation(error) bool { return false }
