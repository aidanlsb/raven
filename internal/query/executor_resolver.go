package query

import (
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/indexschema"
	"github.com/aidanlsb/raven/internal/resolver"
)

// SetDailyDirectory sets the daily directory used when building a fallback resolver.
//
// Date shorthand references like [[2026-01-01]] resolve to the bare-date object ID
// (2026-01-01). The daily directory is retained so legacy prefixed references
// (e.g. [[daily/2026-01-01]]) still resolve to the same bare-date object.
func (e *Executor) SetDailyDirectory(dir string) {
	if dir == "" {
		dir = "daily"
	}
	e.dailyDirectory = dir
}

// getResolver returns a resolver for target resolution, creating it if needed.
func (e *Executor) getResolver() (*resolver.Resolver, error) {
	if e.resolver != nil {
		return e.resolver, nil
	}

	res, err := indexschema.BuildResolver(e.db, indexschema.ResolverOptions{
		DailyDirectory: e.dailyDirectory,
		Schema:         e.schema,
	})
	if err != nil {
		return nil, fmt.Errorf("build resolver: %w", err)
	}
	e.resolver = res
	return e.resolver, nil
}

// resolveTarget resolves a reference to an object ID.
// Returns the resolved ID or an error if ambiguous. A target that does not
// resolve is returned unchanged and matches nothing as an ID.
func (e *Executor) resolveTarget(target string) (string, error) {
	id, _, err := e.resolveTargetFound(target)
	return id, err
}

type resolvedTarget struct {
	id    string
	found bool
}

// resolveTargetFound is resolveTarget plus whether the target resolved to an
// indexed object or section. Compiling one predicate can ask for the same
// target several times, so results are kept for the execution.
func (e *Executor) resolveTargetFound(target string) (string, bool, error) {
	if cached, ok := e.resolvedTargets[target]; ok {
		return cached.id, cached.found, nil
	}
	id, found, err := e.lookupTarget(target)
	if err == nil && e.resolvedTargets != nil {
		e.resolvedTargets[target] = resolvedTarget{id: id, found: found}
	}
	return id, found, err
}

func (e *Executor) lookupTarget(target string) (string, bool, error) {
	if id, ok, err := e.tryResolveExactID(target); err != nil {
		return "", false, err
	} else if ok {
		return id, true, nil
	}

	res, err := e.getResolver()
	if err != nil {
		return "", false, err
	}

	result := res.Resolve(target)
	if result.Ambiguous {
		return "", false, newExecutionError(
			fmt.Sprintf("ambiguous reference '%s' - matches: %s", target, strings.Join(result.Matches, ", ")),
			"Use a full object ID/path to disambiguate",
			nil,
		)
	}
	if result.TargetID == "" {
		return target, false, nil
	}
	return result.TargetID, true, nil
}

// resolvePredicateTarget resolves a literal target written as a predicate
// argument, such as within([[x]]), and records a warning when it does not
// resolve. matchesRaw reports whether the predicate still matches stored raw
// reference text for an unresolved target.
func (e *Executor) resolvePredicateTarget(predName, target string, matchesRaw bool) (string, error) {
	id, found, err := e.resolveTargetFound(target)
	if err != nil {
		return "", err
	}
	if !found {
		e.warnings.add(unresolvedTargetWarning(predName, target, matchesRaw))
	}
	return id, nil
}

func (e *Executor) tryResolveExactID(target string) (string, bool, error) {
	return indexschema.TryResolveExactID(e.db, e.schema, e.dailyDirectory, target)
}
