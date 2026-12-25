// Package embedsvc refreshes the sibling .raven/embeddings.db vector cache.
package embedsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/config"
	"github.com/aidanlsb/raven/internal/embedding"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

// Progress is called after each batch with the texts handled so far.
type Progress func(done, total int)

// Result summarizes one pass over chunks without vectors. Counts are distinct
// chunk texts.
type Result struct {
	Model string
	// Cached is the number of texts that already had a vector.
	Cached int
	// Embedded is the number of vectors this pass added.
	Embedded int
	// Missing is the number of texts that still have no vector.
	Missing int
	Full    bool
	// Warning is set when the provider failed. Keyword search is unaffected.
	Warning string
}

// Map renders the stable JSON shape.
func (r *Result) Map() map[string]interface{} {
	return map[string]interface{}{
		"model":    r.Model,
		"cached":   r.Cached,
		"embedded": r.Embedded,
		"missing":  r.Missing,
		"full":     r.Full,
	}
}

// RunRequest is one embed pass.
type RunRequest struct {
	Full     bool
	Progress Progress
}

// Run refreshes .raven/embeddings.db from the current index. Incremental runs
// reuse vectors whose (content_hash, model) already exist. Full runs rebuild
// the vector cache from scratch.
func Run(ctx context.Context, rt *vaultruntime.Runtime, req RunRequest) (*Result, error) {
	if err := vaultruntime.Require(rt); err != nil {
		return nil, svcerr.Wrap(codes.ErrInvalidInput, "vault path is required", err)
	}
	cfg := rt.VaultCfg.GetEmbeddingsConfig()
	if cfg == nil {
		return nil, svcerr.New(codes.ErrEmbeddingsNotConfigured, "embed requires an embedding endpoint").
			WithSuggestion("Set search.embeddings.endpoint in raven.yaml, then run 'rvn embed'")
	}
	if err := rt.OpenDB(); err != nil {
		return nil, wrapOpen(err)
	}

	if req.Full {
		if err := index.ResetEmbeddings(rt.VaultPath); err != nil {
			return nil, svcerr.Wrap(codes.ErrDatabase, fmt.Sprintf("failed to reset embeddings database: %v", err), err)
		}
	}

	store, err := index.OpenEmbeddings(rt.VaultPath, true)
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrDatabase, fmt.Sprintf("failed to open embeddings database: %v", err), err)
	}
	defer store.Close()

	result, err := embedMissing(ctx, rt.DB, store, *cfg, req.Progress)
	if result != nil {
		result.Full = req.Full
	}
	if err != nil {
		if result == nil {
			result = &Result{Full: req.Full}
		}
		result.Warning = fmt.Sprintf("failed to embed vault text: %v", err)
		if result.Missing+result.Cached+result.Embedded > 0 {
			result.Warning += fmt.Sprintf(" (%d of %d texts have no vector)",
				result.Missing, result.Missing+result.Cached+result.Embedded)
		}
		return result, nil
	}
	if result != nil && result.Model != "" {
		live, hashErr := rt.DB.ChunkHashes()
		if hashErr != nil {
			return result, hashErr
		}
		if pruneErr := store.PruneEmbeddings(result.Model, live); pruneErr != nil {
			return result, pruneErr
		}
	}
	return result, nil
}

func wrapOpen(err error) error {
	if errors.Is(err, index.ErrIndexRebuildRequired) {
		return svcerr.Wrap(codes.ErrDatabase, "index requires a full reindex", err).
			WithSuggestion("Run 'rvn reindex --full' to rebuild the index, then 'rvn embed'")
	}
	if errors.Is(err, index.ErrIndexLocked) {
		return svcerr.Wrap(codes.ErrIndexLocked, "index is locked for rebuild", err).
			WithSuggestion("Wait for the other process to finish and retry")
	}
	return svcerr.Wrap(codes.ErrDatabase, fmt.Sprintf("failed to open database: %v", err), err)
}

func embedMissing(ctx context.Context, db *index.Database, store *index.EmbedStore, cfg config.EmbeddingsConfig, progress Progress) (*Result, error) {
	client := embedding.New(cfg)
	storedModel, storedDims, mixed, err := store.EmbeddingIdentity()
	if err != nil {
		return nil, err
	}

	pending, model, dims, err := pendingForCurrentModel(ctx, client, db, store, storedModel, storedDims, mixed)
	if err != nil {
		return nil, err
	}
	return embedPending(ctx, client, db, store, pending, model, dims, progress, storedModel != "" || mixed)
}

func embedPending(ctx context.Context, client *embedding.Client, db *index.Database, store *index.EmbedStore, pending []index.PendingChunk, model string, dims int, progress Progress, canRestart bool) (*Result, error) {
	coverage, err := coverageFor(db, store, model)
	if err != nil {
		return nil, err
	}
	result := &Result{Model: model, Cached: coverage.Embedded, Missing: coverage.Missing}
	if coverage.Missing == 0 {
		return result, nil
	}

	for start := 0; start < len(pending); start += embedding.BatchSize {
		batch := pending[start:min(start+embedding.BatchSize, len(pending))]
		stored, batchModel, batchDims, err := embedBatch(ctx, client, store, model, dims, batch)
		if err != nil && canRestart && isIdentityChange(err) {
			all, listErr := db.AllChunks()
			if listErr != nil {
				return result, listErr
			}
			return embedPending(ctx, client, db, store, all, "", 0, progress, false)
		}
		if batchModel != "" {
			if model != "" && batchModel != model {
				return result, fmt.Errorf("embedding provider changed model identity from %q to %q", model, batchModel)
			}
			model = batchModel
			result.Model = model
		}
		if batchDims != 0 {
			if dims != 0 && batchDims != dims {
				return result, fmt.Errorf("embedding provider changed vector length from %d to %d", dims, batchDims)
			}
			dims = batchDims
		}
		result.Embedded += stored
		result.Missing -= stored
		if err != nil && (!embedding.IsInputRejected(err) || result.Embedded+result.Cached == 0) {
			return result, err
		}
		if progress != nil {
			progress(start+len(batch), len(pending))
		}
	}
	if result.Model != "" {
		coverage, err = coverageFor(db, store, result.Model)
		if err != nil {
			return result, err
		}
		result.Cached = coverage.Embedded - result.Embedded
		if result.Cached < 0 {
			result.Cached = 0
		}
		result.Missing = coverage.Missing
	}
	return result, nil
}

func coverageFor(db *index.Database, store *index.EmbedStore, model string) (index.EmbeddingCoverage, error) {
	chunks, err := db.AllChunks()
	if err != nil {
		return index.EmbeddingCoverage{}, err
	}
	if model == "" {
		return index.EmbeddingCoverage{Missing: len(chunks)}, nil
	}
	stored, err := store.Hashes(model)
	if err != nil {
		return index.EmbeddingCoverage{}, err
	}
	return index.EmbeddingCoverageFor(chunks, stored), nil
}

func pendingForCurrentModel(ctx context.Context, client *embedding.Client, db *index.Database, store *index.EmbedStore, storedModel string, storedDims int, mixed bool) ([]index.PendingChunk, string, int, error) {
	all, err := db.AllChunks()
	if err != nil {
		return nil, "", 0, err
	}
	if mixed || storedModel == "" {
		return all, "", 0, nil
	}

	hashes, err := store.Hashes(storedModel)
	if err != nil {
		return nil, "", 0, err
	}
	pending := index.PendingChunks(all, hashes)
	if len(pending) > 0 {
		return pending, storedModel, storedDims, nil
	}

	chunk, ok, err := db.AnyChunk()
	if err != nil || !ok {
		return nil, storedModel, storedDims, err
	}
	vectors, model, err := client.EmbedDocuments(ctx, []string{chunk.Text})
	if err != nil {
		return nil, storedModel, storedDims, err
	}
	if model == storedModel && len(vectors[0]) == storedDims {
		return nil, storedModel, storedDims, nil
	}
	return all, model, len(vectors[0]), nil
}

func embedBatch(ctx context.Context, client *embedding.Client, store *index.EmbedStore, expectModel string, expectDims int, batch []index.PendingChunk) (int, string, int, error) {
	texts := make([]string, len(batch))
	for i, chunk := range batch {
		texts[i] = chunk.Text
	}
	vectors, model, err := client.EmbedDocuments(ctx, texts)
	if err == nil {
		if expectModel != "" && model != expectModel {
			return 0, model, 0, fmt.Errorf("embedding provider changed model identity from %q to %q", expectModel, model)
		}
		if len(vectors) > 0 && expectDims != 0 && len(vectors[0]) != expectDims {
			return 0, model, len(vectors[0]), fmt.Errorf("embedding provider changed vector length from %d to %d", expectDims, len(vectors[0]))
		}
		if err := store.StoreEmbeddings(model, batch, vectors); err != nil {
			return 0, model, 0, err
		}
		dims := 0
		if len(vectors) > 0 {
			dims = len(vectors[0])
		}
		return len(batch), model, dims, nil
	}
	if !embedding.IsInputRejected(err) || len(batch) == 1 {
		return 0, "", 0, err
	}

	stored := 0
	var batchModel string
	var batchDims int
	for i := range batch {
		n, singleModel, singleDims, singleErr := embedBatch(ctx, client, store, expectModel, expectDims, batch[i:i+1])
		if singleModel != "" {
			batchModel = singleModel
		}
		if singleDims != 0 {
			batchDims = singleDims
		}
		if singleErr != nil && !embedding.IsInputRejected(singleErr) {
			return stored, batchModel, batchDims, singleErr
		}
		stored += n
	}
	if stored == 0 {
		return 0, batchModel, batchDims, err
	}
	return stored, batchModel, batchDims, nil
}

func isIdentityChange(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "changed model identity") || strings.Contains(msg, "changed vector length")
}
