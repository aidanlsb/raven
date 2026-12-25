// Package sectionsvc implements mutations on Markdown-derived sections.
package sectionsvc

import (
	"strings"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/contenthash"
	"github.com/aidanlsb/raven/internal/reindexsvc"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultlock"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

func requireSectionRuntime(rt *vaultruntime.Runtime) error {
	if err := vaultruntime.Require(rt); err != nil {
		return svcerr.Wrap(codes.ErrInvalidInput, "vault path is required", err)
	}
	if rt.VaultCfg == nil {
		return svcerr.New(codes.ErrValidationFailed, "vault config is required").WithSuggestion("Fix raven.yaml and try again")
	}
	return nil
}

// lockSectionMutation acquires the projection lock shared by create/move/delete/rename
// so plan-and-write cannot race a concurrent projection. Preview skips the lock.
// The returned function always releases it and is safe to defer. Index projection
// happens after the service returns, via vaultsession.Mutate.
func lockSectionMutation(rt *vaultruntime.Runtime, preview bool, ifMatch string) (func(), error) {
	return lockSectionMutationMatch(rt, preview, "", ifMatch)
}

func lockSectionMutationMatch(rt *vaultruntime.Runtime, preview bool, filePath, ifMatch string) (func(), error) {
	if err := requireSectionRuntime(rt); err != nil {
		return nil, err
	}
	var releaseWrite func()
	if !preview || strings.TrimSpace(ifMatch) != "" {
		var err error
		releaseWrite, err = vaultlock.BeginMutation(rt.VaultPath, filePath)
		if err != nil {
			return nil, svcerr.Wrap(codes.ErrFileWrite, "failed to lock vault for write", err).
				WithSuggestion("Close other writers and try again")
		}
		if filePath != "" {
			if err := contenthash.Check(filePath, ifMatch); err != nil {
				releaseWrite()
				return nil, err
			}
		}
	}
	lock, err := reindexsvc.LockProjection(rt, preview)
	if err != nil {
		if releaseWrite != nil {
			releaseWrite()
		}
		return nil, err
	}
	return func() {
		if lock != nil {
			_ = lock.Close()
		}
		if releaseWrite != nil {
			releaseWrite()
		}
	}, nil
}

func normalizeMutationError(err error) error {
	if _, ok := svcerr.AsError(err); ok {
		return err
	}
	return svcerr.Wrap(codes.ErrInternal, err.Error(), err)
}
