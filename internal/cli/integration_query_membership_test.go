//go:build integration

package cli_test

import (
	"slices"
	"sort"
	"testing"

	"github.com/aidanlsb/raven/internal/testutil"
)

func queryItemIDs(t *testing.T, v *testutil.TestVault, query string) []string {
	t.Helper()
	result := v.RunCLI("query", query)
	result.MustSucceed(t)
	ids := []string{}
	for _, item := range result.DataList("items") {
		if m, ok := item.(map[string]interface{}); ok {
			if id, ok := m["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

// The acceptance scenario for oneof(<reference>, type:...). Project A has two
// open issues, one of which mentions B. B has only a closed issue. One
// document belongs to A, one belongs to B and mentions A, and one has no
// project but carries a project trait in its body.
func TestIntegration_RQLQueryMembership(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(`version: 1
types:
  person:
    default_path: person/
    fields:
      team:
        type: string
  project:
    default_path: project/
    fields:
      status:
        type: string
      owner:
        type: ref
        target: person
  issue:
    default_path: issue/
    fields:
      status:
        type: string
      project:
        type: ref
        target: project
  doc:
    default_path: doc/
    fields:
      project:
        type: ref
        target: project
  meeting:
    default_path: meeting/
    fields:
      with:
        type: ref[]
        target: person
traits:
  project:
    type: ref
  reviewers:
    type: ref[]
`).
		WithFile("person/ada.md", "---\ntype: person\nteam: eng\n---\n").
		WithFile("person/bob.md", "---\ntype: person\nteam: ops\n---\n").
		WithFile("project/a.md", "---\ntype: project\nstatus: active\nowner: person/ada\n---\n").
		WithFile("project/b.md", "---\ntype: project\nstatus: paused\nowner: person/bob\n---\n").
		WithFile("issue/a1.md", "---\ntype: issue\nstatus: open\nproject: project/a\n---\n").
		WithFile("issue/a2.md", "---\ntype: issue\nstatus: open\nproject: project/a\n---\nAlso affects [[project/b]].\n").
		WithFile("issue/b1.md", "---\ntype: issue\nstatus: closed\nproject: project/b\n---\n").
		WithFile("doc/on-a.md", "---\ntype: doc\nproject: project/a\n---\n").
		WithFile("doc/on-b.md", "---\ntype: doc\nproject: project/b\n---\nSee [[project/a]].\n").
		WithFile("doc/none.md", "---\ntype: doc\n---\n@project([[project/a]])\n").
		WithFile("meeting/sync.md", "---\ntype: meeting\nwith: [person/ada, person/bob]\n---\n").
		WithFile("meeting/ops.md", "---\ntype: meeting\nwith: [person/bob]\n---\n").
		WithFile("note.md", "# Notes\n\n@project([[project/b]]) see [[project/a]]\n@project([[project/a]]) see [[project/b]]\n@reviewers([person/ada, bob])\n@reviewers([person/ada])\n").
		Build()
	v.RunCLI("reindex").MustSucceed(t)

	motivating := "type:doc oneof(.project, type:project as $p referenced(ref from(type:issue .project==$p .status==open)))"
	cases := []struct {
		q    string
		want []string
	}{
		{motivating, []string{"doc/on-a"}},
		{"type:doc oneof(.project, type:project .status==active)", []string{"doc/on-a"}},
		{"type:doc !oneof(.project, type:project .status==active)", []string{"doc/none", "doc/on-b"}},
		{"type:doc exists(.project) !oneof(.project, type:project .status==active)", []string{"doc/on-b"}},
		{"type:doc oneof(.project.owner, type:person .team==eng)", []string{"doc/on-a"}},
		{"type:meeting any(.with, oneof(_, type:person .team==eng))", []string{"meeting/sync"}},
		{"type:meeting all(.with, oneof(_, type:person .team==ops))", []string{"meeting/ops"}},
		{"type:issue oneof(.status, [open, blocked])", []string{"issue/a1", "issue/a2"}},
	}
	assertCases := func(t *testing.T) {
		t.Helper()
		for _, tc := range cases {
			if got := queryItemIDs(t, v, tc.q); !slices.Equal(got, tc.want) {
				t.Errorf("%s: got %v, want %v", tc.q, got, tc.want)
			}
		}
	}
	assertCases(t)

	// A trait value refers to its own target, not others on the line.
	traitActive := v.RunCLI("query", "trait:project oneof(.value, type:project .status==active)")
	traitActive.MustSucceed(t)
	traitActive.AssertResultCount(t, "items", 2) // note line 4 and doc/none
	traitInactive := v.RunCLI("query", "trait:project oneof(.value, type:project .status==paused)")
	traitInactive.MustSucceed(t)
	traitInactive.AssertResultCount(t, "items", 1)

	reviewersAny := v.RunCLI("query", "trait:reviewers any(.value, oneof(_, type:person .team==ops))")
	reviewersAny.MustSucceed(t)
	reviewersAny.AssertResultCount(t, "items", 1)
	reviewersAll := v.RunCLI("query", "trait:reviewers all(.value, oneof(_, type:person .team==eng))")
	reviewersAll.MustSucceed(t)
	reviewersAll.AssertResultCount(t, "items", 1)

	// The same IDs come back after a full rebuild.
	v.RunCLI("reindex", "--full").MustSucceed(t)
	assertCases(t)

	// Closing both open issues leaves no matches.
	v.WriteFile("issue/a1.md", "---\ntype: issue\nstatus: closed\nproject: project/a\n---\n")
	v.WriteFile("issue/a2.md", "---\ntype: issue\nstatus: closed\nproject: project/a\n---\nAlso affects [[project/b]].\n")
	// Incremental reindex can miss edits made within the same second.
	v.RunCLI("reindex", "--full").MustSucceed(t)
	if got := queryItemIDs(t, v, motivating); len(got) != 0 {
		t.Fatalf("after closing issues: got %v, want none", got)
	}

	for _, tc := range []struct {
		q   string
		msg string
	}{
		{"type:doc oneof(.project, type:person)", "compares references to type:project, got type:person"},
		{"type:meeting oneof(.with, type:person)", "any(.with, oneof(_, type:...))"},
		{"type:doc oneof(.project, trait:project)", "requires a type: query"},
	} {
		v.RunCLI("query", tc.q).MustFail(t, "QUERY_INVALID").MustFailWithMessage(t, tc.msg)
	}
}
