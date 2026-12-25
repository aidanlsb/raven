package reindexsvc

import (
	"context"
	"fmt"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

type RunRequest struct {
	Full    bool
	DryRun  bool
	Context context.Context

	// Embed also embeds text that has no vector, when the vault configures an
	// embedding provider. Automatic refreshes leave it unset so that ordinary
	// reads and writes never wait on the provider.
	Embed         bool
	EmbedProgress EmbedProgress
}

type RunResult struct {
	FilesIndexed  int
	FilesSkipped  int
	FilesDeleted  int
	FilesExcluded int
	Objects       int
	Traits        int
	References    int
	SchemaRebuilt bool
	Incremental   bool
	DryRun        bool
	Errors        []string

	StaleFiles    []string
	DeletedFiles  []string
	ExcludedFiles []string

	RefsResolved   int
	RefsUnresolved int
	HasRefResult   bool

	WarningMessages []string

	Revision index.Revision

	// Embeddings is nil when the run did not embed.
	Embeddings *EmbedResult
	// EmbeddingWarning is set when the provider failed. The index is complete
	// for keyword search.
	EmbeddingWarning string
}

func (r *RunResult) Data() map[string]interface{} {
	data := map[string]interface{}{
		"files_indexed":  r.FilesIndexed,
		"files_skipped":  r.FilesSkipped,
		"files_deleted":  r.FilesDeleted,
		"files_excluded": r.FilesExcluded,
		"objects":        r.Objects,
		"traits":         r.Traits,
		"references":     r.References,
		"schema_rebuilt": r.SchemaRebuilt,
		"incremental":    r.Incremental,
		"dry_run":        r.DryRun,
		"errors":         r.Errors,
	}
	if r.Revision.Generation != "" {
		data["revision"] = r.Revision.Map()
	}
	if r.Incremental {
		data["stale_files"] = r.StaleFiles
		data["deleted_files"] = r.DeletedFiles
		data["excluded_files"] = r.ExcludedFiles
	}
	if r.HasRefResult {
		data["refs_resolved"] = r.RefsResolved
		data["refs_unresolved"] = r.RefsUnresolved
	}
	if r.Embeddings != nil {
		data["embeddings"] = r.Embeddings.Map()
	}
	return data
}

func wrapDB(err error, msg string) *svcerr.Error {
	return svcerr.Wrap(codes.ErrDatabase, fmt.Sprintf("%s: %v", msg, err), err)
}

func Run(rt *vaultruntime.Runtime, req RunRequest) (*RunResult, error) {
	prep, err := prepare(rt, req)
	if err != nil {
		return nil, err
	}
	defer prep.Close()

	plan, err := planFiles(prep)
	if err != nil {
		return nil, err
	}
	result, err := apply(prep, plan)
	if err != nil {
		return nil, err
	}

	cfg := rt.VaultCfg.GetEmbeddingsConfig()
	if req.Embed && !req.DryRun && cfg != nil {
		ctx := prep.ctx
		prep.Close()
		if err := embedAfterRun(ctx, prep.vaultPath, *cfg, req.EmbedProgress, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}
