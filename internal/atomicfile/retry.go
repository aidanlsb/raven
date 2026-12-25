package atomicfile

import (
	"os"
	"time"
)

// Windows refuses to open a file while another process renames over it, and
// refuses to rename over a file another process has open. Both conditions
// last only as long as the other side's open or rename, so retry briefly.
const (
	shareRetryAttempts = 12
	shareRetryInitial  = 2 * time.Millisecond
	shareRetryMax      = 100 * time.Millisecond
)

// ReadFile reads path like os.ReadFile. On Windows it retries briefly when a
// concurrent WriteFile holds the file, so readers do not fail while a write
// replaces it. Read vault files that WriteFile replaces through this function.
func ReadFile(path string) ([]byte, error) {
	var data []byte
	err := retryShareViolation(func() error {
		var readErr error
		data, readErr = os.ReadFile(path)
		return readErr
	})
	return data, err
}

func retryShareViolation(op func() error) error {
	delay := shareRetryInitial
	var err error
	for attempt := 0; attempt < shareRetryAttempts; attempt++ {
		err = op()
		if err == nil || !isShareViolation(err) {
			return err
		}
		time.Sleep(delay)
		delay = min(delay*2, shareRetryMax)
	}
	return err
}
