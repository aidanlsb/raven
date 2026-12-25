package objectsvc

import (
	"strings"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/contenthash"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultlock"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

// beginContentMutation serializes a file mutation and, when ifMatch is set,
// verifies the current file hash before the caller reads or writes. Preview
// skips the lock unless ifMatch is provided.
func beginContentMutation(rt *vaultruntime.Runtime, filePath, ifMatch string, preview bool) (func(), error) {
	if preview && strings.TrimSpace(ifMatch) == "" {
		return func() {}, nil
	}
	vaultPath := ""
	if rt != nil {
		vaultPath = rt.VaultPath
	}
	release, err := vaultlock.BeginMutation(vaultPath, filePath)
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrFileWrite, "failed to lock vault for write", err).
			WithSuggestion("Close other writers and try again")
	}
	if err := contenthash.Check(filePath, ifMatch); err != nil {
		release()
		return nil, err
	}
	return release, nil
}
