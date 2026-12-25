package readsvc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/config"
	"github.com/aidanlsb/raven/internal/embedding"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/querysvc"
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
	// searchEmbedTimeout bounds the query embedding call in one search.
	searchEmbedTimeout = 30 * time.Second
)

// SearchRequest is one page of a text search.
type SearchRequest struct {
	Query      string
	ObjectType string
	// Mode is empty for the vault default: hybrid when embeddings are
	// configured, keyword otherwise. A named mode either runs or fails.
	Mode string
	// Filter is an RQL query or saved query invocation. When set, search
	// covers only the text of the objects or sections it returns.
	Filter string
	Limit  int
	Offset int
	// NoRefresh is unused by search itself; index refresh is handled by the
	// session. Kept so callers can pass the command flag through unchanged.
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
				WithSuggestion("Set search.embeddings in raven.yaml and run 'rvn embed', or use --mode keyword")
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
	scope, filterWarnings, err := searchFilterScope(rt, req.Filter)
	if err != nil {
		return nil, err
	}
	outcome, err := runSearch(ctx, rt, cfg, mode, scope, req)
	if err != nil {
		return nil, err
	}
	outcome.Warnings = append(filterWarnings, outcome.Warnings...)
	return outcome, nil
}

func runSearch(ctx context.Context, rt *vaultruntime.Runtime, cfg *config.EmbeddingsConfig, mode string, scope *index.SearchScope, req SearchRequest) (*SearchOutcome, error) {
	if mode == SearchModeKeyword {
		return keywordSearch(rt, scope, req)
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
		outcome, err := keywordSearch(rt, scope, req)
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
		Vectors:    prepared.vectors,
		Hybrid:     mode == SearchModeHybrid,
		Scope:      scope,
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
			Ref:     "Run 'rvn embed' to embed them",
		})
	}
	if found.Mismatched > 0 {
		outcome.Warnings = append(outcome.Warnings, RefreshWarning{
			Code:    codes.WarnEmbeddingsIncomplete,
			Message: fmt.Sprintf("%d embedding(s) have a different length than the query's, so the provider's model has changed", found.Mismatched),
			Ref:     "Run 'rvn embed --full' to embed the vault again",
		})
	}
	return outcome, nil
}

func keywordSearch(rt *vaultruntime.Runtime, scope *index.SearchScope, req SearchRequest) (*SearchOutcome, error) {
	matches, total, err := rt.DB.SearchPage(req.Query, req.ObjectType, scope, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	outcome := &SearchOutcome{Matches: matches, Total: total}
	if rt.VaultCfg.GetEmbeddingsConfig() != nil {
		outcome.Mode = SearchModeKeyword
	}
	return outcome, nil
}

// searchFilterScope runs the filter query and returns the text units its
// results cover. An empty filter returns a nil scope, which searches the whole
// vault. Object results cover the whole note; section results cover the section
// and its subsections. Trait and link results are single lines, which search
// does not index on their own, so they are rejected.
func searchFilterScope(rt *vaultruntime.Runtime, filter string) (*index.SearchScope, []RefreshWarning, error) {
	if strings.TrimSpace(filter) == "" {
		return nil, nil, nil
	}
	run, err := querysvc.Run(rt, querysvc.ExecuteRequest{QueryString: filter, IDsOnly: true})
	if err != nil {
		return nil, nil, err
	}
	warnings := make([]RefreshWarning, 0, len(run.Warnings))
	for _, w := range run.Warnings {
		warnings = append(warnings, RefreshWarning{Code: w.Code, Message: w.Message, Ref: w.Ref})
	}

	var scope *index.SearchScope
	switch run.Query.QueryKind {
	case "type":
		scope, err = rt.DB.SearchScopeForObjects(run.Query.IDs)
	case "section":
		scope, err = rt.DB.SearchScopeForSections(run.Query.IDs)
	default:
		return nil, nil, svcerr.New(codes.ErrInvalidInput,
			fmt.Sprintf("--filter must return objects or sections, but this query returns %ss", run.Query.QueryKind)).
			WithSuggestion("Search covers notes and sections. Wrap the condition in an object or section query, e.g. 'type:meeting contains(trait:todo)'")
	}
	if err != nil {
		return nil, nil, err
	}
	return scope, warnings, nil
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
	vectors     map[string][]byte
	missing     int
	unavailable *vectorUnavailable
}

// prepareVectorSearch embeds the query and loads cached vectors. Search never
// writes .raven/embeddings.db and never sends vault text to the endpoint.
func prepareVectorSearch(ctx context.Context, rt *vaultruntime.Runtime, cfg config.EmbeddingsConfig, req SearchRequest) (*preparedVectorSearch, error) {
	store, err := index.OpenEmbeddings(rt.VaultPath, false)
	if err != nil {
		return nil, err
	}
	if store != nil {
		defer store.Close()
	}

	hasEmbeddings := false
	if store != nil {
		hasEmbeddings, err = store.HasEmbeddings()
		if err != nil {
			return nil, err
		}
	}

	chunks, err := rt.DB.AllChunks()
	if err != nil {
		return nil, err
	}

	if !hasEmbeddings {
		return &preparedVectorSearch{unavailable: &vectorUnavailable{
			code:    codes.WarnEmbeddingsIncomplete,
			message: "the vault has no embeddings for the current model",
			hint:    "Run 'rvn embed' to embed the vault",
		}}, nil
	}

	queryVector, model, err := embedding.New(cfg).EmbedQuery(ctx, req.Query)
	if err != nil {
		return &preparedVectorSearch{unavailable: providerFailure(err)}, nil
	}
	stored, err := store.Hashes(model)
	if err != nil {
		return nil, err
	}
	coverage := index.EmbeddingCoverageFor(chunks, stored)
	vectors, err := store.Vectors(model)
	if err != nil {
		return nil, err
	}
	if coverage.Embedded == 0 && coverage.Missing > 0 {
		return &preparedVectorSearch{unavailable: &vectorUnavailable{
			code:    codes.WarnEmbeddingsIncomplete,
			message: "the vault has no embeddings for the current model",
			hint:    "Run 'rvn embed' to embed the vault",
		}}, nil
	}
	return &preparedVectorSearch{
		queryVector: queryVector,
		model:       model,
		vectors:     vectors,
		missing:     coverage.Missing,
	}, nil
}

func providerFailure(err error) *vectorUnavailable {
	return &vectorUnavailable{
		code:    codes.WarnEmbeddingsUnavailable,
		message: fmt.Sprintf("could not embed text for semantic search: %v", err),
		hint:    "Check that the endpoint in search.embeddings is running",
		cause:   err,
	}
}
