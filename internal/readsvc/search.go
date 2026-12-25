package readsvc

import (
	"context"
	"fmt"
	"time"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/config"
	"github.com/aidanlsb/raven/internal/embedding"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/reindexsvc"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

// Search modes accepted by SearchRequest.Mode.
const (
	SearchModeKeyword  = "keyword"
	SearchModeSemantic = "semantic"
	SearchModeHybrid   = "hybrid"
)

const (
	// maxSearchEmbeds is the most chunks a search embeds before it runs. That
	// covers recent edits. Larger gaps are left to `rvn reindex`.
	maxSearchEmbeds = 64

	// searchEmbedTimeout bounds all provider calls in one search.
	searchEmbedTimeout = 30 * time.Second
)

// SearchRequest is one page of a text search.
type SearchRequest struct {
	Query      string
	ObjectType string
	// Mode is empty for the vault default: hybrid when embeddings are
	// configured, keyword otherwise. A named mode either runs or fails.
	Mode   string
	Limit  int
	Offset int
	// NoRefresh skips embedding recent edits.
	NoRefresh bool
}

// SearchOutcome is one page of matches. Mode is the search that ran, or empty
// when the vault does not configure embeddings.
type SearchOutcome struct {
	Mode     string
	Matches  []model.SearchMatch
	Total    int
	Warnings []RefreshWarning
}

// Search runs a keyword, semantic, or hybrid search. In the default mode, an
// embedding failure falls back to keyword search with a warning.
func Search(ctx context.Context, rt *vaultruntime.Runtime, req SearchRequest) (*SearchOutcome, error) {
	if rt == nil || rt.DB == nil {
		return nil, fmt.Errorf("runtime with database is required")
	}
	cfg := rt.VaultCfg.GetEmbeddingsConfig()

	mode := req.Mode
	switch mode {
	case SearchModeKeyword:
	case SearchModeSemantic, SearchModeHybrid:
		if cfg == nil {
			return nil, svcerr.New(codes.ErrEmbeddingsNotConfigured, fmt.Sprintf("%s search requires an embedding provider", mode)).
				WithSuggestion("Set search.embeddings in raven.yaml and run 'rvn reindex', or use --mode keyword")
		}
	case "":
		mode = SearchModeKeyword
		if cfg != nil {
			mode = SearchModeHybrid
		}
	default:
		return nil, svcerr.New(codes.ErrInvalidInput, fmt.Sprintf("unknown search mode %q", mode)).
			WithSuggestion("Use --mode keyword, semantic, or hybrid")
	}
	if mode == SearchModeKeyword {
		return keywordSearch(rt, req)
	}

	ctx, cancel := context.WithTimeout(ctx, searchEmbedTimeout)
	defer cancel()
	prepared, err := prepareVectorSearch(ctx, rt, *cfg, req)
	if err != nil {
		return nil, err
	}
	if prepared.unavailable != nil {
		if req.Mode != "" {
			return nil, prepared.unavailable.asError()
		}
		outcome, err := keywordSearch(rt, req)
		if err != nil {
			return nil, err
		}
		outcome.Warnings = append(outcome.Warnings, prepared.unavailable.asWarning())
		return outcome, nil
	}

	found, err := rt.DB.VectorSearch(index.VectorSearchRequest{
		Query:      req.Query,
		ObjectType: req.ObjectType,
		Model:      prepared.model,
		Vector:     prepared.queryVector,
		Hybrid:     mode == SearchModeHybrid,
		Limit:      req.Limit,
		Offset:     req.Offset,
	})
	if err != nil {
		return nil, err
	}
	outcome := &SearchOutcome{Mode: mode, Matches: found.Matches, Total: found.Total}
	if prepared.missing > 0 {
		outcome.Warnings = append(outcome.Warnings, RefreshWarning{
			Code:    codes.WarnEmbeddingsIncomplete,
			Message: fmt.Sprintf("%d text(s) have no embedding, so semantic matches may be missing", prepared.missing),
			Ref:     "Run 'rvn reindex' to embed them",
		})
	}
	if found.Mismatched > 0 {
		outcome.Warnings = append(outcome.Warnings, RefreshWarning{
			Code:    codes.WarnEmbeddingsIncomplete,
			Message: fmt.Sprintf("%d embedding(s) have a different length than the query's, so the provider's model has changed", found.Mismatched),
			Ref:     "Run 'rvn reindex --full' to embed the vault again",
		})
	}
	return outcome, nil
}

func keywordSearch(rt *vaultruntime.Runtime, req SearchRequest) (*SearchOutcome, error) {
	matches, total, err := rt.DB.SearchPage(req.Query, req.ObjectType, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	outcome := &SearchOutcome{Matches: matches, Total: total}
	if rt.VaultCfg.GetEmbeddingsConfig() != nil {
		outcome.Mode = SearchModeKeyword
	}
	return outcome, nil
}

// vectorUnavailable explains why a vector search cannot run right now.
type vectorUnavailable struct {
	code    codes.WarningCode
	message string
	hint    string
	cause   error
}

func (u *vectorUnavailable) asError() error {
	return svcerr.Wrap(codes.ErrEmbeddingFailed, u.message, u.cause).
		WithSuggestion(u.hint + ", or use --mode keyword")
}

func (u *vectorUnavailable) asWarning() RefreshWarning {
	return RefreshWarning{Code: u.code, Message: u.message + "; showing keyword matches only", Ref: u.hint}
}

type preparedVectorSearch struct {
	queryVector []float32
	model       string
	missing     int
	unavailable *vectorUnavailable
}

// prepareVectorSearch embeds a small number of recent edits and the query. The
// returned error is for index failures only; provider trouble is reported as
// unavailable.
func prepareVectorSearch(ctx context.Context, rt *vaultruntime.Runtime, cfg config.EmbeddingsConfig, req SearchRequest) (*preparedVectorSearch, error) {
	hasEmbeddings, err := rt.DB.HasEmbeddings()
	if err != nil {
		return nil, err
	}

	var (
		queryVector []float32
		model       string
		missing     int
		embedded    int
	)
	if hasEmbeddings {
		queryVector, model, err = embedding.New(cfg).EmbedQuery(ctx, req.Query)
		if err != nil {
			return &preparedVectorSearch{unavailable: providerFailure(err)}, nil
		}
		coverage, err := rt.DB.EmbeddingCoverage(model)
		if err != nil {
			return nil, err
		}
		missing = coverage.Missing
		embedded = coverage.Embedded
	} else {
		total, err := rt.DB.DistinctChunkCount()
		if err != nil {
			return nil, err
		}
		missing = total
	}

	if missing > 0 && missing <= maxSearchEmbeds && ShouldRefresh(rt, req.NoRefresh, nil) {
		result, err := reindexsvc.EmbedMissing(ctx, rt.DB, cfg, nil)
		if err != nil && !embedding.IsInputRejected(err) {
			return &preparedVectorSearch{unavailable: providerFailure(err)}, nil
		}
		if result != nil {
			missing = result.Missing
			embedded = result.Cached + result.Embedded
			if result.Model != "" {
				if model != "" && result.Model != model {
					return &preparedVectorSearch{unavailable: &vectorUnavailable{
						code:    codes.WarnEmbeddingsIncomplete,
						message: "the embedding provider changed model identity while searching",
						hint:    "Run 'rvn reindex --full' to embed the vault again",
					}}, nil
				}
				model = result.Model
			}
		}
	}
	if embedded == 0 && missing > 0 {
		return &preparedVectorSearch{unavailable: &vectorUnavailable{
			code:    codes.WarnEmbeddingsIncomplete,
			message: "the vault has no embeddings for the current model",
			hint:    "Run 'rvn reindex' to embed the vault",
		}}, nil
	}

	if queryVector == nil {
		queryVector, model, err = embedding.New(cfg).EmbedQuery(ctx, req.Query)
		if err != nil {
			return &preparedVectorSearch{unavailable: providerFailure(err)}, nil
		}
	}
	return &preparedVectorSearch{queryVector: queryVector, model: model, missing: missing}, nil
}

func providerFailure(err error) *vectorUnavailable {
	return &vectorUnavailable{
		code:    codes.WarnEmbeddingsUnavailable,
		message: fmt.Sprintf("could not embed text for semantic search: %v", err),
		hint:    "Check that the endpoint in search.embeddings is running",
		cause:   err,
	}
}
