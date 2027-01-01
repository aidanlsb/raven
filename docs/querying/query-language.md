# Query language

> Wrap query strings in single quotes so the shell does not eat `(`, `)`, `|`, and `!`.
> This page is a reference and decision guide for Raven Query Language (RQL).

## Start here

### Choose the right tool

| Use this | When you want |
|----------|---------------|
| `rvn query` | Structured filtering by type/section/trait/ref/link, field values, scope, references, and outgoing links |
| `rvn search` | Free-text discovery when you do not know the structure yet; semantic search when `search.embeddings` is configured |
| `rvn backlinks` | All incoming references to one specific object or section |
| `rvn outlinks` | All outgoing references from one specific target |
| `rvn read` | Full file content after you already identified relevant objects |
| `rvn objects` | Cheap vault-wide corpus of every object (`id`, `type`, `name`, `file_path`; no bodies) |
| `rvn resolve` | Map an accepted reference input to its canonical target ID (no content) |
| `rvn date` / `rvn daily` | Everything for one date / open or create a daily note |

Retrieval commands overlap. When several could work, this table picks the sharpest tool for each intent:

| Intent | Prefer | Alternatives / notes |
|--------|--------|----------------------|
| Find files mentioning a word | `rvn search "word"` | `rvn query 'type:<t> content("word")'` scopes the text match to a type/section/trait root; use it when you know the structure |
| Find text inside a known set of notes | `rvn search "word" --filter '<rql>'` | The filter may be inline RQL or a saved query name and must return objects or sections. See [Search within query results](../using-your-vault/common-commands.md#search-within-query-results) |
| Semantic search | `rvn search "question"` with `search.embeddings` configured | Hybrid by default; `--mode semantic` for semantic only. See [Semantic search](../using-your-vault/common-commands.md#semantic-search) |
| Find **real** todo/due traits (not prose) | `rvn query 'trait:todo'` | `rvn search "@todo"` matches the literal text `@todo` and cannot tell a real trait from a mention |
| What links here (incoming refs) | `rvn backlinks <reference>` | `rvn query '... referenced(ref from(...))'` for structured/bulk use; `rvn read <reference>` appends backlinks after content |
| What does this link to (outgoing) | `rvn outlinks <reference>` | `rvn query '... contains(ref to(...))'` when you need structured filtering |
| Resolve an alias, date, or other reference input | `rvn resolve <reference>` | Use the returned canonical ID when authoring references; `rvn read <reference>` also resolves, but returns full content |
| Load every object id/type/name/path for a picker | `rvn objects` | `rvn query 'type:<t>'` when you already know the type; `objects` is index-backed and omits bodies |
| Everything on a date | `rvn date <date>` / `rvn daily <date>` | `rvn query 'type:date .date==<date>'` for the daily-note object; `rvn query 'trait:due .value==<date>'` for items due that date |
| Values from related rows on each result (a todo's due date, a project's open issues) | `rvn query '<root> as $x ...' --project '{...}'` | Running a second query per row; see [Projections](#projections) |

### Choose query type

| Query type | Returns | Best for |
|------------|---------|----------|
| `type:<type> ...` | Objects | Find file-backed objects by frontmatter fields and structural relationships |
| `section ...` | Sections | Find Markdown heading sections by title, slug, file, line range, and scope |
| `trait:<name> ...` | Trait instances | Find inline annotations (`@todo`, `@due`, etc.) and surrounding content|
| `ref ...` | Reference edges | Find indexed Raven reference mentions by source, target, and location |
| `link ...` | Link edges | Find indexed outgoing Markdown links/images by target metadata and source scope |

Core rules:
1. Every query returns exactly one kind of result (objects, sections, traits, reference edges, or link edges).
2. Queries can nest arbitrarily, e.g. `type:project contains(trait:...)`.
3. Boolean composition is `AND` (space), `OR` (`|`), and `NOT` (`!`).

## Predicate-by-root capability matrix

Which predicates are legal depends on the query root. Predicates rejected for a
root produce a validation error. Field, string, and array predicates are also
subject to schema field types; the per-root sections on this page give details.

| Predicate / family | `type:<t>` | `section` | `trait:<name>` | `ref` | `link` |
|--------------------|:----------:|:---------:|:--------------:|:-----:|:------:|
| Field compares (`==`, `!=`, `<`, `>`, `<=`, `>=`), `exists(.field)` | yes (schema fields) | yes (built-in section fields) | yes (`.value` only) | yes (built-in ref fields, including `.resolution`; `exists()` only on nullable fields) | compares only; `exists()` is rejected because every link field is present |
| `oneof(.field, [...])` | yes | yes | yes (`.value`) | yes | yes |
| `oneof(.ref, type:...)`: reference membership | yes (`ref` fields) | no | yes (`.value` of a `ref` trait) | no | no |
| String funcs (`includes`, `startswith`, `endswith`, `matches`) | yes (string fields) | yes (non-numeric fields) | yes (`.value` only) | yes (string fields) | yes (string fields) |
| Array quantifiers (`any`, `all`, `none`) | yes (array fields) | no | yes (array-valued `.value`) | no | no |
| `has(...)`: direct downward | yes | yes | no | no | no |
| `contains(...)`: recursive downward | yes | yes | no | no | no |
| `in(...)`: direct upward scope | no | yes | yes | yes | yes |
| `within(...)`: recursive upward scope | no | yes | yes | yes | yes |
| `at(trait:...)` / `at(ref ...)` / `at(link ...)` | no | no | yes | no | no |
| `to(...)` / `from(...)` | no | no | no | yes | no |
| `referenced(ref ...)`: incoming reference | yes | yes | no | no | no |
| `content("term")`: full-text | yes | yes | yes | no | no |
| `sort(.field)` / `sort(.field, desc)` (repeatable, top-level only) | yes (schema scalar fields; `.date` on `type:date`) | yes (built-in section fields) | yes (`.value` only; not array-valued traits) | yes (built-in ref fields) | yes (built-in link fields) |

`sort()` is not a predicate. It orders the top-level result set and cannot be
negated, grouped, ORed, or nested inside subqueries (`has`, `contains`, `in`,
`within`, `to`, `from`, `referenced`, `oneof`, `at`, `any`/`all`/`none`). Repeat
`sort(...)` clauses in priority order, for example
`sort(.priority, desc) sort(.title, asc)`. Strings sort case-insensitively.
Missing or JSON-null values sort last (`NULLS LAST`) in both `asc` and `desc`.
Array fields are not sortable. Pagination with `--limit`/`--offset` follows
the same order, with the root's canonical identity columns as a final
tie-breaker.

Reading the scope rows:

- **Downward** predicates (`has`, `contains`) look from a container to what it holds, so they live on the container roots `type:` and `section`.
- **Upward** predicates (`in`, `within`) look from an inner item to the scope around it, so they live on the contained roots `trait:` and `section`.
- `has`/`in` match the **direct** relationship only; `contains`/`within` match **recursively** through the section tree.
- Ref and link edges support `in(...)` and `within(...)`: `in(type:...)` matches a direct source scope, while `within(section ...)` matches sections whose subtree contains the edge line.
- Each structural predicate also accepts a named binding as its target, such as `within($p)` or `at($t)`. See [Named bindings](#named-bindings) for which binding kinds each accepts.

Outgoing predicate scope is also root-dependent:

- On `type:<t>`, `has(ref ...)` and `has(link ...)` match edges sourced directly on the object. `contains(ref ...)` and `contains(link ...)` inspect the whole file, including edges whose `source_id` is a section fragment (`objectId#slug`).
- On `section`, `has` matches edges sourced on that section; `contains` inspects the complete subtree.
- On `trait:<name>`, use `at(ref ...)` and `at(link ...)` for same-line matches.
- The bare `ref` and `link` roots already return edge rows.

`contains(link ...)` and the bare `link` root use the same link fields: `.source_id`,
`.source_type`, `.file_path`, `.line`, `.position_start`, `.position_end`,
`.raw_target`, `.display`, `.is_image`, `.scheme`, `.ext`, and
`.normalized_key`. For example: `type:project contains(link .ext==pdf)`.
Equality on `.raw_target` and `.normalized_key` is case-sensitive because both
fields preserve meaningful target case. Equality on the other string link
fields remains case-insensitive.
It is outgoing-only: unlike `contains(ref to())`/`referenced(ref from())`, there is no `linkd()` because
external files and URLs are leaf targets that cannot link back.

### Common mistake: todos under a heading

Traits attach to the **nearest section**, not to the file object. A `@todo` written under a `## Tasks` heading is nested in that section, so it is not *directly* on the project object. As a result:

- `type:project has(trait:todo)` usually returns **nothing** (no todo directly on the object).
- `type:project contains(trait:todo .value==todo)` searches the whole section tree. That is the usual form.
- From the trait side, use `trait:todo within(type:project)`, not `in(type:project)`.

In the starter schema, `todo` is an enum with `todo`/`done` values and a
default of `todo`, so a bare `@todo` matches `.value==todo`.

Lead with the forgiving forms `contains`/`within` unless you specifically want a direct-only match.

### Naming collision: `in()` vs `oneof()`

`in(...)` is a **scope** predicate (containment) on `trait:`/`section` queries. It has nothing to do with set membership. If you come from SQL and want "field is one of these values," use `oneof(.field, [a,b,c])` instead:

```text
trait:todo in(type:project)               # scope: todos directly in a project
type:project oneof(.status, [active,paused])  # membership: status is one of a set
```

There is no `in()` set-membership form and no `inside()` alias; the containment predicate is always `in()`/`within()`, and membership is always `oneof()`.

## Query shapes

### Object query

```text
type:<type> [predicates...]
```

Examples:

```text
type:project
type:project .status==active
type:project sort(.title)
type:meeting has(trait:due .value<today)
type:project contains(trait:todo .value==todo)
```

### Section query

```text
section [predicates...]
```

Examples:

```text
section
section .title==Tasks
section .subtree_line_end>=20
section within(type:project .status==active)
section contains(trait:todo .value==todo)
```

Section rows expose structural fields including `.id`, `.file_object_id`, `.file_path`, `.slug`, `.title`, `.level`, `.line_start`, `.line_end`/`.direct_line_end`, `.subtree_line_end`, and `.parent_section_id`. `line_end` is the direct range end before the next heading of any level; `subtree_line_end` includes nested child sections up to the next same-or-higher heading.

### Trait query

```text
trait:<name> [predicates...]
```

Examples:

```text
trait:due
trait:due .value<today
trait:highlight in(type:book .status==reading)
```

### Ref query

```text
ref [predicates...]
```

Examples:

```text
ref to([[person/x]]) within(type:meeting)
ref from(type:task) .field==owner
ref .target_id==person/freya
```

### Link query

```text
link [predicates...]
```

Examples:

```text
link .ext==pdf within(type:project)
link .is_image==true
link .scheme==url includes(.display, "documentation")
link in(type:project)
link within(section .title==Resources)
```

## Syntax building blocks

| Element | Syntax | Example |
|---------|--------|---------|
| Field access | `.` prefix | `.status==active`, `.value<today` |
| Named ref path | `.field.hop` | `type:task .project.status==active` |
| Named binding | `as $name`, then `$name` / `$name.field` | `type:person as $p referenced(ref from(type:task .owner==$p))` |
| Equality / inequality | `==`, `!=` | `.status!=done` |
| Comparison | `<`, `>`, `<=`, `>=` | `.priority>5` |
| Presence | `exists(.field)` | `exists(.email)`, `!exists(.email)` |
| Scalar membership | `oneof(.field, [a,b])` | `oneof(.status, [active,backlog])` |
| Query membership | `oneof(.ref, type:...)` | `oneof(.project, type:project .status==active)` |
| Array quantifiers | `any()` / `all()` / `none()` | `any(.tags, _ == "urgent")` |
| String functions | `includes()`, `startswith()`, `endswith()`, `matches()` | `includes(.name, "website")` |
| References | `[[...]]` | `[[person/freya]]` |
| Raw string | `r"..."` | `matches(.file_path, r"C:\Users\.*")` |
| Result sort | `sort(.field)` / `sort(.field, asc\|desc)` | `sort(.title, desc)`, `sort(.priority, desc) sort(.title)` |

Notes:
- `.field==*` / `!.field==*` are not supported. Use `exists(.field)` / `!exists(.field)`.
- String functions are case-insensitive by default. Pass `true` as a third argument for case-sensitive matching.
- `matches()` accepts either a quoted pattern or regex literal (`/pattern/`).
- `.` is always a property of the current subject. Unquoted `.created` on the
  right-hand side is a path, not the literal string `".created"`. Quote dotted
  literals: `.ext==".pdf"`.
- `as $name` right after a query root names that query's row. `$name` and
  `$name.field` refer to it from anywhere inside the query. See
  [Named bindings](#named-bindings).
- `sort()` is a field of the query root only; multi-hop paths are rejected.

## Graph paths

Raven stores three relationship kinds. The document tree (`has` / `contains` /
`in` / `within` / `at`) and external Markdown file/URL links (`contains(link )` and
the `link` root) are unchanged. The vault graph — frontmatter `ref`/`ref[]`,
trait `ref`/`ref[]`, and body `[[wikilinks]]` — is queried with paths and
named bindings, plus untyped `contains(ref to())` / `referenced(ref from())` for “any edge.”

A query still has one root and returns that kind of thing. Nesting never
changes the result type.

`.field` is a property of the current subject. Named refs are paths:

```text
type:task .project.status==active
type:task .project.company.tier==1
type:task includes(.project.name, "web")
type:task exists(.project.email)
type:task oneof(.project.status, [active, backlog])
```

Intermediate hops must be scalar `ref` fields. `.status.active` on a string
field is a validation error. Use `any()` / `all()` / `none()` to quantify over
`ref[]` elements; inside those, the subject is the element, dereferenced if it
is a ref. `_` is still the element itself:

```text
type:task any(.collaborators, .team==infra)
type:person as $p referenced(ref from(type:task any(.collaborators, _==$p)))
```

## Named bindings

A subquery normally filters on its own rows only. To relate a nested row to
an outer one, name the outer row with `as $name` directly after its root, and
use `$name` inside:

```text
type:person as $p referenced(ref from(type:task .owner==$p .status==open))
type:meeting as $m exists(.company) any(.with, exists(.company) .company!=$m.company)
type:company as $c referenced(ref from(type:project as $p .company==$c referenced(ref from(type:task .project==$p))))
```

The first query finds people who own an open task. Without `$p`,
`referenced(ref from(type:task .status==open))` would accept any open task
that mentions the person, including tasks owned by someone else. The second
finds meetings with an attendee from a different company. The third binds
both levels, so each `referenced` check uses the field that points at its
own parent.

Rules:

- `as $name` comes immediately after the root: `type:project as $p`,
  `trait:todo as $t`, `section as $s`, `link as $l`. One binding per root.
  Elsewhere `as $name` is a parse error.
- Names match `[a-z_][a-z0-9_]*`. The `$` sigil is required both where the
  name is declared and where it is used.
- A binding is visible inside the query that declares it, at any depth. It is
  not visible to sibling or outer queries. Reusing a name that an enclosing
  query already bound is an error.
- An unbound `$name` is a validation error. A binding that is declared but
  never used produces a `QUERY_BINDING_UNUSED` warning.

A binding can be used in three ways.

**Field paths.** `$name.field` reads a field of the bound row, on either side
of a comparison or as the first argument of a string function or
`oneof(...)`. Field rules follow the bound root: object fields for
`type:`, section fields for `section`, `.value` for `trait:`, and link
fields such as `.file_path` for `link`.

```text
type:issue as $i oneof(.project, type:project $i.status==closed)
link as $l within(type:project referenced(ref from(section .file_path!=$l.file_path)))
```

**Identity comparisons.** `.ref==$p`, `_==$p`, and `$p==[[target]]` compare
a reference with the bound row itself. Only `==` and `!=` are allowed, and the
binding must name an object or section; traits and links are not reference
targets.

**Structural targets.** The structural predicates accept a binding wherever
they accept a target. The binding's root must be a kind the predicate can
point at:

| Predicate | Binding kinds | Example |
|-----------|---------------|---------|
| `in($x)`, `within($x)` | object, section | `type:project as $p contains(trait:todo within($p))` |
| `at(ref to($x))`, `referenced(ref from($x))` | object, section | `type:issue as $i contains(ref to(type:project referenced(ref from($i))))` |
| `has($x)`, `contains($x)` | section, trait | `trait:todo as $t within(type:project contains($t))` |
| `at($x)` | trait | `trait:todo as $t in(section has(trait:priority at($t)))` |

`at($t)` matches other traits on the bound trait's line, never the bound
trait itself, the same as `at(trait:...)`.

Bindings matter most when a condition passes through more than one level.
This query returns todos whose own line carries a priority in the same
section, rather than todos in any section that happens to have a prioritized
line somewhere:

```text
trait:todo as $t within(section contains(trait:priority at($t)))
```

### Unresolved targets

A literal target in `in`, `within`, `to`, or `from` that does not resolve to
an object or section produces a `QUERY_TARGET_UNRESOLVED` warning. `in`,
`within`, and `from` then match nothing. `to` still matches references
whose raw text equals the target, so unresolved wikilinks remain findable.
Check the warning before reading an empty result as "none exist."

### Incoming references and query membership

Use `referenced(ref from(...))` when the matching source must reference the result directly.
Every branch of the source filter has that requirement, even when it uses
a binding.

Use `oneof(<reference>, type:...)` to ask whether one specific reference
points at an object matching a query. The first argument selects the
reference: a scalar `ref` path, a reference trait's `.value`, or `_` for the
current element of a reference array. The query names the objects that count.

```text
type:doc oneof(.project, type:project as $p referenced(ref from(type:issue .project==$p .status==open)))
```

This query finds documents assigned to a project with at least one open
issue. Only the document's `.project` field qualifies it; a body mention of a
project does not. `.project==$p` rules out issues assigned elsewhere that
happen to mention the project. Each document is returned once, however many
issues qualify.

Membership compares resolved canonical identities. Missing, unresolved, and
ambiguous references never match, and an empty query matches nothing.
`!oneof(...)` negates the whole test, so it also matches subjects whose
reference is missing. Add `exists(.project)` to require a populated field.

Sort and pagination apply to the outer results.

A comparison right-hand side can be a literal, a path on the current subject,
or a binding (`$p` / `$p.field`):

```text
type:task .project==[[project/foo]]
type:task .due>.created
```

Existing ID comparison (`.project==[[project/foo]]`) is unchanged. Quote a
dotted literal when you mean a string rather than a path.

## Projections

A query returns one kind of row. Projections attach values from related rows
to each result row without changing which rows come back. Pass `--project`
(MCP: the `project` argument) with an object that maps each output name to an
RQL query and a field to select:

```bash
rvn query 'trait:todo as $t .value==todo' --json --project '{
  "due":      {"query": "trait:due at($t)",      "select": "value"},
  "priority": {"query": "trait:priority at($t)", "select": "value"}
}'
```

Each item gets a `projected` map:

```json
{ "id": "...", "content": "Ship the release", "projected": { "due": ["2026-06-12"], "priority": [] } }
```

How a projection works:

- The primary query binds its root (`as $t`), and every projection query must
  use that binding. The projection query runs as if nested under the primary
  root, so it is an ordinary RQL query and can use any predicate, nesting, or
  binding target. A projection that ignores the binding is rejected, because
  every row would get the same values.
- `select` names one field of the projection query's root: `value` for
  traits, a schema field for objects (`status`, `title`), a built-in section
  field (`title`, `level`), or a link field (`raw_target`, `is_image`). It is
  a bare name, not a path.
- Every projected entry is an array. No match gives `[]`; matches are listed
  in file and line order. A match with no value for the selected field adds
  nothing. Object fields keep their JSON types: numbers, booleans, and arrays
  are returned as such.
- Totals, order, and `--limit`/`--offset` pagination are the same with or
  without projections. Projections are evaluated only for the returned page.
- Without `--project`, items have no `projected` key.

Put traversal in the projection query rather than in `select`. To show each
open issue's project status, bind the projection root and compare the field
with it:

```bash
rvn query 'type:issue as $i .status==open' --json --project \
  '{"project_status": {"query": "type:project as $q $i.project==$q", "select": "status"}}'
```

More shapes:

```text
type:project as $p    {"open_issues": {"query": "type:issue .project==$p .status==open", "select": "title"}}
type:project as $p    {"todos": {"query": "trait:todo within($p)", "select": "value"}}
trait:todo as $t      {"project_status": {"query": "type:project contains($t)", "select": "status"}}
type:person as $p     {"meetings": {"query": "type:meeting any(.with, _==$p)", "select": "date"}}
link as $l            {"sections": {"query": "section .file_path==$l.file_path", "select": "title"}}
```

Errors name the projection (`projection 'due': ...`) and are reported before
the query runs, even when it would return no rows. `--project` cannot be
combined with `--ids`, `--count-only`, `--apply`, or `--browse`. In human
output each projection is a column before the location column; `--pipe`
output appends one tab-separated column per projection, in name order, after
the standard columns. Projections are invocation options: saved queries do not
store them, so pass `--project` when running a saved query whose RQL declares
the binding.

## Sorting results

`sort(.field)` orders the top-level result set. Direction defaults to `asc`;
pass `desc` as a second argument. Repeat `sort(...)` for a stable multi-field
order. `sort()` may appear anywhere among top-level clauses, most often at the
end:

```text
type:project sort(.title)
type:project sort(.title, asc)
type:date sort(.date, desc)
type:issue .status==open sort(.priority, desc) sort(.title, asc)
section sort(.level, desc) sort(.title)
trait:due sort(.value, desc)
link .ext==pdf sort(.line)
```

Rules:

- Top-level only. `!sort(...)`, `(sort(...))`, `... | sort(...)`, and
  `sort(...)` inside subqueries are parse errors.
- Type-aware: numbers sort numerically, strings/enums/refs/urls
  case-insensitively, and `type:date` `.date` uses the virtual daily-note date.
- Missing values are last in both directions (`NULLS LAST`).
- Duplicate sort fields are rejected. Array fields and array-valued traits
  cannot be sorted.
- `--limit`/`--offset` pages through this order. When sort values tie or are
  missing, the root's canonical file/line identity order breaks the tie so
  paging stays deterministic.

## Object query predicates

### Field predicates

| Predicate | Meaning |
|-----------|---------|
| `.field==value` | Field equals value |
| `.field!=value` | Field does not equal value |
| `.field>value`, `.field<value` | Numeric/date comparison |
| `.field>=value`, `.field<=value` | Inclusive comparison |
| `exists(.field)` | Field has a value |
| `oneof(.field, [a,b,c])` | Field matches any listed scalar value |
| `oneof(.ref, type:...)` | Reference field points at an object matching the query |

Examples:

```text
type:project .status==active
type:project .title=="Website Redesign"
type:person exists(.email)
type:person !exists(.email)
type:project oneof(.status, [active,paused])
type:doc oneof(.project, type:project .status==active)
type:doc oneof(.project.owner, type:person .team==engineering)
type:date .date>=2026-05-01 .date<=2026-05-31
```

Query membership needs one reference on the left. A `ref[]` field is rejected
with a suggestion to quantify instead. When the field declares a `target`, the
query must use that type.

For `ref` and `ref[]` fields (from `schema.yaml`), comparison values are resolved
as reference targets. Prefer canonical object IDs, such as
`.company==company/cursor`. Unbracketed short forms such as `.company==cursor`
are accepted as resolution sugar but can become ambiguous.

String functions on scalar `ref` fields, and on `ref[]` elements inside
`any()`/`all()`/`none()`, search the resolved target ID and the stored raw
target. They do not search the frontmatter JSON token, so a stored wikilink
such as `[[people/freya]]` is not matched by `includes(.company, "[[")`.

The built-in `date` type has a generated `.date` field derived from the daily note's canonical `YYYY-MM-DD` object ID. It is queryable but not authored in frontmatter.

### String matching

| Function | Meaning |
|----------|---------|
| `includes(.field, "str")` | Substring match |
| `startswith(.field, "str")` | Prefix match |
| `endswith(.field, "str")` | Suffix match |
| `matches(.field, "pattern")` / `matches(.field, /pattern/)` | Regex match |

Case-sensitive example:

```text
includes(.name, "API", true)
```

### Array predicates

Use quantifiers for array fields. `_` represents the current array element.

```text
type:project any(.tags, _ == "urgent")
type:project all(.tags, startswith(_, "feature-"))
type:project none(.tags, _ == "deprecated")
type:meeting any(.with, oneof(_, type:person .team==engineering))
type:meeting all(.with, oneof(_, [person/freya, person/thor]))
```

Inside a quantifier, `oneof(_, ...)` tests the current element. Quantifiers
keep their usual semantics: `all()` and `none()` are true for an empty array.

### Structural predicates

| Predicate | Meaning |
|-----------|---------|
| `has(trait:...)` | Object has matching trait directly on itself |
| `has(section...)` | Object has matching section directly in the file |
| `contains(trait:...)` | Object recursively contains matching trait in its section tree |
| `contains(section...)` | Object recursively contains matching section in its section tree |
| `has($x)`, `contains($x)` | Object holds the section, trait, ref, or link bound to `$x` (directly or recursively) |
| `has(ref ...)` / `contains(ref ...)` | Object has a matching reference mention, directly or anywhere in the file |
| `has(link ...)` / `contains(link ...)` | Object has a matching outgoing non-Raven link, directly or anywhere in the file |
| `referenced(ref from(...))` | Object is referenced by a source or query match (`type:<t>` and `section` roots; not `trait:` or `link`) |
| `content("term")` | Full-text term in object content |

`to`, `from`, and `referenced` accept direct targets, nested queries, or an
object or section binding (`contains(ref to($p))`, `referenced(ref from($p))`).

Direct `contains(ref to([[target]]))`, field-ref equality, and `referenced(ref from())` share one match
rule: a resolved refs row matches on its canonical `target_id` only.
Unresolved rows, where `target_id` is null, still match on the stored
`target_raw`. A resolved row whose leftover `target_raw` happens to equal
another name does not match that name.

`has` matches only traits/sections *directly* on the object; `contains` searches the whole section tree. Because traits attach to the nearest section, prefer `contains(trait:...)` for inline traits like `@todo`/`@due` that usually live under a heading. See [Common Mistake: Todos Under a Heading](#common-mistake-todos-under-a-heading).

Examples:

```text
type:project has(trait:due)
type:project has(section .title==Tasks)
type:project contains(trait:todo .value==todo)
type:meeting contains(ref to([[project/website]]))
type:meeting contains(ref to(type:project .status==active))
type:project contains(link .ext==pdf)
type:project referenced(ref from(type:meeting))
section referenced(ref from([[person/freya]]))
section within(type:meeting) has(ref to(type:person))
```

## Link query predicates

The bare `link` root returns one row per indexed outgoing Markdown link or
image to a non-Raven file or URL. It reads the derived `links` table directly
and does not re-parse Markdown. Result rows expose:

| Field | Type | Meaning |
|-------|------|---------|
| `.source_id` | string | File object containing the edge |
| `.source_type` | string | Raven type of the source object |
| `.file_path` | string | Vault-relative source Markdown path |
| `.line` | number | 1-indexed source line |
| `.position_start`, `.position_end` | number | 0-indexed byte range for the Markdown syntax; end is exclusive |
| `.raw_target` | string | Target exactly as authored |
| `.display` | string | Rendered label or image alt text |
| `.is_image` | boolean | Whether the edge came from Markdown image syntax |
| `.scheme` | string | `file`, `url`, or `other` |
| `.ext` | string | Lowercase target extension without the dot |
| `.normalized_key` | string | Canonical target key used by the index |

For URL targets, `.normalized_key` lowercases the host and strips only default
ports (`:80` for HTTP and `:443` for HTTPS). Path case, the query string,
trailing slash, and fragment are preserved. File targets inside the vault use a
vault-relative POSIX key; absolute targets outside the vault remain absolute.
Equality on `.normalized_key` and `.raw_target` is case-sensitive. Equality on
the other string link fields remains case-insensitive.

The `link` root and `contains(link ...)` predicate share this complete field
vocabulary. All fields support scalar comparisons, string-valued fields support
string functions, and `.line` / `.position_start` / `.position_end` use numeric
comparison semantics. All indexed link columns are present, so `exists()` and
`!exists()` are rejected; use an empty-value comparison such as `.ext==""`
when that is the intended test. The root also supports source scoping with
`within(...)`:

```text
link .ext==pdf within(type:project)
link .is_image==true within(section includes(.title, "resources"))
```

`in(type:...)` matches links whose line sits directly on the source object.
`within(type:...)` filters the source object. `within(section ...)` matches the
indexed link line against the section's complete subtree range. Link queries do
not support `contains(ref to())`, `referenced(ref ...)`, `content()`, structural
containment, or array predicates. To find traits whose line contains a matching
link, use `trait:<name> at(link ...)`, not `link within(trait:<name>)`.

## Trait query predicates

### Value predicates

| Predicate | Meaning |
|-----------|---------|
| `.value==val`, `.value!=val` | Value equality/inequality |
| `.value>val`, `.value<val` | Numeric/date comparison |
| `.value>=val`, `.value<=val` | Inclusive comparison |
| `oneof(.value, [a,b,c])` | Value is one of listed values |
| `oneof(.value, type:...)` | A `ref` trait's value points at an object matching the query |

Date and datetime comparisons also support relative date keywords:
- `today`
- `tomorrow`
- `yesterday`

Relative keywords compare by calendar date. Datetime literals compare by datetime
when written as full datetime values such as `2026-03-01T09:30`. A value that
looks like a date or datetime but is invalid (for example `2026-13-45` or
`2026-04-05T99:00`) is a query error for both object fields and trait `.value`;
it does not fall back to string comparison.

The same date comparison values work for `type:date .date...` predicates and
for object fields declared as `ref` with `target: date`. Date-target ref fields
store calendar dates such as `2026-03-01`, while queries resolve them to the
corresponding daily note object.

Examples:

```text
trait:due .value<today
trait:due oneof(.value, [today,tomorrow])
trait:project oneof(.value, type:project .status==active)
trait:due .value<=2026-03-01
trait:remind .value>="2026-03-01T09:30"
type:brief .date==today
```

### Trait structural predicates

| Predicate | Meaning |
|-----------|---------|
| `in(...)` | Trait is directly on matching object or section scope |
| `within(...)` | Trait is anywhere within matching object or section scope |
| `at(trait:...)` | Co-located with matching trait (same file and line) |
| `at($t)` | Co-located with the trait bound to `$t`, excluding `$t` itself |
| `in($x)`, `within($x)` | Trait is in the object or section bound to `$x` (directly or recursively) |
| `at(ref to(...))` | Trait's line references target or query match |
| `at(link ...)` | Trait's line contains a matching outgoing non-Raven link |
| `content("term")` | Trait's line contains term |
| `any(.value, ...)`, `all(.value, ...)`, `none(.value, ...)` | Element predicates for array-valued traits |

`in(...)` matches only when the trait sits *directly* in the named scope; `within(...)` matches any ancestor scope. Since a `@todo` under `## Tasks` sits in that section (not directly on the project object), prefer `within(type:project ...)` over `in(type:project ...)`. Note `in(...)` is scope containment, not set membership. For "value is one of a set" use `oneof(.value, [...])`. See [Naming collision: `in()` vs `oneof()`](#naming-collision-in-vs-oneof).

Examples:

```text
trait:due in(type:meeting)
trait:todo within(type:project .status==active)
trait:due at(trait:todo)
trait:todo as $t within(section contains(trait:priority at($t)))
trait:due at(ref to([[person/freya]]))
trait:todo content("refactor")
trait:tags any(.value, _ == "raven")
trait:reviewers any(.value, _ == [[person/freya]])
trait:reviewers all(.value, oneof(_, type:person .status==active))
```

A reference trait tests its own value, even when the same line mentions other
targets. Reference traits need no declared target; the query names the type.

## Ref query predicates

The bare `ref` root returns one row per indexed Raven reference mention: a
body wikilink or a frontmatter `ref`/`ref[]` field. External URLs and files
stay on the `link` root. Result rows expose:

| Field | Type | Meaning |
|-------|------|---------|
| `.source_id` | string | Object or section fragment that contains the mention |
| `.source_type` | string | Raven type of the source, or `section` |
| `.file_path` | string | Vault-relative source Markdown path |
| `.line` | number | 1-indexed source line; may be absent on some frontmatter refs |
| `.position_start`, `.position_end` | number | Byte range of a body mention |
| `.field` | string | Frontmatter field name; absent for body wikilinks |
| `.raw_target` | string | Target exactly as authored |
| `.display` | string | Display text of a body wikilink |
| `.target_id` | string | Resolved object or section id |
| `.target_type` | string | Raven type of the resolved target, or `section` |
| `.resolution` | string | Index status: `resolved`, `ambiguous`, or `missing` |

`.resolution` is always present, so `exists()` and `!exists()` are rejected.
`resolved` means the mention points at one indexed object or section.
`ambiguous` means more than one candidate matched. `missing` means no
candidate matched.

`to(...)` filters the target. `from(...)` filters the source. `in(...)` and
`within(...)` filter source scope the same way they do for traits.

```text
ref to([[person/x]]) within(type:meeting)
ref from(type:meeting)
ref .field==owner
ref .resolution==missing
type:project contains(ref .resolution!=resolved)
```

## `referenced(ref ...)`

`referenced(ref ...)` is supported on `type:<t>` and `section` roots, not on
`trait:`, `ref`, or `link`. It is true when some matching ref edge points at
the row. The inner query must be a `ref` query.
Both `referenced(ref from(section .title==Tasks))` and
`referenced(ref from([[project/web#tasks]]))` include references under nested
headings.

```text
type:project referenced(ref from([[person/freya]]))
type:project referenced(ref from(type:meeting))
type:person referenced(ref from(type:meeting))
type:person as $p referenced(ref from(type:task) .field==owner)
section referenced(ref from(section .title==Tasks))
```

## Boolean composition

| Operator | Syntax | Precedence |
|----------|--------|------------|
| NOT | `!pred` | Highest |
| AND | `pred1 pred2` | Middle |
| OR | `pred1 \| pred2` | Lowest |
| Grouping | `( ... )` | Explicit |

Examples:

```text
type:project .status==active has(trait:due)
type:project (.status==active | .status==backlog) !.archived==true
type:meeting (has(trait:due .value<today) | has(trait:remind .value<today))
```

## Running and applying queries

### Inspect results

```bash
rvn query 'type:project .status==active' --json
rvn query 'trait:due .value<today' --ids
rvn query 'link .ext==pdf within(type:project)' --json
rvn query 'type:project contains(ref to([[company/acme]]))' --json
rvn query 'type:project .status==active' --browse
rvn query 'trait:todo .value==todo' --pipe | rvn pick --multi | rvn update --stdin todo done --confirm
```

Key flags:
- `--json`: structured JSON output (recommended for agents and scripts)
- `--ids`: output one ID per row; link queries project `source_id` once per matching edge
- `--count-only`: return only the total match count (no items or IDs)
- `--project`: attach values from related rows to each result (see [Projections](#projections))
- `--limit` / `--offset`: page through results (see [Counting and pagination](#counting-and-pagination); unlimited by default)
- `--pipe`: output tab-separated rows for pipe workflows, including `rvn pick`
- `--refresh`: force a refresh before the query, even when `auto_reindex` is false
- `--no-refresh`: skip the default pre-query refresh of changed, new, and deleted files
- `--browse`: open an interactive Raven picker and open the selected result in your configured editor

Use `rvn pick` when you want Raven-native interactive selection in a pipeline. It reads `--pipe` output, opens a picker on the terminal, and writes selected IDs to stdout. Cancelling the picker exits with code 130 (and prints nothing), so scripts can distinguish cancellation from a selection.

Section query IDs are stable `file#slug` IDs. Link rows have no durable edge ID,
so `link --ids` emits the source object ID once per edge. Link queries do not
support `--apply`. Section queries also reject `--apply`; use
`rvn section move <file#slug>` to move a section.

### Counting and pagination

Results are **unlimited by default** (`--limit 0`). Omitting `--limit` returns the full result set.

Use `--count-only` to return just the total match count, with no items or IDs. This is the cheapest way to probe how large a result set is before deciding how to read it:

```bash
rvn query 'type:project' --count-only --json           # Just the total count
```

Use `--limit` and `--offset` to page through large result sets. Add
`sort(.field)` when you need a field order instead of the default
file-path/line identity order; paging follows the sort, with identity columns
as the final tie-breaker:

```bash
rvn query 'type:project' --limit 20                   # First 20 results
rvn query 'type:project' --limit 20 --offset 20       # Next 20
rvn query 'trait:todo' --limit 50 --json                 # Cap results at 50
rvn query 'type:project sort(.title, desc)' --limit 20 --json
```

The JSON response includes `total`, `returned`, `offset`, and `limit`, plus the fields you need to page without guessing:

- `has_more`: `true` when more results exist beyond the returned window.
- `next_offset`: the offset to use for the next page (only present when `has_more` is `true`).

The batch pattern is: probe with `--count-only`, then page with `--limit`/`--offset`, requesting the next page at `next_offset` while `has_more` is `true`. For an unlimited (default) query the full set is returned in one call, so `has_more` is `false` and `next_offset` is omitted.

```json
{
  "ok": true,
  "data": {
    "query_kind": "type",
    "type": "project",
    "items": [ ... 20 items ... ],
    "total": 47,
    "returned": 20,
    "offset": 0,
    "limit": 20,
    "has_more": true,
    "next_offset": 20
  }
}
```

### Save and reuse queries

Saved queries live in `raven.yaml` under `queries:` and are managed via dedicated commands:

```bash
rvn query saved list --json                                         # List all saved queries
rvn query saved get overdue --json                                  # Show one saved query
rvn query saved set overdue 'trait:due .value<today' --json         # Create or replace
rvn query saved remove overdue --json                               # Delete

rvn query overdue --json                                            # Run a saved query by name
```

Add `--description` to document the query, and `--arg <name>` (repeatable) to declare positional inputs that placeholders reference:

```bash
rvn query saved set project-todos \
  'trait:todo at(ref to([[{{args.project}}]]))' \
  --arg project \
  --description "Todos linked to a project" \
  --json
```

Pass inputs to a saved query positionally (in the order they were declared with `--arg`) or as `key=value` pairs:

```bash
rvn query project-todos project/raven --json                 # positional
rvn query project-todos project=project/raven --json         # key=value
```

Saved query placeholders use `{{args.<name>}}` syntax. Every placeholder must be declared with `--arg`, which also fixes the positional input order.

Saved queries are reusable definitions: they persist the RQL, declared arguments, and optional description. Pass execution options each time you invoke one:

```bash
rvn query open-projects --limit 100 --json
rvn query open-projects --apply 'set status=done' --confirm --json
```

Flags such as `--refresh`, `--no-refresh`, `--ids`, `--limit`, `--offset`, `--count-only`, `--project`, `--apply`, `--confirm`, `--pipe`, `--no-pipe`, and `--browse` are runtime policy and are never stored by `query saved set`.

### Bulk operations by query type

- Object query `--apply` supports: `set`, `add`, `delete`, `move`.
- Trait query `--apply` supports only: `update <trait> [value]`.
- Link queries and section queries do not support `--apply`. Use
  `rvn section move <file#slug>` to move a section.
- All `--apply` operations preview by default; use `--confirm` to apply.

Examples:

```bash
# Object query bulk update
rvn query 'type:project has(trait:due .value<today)' --apply 'set status=overdue' --confirm

# Trait query bulk update
rvn query 'trait:todo .value==todo' --apply 'update todo done' --confirm
```

## Quick Reference

| Construct | Syntax |
|-----------|--------|
| Object root | `type:<t> ...` |
| Section root | `section ...` |
| Trait root | `trait:<name> ...` |
| Ref root | `ref ...` |
| Link root | `link ...` |
| Result sort | `sort(.field)` / `sort(.field, asc\|desc)` |
| Query membership | `oneof(.project, type:project .status==active)`, `any(.with, oneof(_, type:person ...))` |
| Incoming refs | `referenced(ref from([[target]]))`, `referenced(ref from(type:...))`, `referenced(ref from(section ...))` |
| Outgoing refs | `ref to([[target]])`, `contains(ref to(type:...))`, `at(ref to(...))` |
| Named-edge path | `.project.status==active`, `.project.company.tier==1` |
| Named binding | `type:person as $p referenced(ref from(type:task .owner==$p))`, `$p.lead` |
| Binding target | `within($p)`, `contains(ref to($p))`, `referenced(ref from($p))`, `contains($t)`, `at($t)` |
| Projection | `--project '{"due": {"query": "trait:due at($t)", "select": "value"}}'` |
| Outgoing file/URL links | `contains(link .ext==pdf)` (on `type:` and `section`); `at(link .ext==pdf)` on `trait:` |

## Related docs

- [RQL internals](internals.md): maintainer-facing parser, validator, façade,
  and executor boundaries.
- [Bulk operations](../vault-management/bulk-operations.md): query-driven
  changes.
- [File links](../using-your-vault/file-links.md): link indexing and
  maintenance.
- [Schema reference](../types-and-traits/schema.md): queryable fields and
  traits.
- [File format](../types-and-traits/file-format.md): object and section IDs.
- [Configuration](../using-your-vault/configuration.md): saved queries.
- [Common commands](../using-your-vault/common-commands.md): search and
  retrieval commands.
- [MCP reference](../agents/mcp.md): compact-surface invocation.
- [Documentation map](../getting-started/documentation-map.md): every topic.
