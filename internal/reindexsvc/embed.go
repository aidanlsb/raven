package reindexsvc

import (
	"context"
	"fmt"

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

// EmbedMissing embeds every indexed chunk that has no vector for the configured
// model, wherever it is in the vault. Each batch commits on its own, so an
// interrupted pass resumes where it stopped.
//
// Text the provider rejects is skipped and stays in Missing. Any other provider
// failure stops the pass; the result still counts the completed batches.
func EmbedMissing(ctx context.Context, db *index.Database, cfg config.EmbeddingsConfig, progress EmbedProgress) (*EmbedResult, error) {
	modelKey := embedding.ModelKey(cfg)
	coverage, err := db.EmbeddingCoverage(modelKey)
	if err != nil {
		return nil, err
	}
	result := &EmbedResult{Model: cfg.Model, Cached: coverage.Embedded, Missing: coverage.Missing}
	if coverage.Missing == 0 {
		return result, nil
	}
	pending, err := db.PendingChunks(modelKey)
	if err != nil {
		return result, err
	}

	client := embedding.New(cfg)
	for start := 0; start < len(pending); start += embedding.BatchSize {
		batch := pending[start:min(start+embedding.BatchSize, len(pending))]
		stored, err := embedBatch(ctx, client, db, modelKey, batch)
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
	return result, nil
}

// embedBatch embeds and stores one batch. When the provider rejects the batch
// input, it retries each text alone so one bad text cannot block the others.
func embedBatch(ctx context.Context, client *embedding.Client, db *index.Database, modelKey string, batch []index.PendingChunk) (int, error) {
	texts := make([]string, len(batch))
	for i, chunk := range batch {
		texts[i] = chunk.Text
	}
	vectors, err := client.EmbedDocuments(ctx, texts)
	if err == nil {
		if err := db.StoreEmbeddings(modelKey, batch, vectors); err != nil {
			return 0, err
		}
		return len(batch), nil
	}
	if !embedding.IsInputRejected(err) || len(batch) == 1 {
		return 0, err
	}

	stored := 0
	for i := range batch {
		n, singleErr := embedBatch(ctx, client, db, modelKey, batch[i:i+1])
		if singleErr != nil && !embedding.IsInputRejected(singleErr) {
			return stored, singleErr
		}
		stored += n
	}
	if stored == 0 {
		// Every text failed, so the request itself is wrong.
		return 0, err
	}
	return stored, nil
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
	if err := db.PruneEmbeddings(embedding.ModelKey(cfg)); err != nil {
		result.WarningMessages = append(result.WarningMessages, err.Error())
	}
	return nil
}
