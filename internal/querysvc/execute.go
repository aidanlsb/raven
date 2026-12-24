package querysvc

import (
	"errors"
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/bulkops"
	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/indexschema"
	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/query"
	"github.com/aidanlsb/raven/internal/shellquote"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

type ExecuteRequest struct {
	QueryString string
	Inputs      []string
	IDsOnly     bool
	Limit       int
	Offset      int
	CountOnly   bool
	Apply       []string
	// Projections request per-row values from related rows. Names are unique;
	// callers pass them in the order they should appear.
	Projections []ProjectionSpec
}

// ProjectionSpec is one requested projection: an RQL query that uses the
// primary query's binding, and the field of its root to return.
type ProjectionSpec struct {
	Name   string
	Query  string
	Select string
}

type ExecuteResult struct {
	QueryKind string
	TypeName  string
	Total     int
	Returned  int
	Offset    int
	Limit     int
	IDs       []string
	Objects   []model.Object
	Traits    []model.Trait
	Sections  []model.Section
	Links     []model.Link
	// ProjectionNames lists the requested projections in request order.
	ProjectionNames []string
	// Projected is aligned with the returned rows when projections were
	// requested.
	Projected []query.ProjectedValues
	// Warnings are non-fatal validation and execution diagnostics.
	Warnings []commandexec.Warning
}

type ExecuteQueryRequest = ExecuteRequest
type ExecuteQueryResult = ExecuteResult

func (r *ExecuteResult) HasMore() bool {
	return r != nil && r.Offset+r.Returned < r.Total
}

func (r *ExecuteResult) NextOffset() int {
	if r == nil {
		return 0
	}
	return r.Offset + r.Returned
}

type ApplyPlan struct {
	Command         string
	TraitIDs        []string
	TraitName       string
	NewValue        string
	IDs             []string
	SetUpdates      map[string]string
	AddText         string
	MoveDestination string
	Empty           bool
}

type RunResult struct {
	Query     *ExecuteResult
	IsSaved   bool
	SavedName string
	Warnings  []commandexec.Warning
	ApplyPlan *ApplyPlan
	CountOnly bool
	IDsOnly   bool
}

// Run resolves, validates, refreshes, and executes one query invocation. When
// Apply is present it also builds the nested mutation plan, leaving only nested
// command dispatch and response-envelope shaping to commandimpl.
func Run(rt *vaultruntime.Runtime, req ExecuteRequest) (*RunResult, error) {
	queryString := strings.TrimSpace(req.QueryString)
	if queryString == "" {
		return nil, svcerr.New(codes.ErrMissingArgument, "specify a query string").
			WithSuggestion("Run 'rvn query saved list' to see saved queries")
	}
	if req.Limit < 0 {
		return nil, svcerr.New(codes.ErrInvalidInput, "--limit must be >= 0").
			WithSuggestion("Use --limit 0 for no limit")
	}
	if req.Offset < 0 {
		return nil, svcerr.New(codes.ErrInvalidInput, "--offset must be >= 0").
			WithSuggestion("Use --offset 0 for no offset")
	}
	if len(req.Projections) > 0 && (req.IDsOnly || req.CountOnly || len(req.Apply) > 0) {
		return nil, svcerr.New(codes.ErrInvalidInput, "--project cannot be used with --ids, --count-only, or --apply").
			WithSuggestion("Projections attach values to result rows; run the query in row mode")
	}
	if len(req.Apply) > 0 && (req.Limit > 0 || req.Offset > 0 || req.CountOnly) {
		return nil, svcerr.New(codes.ErrInvalidInput, "--limit, --offset, and --count-only cannot be used with --apply").
			WithSuggestion("Remove pagination/count-only flags when using --apply")
	}
	if err := vaultruntime.Require(rt); err != nil {
		return nil, svcerr.Wrap(codes.ErrInvalidInput, "vault runtime is required", err)
	}
	if rt.VaultCfg == nil {
		return nil, svcerr.New(codes.ErrConfigInvalid, "vault config runtime is required").
			WithSuggestion("Fix raven.yaml and try again")
	}

	name, saved, inputTokens, isSaved := MatchInvocation(rt.VaultCfg, queryString)
	resolvedQuery := queryString
	if isSaved {
		var err error
		resolvedQuery, err = ResolveSavedQuery(name, saved, inputTokens, req.Inputs)
		if err != nil {
			return nil, err
		}
		if !IsFullQueryRoot(resolvedQuery) {
			return nil, svcerr.New(codes.ErrQueryInvalid, fmt.Sprintf("saved query '%s' must start with 'type:', 'trait:', 'section', or 'link'", name))
		}
	}

	if rt.SchemaLoadErr != nil {
		return nil, svcerr.Wrap(codes.ErrSchemaInvalid, "failed to load schema", rt.SchemaLoadErr).
			WithSuggestion("Fix schema.yaml and try again")
	}
	var warnings []commandexec.Warning
	if rt.DB == nil {
		if err := rt.OpenDB(); err != nil {
			return nil, openIndexError(err)
		}
	}

	if !isSaved && !IsFullQueryRoot(resolvedQuery) {
		return nil, svcerr.New(codes.ErrQueryInvalid, "unknown query: "+resolvedQuery).
			WithSuggestion(unknownQuerySuggestion(rt, resolvedQuery))
	}
	if rt.DB == nil {
		return nil, svcerr.New(codes.ErrDatabase, "failed to open database").
			WithSuggestion("Run 'rvn reindex' to rebuild the database")
	}
	compatible, err := rt.DB.SchemaCompatible()
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrDatabase, "failed to read index schema version", err).
			WithSuggestion("Run 'rvn reindex --full' to rebuild the index")
	}
	if !compatible {
		return nil, svcerr.New(codes.ErrDatabaseVersion, "index schema is stale or incompatible").
			WithSuggestion("Run 'rvn reindex --full' to rebuild the index")
	}

	result, err := ExecuteQuery(rt, ExecuteRequest{
		QueryString: resolvedQuery,
		IDsOnly:     req.IDsOnly,
		Limit:       req.Limit,
		Offset:      req.Offset,
		CountOnly:   req.CountOnly,
		Projections: req.Projections,
	})
	if err != nil {
		return nil, executeError(resolvedQuery, err)
	}

	warnings = append(warnings, result.Warnings...)
	runResult := &RunResult{
		Query:     result,
		IsSaved:   isSaved,
		SavedName: name,
		Warnings:  warnings,
		CountOnly: req.CountOnly,
		IDsOnly:   req.IDsOnly,
	}
	if len(req.Apply) > 0 {
		plan, planErr := planApply(result, req.Apply)
		if planErr != nil {
			return nil, planErr
		}
		runResult.ApplyPlan = plan
	}
	return runResult, nil
}

// ExecuteQuery parses, validates, and executes an already-resolved query.
func ExecuteQuery(rt *vaultruntime.Runtime, req ExecuteRequest) (*ExecuteResult, error) {
	if rt == nil || rt.DB == nil {
		return nil, fmt.Errorf("runtime with database is required")
	}
	if req.Limit < 0 {
		return nil, fmt.Errorf("limit must be >= 0")
	}
	if req.Offset < 0 {
		return nil, fmt.Errorf("offset must be >= 0")
	}
	parsed, err := query.Parse(req.QueryString)
	if err != nil {
		return nil, err
	}
	projections, err := parseProjections(req.Projections)
	if err != nil {
		return nil, err
	}
	validator := query.NewValidator(rt.Schema)
	if err := validator.ValidateWithProjections(parsed, projections); err != nil {
		return nil, err
	}
	executor := query.NewExecutor(rt.DB.DB())
	executor.SetDailyDirectory(rt.VaultCfg.GetDailyDirectory())
	executor.SetSchema(rt.Schema)
	runResult, err := executor.Run(parsed, query.RunRequest{
		IDsOnly: req.IDsOnly, CountOnly: req.CountOnly,
		Limit: req.Limit, Offset: req.Offset,
		Projections: projections,
	})
	if err != nil {
		return nil, err
	}
	execWarnings := runResult.Warnings
	if runResult.Total == 0 {
		if w, ok := directScopeHint(executor, parsed); ok {
			execWarnings = append(execWarnings, w)
		}
	}
	return &ExecuteResult{
		QueryKind: queryKindString(parsed.Type), TypeName: parsed.TypeName,
		Total: runResult.Total, Returned: runResult.Returned,
		Offset: req.Offset, Limit: req.Limit, IDs: runResult.IDs,
		Objects: runResult.Objects, Traits: runResult.Traits,
		Sections: runResult.Sections, Links: runResult.Links,
		ProjectionNames: projectionNames(projections),
		Projected:       runResult.Projected,
		Warnings:        queryWarnings(validator.Warnings(), execWarnings),
	}, nil
}

// directScopeHint checks whether an empty query would match rows with its
// has()/in() predicates replaced by contains()/within(). It runs one count
// query, and only for empty results. A failed probe yields no hint: it is
// advisory and must not turn a successful query into an error.
func directScopeHint(executor *query.Executor, parsed *query.Query) (query.Warning, bool) {
	widened, widening := query.WidenDirectScope(parsed)
	if !widening.Changed() {
		return query.Warning{}, false
	}
	probe, err := executor.Run(widened, query.RunRequest{CountOnly: true})
	if err != nil || probe.Total == 0 {
		return query.Warning{}, false
	}
	return query.DirectScopeEmptyWarning(widening, probe.Total), true
}

// parseProjections parses each projection query. Parse errors name the
// projection; semantic checks happen in the validator.
func parseProjections(specs []ProjectionSpec) ([]query.Projection, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	out := make([]query.Projection, 0, len(specs))
	seen := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		if _, dup := seen[spec.Name]; dup {
			return nil, &query.ValidationError{Message: fmt.Sprintf("duplicate projection name '%s'", spec.Name)}
		}
		seen[spec.Name] = struct{}{}
		queryString := strings.TrimSpace(spec.Query)
		if queryString == "" {
			return nil, &query.ValidationError{
				Message:    fmt.Sprintf("projection '%s': query is required", spec.Name),
				Suggestion: "Give each projection a query and a select, for example: {\"query\": \"trait:due at($t)\", \"select\": \"value\"}",
			}
		}
		parsed, err := query.Parse(queryString)
		if err != nil {
			return nil, &query.ValidationError{
				Message:    fmt.Sprintf("projection '%s': parse error: %v", spec.Name, err),
				Suggestion: queryParseSuggestion(queryString),
			}
		}
		out = append(out, query.Projection{Name: spec.Name, Query: parsed, Select: strings.TrimSpace(spec.Select)})
	}
	return out, nil
}

func projectionNames(projections []query.Projection) []string {
	if len(projections) == 0 {
		return nil
	}
	names := make([]string, len(projections))
	for i, p := range projections {
		names[i] = p.Name
	}
	return names
}

// queryWarnings converts query-layer diagnostics into envelope warnings,
// validation warnings first.
func queryWarnings(groups ...[]query.Warning) []commandexec.Warning {
	var out []commandexec.Warning
	for _, group := range groups {
		for _, w := range group {
			out = append(out, commandexec.Warning{Code: w.Code, Message: w.Message, Ref: w.Ref})
		}
	}
	return out
}

func queryKindString(queryType query.QueryType) string {
	switch queryType {
	case query.QueryTypeObject:
		return "type"
	case query.QueryTypeSection:
		return "section"
	case query.QueryTypeLink:
		return "link"
	default:
		return "trait"
	}
}

func executeError(queryString string, err error) error {
	var validationErr *query.ValidationError
	if errors.As(err, &validationErr) {
		return svcerr.Wrap(codes.ErrQueryInvalid, validationErr.Message, err).
			WithSuggestion(validationErr.Suggestion)
	}
	var executionErr *query.ExecutionError
	if errors.As(err, &executionErr) {
		return svcerr.Wrap(codes.ErrQueryInvalid, executionErr.Message, err).
			WithSuggestion(executionErr.Suggestion)
	}
	if _, parseErr := query.Parse(queryString); parseErr != nil {
		return svcerr.Wrap(codes.ErrQueryInvalid, fmt.Sprintf("parse error: %v", parseErr), err).
			WithSuggestion(queryParseSuggestion(queryString))
	}
	if query.IsFTSQuerySyntaxError(err) {
		return svcerr.Wrap(codes.ErrQueryInvalid, "invalid full-text search query", err).
			WithSuggestion("Quote special characters or simplify the content() query and retry.")
	}
	return svcerr.Wrap(codes.ErrDatabase, err.Error(), err).
		WithSuggestion("Run 'rvn reindex' to rebuild the database")
}

func queryParseSuggestion(queryString string) string {
	if hint, ok := querySyntaxHint(queryString); ok {
		return hint
	}
	return "Run 'rvn docs querying query-language' for RQL syntax and examples"
}

func querySyntaxHint(queryString string) (string, bool) {
	trimmed := strings.TrimSpace(queryString)
	lower := strings.ToLower(trimmed)
	if strings.Contains(trimmed, "'") {
		return `RQL strings use double quotes, not single quotes. For example: .status=="open"`, true
	}
	if strings.Contains(" "+lower+" ", " where ") {
		return "RQL does not use 'where'. Put predicates directly after the query root, for example: type:issue .status==open", true
	}
	return "", false
}

func unknownQuerySuggestion(rt *vaultruntime.Runtime, queryString string) string {
	base := "Queries must start with 'type:', 'trait:', 'section', or 'link', or be a saved query name. Run 'rvn query saved list' to see saved queries."
	q := strings.TrimSpace(queryString)
	if q == "" || strings.ContainsAny(q, " \t\r\n") {
		if hint, ok := querySyntaxHint(q); ok {
			return hint
		}
		return base
	}
	if rt.Schema != nil {
		if _, ok := rt.Schema.Types[q]; ok {
			return base + fmt.Sprintf(" Did you mean to query type %q? Try: %s", q, "rvn query type:"+q)
		}
	}
	resolver, err := rt.DB.Resolver(indexschema.ResolverOptions{
		DailyDirectory: rt.VaultCfg.GetDailyDirectory(),
		Schema:         rt.Schema,
	})
	if err != nil {
		return base
	}
	resolved := resolver.Resolve(q)
	if resolved.Ambiguous {
		return base + " Did you mean to resolve a reference? Try: rvn resolve " + shellquote.QuoteIfNeeded(q)
	}
	if resolved.TargetID == "" {
		return base
	}
	return base + fmt.Sprintf(
		" Did you mean to open/read an object reference? Try: %s or %s",
		"rvn read "+shellquote.QuoteIfNeeded(q),
		"rvn open "+shellquote.QuoteIfNeeded(q),
	)
}

func planApply(result *ExecuteResult, applyArgs []string) (*ApplyPlan, error) {
	if result.QueryKind == "link" {
		return nil, unsupportedApplyError(result.QueryKind)
	}
	if result.QueryKind == "section" {
		return nil, svcerr.New(codes.ErrInvalidInput, "--apply is not supported for section queries").
			WithSuggestion("Use 'rvn section move <file#slug>' to move a section")
	}
	rawApply, err := bulkops.ParseRawApply(applyArgs)
	if err != nil {
		return nil, err
	}
	if result.QueryKind == "trait" {
		plan, err := bulkops.PlanTraitApply(rawApply, result.Traits)
		if err != nil {
			return nil, err
		}
		return &ApplyPlan{
			Command:   "update",
			TraitName: plan.TraitName,
			NewValue:  plan.NewValue,
			TraitIDs:  traitIDs(result.Traits),
		}, nil
	}

	ids := make([]string, 0, len(result.Objects)+len(result.Sections))
	if result.QueryKind == "section" {
		for _, row := range result.Sections {
			ids = append(ids, row.ID)
		}
	} else {
		for _, row := range result.Objects {
			ids = append(ids, row.ID)
		}
	}
	ids = dedupeApplyIDs(ids)
	if len(ids) == 0 {
		return &ApplyPlan{Command: rawApply.Command, Empty: true}, nil
	}
	plan, err := bulkops.PlanObjectApply(rawApply, ids)
	if err != nil {
		return nil, err
	}
	switch plan.Command {
	case bulkops.ObjectApplySet:
		return &ApplyPlan{Command: "set", IDs: plan.IDs, SetUpdates: plan.SetUpdates}, nil
	case bulkops.ObjectApplyDelete:
		return &ApplyPlan{Command: "delete", IDs: plan.IDs}, nil
	case bulkops.ObjectApplyAdd:
		return &ApplyPlan{Command: "add", IDs: plan.IDs, AddText: plan.AddText}, nil
	case bulkops.ObjectApplyMove:
		return &ApplyPlan{Command: "move", IDs: plan.IDs, MoveDestination: plan.MoveDestination}, nil
	default:
		return nil, svcerr.New(codes.ErrInvalidInput, fmt.Sprintf("unknown apply command: %s", plan.Command)).
			WithSuggestion("Supported commands: set, delete, add, move")
	}
}

func unsupportedApplyError(queryKind string) error {
	return svcerr.New(codes.ErrInvalidInput, fmt.Sprintf("--apply is not supported for %s queries", queryKind)).
		WithSuggestion("Use --ids and pass results to a compatible command")
}

func dedupeApplyIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func traitIDs(items []model.Trait) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.ID)
	}
	return out
}

func openIndexError(err error) error {
	if mapped := mapIndexAccessError(err); mapped != nil {
		return mapped
	}
	return svcerr.Wrap(codes.ErrDatabase, "failed to open database", err).
		WithSuggestion("Run 'rvn reindex' to rebuild the database")
}

func mapIndexAccessError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := svcerr.AsError(err); ok {
		return err
	}
	if errors.Is(err, index.ErrIndexRebuildRequired) {
		return svcerr.Wrap(codes.ErrDatabaseVersion, "index schema is stale or a rebuild was interrupted", err).
			WithSuggestion("Run 'rvn reindex --full' to rebuild the index")
	}
	if errors.Is(err, index.ErrIndexLocked) {
		return svcerr.Wrap(codes.ErrIndexLocked, "index is locked for rebuild", err).
			WithSuggestion("Wait for the other process to finish and retry")
	}
	var setupErr *vaultruntime.SetupError
	if errors.As(err, &setupErr) && setupErr.Failure == vaultruntime.SetupFailureIndexRebuildRequired {
		return svcerr.Wrap(codes.ErrDatabaseVersion, "index schema is stale or a rebuild was interrupted", err).
			WithSuggestion("Run 'rvn reindex --full' to rebuild the index")
	}
	return nil
}
