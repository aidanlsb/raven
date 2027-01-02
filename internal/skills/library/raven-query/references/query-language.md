# Query Language Quick Reference

Use this page to check RQL syntax and root-specific predicate rules.

## Query roots

- Object query: `type:<type> [predicates...]`
- Section query: `section [predicates...]`
- Trait query: `trait:<name> [predicates...]`
- Ref query: `ref [predicates...]`
- Link query: `link [predicates...]`

Examples:

```text
type:project .status==active
section .title==Tasks
trait:due .value<today
ref to([[person/x]]) within(type:meeting)
ref .resolution==missing
link .ext==pdf within(type:project)
```

Every query returns exactly one result kind: objects, sections, traits,
reference edges, or outgoing link edges. Use `rvn schema`, `rvn schema type <name>`, and `rvn schema
trait <name>` to verify local names before writing specific predicates.

## Predicate-by-root capability matrix

Scope/structural predicates are root-dependent. Predicates rejected for a root produce a validation error.

| Predicate / family | `type:<t>` | `section` | `trait:<name>` | `ref` | `link` |
|--------------------|:----------:|:---------:|:--------------:|:-----:|:------:|
| Field compares, `exists(.field)` | yes | yes (built-in fields) | yes (`.value`) | yes (built-in fields, including `.resolution`; nullable fields only for `exists()`) | compares only; `exists()` is rejected |
| `oneof(.field, [...])` | yes | yes | yes (`.value`) | yes | yes |
| `oneof(.ref, type:...)` | yes (`ref` fields) | no | yes (`ref` `.value`) | no | no |
| String funcs (`includes`/`startswith`/`endswith`/`matches`) | yes | yes (non-numeric) | yes (`.value`) | yes (string fields) | yes (string fields) |
| `any`/`all`/`none` | yes (array fields) | no | yes (array `.value`) | no | no |
| `has(...)` (direct downward) | yes | yes | no | no | no |
| `contains(...)` (recursive downward) | yes | yes | no | no | no |
| `in(...)` (direct upward scope) | no | yes | yes | yes | yes |
| `within(...)` (recursive upward/source scope) | no | yes | yes | yes | yes |
| `at(trait:...)` / `at(ref ...)` / `at(link ...)` | no | no | yes | no | no |
| `to(...)` / `from(...)` | no | no | no | yes | no |
| `referenced(ref ...)` | yes | yes | no | no | no |
| `content("term")` | yes | yes | yes | no | no |
| `sort(.field)` / `sort(.field, desc)` (top-level only) | yes (scalar fields; `.date` on `type:date`) | yes (built-in fields) | yes (`.value` only) | yes (built-in fields) | yes (built-in fields) |

Scope shortcuts: downward (`has`/`contains`) live on container roots (`type:`/`section`); upward (`in`/`within`) live on contained roots (`trait:`/`section`) and on `ref`/`link` source scope. `has`/`in` are direct-only; `contains`/`within` are recursive.

Traits attach to the nearest section, so lead with the forgiving forms: use `type:project contains(trait:todo ...)` (not `has`) and `trait:todo within(type:project)` (not `in`). `in(...)` is containment scope, not set membership — for value-in-a-set use `oneof(.field, [...])`.

`contains(ref ...)` and `contains(link ...)` on type roots inspect the whole file
(including section-fragment `source_id` values such as `objectId#slug`).
Section roots inspect the complete section subtree. Trait roots use
`at(ref ...)` and `at(link ...)` for the source line.

## Scalar predicates

- Equality and inequality: `.field==value`, `.field!=value`
- Comparisons: `.field<value`, `.field<=value`, `.field>value`, `.field>=value`
- Presence: `exists(.field)`, `!exists(.field)`
- Scalar membership: `oneof(.field, [a,b,"quoted",[[target]]])`
- Query membership: `oneof(.project, type:project .status==active)`

Values can be bare identifiers, quoted strings, or wikilink references.

## String predicates

- `includes(.field, "text")`
- `startswith(.field, "prefix")`
- `endswith(.field, "suffix")`
- `matches(.field, "pattern")` or `matches(.field, /pattern/)`

String functions are case-insensitive by default. Add `true` as the third argument for case-sensitive matching, for example `includes(.name, "API", true)`.

Use string predicates on scalar string-like type fields, trait `.value`, and
the string-valued shared link fields. For array fields, use
`any()`/`all()`/`none()` with `_`. On `ref` fields and `ref[]` elements, string
functions search the resolved target ID and stored raw target, not the
frontmatter JSON token.

## Array predicates

Array quantifiers apply to type-query array fields:

```text
type:project any(.tags, _ == "urgent")
type:project all(.tags, startswith(_, "feature-"))
type:project none(.tags, _ == "deprecated")
```

Element predicates support `_ == value`, `_ != value`, comparisons, string functions, boolean composition, and wikilink values for `ref[]` fields.

## Type-query predicates

Type queries support field predicates plus:

- `has(trait:...)`: matching trait directly on the object
- `has(section...)`: matching section directly under the object
- `contains(trait:...)`: matching trait recursively in the section tree
- `contains(section...)`: matching section recursively in the section tree
- `contains(ref to(...))`: object references a target or matching type query
- `contains(link ...)`: object has an outgoing non-Raven link matching the shared link fields
- `referenced(ref ...)`: object is referenced by a matching ref edge. The same
  predicate is valid on `section` roots. Not valid on `trait:`, `ref`, or `link`.
- `content("term")`: full-text content search within objects

Named refs are paths on the current subject: `type:task .project.status==active`,
multi-hop `.project.company.tier==1`. Inside `any`/`all`/`none` the subject is
the element (`any(.collaborators, .team==infra)`); `_` is the element.

Named bindings relate nested rows to outer ones. Put `as $name` immediately
after a root (`type:task as $t`, `trait:todo as $t`, `section as $s`,
`link as $l`), then use it anywhere inside that query:

- Field paths: `type:task as $t any(.collaborators, _==$t.owner)`.
- Identity: `type:person as $p referenced(ref from(type:task .owner==$p))`; only `==`/`!=`,
  and only object or section bindings.
- Targets: `in`/`within`/`to`/`from` take object or section bindings
  (`type:project as $p contains(trait:todo within($p))`); `has`/`contains`
  take section, trait, ref, or link bindings; `at` takes a trait, ref, or link
  binding (`trait:todo as $t within(section contains(trait:priority at($t)))`).

Names match `[a-z_][a-z0-9_]*`, one per root, and cannot shadow an enclosing
binding. Unused bindings warn with
`QUERY_BINDING_UNUSED`. A literal target in `in`/`within`/`to`/`from` that
resolves to nothing warns with `QUERY_TARGET_UNRESOLVED`; `to` still
matches raw reference text, the others match nothing.

`referenced(ref ...)` requires an incoming reference even with a binding.
Section sources include nested headings. To test where one specific reference
points, use
`oneof(<reference>, type:...)`, for example
`type:doc oneof(.project, type:project as $p referenced(ref from(type:issue .project==$p .status==open)))`.
The left side is a scalar ref path, a ref trait's `.value`, or `_` inside
`any`/`all`/`none`. Missing and unresolved references never match, and
`!oneof(...)` includes them; add `exists(.field)` to exclude them. A `ref[]` field on the left
is rejected; quantify with `any(.with, oneof(_, type:...))` instead.
`.due>.created` compares fields. Quote dotted literals (`.ext==".pdf"`).

Direct `contains(ref to([[target]]))` and field-ref equality match a resolved refs row on
its canonical target id. Unresolved rows still match on the stored raw
target. `referenced(ref from())` uses the same rule. Untyped `contains(ref to())`/`referenced(ref from())` remain “any
edge.”

Scope predicates accept nested type/section queries, wikilinks, or target
shorthands. Prefer canonical object IDs in direct targets; short forms are
resolution sugar and can become ambiguous as the vault grows:

```text
section within(type:project)
type:meeting contains(ref to([[project/website]]))
type:project referenced(ref from(type:meeting))
type:project contains(trait:todo .value==todo)
```

`has()` matches traits/sections directly on the object; `contains()` searches the whole section tree. Because traits attach to the nearest section, a `@todo` under a `## Tasks` heading is not directly on the object — `type:project has(trait:todo)` usually returns nothing, so prefer `type:project contains(trait:todo .value==todo)`.

## Projections

`--project` (MCP: `project`) attaches values from related rows to each result
row. Bind the primary root, then map each output name to a query that uses the
binding and a bare `select` field of that query's root:

```bash
rvn query 'trait:todo as $t .value==todo' --json --project \
  '{"due": {"query": "trait:due at($t)", "select": "value"}}'
rvn query 'type:project as $p .status==active' --json --project \
  '{"open_issues": {"query": "type:issue .project==$p .status==open", "select": "title"}}'
```

Each item gets `projected.<name>`, always an array in file/line order (`[]`
when nothing matches; matches without the field add nothing). `select` is
`value` for traits, a schema field for objects, or a built-in section or link
field, never a path. Put traversal in the projection query instead:
`{"query": "type:project as $q $i.project==$q", "select": "status"}` gives an
issue's project status. A projection that does not use the primary binding is
rejected. Totals and pagination are unchanged; only the returned page is
projected. `--project` cannot be combined with `--ids`, `--count-only`,
`--apply`, or `--browse`, and saved queries do not store it.

## Trait-query predicates

Trait queries support `.value` predicates plus:

- `in(...)`: trait is directly on a matching object or section scope
- `within(...)`: trait is within a matching object or section scope
- `at(trait:...)`: trait is co-located with a matching trait on the same line
- `at($t)`: trait shares a line with the trait bound to `$t` (never `$t` itself)
- `at(ref to(...))`: trait line references a target or matching type query
- `at(link ...)`: trait line contains an outgoing non-Raven link matching the shared link fields
- `content("term")`: term appears in the trait line
- `any(.value, ...)`, `all(.value, ...)`, `none(.value, ...)`: element predicates for array-valued traits

Examples:

```text
trait:todo .value==todo within(type:project .status==active)
trait:due at(trait:todo)
trait:todo at(ref to([[person/freya]]))
trait:tags any(.value, _ == "raven")
trait:reviewers any(.value, _ == [[person/freya]])
```

`in(...)` matches only the direct scope; `within(...)` matches any ancestor scope. Prefer `within(type:project ...)` for inline traits that live under a heading. `in(...)` is scope containment, not set membership — for "value is one of a set" use `oneof(.value, [...])`.

`referenced(ref from(...))`, `has(...)`, downward scope predicates, and arbitrary fields other than `.value` are not valid on trait queries.

## Ref-query predicates

The bare `ref` root returns one indexed Raven reference mention per row: a
body wikilink or a frontmatter `ref`/`ref[]` field. External URLs and files
stay on the `link` root. Result fields include `.source_id`, `.source_type`,
`.file_path`, `.line`, `.position_start`, `.position_end`, `.field`,
`.raw_target`, `.display`, `.target_id`, `.target_type`, and `.resolution`.

`.field` is the frontmatter field name and is absent on body wikilinks.
`.resolution` is always present: `resolved`, `ambiguous`, or `missing`.
`to(...)` filters the target. `from(...)` filters the source. `in(...)` and
`within(...)` filter source scope.

```text
ref to([[person/x]]) within(type:meeting)
ref from(type:task) .field==owner
ref .resolution==missing
type:project contains(ref .resolution!=resolved)
```

## Outgoing link predicates

Use `contains(link ...)` on type and section roots, and `at(link ...)` on trait
roots, to filter source entities by outgoing non-Raven file/URL links:

```text
type:project contains(link .ext==pdf)
section contains(link .scheme==url)
trait:todo at(link .is_image==true)
```

`at(link ...)` and the bare `link` root share exactly these filter fields:
`.source_id`, `.source_type`, `.file_path`, `.line`, `.position_start`,
`.position_end`, `.raw_target`, `.display`, `.is_image`, `.scheme`, `.ext`,
and `.normalized_key`. There is no inverse `linkd()` predicate.

For `.normalized_key`, URLs lowercase the host and strip only default ports
(`:80` for HTTP and `:443` for HTTPS), preserving path case, query, trailing
slash, and fragment. Files inside the vault use vault-relative POSIX keys;
absolute targets outside the vault remain absolute.
Equality on `.normalized_key` and `.raw_target` is case-sensitive; other string
link fields retain case-insensitive equality. Link columns are always present,
so `exists()`/`!exists()` are rejected; use `.ext==""` to match an empty
extension.

## Link-query predicates

The bare `link` root returns one indexed outgoing Markdown link/image edge per
row. Result fields are `.source_id`, `.source_type`, `.file_path`, `.line`,
`.position_start`, `.position_end`, `.raw_target`, `.display`, `.is_image`,
`.scheme`, `.ext`, and `.normalized_key`.

```text
link .ext==pdf within(type:project)
link in(type:project)
link .is_image==true within(section .title==Resources)
link .scheme==url includes(.display, "documentation")
```

All result fields use the same predicate grammar as `contains(link ...)`; line and
position fields compare numerically. `within(type:...)` filters the source file
object; `within(section ...)` filters by the indexed link line in a matching
section subtree. `in(...)` matches direct source scope. Link rows are
outgoing-only and do not support `contains(ref to())`, `contains(link ...)`,
`referenced(ref ...)`, `content()`, structural containment, or arrays.
`link --ids` projects `source_id` once per matching edge, and link queries do
not support `--apply`. Use `trait:<name> at(link ...)` to find trait lines with
matching links, not `link within(trait:<name>)`.

## Sorting

`sort(.field)` orders the top-level result set (`asc` by default). Repeat
`sort(...)` for multi-field priority. It is not a predicate: do not negate it,
put it in `(...)` / `|` branches, or nest it in subqueries.

```text
type:project sort(.title, desc)
type:issue .status==open sort(.priority, desc) sort(.title, asc)
trait:due sort(.value)
```

Strings sort case-insensitively. Missing values sort last in both directions.
Array fields are not sortable. `--limit`/`--offset` pages through the sort
order.

## Boolean composition

- `!pred` (NOT), highest precedence
- `pred1 pred2` (AND), middle precedence
- `pred1 | pred2` (OR), lowest precedence
- Use parentheses to force grouping

Example:

```text
type:project (.status==active | .status==backlog) !.archived==true
```

## Dates

Supported relative date keywords in date/date-time comparisons: `today`, `tomorrow`, `yesterday`.

Examples:

```text
trait:due .value<=today
type:date .date>=2026-05-01 .date<=today
```

## Saved query inputs

- Declare placeholders in query text: `{{args.name}}`
- Declare matching inputs with `rvn query saved set <name> '<rql>' --arg name --json`
- Invoke by position or `key=value` inputs
- Pass runtime flags on each `rvn query <name>` invocation; saved definitions
  do not persist refresh, output, pagination, browse, or apply policy.

## Apply support by query kind

- Object queries support `--apply "set ..."`, `add`, `delete`, and `move`.
- Trait queries support only `--apply "update <trait> [value]"`.
- Link queries and section queries do not support `--apply`. Use
  `rvn section move <file#slug>` to move a section.
- All apply flows preview first; add `--confirm` to execute.

## Related guidance

- [Back to Raven Query](../body.md)
- [Query recipes](query-recipes.md)
- [Query troubleshooting](query-troubleshooting.md)
- Canonical long-form RQL guide:
  `rvn docs querying query-language --json`
