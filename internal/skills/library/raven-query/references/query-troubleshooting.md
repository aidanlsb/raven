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
- Equality on a `ref` field, such as `.project==[[dup]]`, errors with
  `QUERY_INVALID` when the stored reference is ambiguous. Query membership
  with `oneof(.project, type:...)` silently skips that row and emits no
  warning. Use `rvn check` to find ambiguous references.

## Unexpectedly broad results

- Narrow according to the root: use fields or `contains(trait:...)` on
  `type:` queries, and `within(type:...)` on `trait:` queries. `in(...)` and
  `within(...)` are not valid on every root.
- Use `--limit` and inspect IDs before any apply command.

## Path and `this` errors

- `.` is a property of the current subject. Intermediate hops must be scalar
  `ref` fields; `.status.active` on a string is rejected.
- Use `this` inside nested queries or top-level reference array predicates.
  If a `refd` query that compared fields with `this` stopped matching after
  v0.2.0, the source never referenced the result directly. Test the reference
  with `oneof` instead, for example
  `type:doc oneof(.project, type:project refd(type:issue .project==this .status==open))`,
  or chain `refd(type:project .company==this refd(type:task .project==this))`.
- `oneof(.field, type:...)` rejects `ref[]` fields, non-reference fields, and a
  query whose type differs from the field's declared target. Quantify arrays
  with `any(.field, oneof(_, type:...))`. `!oneof` includes missing references.
- `all(.field, ...)` is false when any `ref[]` element is missing or
  unresolved, including `all(.with, oneof(_, type:person))`.
- Unquoted `.created` on the right-hand side is a path, not the string
  `".created"`. Quote dotted literals: `.ext==".pdf"`.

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
