# Querying

Use this guide when composing Raven Query Language (RQL) expressions.

## Start with structure

Every query starts with one root:

- `type:<t>` — file-backed objects
- `section` — Markdown heading sections
- `trait:<name>` — trait instances
- `ref` — Raven reference mentions (body wikilinks and frontmatter ref fields)
- `link` — outgoing Markdown file/URL link edges

Use `contains(ref ...)` / `contains(link ...)` on `type:` and `section`, and
`at(ref ...)` / `at(link ...)` on `trait:`, to filter source rows by edges.
Use `sort(.field)` or `sort(.field, asc|desc)` at the top level to order
results (repeatable).

If you are unsure what types or traits exist:

```text
raven_invoke(command="schema", args={"subcommand":"types"})
raven_invoke(command="schema", args={"subcommand":"traits"})
```

## Query strategy

1. Start with the most specific query that matches the user's intent.
2. If no results, remove one predicate at a time.
3. Prefer structured predicates over broad text search.
4. Use `search` only when the structure is unknown.

## Choosing the retrieval tool

- `query` — real Raven items, real trait instances, reference-edge rows, or outgoing link-edge rows; filter by type/section/trait/ref/link, fields, scope, references, and links.
- `search` — you only know a text fragment and do not yet know the type, trait, or structure. Returns file/snippet matches; it does NOT distinguish a real `@todo` trait from prose that mentions `@todo`. For real traits use `query "trait:todo"`.
- `backlinks <reference>` — incoming references to one object or section (structured equivalent: `query "... referenced(ref from(...))"`; `read` also appends backlinks).
- `outlinks <reference>` — outgoing references from one object (structured equivalent: `query "... contains(ref to(...))"`).
- `resolve <reference>` — map an accepted reference input to its canonical object ID without reading content; use that ID in authored references.
- `read <reference>` — full file content once you have identified the object.
- `objects` — cheap index-backed corpus of every object (`id`, `type`, `name`, `file_path`, no bodies). Page with `limit`/`offset`. Use for fuzzy pickers; do not use it as a substitute for structured `query`.
- `date <date>` — everything for a date; in RQL use `type:date .date==<date>` for the daily-note object or `trait:due .value==<date>` for items due that day.
- If the user asks for actual open tasks, due items, briefs, or typed items, start with `query`.

## Scope predicates are root-dependent

Traits attach to the nearest section, so lead with the forgiving forms:

- From the object side use `contains(trait:...)` (recursive), not `has(trait:...)` (direct-only): `type:project has(trait:todo)` usually returns nothing; use `type:project contains(trait:todo .value==todo)`.
- From the trait side use `within(type:...)` (recursive), not `in(type:...)` (direct-only).
- `has`/`contains` look downward (on `type:`/`section`); `in`/`within` look upward (on `trait:`/`section`).
- `in(...)` is scope containment, not set membership — for "value is one of a set" use `oneof(.field, [a,b])`.
- `at(trait:...)` is available only on trait roots and matches a second trait on
  the same source line. `at($t)` matches traits on the line of the trait bound
  to `$t`, never `$t` itself.

For the complete root/predicate capability matrix, invoke
`raven_invoke(command="docs", args={"section":"querying","topic":"query-language"})`.

## Examples

```text
raven_invoke(command="query", args={"query_string":"type:project .status==active"})
raven_invoke(command="query", args={"query_string":"type:project sort(.title, desc)"})
raven_invoke(command="query", args={"query_string":"trait:todo .value==todo"})
raven_invoke(command="query", args={"query_string":"type:meeting at(ref to([[project/website]]))"})
raven_invoke(command="query", args={"query_string":"type:task .project.status==active"})
raven_invoke(command="query", args={"query_string":"type:person as $p referenced(ref from(type:task .owner==$p .status==open))"})
raven_invoke(command="query", args={"query_string":"type:doc oneof(.project, type:project as $p referenced(ref from(type:issue .project==$p .status==open)))"})
raven_invoke(command="query", args={"query_string":"trait:todo as $t within(section contains(trait:priority at($t)))"})
raven_invoke(command="query", args={"query_string":"link .ext==pdf within(type:project)"})
```

Use `referenced(ref from(...))` for incoming references. Section sources include their full
subtree. To test where one specific reference points, use
`oneof(<reference>, type:...)`: `.project` for a ref field, `.value` for a ref
trait, or `_` inside `any`/`all`/`none` for a ref array. Body mentions never
qualify. Missing references never match, and `!oneof(...)` includes them.

To relate a nested row to an outer one, name the outer row with `as $name`
right after its root and use `$name` inside: `$name.field` in comparisons,
`.ref==$name` or `_==$name` for identity, or `$name` as the target of `in`,
`within`, `to`, `from` (object/section bindings), `has`, `contains`
(section/trait/ref/link), or `at` (trait/ref/link). Example:
`type:task as $t any(.collaborators, _==$t.owner)`. A `$name` that no
enclosing query binds is a validation error.

Two query warnings change how to read a result. `QUERY_TARGET_UNRESOLVED`
means a literal target in `in`/`within`/`to`/`from` resolved to nothing, so
an empty result says nothing about the vault; fix the target.
`QUERY_BINDING_UNUSED` means a declared `$name` is never used, which usually
means a missing correlation.

For text search inside typed queries, use `content("term")`.

## Projections: related values on each row

When the user wants each result *with* related values (each todo with its due
date, each project with its open issues), use `project` instead of running a
second query per row. Bind the primary root, then map each output name to a
query that uses the binding and a bare field of that query's root:

```text
raven_invoke(command="query", args={"query_string":"trait:todo as $t .value==todo","project":{"due":{"query":"trait:due at($t)","select":"value"}}})
raven_invoke(command="query", args={"query_string":"type:project as $p .status==active","project":{"open_issues":{"query":"type:issue .project==$p .status==open","select":"title"}}})
raven_invoke(command="query", args={"query_string":"type:issue as $i .status==open","project":{"project_status":{"query":"type:project as $q $i.project==$q","select":"status"}}})
```

- Each item gets `projected.<name>`, always an array: `[]` means no related
  row has a value, not an error.
- Traversal belongs in the projection query; `select` is never a path.
- A projection that does not use the primary binding is rejected.
- Totals and pagination are unchanged, and only the returned page is
  projected. `project` cannot be combined with `ids`, `count-only`, or
  `apply`.

## Saved queries

Saved queries are named RQL definitions with optional declared inputs and a
description. They do not store runtime execution policy. When invoking one,
pass `no-refresh`, `refresh`, `ids`, `limit`, `offset`, `count-only`,
`project`, `apply`, `confirm`, `pipe`, or `browse` in the current `query` call
as needed.
Queries refresh stale Markdown files automatically; set `no-refresh` to skip
that, or `refresh` to force it when `auto_reindex` is false.

`pipe` and `browse` are interactive CLI presentation choices; MCP agents should
use structured JSON rows or `ids`. `apply` cannot be combined with `limit`,
`offset`, or `count-only`, because it plans against the complete result set.

```text
raven_invoke(command="query", args={"query_string":"open-projects","limit":100})
raven_invoke(command="query", args={"query_string":"project-todos","inputs":{"project":"projects/raven"}})
raven_invoke(command="query_saved_list")
raven_invoke(command="objects", args={"limit":200,"offset":0})
```

Declared saved-query inputs are on each list/get entry as `args` (always an
array). Pass values in `inputs` when invoking `query`.

Sections use the bare `section` query root and return heading-derived rows with
IDs like `file#slug`. Section rows include `line_start`, direct `line_end`, and
`subtree_line_end`. Body appends with `add` use the direct range so they land
before child headings; structural placement with `section_create` and
`section_move` uses complete subtree boundaries. To bulk-append through MCP,
run the section query with `ids=true`, then pass those IDs as `object_ids` to
`add` with `confirm=true`. `stdin=true` is CLI-only. `read` with
`sections=true` returns a file's outline directly.

Do not use query `apply` on section results. Invoke `section_move` separately
for each intended `file#slug`.

Use `contains(link ...)` on type and section roots, and `at(link ...)` on
trait roots, to filter by outgoing non-Raven links, for example
`type:project contains(link .ext==pdf)` or `trait:todo at(link .is_image==true)`.
For both refs and links, a type root covers the whole file
(including section-fragment `source_id` values such as `objectId#slug`), a
section root covers the complete section subtree, and a trait root covers only
the trait's source line.

The bare `link` root returns outgoing Markdown link/image edges to non-Raven
file and URL targets. Both surfaces use the same complete field grammar:
`.source_id`, `.source_type`, `.file_path`, `.line`, `.position_start`,
`.position_end`, `.raw_target`, `.display`, `.is_image`, `.scheme`, `.ext`,
and `.normalized_key`. Line and position fields compare numerically. Use
`within(type:...)` or `within(section ...)` for root source scope.
For `.normalized_key`, URLs lowercase the host and strip only default ports
(`:80` for HTTP and `:443` for HTTPS), preserving path case, query, trailing
slash, and fragment. Files inside the vault use vault-relative POSIX keys;
absolute targets outside the vault remain absolute.
Equality on `.normalized_key` and `.raw_target` is case-sensitive; equality on
other string link fields remains case-insensitive. Every link field is present,
so `exists()`/`!exists()` are rejected; use `.ext==""` for an empty extension.
`link --ids` projects `source_id` once per edge. Link rows are outgoing-only
and do not support `contains(ref to())`, `referenced(ref ...)`, `content()`, arrays, or
`--apply`; there is no inverse because external files and URLs are leaf targets.
Use `in(...)` for direct source scope. Use `trait:<name> at(link ...)` to find
trait lines with matching links, not `link within(trait:<name>)`.

The bare `ref` root returns Raven reference mentions. Filter with `to(...)`,
`from(...)`, `in(...)`, and `within(...)`. `.resolution` is `resolved`,
`ambiguous`, or `missing`. Examples:
`ref to([[person/x]]) within(type:meeting)`,
`ref .resolution==missing`,
`type:project contains(ref .resolution!=resolved)`.

If you see SQLite/FTS errors during full-text search, treat them as query-syntax issues and simplify or quote punctuation-heavy terms.

## Common agent patterns

Real open todos:

```text
raven_invoke(command="query", args={"query_string":"trait:todo .value==todo"})
```

Open todos in briefs:

```text
raven_invoke(command="query", args={"query_string":"trait:todo .value==todo within(type:brief)"})
```

Open todos under a topic heading or section:

```text
raven_invoke(command="query", args={"query_string":"trait:todo .value==todo within(section includes(.title, \"pricing\"))"})
```

Open todos in a path plus structured filter:

```text
raven_invoke(command="query", args={"query_string":"section matches(.file_path, \"^pages/work/\") contains(trait:todo .value==todo)"})
```

Text mentions instead of real traits:

```text
raven_invoke(command="search", args={"query":"@todo pricing"})
```

If the vault configures `search.embeddings.endpoint`, run `embed` after
`reindex` to enable semantic search. Pass `mode` to choose:

```text
raven_invoke(command="search", args={"query":"how do we decide pricing", "mode":"semantic"})
raven_invoke(command="search", args={"query":"\"team meeting\" NOT standup", "mode":"keyword"})
```

Use `keyword` for literal text, phrases, and boolean operators, because semantic
search ignores that syntax. Check `data.mode` to see which search ran.

To search only part of the vault, pass `filter` an RQL query or a saved query
name. Search then covers only the text of what that query returns: a note and
its sections for object results, a section and its subsections for section
results. Results keep their usual shape. A trait or link query fails with
`INVALID_INPUT`; wrap it in an object or section query instead.

```text
raven_invoke(command="search", args={"query":"pricing decisions", "filter":"type:meeting contains(ref to([[project/website]]))"})
raven_invoke(command="search", args={"query":"open risks", "filter":"section .title==Risks"})
```

If this returns relevant files, convert the follow-up to `query` so the result set is trait-aware and safe to mutate.

## Related topics

- `raven://guide/query-cheatsheet`
- `raven://guide/query-at-scale`
- `raven://guide/key-flows`
- `raven://guide/response-contract`
