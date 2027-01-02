# Raven Query Cheatsheet

Quick reference for common Raven Query Language (RQL) patterns.

## Query shapes

- `type:<type> [predicates...]`
- `section [predicates...]`
- `trait:<name> [predicates...]`
- `ref [predicates...]`
- `link [predicates...]`

## Predicates

- Field comparisons: `.field == value`, `.field != value`, `.field < value`, `.field >= value`
- Trait value: `.value == value` (for `trait:...` queries)
- Array membership:
  - `.field == value` (works for arrays)
  - `any(.field, _ == value)` (explicit)
- List membership: `oneof(.field, [a, b, c])` (this is set membership, NOT the scope predicate `in(...)`)
- Query membership: `oneof(.project, type:project .status==active)` (where one reference points)
  - `type:doc oneof(.project, type:project as $p referenced(ref from(type:issue .project==$p .status==open)))`
  - `trait:project oneof(.value, type:project .status==active)` (the trait's own value)
  - `type:meeting any(.with, oneof(_, type:person .team==engineering))` (reference arrays)
  - `!oneof(...)` includes missing references; add `exists(.project)` to exclude them
- String matching: `includes(.field, "text")`, `startswith(...)`, `endswith(...)`, `matches(...)`. On `ref` / `ref[]`, these search resolved target ID and stored raw target, not frontmatter JSON.
- Text search: `content("phrase")`
- Result sort (top-level only, repeatable): `sort(.field)`, `sort(.field, desc)`. Strings are case-insensitive; missing values sort last. Example: `type:issue .status==open sort(.priority, desc) sort(.title)`
- Named graph paths (`.` is the current subject; hops must be scalar refs):
  - `type:task .project.status==active`
  - `type:task .project.company.tier==1`
  - `type:task any(.collaborators, .team==infra)`
  - `type:task .due>.created` (RHS path, not the literal `".created"`)
- Named bindings: `as $name` right after a root names its row; use `$name` anywhere inside.
  - `type:person as $p referenced(ref from(type:task .owner==$p .status==open))`
  - `type:company as $c referenced(ref from(type:project as $p .company==$c referenced(ref from(type:task .project==$p))))` (multi-hop reverse)
  - `type:person as $p referenced(ref from(type:task any(.collaborators, _==$p)))`
  - `type:task as $t any(.collaborators, _==$t.owner)`
  - Binding targets: `within($p)`, `in($s)`, `contains(ref to($p))`, `referenced(ref from($p))` take object/section bindings; `has($t)`, `contains($t)` take section/trait/ref/link bindings; `at($t)` takes a trait, ref, or link binding
  - `trait:todo as $t within(section contains(trait:priority at($t)))` (correlated across levels)
  - Unused bindings warn with `QUERY_BINDING_UNUSED`; unresolved literal targets warn with `QUERY_TARGET_UNRESOLVED`
- References:
  - `contains(ref to([[target]]))` (objects/sections that reference target)
  - `at(ref to([[target]]))` (traits whose line references target)
  - `contains(ref to(type:project .status==active))`
  - `referenced(ref from(...))` (objects/sections pointed at by a matching ref)
  - `contains(link .ext==pdf)` (type/section has a matching non-Raven outgoing link)
  - `at(link .ext==pdf)` (trait line has a matching non-Raven outgoing link)
  - `ref to([[person/x]]) within(type:meeting)`
  - `ref from(type:task) .field==owner`
  - `ref .resolution==missing` (`resolved`, `ambiguous`, or `missing`)
  - `type:project contains(ref .resolution!=resolved)`
  - `link in(type:project)` (direct source scope)
  - Upward scope (on `trait:`/`section`/`ref`/`link`) — direct: `in([[target]])`, `in(type:...)`, `in(section ...)`
  - Upward scope (on `trait:`/`section`/`ref`/`link`) — recursive: `within([[target]])`, `within(type:...)`, `within(section ...)`
  - Downward scope (on `type:`/`section`): `has(section ...)`, `has(trait:...)`, `contains(section ...)`, `contains(trait:...)`
  - Same-line trait match (on `trait:` only): `at(trait:priority .value==high)`, or `at($t)` for the line of a bound trait

**Scope is root-dependent, and traits attach to the nearest section.** Lead with the forgiving forms: `type:project contains(trait:todo ...)` (not `has`) and `trait:todo within(type:project)` (not `in`). A `@todo` under `## Tasks` is not directly on the project object, so `has`/`in` (direct-only) usually return nothing.

`contains(link ...)` / `at(link ...)` and the bare `link` root share `.source_id`, `.source_type`,
`.file_path`, `.line`, `.position_start`, `.position_end`, `.raw_target`,
`.display`, `.is_image`, `.scheme`, `.ext`, and `.normalized_key`. The root
returns edge rows; `contains(link ...)` filters type/section source rows and
`at(link ...)` filters trait lines.

## Sub-queries

Nest queries inside predicates to filter by related objects or traits:

- `contains(ref to(type:project .status == active))`
- `within(type:meeting contains(ref to([[project/raven]])))`
- `has(trait:due .value < today)`
- `in(type:project .status == active)`

## Boolean logic

Combine predicates with boolean operators:

- Space between predicates = AND
- `|` = OR (use parentheses for grouping)
- `!` = NOT (prefix)
- `(...)` = grouping

Example:
- `trait:todo (.value == todo | .value == doing) !at(ref to([[project/legacy]]))`

If a question is vague, clarify the intended result kind first. If two
interpretations are both plausible, run small bounded samples and explain the
difference instead of returning several unbounded result sets.

## Examples

- Open todos for a project page:
  - `trait:todo within([[project/raven]]) .value != done`
- Todos referencing a project:
  - `trait:todo at(ref to([[project/raven]])) .value != done`
- Open todos in briefs:
  - `trait:todo .value == todo within(type:brief)`
- Real traits, not prose mentions:
  - `trait:todo .value == todo`
- Text mentions of a token when structure is unknown:
  - `search "@todo pricing"`
- Vault-wide object corpus for a picker (id, type, name, path; no bodies):
  - `objects` with `limit`/`offset`
- Todos under a topic section:
  - `trait:todo .value == todo within(section includes(.title, "pricing"))`
- Path-scoped pages with open todos:
  - `section matches(.file_path, "^pages/work/") contains(trait:todo .value == todo)`
- Due tomorrow:
  - `trait:due .value == tomorrow`
- Meetings with an attendee:
  - `type:meeting .attendees == [[person/freya]]`
- Active projects:
  - `type:project .status == active`
- PDF links from projects:
  - `link .ext == pdf within(type:project)`
- Each todo with its due date and priority (projection):
  - `query_string: "trait:todo as $t .value==todo"`, `project: {"due": {"query": "trait:due at($t)", "select": "value"}, "priority": {"query": "trait:priority at($t)", "select": "value"}}`
- Each active project with its open issue titles (projection):
  - `query_string: "type:project as $p .status==active"`, `project: {"open_issues": {"query": "type:issue .project==$p .status==open", "select": "title"}}`
- Each issue with its project's status (traversal inside the projection query):
  - `query_string: "type:issue as $i"`, `project: {"project_status": {"query": "type:project as $q $i.project==$q", "select": "status"}}`

## Related topics

- `raven://guide/querying`
- `raven://guide/query-at-scale`
- `raven://guide/examples`
