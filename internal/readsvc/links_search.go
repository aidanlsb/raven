package readsvc

import (
	"fmt"

	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/query"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

// BacklinkOptions controls path variants considered by a backlink read.
type BacklinkOptions struct {
	ObjectsRoot string
	PagesRoot   string
}

func Backlinks(rt *vaultruntime.Runtime, target string) ([]model.Reference, error) {
	return BacklinksWithOptions(rt, target, BacklinkOptions{})
}

// BacklinksWithOptions reads inbound references by running a ref query.
// ObjectsRoot and PagesRoot remain accepted for callers that previously
// needed directory-prefixed variants; those rooted matches still use the
// index helper because `to([[id]])` matches the resolved identity only.
func BacklinksWithOptions(rt *vaultruntime.Runtime, target string, opts BacklinkOptions) ([]model.Reference, error) {
	if rt == nil {
		return nil, fmt.Errorf("runtime is required")
	}
	if err := rt.OpenDB(); err != nil {
		return nil, err
	}
	if opts.ObjectsRoot != "" || opts.PagesRoot != "" {
		return rt.DB.BacklinksWithRoots(target, opts.ObjectsRoot, opts.PagesRoot)
	}
	return queryRefEdges(rt, fmt.Sprintf("ref to([[%s]])", target), true)
}

func Outlinks(rt *vaultruntime.Runtime, source string) ([]model.Reference, error) {
	if rt == nil {
		return nil, fmt.Errorf("runtime is required")
	}
	if rt.DB == nil {
		if err := rt.OpenDB(); err != nil {
			return nil, err
		}
	}
	return queryRefEdges(rt, fmt.Sprintf("ref from([[%s]])", source), false)
}

func queryRefEdges(rt *vaultruntime.Runtime, queryString string, includePositions bool) ([]model.Reference, error) {
	parsed, err := query.Parse(queryString)
	if err != nil {
		return nil, err
	}
	if err := query.NewValidator(nil).Validate(parsed); err != nil {
		return nil, err
	}
	run, err := query.NewExecutor(rt.DB.DB()).Run(parsed, query.RunRequest{})
	if err != nil {
		return nil, err
	}
	out := make([]model.Reference, 0, len(run.Refs))
	for _, row := range run.Refs {
		ref := model.Reference{
			SourceID:    row.SourceID,
			SourceType:  row.SourceType,
			TargetRaw:   row.RawTarget,
			FilePath:    row.FilePath,
			Line:        row.Line,
			DisplayText: row.Display,
			Resolution:  row.Resolution,
		}
		if includePositions {
			ref.PositionStart = row.PositionStart
			ref.PositionEnd = row.PositionEnd
		}
		out = append(out, ref)
	}
	return out, nil
}
