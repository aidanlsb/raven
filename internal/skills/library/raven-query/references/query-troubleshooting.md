# Query Troubleshooting

Use this page to diagnose empty, broad, ambiguous, or rejected queries.

## No matches returned

- Check type and field names with `rvn schema`.
- Validate query mode: `type:<type>` vs `section` vs `trait:<name>` vs `link`.
- Remove predicates one-by-one to isolate the failing constraint.
- Scope trap: traits attach to the nearest section, so `type:project has(trait:todo)` (direct-only) usually returns nothing. Use `contains(trait:todo ...)` from the object side or `within(type:project)` from the trait side.

## Ambiguous references

- Resolve the target first: `rvn resolve <reference> --json`.
- Use the returned canonical object ID in `[[...]]`; canonical targets avoid
  ambiguity and are the preferred authoring form.

## Unexpectedly broad results

- Narrow according to the root: use fields or `contains(trait:...)` on
  `type:` queries, and `within(type:...)` on `trait:` queries. `in(...)` and
  `within(...)` are not valid on every root.
- Use `--limit` and inspect IDs before any apply command.

## Path and binding errors

- `.` is a property of the current subject. Intermediate hops must be scalar
  `ref` fields; `.status.active` on a string is rejected.
- `$x is not bound by an enclosing query`: the binding is declared in a
  sibling or inner query, or not at all. Declare it on a query that encloses
  the use.
- `within($t) requires an object or section binding`: the binding's root
  cannot be that predicate's target. `in`/`within`/`refs`/`refd` take
  object/section bindings, `has`/`contains` take section/trait bindings, and
  `at` takes a trait binding.
- `QUERY_BINDING_UNUSED` warning: a declared binding is never used, so the
  correlation you meant to write is missing.
- `QUERY_TARGET_UNRESOLVED` warning: a literal target in `in`/`within`/`refs`/
  `refd` resolves to no object or section. The empty result is not evidence;
  fix the target.
- `QUERY_DIRECT_SCOPE_EMPTY` warning: `has()`/`in()` matched nothing because
  they look at direct relationships only. The message gives the count with
  `contains()`/`within()`; use those for "anywhere inside".
- If a `refd` query compares with a binding but matches nothing, the source
  may not reference the result directly. Test the reference with `oneof`
  instead, for example
  `type:doc oneof(.project, type:project as $p refd(type:issue .project==$p .status==open))`,
  or chain `type:company as $c refd(type:project as $p .company==$c refd(type:task .project==$p))`.
- `oneof(.field, type:...)` rejects `ref[]` fields, non-reference fields, and a
  query whose type differs from the field's declared target. Quantify arrays
  with `any(.field, oneof(_, type:...))`. `!oneof` includes missing references.
- Unquoted `.created` on the right-hand side is a path, not the string
  `".created"`. Quote dotted literals: `.ext==".pdf"`.

## Projection errors

- `projection '<name>': the primary query must declare a binding`: add
  `as $name` after the primary root.
- `projection '<name>': query must use $x`: the projection query ignores the
  primary row, so every row would get the same values. Relate it with
  `at($x)`, `within($x)`, `.field==$x`, or similar.
- `select must be a bare field name`: `select` cannot follow paths. Move the
  traversal into the projection query and select a field of its root.
- `trait projections can only select value`: trait roots expose only `value`.
- An empty `projected.<name>` array means no related row had a value. It is
  not an error.
- `--project cannot be used with --ids, --count-only, or --apply`: run the
  query in row mode.

## Shell parsing issues

- Wrap query strings in single quotes.
- Keep regex and parentheses inside the quoted string.

## Apply rejected or unsafe

- Confirm query type:
  - type query: `set`, `add`, `delete`, `move`
  - trait query: `update <trait> [value]`
  - section query: `--apply` is rejected; use `rvn section move <file#slug>`
  - link query: no `--apply` support
- Re-run without `--confirm` first to inspect preview.

## Saved query input errors

- Declare each placeholder with `--arg <name>` on
  `rvn query saved set`; Raven stores those declarations as `args:` in
  `raven.yaml`. Every `{{args.<name>}}` must match one.
- Pass missing inputs by position or `key=value` pairs.

## Stale index suspicion

- Index-backed reads refresh changed Markdown automatically. Retry the query
  without `--no-refresh`.
- If `auto_reindex` is false: `rvn query ... --refresh --json`.
- If needed after broader file or schema changes: `rvn reindex --json`.

## Related guidance

- [Back to Raven Query](../body.md)
- [Query language](query-language.md)
- [Query recipes](query-recipes.md)
- Canonical long-form RQL guide:
  `rvn docs querying query-language --json`
