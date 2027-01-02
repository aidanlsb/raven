# Query Recipes

Use these as templates and adapt predicates to the local schema.

## Discovery and narrowing

```bash
rvn query 'type:project' --count-only --json
rvn query 'type:project .status==active' --limit 20 --json
rvn query 'type:project sort(.title, desc)' --limit 20 --json
rvn query 'type:project .status==active' --ids --json
```

## References and scope

Lead with the forgiving scope forms `contains(...)`/`within(...)`; traits attach to the nearest section, so `has(trait:todo)`/`in(type:...)` miss todos nested under headings.

```bash
rvn query 'type:meeting contains(ref to([[project/website]]))' --json
rvn query 'type:task .project.status==active' --json
rvn query 'type:person as $p referenced(ref from(type:task .owner==$p .status==open))' --json
rvn query 'type:doc oneof(.project, type:project as $p referenced(ref from(type:issue .project==$p .status==open)))' --json
rvn query 'trait:todo as $t within(section contains(trait:priority at($t)))' --json
rvn query 'type:meeting any(.with, oneof(_, type:person .team==engineering))' --json
rvn query 'section within(type:project .status==active)' --json
rvn query 'type:project contains(trait:todo .value==todo)' --json
rvn query 'trait:todo .value==todo within(type:project .status==active)' --json
rvn query 'ref from(type:task) .field==owner' --json
rvn query 'ref .resolution==missing' --json
rvn query 'type:project contains(ref .resolution!=resolved)' --json
```

## Outgoing links

```bash
rvn query 'type:project contains(link .ext==pdf)' --json
rvn query 'trait:todo at(link .is_image==true)' --json
rvn query 'link .ext==pdf within(type:project)' --json
rvn query 'link in(type:project)' --json
```

Use `contains(link ...)` when the results should remain source entities; use the bare
`link` root when the results should be individual edge rows. Both use the same
complete link-field grammar.

## Trait-centric work

```bash
rvn query 'trait:due .value<today' --json
rvn query 'trait:todo within(type:project .status==active)' --json
rvn query 'trait:todo at(ref to([[person/freya]]))' --json
rvn query 'trait:tags any(.value, _ == "raven")' --json
rvn query 'trait:reviewers any(.value, _ == [[person/freya]])' --json
```

## Related values per row (projections)

```bash
rvn query 'trait:todo as $t .value==todo' --json --project \
  '{"due": {"query": "trait:due at($t)", "select": "value"}, "priority": {"query": "trait:priority at($t)", "select": "value"}}'
rvn query 'type:project as $p .status==active' --json --project \
  '{"open_issues": {"query": "type:issue .project==$p .status==open", "select": "title"}}'
rvn query 'type:issue as $i .status==open' --json --project \
  '{"project_status": {"query": "type:project as $q $i.project==$q", "select": "status"}}'
rvn query 'trait:todo as $t .value==todo' --json --project \
  '{"project": {"query": "type:project contains($t)", "select": "name"}}'
```

## Bulk operations

```bash
rvn query 'type:project has(trait:due .value<today)' --apply 'set status=overdue' --json
rvn query 'type:project has(trait:due .value<today)' --apply 'set status=overdue' --confirm --json
rvn query 'trait:todo .value==todo' --apply 'update todo done' --json
rvn query 'trait:todo .value==todo' --apply 'update todo done' --confirm --json
```

In each pair, the first command previews the bulk change and the second applies
it after approval. Link queries and section queries do not support `--apply`.

## Saved query lifecycle

```bash
rvn query saved set overdue 'trait:due .value<today' --json
rvn query overdue --json
rvn query saved remove overdue --json
```

## Adjacent helpers

```bash
rvn search 'meeting notes' --type meeting --json
rvn backlinks project/website --json
rvn outlinks meeting/team-sync --json
```

## Related guidance

- [Back to Raven Query](../body.md)
- [Query language](query-language.md)
- [Query troubleshooting](query-troubleshooting.md)
- Canonical long-form RQL guide:
  `rvn docs querying query-language --json`
