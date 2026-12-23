package commandimpl

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/querysvc"
	"github.com/aidanlsb/raven/internal/vaultsession"
)

// HandleQuery executes the canonical `query` command path.
func HandleQuery(ctx context.Context, req commandexec.Request) (out commandexec.Result) {
	start := time.Now()
	sess, failure := openSession(req.VaultPath, vaultsession.Read(refreshPolicy(req.Args)))
	if failure.Error != nil {
		return failure
	}
	defer sess.Close()
	rt := sess.Runtime()

	projections, err := projectionSpecs(req.Args["project"])
	if err != nil {
		return commandexec.Failure("INVALID_INPUT", err.Error(), nil,
			`Pass an object mapping each name to {"query": "<rql>", "select": "<field>"}`)
	}
	applyArgs := keyValuePairs(req.Args["apply"])
	limit, _ := intArg(req.Args, "limit")
	offset, _ := intArg(req.Args, "offset")
	result, err := querysvc.Run(rt, querysvc.ExecuteRequest{
		QueryString: stringArg(req.Args, "query_string"),
		Inputs:      keyValuePairs(req.Args["inputs"]),
		IDsOnly:     boolArg(req.Args, "ids"),
		Limit:       limit,
		Offset:      offset,
		CountOnly:   boolArg(req.Args, "count-only"),
		Apply:       applyArgs,
		Projections: projections,
	})
	if err != nil {
		return commandexec.FromServiceError(err)
	}

	queryTimeMs := time.Since(start).Milliseconds()
	if result.ApplyPlan != nil {
		out = handleQueryApply(ctx, req, result.ApplyPlan, queryTimeMs)
	} else {
		out = shapeQueryResult(result.Query, queryResultShapeOptions{
			IDsOnly:        result.IDsOnly,
			CountOnly:      result.CountOnly,
			IsSavedQuery:   result.IsSaved,
			SavedQueryName: result.SavedName,
			QueryTimeMs:    queryTimeMs,
		})
	}
	if out.OK {
		out.Warnings = append(append(sess.RefreshWarnings(), result.Warnings...), out.Warnings...)
	}
	return out
}

// projectionSpecs decodes the query `project` argument: an object mapping each
// projection name to {"query": ..., "select": ...}. The CLI passes the decoded
// JSON object; a JSON string is accepted too. Names are returned sorted so the
// order is stable.
func projectionSpecs(raw any) ([]querysvc.ProjectionSpec, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case string:
		if strings.TrimSpace(v) == "" {
			return nil, nil
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(v), &decoded); err != nil {
			return nil, fmt.Errorf("invalid project JSON: %w", err)
		}
		return projectionSpecs(decoded)
	case map[string]any:
		names := make([]string, 0, len(v))
		for name := range v {
			names = append(names, name)
		}
		sort.Strings(names)
		specs := make([]querysvc.ProjectionSpec, 0, len(names))
		for _, name := range names {
			entry, ok := v[name].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("projection '%s' must be an object with query and select", name)
			}
			spec := querysvc.ProjectionSpec{Name: name}
			for key, value := range entry {
				text, ok := value.(string)
				if !ok {
					return nil, fmt.Errorf("projection '%s': %s must be a string", name, key)
				}
				switch key {
				case "query":
					spec.Query = text
				case "select":
					spec.Select = text
				default:
					return nil, fmt.Errorf("projection '%s': unknown key '%s' (expected query and select)", name, key)
				}
			}
			specs = append(specs, spec)
		}
		return specs, nil
	default:
		return nil, fmt.Errorf("project must be an object mapping names to {query, select}")
	}
}
