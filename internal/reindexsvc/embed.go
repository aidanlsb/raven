package reindexsvc

import (
	"context"
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/config"
	"github.com/aidanlsb/raven/internal/embedding"
	"github.com/aidanlsb/raven/internal/index"
)

// EmbedProgress is called after each batch with the texts handled so far.
type EmbedProgress func(done, total int)

// EmbedResult summarizes one pass over chunks without vectors. Counts are
// distinct chunk texts.
type EmbedResult struct {
	Model string
	// Cached is the number of texts that already had a vector.
	Cached int
	// Embedded is the number of vectors this pass added.
	Embedded int
	// Missing is the number of texts that still have no vector.
	Missing int
}

// Map renders the stable JSON shape.
func (r *EmbedResult) Map() map[string]interface{} {
	return map[string]interface{}{
		"model":    r.Model,
		"cached":   r.Cached,
		"embedded": r.Embedded,
		"missing":  r.Missing,
	}
}

// EmbedMissing embeds every indexed chunk that has no vector for the provider's
// current model identity, wherever it is in the vault. Each batch commits on
// its own, so an interrupted pass resumes where it stopped.
//
// Text the provider rejects is skipped and stays in Missing. Any other provider
// failure stops the pass; the result still counts the completed batches.
func EmbedMissing(ctx context.Context, db *index.Database, cfg config.EmbeddingsConfig, progress EmbedProgress) (*EmbedResult, error) {
	client := embedding.New(cfg)
	storedModel, storedDims, mixed, err := db.EmbeddingIdentity()
	if err != nil {
		return nil, err
	}

	pending, model, dims, err := pendingForCurrentModel(ctx, client, db, storedModel, storedDims, mixed)
	if err != nil {
		return nil, err
	}
	return embedPending(ctx, client, db, pending, model, dims, progress, storedModel != "" || mixed)
}

func embedPending(ctx context.Context, client *embedding.Client, db *index.Database, pending []index.PendingChunk, model string, dims int, progress EmbedProgress, canRestart bool) (*EmbedResult, error) {
	coverage, err := coverageFor(db, model)
	if err != nil {
		return nil, err
	}
	result := &EmbedResult{Model: model, Cached: coverage.Embedded, Missing: coverage.Missing}
	if coverage.Missing == 0 {
		return result, nil
	}

	for start := 0; start < len(pending); start += embedding.BatchSize {
		batch := pending[start:min(start+embedding.BatchSize, len(pending))]
		stored, batchModel, batchDims, err := embedBatch(ctx, client, db, model, dims, batch)
		if err != nil && canRestart && isIdentityChange(err) {
			all, listErr := db.AllChunks()
			if listErr != nil {
				return result, listErr
			}
			return embedPending(ctx, client, db, all, "", 0, progress, false)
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
		// A rejected batch stops the pass only when nothing has ever worked.
		// Otherwise the settings are fine and this text is the problem.
		if err != nil && (!embedding.IsInputRejected(err) || result.Embedded+result.Cached == 0) {
			return result, err
		}
		if progress != nil {
			progress(start+len(batch), len(pending))
		}
	}
	if result.Model != "" {
		coverage, err = db.EmbeddingCoverage(result.Model)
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

func coverageFor(db *index.Database, model string) (index.EmbeddingCoverage, error) {
	if model == "" {
		total, err := db.DistinctChunkCount()
		if err != nil {
			return index.EmbeddingCoverage{}, err
		}
		return index.EmbeddingCoverage{Missing: total}, nil
	}
	return db.EmbeddingCoverage(model)
}

// pendingForCurrentModel learns the provider's current identity when stored
// vectors may be stale, and returns the chunks that still need a vector.
func pendingForCurrentModel(ctx context.Context, client *embedding.Client, db *index.Database, storedModel string, storedDims int, mixed bool) ([]index.PendingChunk, string, int, error) {
	if mixed || storedModel == "" {
		pending, err := db.AllChunks()
		return pending, "", 0, err
	}

	pending, err := db.PendingChunks(storedModel)
	if err != nil {
		return nil, "", 0, err
	}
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
	all, err := db.AllChunks()
	return all, model, len(vectors[0]), err
}

// embedBatch embeds and stores one batch. When the provider rejects the batch
// input, it retries each text alone so one bad text cannot block the others.
func embedBatch(ctx context.Context, client *embedding.Client, db *index.Database, expectModel string, expectDims int, batch []index.PendingChunk) (int, string, int, error) {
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
		if err := db.StoreEmbeddings(model, batch, vectors); err != nil {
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
		n, singleModel, singleDims, singleErr := embedBatch(ctx, client, db, expectModel, expectDims, batch[i:i+1])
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
		// Every text failed, so the request itself is wrong.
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

// embedAfterRun brings vectors up to date once the index itself is complete.
// It opens its own database handle: the rebuild lock is already released, so
// keyword search keeps working while a long embedding pass runs.
func embedAfterRun(ctx context.Context, vaultPath string, cfg config.EmbeddingsConfig, progress EmbedProgress, result *RunResult) error {
	db, err := index.Open(vaultPath)
	if err != nil {
		return wrapDB(err, "failed to open database for embeddings")
	}
	defer db.Close()

	embedded, err := EmbedMissing(ctx, db, cfg, progress)
	result.Embeddings = embedded
	if err != nil {
		result.EmbeddingWarning = fmt.Sprintf("failed to embed vault text: %v", err)
		if embedded != nil {
			result.EmbeddingWarning += fmt.Sprintf(" (%d of %d texts have no vector)",
				embedded.Missing, embedded.Missing+embedded.Cached+embedded.Embedded)
		}
		return nil
	}
	if embedded != nil && embedded.Model != "" {
		if err := db.PruneEmbeddings(embedded.Model); err != nil {
			result.WarningMessages = append(result.WarningMessages, err.Error())
		}
	}
	return nil
}
