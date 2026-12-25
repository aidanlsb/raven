//go:build windows

package atomicfile

import (
	"errors"
	"syscall"
)

// errorSharingViolation is ERROR_SHARING_VIOLATION, which package syscall does
// not name.
const errorSharingViolation syscall.Errno = 32

// isShareViolation reports whether err comes from another process holding the
// file open or mid-rename.
func isShareViolation(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	return errno == errorSharingViolation || errno == syscall.ERROR_ACCESS_DENIED
}
