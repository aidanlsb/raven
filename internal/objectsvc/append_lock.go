package objectsvc

import (
	"github.com/aidanlsb/raven/internal/vaultlock"
)

// acquireAppendLock returns a release function that must be invoked to unlock
// and close the coordinating lock file. The lock is exclusive and serializes
// concurrent appends to the same destination across goroutines and processes.
func acquireAppendLock(vaultPath, destPath string) (release func(), err error) {
	return vaultlock.AcquireFile(vaultPath, destPath)
}
