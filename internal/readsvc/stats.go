package readsvc

import (
	"errors"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

type StatsResult struct {
	FileCount         int
	ObjectCount       int
	TraitCount        int
	RefCount          int
	Revision          index.Revision
	EmbeddingsDB      string
	EmbeddingsPresent *bool
}

func Stats(rt *vaultruntime.Runtime) (*StatsResult, error) {
	if err := vaultruntime.Require(rt); err != nil {
		return nil, svcerr.Wrap(codes.ErrInvalidInput, "vault path is required", err)
	}
	if err := rt.OpenDB(); err != nil {
		if errors.Is(err, index.ErrIndexLocked) {
			return nil, svcerr.Wrap(codes.ErrIndexLocked, "index is locked for rebuild", err).
				WithSuggestion("Wait for the other process to finish and retry")
		}
		return nil, svcerr.Wrap(codes.ErrDatabase, "failed to open database", err).
			WithSuggestion("Run 'rvn reindex' to rebuild the database")
	}
	stats, err := rt.DB.Stats()
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrDatabase, "failed to query stats", err)
	}
	result := &StatsResult{
		FileCount: stats.FileCount, ObjectCount: stats.ObjectCount,
		TraitCount: stats.TraitCount, RefCount: stats.RefCount,
	}
	if rev, revErr := rt.DB.Revision(); revErr == nil {
		result.Revision = rev
	}
	if rt.VaultCfg.GetEmbeddingsConfig() != nil {
		present := index.EmbeddingsExist(rt.VaultPath)
		result.EmbeddingsDB = ".raven/embeddings.db"
		result.EmbeddingsPresent = &present
	}
	return result, nil
}
