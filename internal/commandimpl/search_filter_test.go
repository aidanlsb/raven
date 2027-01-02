package commandimpl

import (
	"context"
	"slices"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/readsvc"
	"github.com/aidanlsb/raven/internal/testutil"
)

func newFilterVault(t *testing.T) *testutil.TestVault {
	t.Helper()
	return testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		WithRavenYAML("queries:\n  active-projects:\n    query: \"type:project .status==active\"\n").
		WithFile("projects/plan.md", "---\ntype: project\ntitle: Plan\nstatus: active\n---\n# Plan\n\n## Money\n\nWhat each customer should cost.\n\n### Discounts\n\nCustomer discounts for early buyers.\n\n## People\n\nWho to recruit first.\n").
		WithFile("projects/old.md", "---\ntype: project\ntitle: Old\nstatus: done\n---\n## Pricing\n\nOld pricing ideas for each customer.\n").
		WithFile("people/alice.md", "---\ntype: person\nname: Alice\n---\nBooks every flight early. @priority(high)\n").
		WithFile("notes/pricing.md", "The word pricing appears here.\n").
		Build()
}

func runSearch(t *testing.T, v *testutil.TestVault, args map[string]any) commandexec.Result {
	t.Helper()
	return HandleSearch(context.Background(), commandexec.Request{VaultPath: v.Path, Args: args})
}

func runReindex(t *testing.T, v *testutil.TestVault, args map[string]any) commandexec.Result {
	t.Helper()
	result := HandleReindex(context.Background(), commandexec.Request{VaultPath: v.Path, Args: args})
	if !result.OK {
		t.Fatalf("HandleReindex(%v) failed: %#v", args, result.Error)
	}
	return result
}

func searchIDs(t *testing.T, result commandexec.Result) []string {
	t.Helper()
	if !result.OK {
		t.Fatalf("search failed: %#v", result.Error)
	}
	var ids []string
	for _, item := range result.Data.(readsvc.SearchResult).Items {
		ids = append(ids, item.ObjectID)
	}
	return ids
}

func sortedSearchIDs(t *testing.T, args map[string]any, v *testutil.TestVault) []string {
	t.Helper()
	ids := searchIDs(t, runSearch(t, v, args))
	slices.Sort(ids)
	return ids
}

func TestSearchFilterScopesSearchedText(t *testing.T) {
	t.Parallel()
	v := newFilterVault(t)
	runReindex(t, v, nil)

	tests := []struct {
		name string
		args map[string]any
		want []string
	}{
		{
			name: "no filter searches the whole vault",
			args: map[string]any{"query": "pricing"},
			want: []string{"notes/pricing", "projects/old", "projects/old#pricing"},
		},
		{
			name: "object results cover the note and its sections",
			args: map[string]any{"query": "pricing", "filter": "type:project"},
			want: []string{"projects/old", "projects/old#pricing"},
		},
		{
			name: "objects outside the results are not searched",
			args: map[string]any{"query": "pricing", "filter": "type:project .status==active"},
			want: nil,
		},
		{
			name: "saved query name",
			args: map[string]any{"query": "customer", "filter": "active-projects"},
			want: []string{"projects/plan", "projects/plan#discounts", "projects/plan#money"},
		},
		{
			name: "section results cover the section and its subsections",
			args: map[string]any{"query": "customer", "filter": "section .title==Money"},
			want: []string{"projects/plan#discounts", "projects/plan#money"},
		},
		{
			name: "subsection results exclude the parent section",
			args: map[string]any{"query": "customer", "filter": "section .title==Discounts"},
			want: []string{"projects/plan#discounts"},
		},
		{
			name: "filter combines with type",
			args: map[string]any{"query": "customer", "filter": "section", "type": "project"},
			want: nil,
		},
		{
			name: "query with no results searches nothing",
			args: map[string]any{"query": "pricing", "filter": "type:project .status==paused"},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sortedSearchIDs(t, tt.args, v)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("ids = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSearchFilterRejectsInvalidFilters(t *testing.T) {
	t.Parallel()
	v := newFilterVault(t)
	runReindex(t, v, nil)

	tests := []struct {
		name   string
		filter string
		code   codes.ErrorCode
	}{
		{name: "trait query", filter: "trait:priority", code: codes.ErrInvalidInput},
		{name: "link query", filter: "link", code: codes.ErrInvalidInput},
		{name: "unknown query", filter: "no-such-query", code: codes.ErrQueryInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := runSearch(t, v, map[string]any{"query": "pricing", "filter": tt.filter})
			if result.OK {
				t.Fatalf("search with filter %q succeeded, want %s", tt.filter, tt.code)
			}
			if result.Error.Code != tt.code {
				t.Fatalf("error code = %s, want %s (%s)", result.Error.Code, tt.code, result.Error.Message)
			}
		})
	}
}
