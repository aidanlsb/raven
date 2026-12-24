//go:build integration

package cli_test

import (
	"fmt"
	"testing"

	"github.com/aidanlsb/raven/internal/testutil"
)

func TestIntegration_RQLRelationshipCoverage(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(`version: 1
types:
  company:
    default_path: company/
    name_field: name
    fields:
      name:
        type: string
        required: true
      tier:
        type: number
  project:
    default_path: project/
    name_field: name
    fields:
      name:
        type: string
        required: true
      status:
        type: string
      company:
        type: ref
        target: company
  person:
    default_path: person/
    name_field: name
    fields:
      name:
        type: string
        required: true
      team:
        type: string
  task:
    default_path: task/
    name_field: title
    fields:
      title:
        type: string
        required: true
      status:
        type: string
      project:
        type: ref
        target: project
      collaborators:
        type: ref[]
        target: person
      owner:
        type: ref
        target: person
traits:
  related:
    type: ref
`).
		WithFile("company/acme.md", `---
type: company
name: Acme
tier: 1
---
`).
		WithFile("project/web.md", `---
type: project
name: Website
status: active
company: company/acme
---
`).
		WithFile("person/ada.md", `---
type: person
name: Ada
team: infra
---

@related(person/bob) mentions [[person/ada]]
`).
		WithFile("person/bob.md", `---
type: person
name: Bob
team: platform
---
`).
		WithFile("task/one.md", `---
type: task
title: Ship
status: open
project: project/web
owner: person/ada
collaborators: [person/ada, person/bob]
---
# Work
## Tasks
[[person/bob]]

`).
		Build()

	forward := v.RunCLI("query", "type:task .project.status==active")
	forward.MustSucceed(t)
	forward.AssertResultCount(t, "items", 1)

	twoHop := v.RunCLI("query", "type:task .project.company.tier==1")
	twoHop.MustSucceed(t)
	twoHop.AssertResultCount(t, "items", 1)

	reverse := v.RunCLI("query", "type:person as $p refd(type:task .owner==$p .status==open)")
	reverse.MustSucceed(t)
	reverse.AssertResultCount(t, "items", 1)

	reversePath := v.RunCLI("query", "type:company as $c refd(type:project as $p .company==$c refd(type:task .project==$p))")
	reversePath.MustSucceed(t)
	reversePath.AssertResultCount(t, "items", 1)

	nested := v.RunCLI("query", "type:task refs(type:project refs(type:company .tier==1))")
	nested.MustSucceed(t)
	nested.AssertResultCount(t, "items", 1)

	traitRef := v.RunCLI("query", "type:person refd(trait:related)")
	traitRef.MustSucceed(t)
	traitRef.AssertResultCount(t, "items", 2)

	for _, tc := range []struct {
		q     string
		count int
	}{
		{"type:company as $c refd(type:task .project.company==$c)", 0},
		{"type:person as $p refd(trait:related .value==$p)", 1},
		{"type:task has(section has(section))", 1},
		{"type:person refd([[task/one#work]])", 1},
		{"type:person refd(section .title==Work)", 1},
		{"type:task as $t any(.collaborators, .team!=$t.owner.team)", 1},
		{"type:task as $t any(.collaborators, _==$t.owner)", 1},
	} {
		t.Run(tc.q, func(t *testing.T) {
			result := v.RunCLI("query", tc.q)
			result.MustSucceed(t)
			result.AssertResultCount(t, "items", tc.count)
		})
	}

	idCmp := v.RunCLI("query", "type:task .project==[[project/web]]")
	idCmp.MustSucceed(t)
	idCmp.AssertResultCount(t, "items", 1)

	invalid := v.RunCLI("query", "type:task .status.active==yes")
	if invalid.OK {
		t.Fatal("expected invalid path to fail")
	}

	unbound := v.RunCLI("query", "type:task .owner==$p")
	if unbound.OK {
		t.Fatal("expected unbound binding to fail")
	}

	correlated := v.RunCLI("query", "type:task as $t refs(type:project refd($t))")
	correlated.MustSucceed(t)
	correlated.AssertResultCount(t, "items", 1)

	unused := v.RunCLI("query", "type:task as $t")
	unused.MustSucceed(t)
	unused.AssertHasWarning(t, "QUERY_BINDING_UNUSED")

	unresolved := v.RunCLI("query", "section within([[nope/missing]])")
	unresolved.MustSucceed(t)
	unresolved.AssertResultCount(t, "items", 0)
	unresolved.AssertHasWarning(t, "QUERY_TARGET_UNRESOLVED")
}

func TestIntegration_QueryProjections(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(`version: 1
types:
  project:
    default_path: project/
    name_field: name
    fields:
      name:
        type: string
        required: true
      status:
        type: string
  issue:
    default_path: issue/
    name_field: title
    fields:
      title:
        type: string
        required: true
      status:
        type: string
      project:
        type: ref
        target: project
traits:
  todo:
    type: string
  due:
    type: date
  priority:
    type: string
`).
		WithFile("project/web.md", "---\ntype: project\nname: Website\nstatus: active\n---\n# Tasks\n- @todo(todo) Ship @due(2026-06-12) @priority(high)\n- @todo(todo) Polish\n").
		WithFile("project/app.md", "---\ntype: project\nname: App\nstatus: paused\n---\n- @priority(low)\n- @todo(todo) Ship @priority(other)\n").
		WithFile("issue/a.md", "---\ntype: issue\ntitle: Broken nav\nstatus: open\nproject: project/web\n---\n").
		WithFile("issue/b.md", "---\ntype: issue\ntitle: Slow load\nstatus: open\nproject: project/web\n---\n").
		WithFile("issue/c.md", "---\ntype: issue\ntitle: Old bug\nstatus: closed\nproject: project/web\n---\n").
		Build()
	v.RunCLI("reindex").MustSucceed(t)

	projected := func(t *testing.T, result *testutil.CLIResult) map[string]map[string][]interface{} {
		t.Helper()
		out := map[string]map[string][]interface{}{}
		for _, raw := range result.DataList("items") {
			item := raw.(map[string]interface{})
			key, _ := item["id"].(string)
			if item["trait_type"] != nil {
				key = fmt.Sprintf("%v:%v", item["file_path"], item["line"])
			}
			values := map[string][]interface{}{}
			for name, list := range item["projected"].(map[string]interface{}) {
				values[name] = list.([]interface{})
			}
			out[key] = values
		}
		return out
	}

	todos := v.RunCLI("query", "trait:todo as $t .value==todo", "--project",
		`{"due": {"query": "trait:due at($t)", "select": "value"}, "priority": {"query": "trait:priority at($t)", "select": "value"}}`)
	todos.MustSucceed(t)
	todos.AssertResultCount(t, "items", 3)
	got := projected(t, todos)
	if due := got["project/web.md:7"]["due"]; len(due) != 1 || due[0] != "2026-06-12" {
		t.Fatalf("due for web todo = %v", due)
	}
	if prio := got["project/web.md:8"]["priority"]; len(prio) != 0 {
		t.Fatalf("priority for Polish = %v, want []", prio)
	}
	if prio := got["project/app.md:7"]["priority"]; len(prio) != 1 || prio[0] != "other" {
		t.Fatalf("priority for app todo = %v, want [other] (not the adjacent low)", prio)
	}

	projects := v.RunCLI("query", "type:project as $p", "--project",
		`{"open_issues": {"query": "type:issue .project==$p .status==open", "select": "title"}}`)
	projects.MustSucceed(t)
	byProject := projected(t, projects)
	if issues := byProject["project/web"]["open_issues"]; len(issues) != 2 || issues[0] != "Broken nav" || issues[1] != "Slow load" {
		t.Fatalf("open issues for web = %v", issues)
	}
	if issues := byProject["project/app"]["open_issues"]; len(issues) != 0 {
		t.Fatalf("open issues for app = %v, want []", issues)
	}

	plain := v.RunCLI("query", "type:project as $p")
	plain.MustSucceed(t)
	for _, raw := range plain.DataList("items") {
		if _, ok := raw.(map[string]interface{})["projected"]; ok {
			t.Fatal("projected must be absent without --project")
		}
	}

	v.RunCLI("query", "trait:todo as $t", "--project", `{"due": {"query": "trait:due", "select": "value"}}`).
		MustFailWithMessage(t, "projection 'due': query must use $t")
	v.RunCLI("query", "trait:todo as $t", "--count-only", "--project", `{"due": {"query": "trait:due at($t)", "select": "value"}}`).
		MustFail(t, "INVALID_INPUT")
}

func TestIntegration_QueryDirectScopeHint(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(`version: 1
types:
  project:
    default_path: project/
    name_field: name
    fields:
      name:
        type: string
        required: true
traits:
  todo:
    type: bool
`).
		WithFile("project/web.md", `---
type: project
name: Website
---
# Website
## Tasks
- @todo Ship the homepage
`).
		Build()

	hasWarning := func(r *testutil.CLIResult, code string) bool {
		for _, w := range r.Warnings {
			if w.Code == code {
				return true
			}
		}
		return false
	}

	for _, tc := range []struct {
		name      string
		q         string
		wantCount int
		wantHint  bool
	}{
		{name: "has finds nothing under a heading", q: "type:project has(trait:todo)", wantCount: 0, wantHint: true},
		{name: "in finds nothing under a heading", q: "trait:todo in(type:project)", wantCount: 0, wantHint: true},
		{name: "recursive form matches", q: "type:project contains(trait:todo)", wantCount: 1},
		{name: "non-empty direct result", q: "section has(trait:todo)", wantCount: 1},
		{name: "widening would not help", q: "type:project has(section .title==Missing)", wantCount: 0},
		{name: "negated has", q: "type:project !has(trait:todo) .name==Nope", wantCount: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := v.RunCLI("query", tc.q)
			result.MustSucceed(t)
			result.AssertResultCount(t, "items", tc.wantCount)
			if got := hasWarning(result, "QUERY_DIRECT_SCOPE_EMPTY"); got != tc.wantHint {
				t.Fatalf("QUERY_DIRECT_SCOPE_EMPTY present = %v, want %v; warnings: %+v", got, tc.wantHint, result.Warnings)
			}
		})
	}

	count := v.RunCLI("query", "type:project has(trait:todo)", "--count-only")
	count.MustSucceed(t)
	count.AssertHasWarning(t, "QUERY_DIRECT_SCOPE_EMPTY")
}
