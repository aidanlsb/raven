package commandimpl

import (
	"slices"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/testutil"
)

func newFilterVault(t *testing.T) *testutil.TestVault {
	t.Helper()
	embedder := testutil.NewFakeEmbedder(t)
	return testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		WithRavenYAML(embedder.VaultConfig()+"queries:\n  active-projects:\n    query: \"type:project .status==active\"\n").
		WithFile("projects/plan.md", "---\ntype: project\ntitle: Plan\nstatus: active\n---\n# Plan\n\n## Money\n\nWhat each customer should cost.\n\n### Discounts\n\nCustomer discounts for early buyers.\n\n## People\n\nWho to recruit first.\n").
		WithFile("projects/old.md", "---\ntype: project\ntitle: Old\nstatus: done\n---\n## Pricing\n\nOld pricing ideas for each customer.\n").
		WithFile("people/alice.md", "---\ntype: person\nname: Alice\n---\nBooks every flight early. @priority(high)\n").
		WithFile("notes/pricing.md", "The word pricing appears here.\n").
		Build()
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
	runEmbed(t, v, nil)

	tests := []struct {
		name string
		args map[string]any
		want []string
	}{
		{
			name: "no filter searches the whole vault",
			args: map[string]any{"query": "pricing", "mode": "keyword"},
			want: []string{"notes/pricing", "projects/old", "projects/old#pricing"},
		},
		{
			name: "object results cover the note and its sections",
			args: map[string]any{"query": "pricing", "mode": "keyword", "filter": "type:project"},
			want: []string{"projects/old", "projects/old#pricing"},
		},
		{
			name: "objects outside the results are not searched",
			args: map[string]any{"query": "pricing", "mode": "keyword", "filter": "type:project .status==active"},
			want: nil,
		},
		{
			name: "saved query name",
			args: map[string]any{"query": "customer", "mode": "keyword", "filter": "active-projects"},
			want: []string{"projects/plan", "projects/plan#discounts", "projects/plan#money"},
		},
		{
			name: "section results cover the section and its subsections",
			args: map[string]any{"query": "customer", "mode": "keyword", "filter": "section .title==Money"},
			want: []string{"projects/plan#discounts", "projects/plan#money"},
		},
		{
			name: "subsection results exclude the parent section",
			args: map[string]any{"query": "customer", "mode": "keyword", "filter": "section .title==Discounts"},
			want: []string{"projects/plan#discounts"},
		},
		{
			name: "filter combines with type",
			args: map[string]any{"query": "customer", "mode": "keyword", "filter": "section", "type": "project"},
			want: nil,
		},
		{
			name: "query with no results searches nothing",
			args: map[string]any{"query": "pricing", "mode": "hybrid", "filter": "type:project .status==paused"},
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

func TestSearchFilterSemanticAndHybrid(t *testing.T) {
	t.Parallel()
	v := newFilterVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)

	for _, mode := range []string{"semantic", "hybrid"} {
		ids := searchIDs(t, runSearch(t, v, map[string]any{"query": "fee", "mode": mode, "filter": "type:project .status==active"}))
		if !slices.Contains(ids, "projects/plan#money") {
			t.Fatalf("%s ids = %v, want projects/plan#money", mode, ids)
		}
		for _, id := range ids {
			if !strings.HasPrefix(id, "projects/plan") {
				t.Fatalf("%s ids = %v, want only text from projects/plan", mode, ids)
			}
		}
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
			result := runSearch(t, v, map[string]any{"query": "pricing", "mode": "keyword", "filter": tt.filter})
			if result.OK {
				t.Fatalf("search with filter %q succeeded, want %s", tt.filter, tt.code)
			}
			if result.Error.Code != tt.code {
				t.Fatalf("error code = %s, want %s (%s)", result.Error.Code, tt.code, result.Error.Message)
			}
		})
	}
}
