# Raven Query

Use this skill for structured retrieval, text search, link traversal, and saved query management.

This skill is CLI-first. Use MCP as a fallback when CLI access is unavailable, preserving the same JSON and preview/apply expectations.

## Operating rules

- Use `rvn query` for structured filters when type, field, trait, or link shape is known.
- Use `rvn search` for open-ended text discovery when structure is unknown.
- Always pass `--json` so output is deterministic and parseable.
- Use single-quoted query strings in shell invocations to avoid shell expansion.
- Decide early whether the result should be objects (`type:<type>`), sections (`section`), traits (`trait:<name>`), reference edges (`ref`), or outgoing link edges (`link`).
- Use canonical object IDs in direct reference targets such as
  `contains(ref to([[project/raven]]))`; short forms are resolution sugar and can become ambiguous.
- Scope predicates are root-dependent and traits attach to the nearest section: prefer the forgiving forms `contains(...)`/`within(...)` over `has(...)`/`in(...)` for inline traits under headings. `type:project has(trait:todo)` usually returns nothing; use `type:project contains(trait:todo .value==todo)`.
- Use `contains(ref ...)` / `contains(link ...)` on type and section rows, and
  `at(ref ...)` / `at(link ...)` on trait rows. Use the bare `ref` or `link`
  root when the result should be edge rows.
- Count or sample before pulling large result sets into context.
- Use `sort(.field)` / `sort(.field, desc)` on the top-level query when result
  order matters. Repeat for multi-field sorts. Do not put `sort()` inside
  subqueries, `|` branches, or parentheses.
- To relate a nested row to an outer one, bind the outer root with `as $name`
  and use `$name` inside (`type:person as $p referenced(ref from(type:task .owner==$p))`).
  There is no `this`.
- When each result needs related values (a todo's due date, a project's open
  issues), use `--project` on one query rather than a query per row. Bind the
  primary root and give each projection a query that uses the binding plus a
  bare `select` field:
  `rvn query 'trait:todo as $t .value==todo' --project '{"due": {"query": "trait:due at($t)", "select": "value"}}' --json`.
- Read `QUERY_TARGET_UNRESOLVED` and `QUERY_BINDING_UNUSED` warnings before
  trusting an empty or surprising result.
- For `--apply`, always preview first, then add `--confirm` only when the user approves.

## Choosing query vs search

- `rvn query`: returns schema-aware item rows, real trait rows, or outgoing
  link-edge rows. Use when you know the type, field names, trait names, or link
  target/source criteria. Supports predicates and pagination; object and trait
  queries support bulk apply.
- `rvn search`: returns file/snippet matches ranked by relevance. Use when you
  don't yet know the right type or structural context. A search for `@todo`
  matches literal prose too; use `rvn query 'trait:todo ...'` when you need real
  trait instances. Search supports prefix matching, phrases, and boolean
  operators. JSON includes the same paging fields as query (`total`, `has_more`,
  `next_offset`); page with `--limit` / `--offset`. If the vault configures
  `search.embeddings.endpoint`, run `rvn embed` after `rvn reindex`, to enable
  semantic search; pass `--mode keyword` for phrases and boolean operators, or
  `--mode semantic` for semantic only. To search inside a known
  set of notes, pass `--filter` an RQL query or saved query name, e.g.
  `rvn search "pricing" --filter 'type:meeting contains(ref to([[project/website]]))'`.
- `rvn backlinks`/`rvn outlinks`: direct Raven-reference traversal by object or
  section ID. Use when you need the reference graph around one specific target.

## Typical flow

1. Verify schema shape first: `rvn schema`, `rvn schema type <name>`, `rvn schema trait <name>`.
2. Estimate result size with `--count-only`, or start with a small `--limit` sample.
3. Page with `--limit` and `--offset`; while `has_more` is true, pass the
   returned `next_offset` as the next `--offset`. Use `--ids` when the next step
   is another Raven command.
4. Read only the narrowed results you actually need.
5. If this is repeated work, save the query with `rvn query saved set`.
6. For bulk changes, preview with `rvn query --apply ...`, inspect the results, then add `--confirm` only after approval. Follow with a verification query or `rvn check`.

Section queries can feed `--ids` into `rvn add --stdin` for bulk appends.
Section queries reject `--apply`. Use `rvn section move <file#slug>` for each section.

## Saved queries

- List all saved queries: `rvn query saved list --json`
- Show a saved query definition: `rvn query saved get <name> --json`
- Create or replace: `rvn query saved set <name> '<rql>' --json`
- With declared inputs: `rvn query saved set <name> '<rql with {{args.x}}>' --arg x --json`
- Remove: `rvn query saved remove <name> --json`
- Run a saved query: `rvn query <name> [inputs...] --json`
- Saved definitions persist only RQL, declared args, and description. Put
  `--no-refresh` / `--refresh`, pagination/output flags, `--browse`, and
  `--apply`/`--confirm` on each `rvn query <name>` invocation. Queries refresh
  stale Markdown files automatically unless `--no-refresh` is set or
  `auto_reindex` is false.

## Cross-references

- Use `raven-core` for the read/resolve commands needed to inspect query results.
- Use `raven-maintenance` for `rvn check` after bulk apply operations.

## Load references as needed

- [RQL syntax and predicate semantics](references/query-language.md)
- [Common high-signal patterns](references/query-recipes.md)
- [Error recovery and disambiguation](references/query-troubleshooting.md)
- Canonical long-form RQL guide:
  `rvn docs querying query-language --json`
