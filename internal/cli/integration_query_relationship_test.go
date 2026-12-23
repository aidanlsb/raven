//go:build integration

package cli_test

import (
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
