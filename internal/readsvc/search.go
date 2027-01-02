package readsvc

import (
	"context"
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/querysvc"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

// SearchRequest is one page of a text search.
type SearchRequest struct {
	Query      string
	ObjectType string
	// Filter is an RQL query or saved query invocation. When set, search
	// covers only the text of the objects or sections it returns.
	Filter string
	Limit  int
	Offset int
	// NoRefresh is unused by search itself; index refresh is handled by the
	// session. Kept so callers can pass the command flag through unchanged.
	NoRefresh bool
}

// SearchOutcome is one page of keyword matches.
type SearchOutcome struct {
	Matches  []model.SearchMatch
	Total    int
	Warnings []RefreshWarning
}

// Search runs a keyword search over the vault index.
func Search(_ context.Context, rt *vaultruntime.Runtime, req SearchRequest) (*SearchOutcome, error) {
	if rt == nil || rt.DB == nil {
		return nil, fmt.Errorf("runtime with database is required")
	}
	scope, filterWarnings, err := searchFilterScope(rt, req.Filter)
	if err != nil {
		return nil, err
	}
	matches, total, err := rt.DB.SearchPage(req.Query, req.ObjectType, scope, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	return &SearchOutcome{Matches: matches, Total: total, Warnings: filterWarnings}, nil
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
