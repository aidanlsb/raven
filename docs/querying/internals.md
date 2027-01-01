# RQL internals

This note is for maintainers changing Raven Query Language (RQL) behavior. For
user-facing syntax, see the [query language reference](query-language.md).

RQL runs through four main layers:

1. Parse the query string into a small AST in `internal/query`.
2. Validate the AST against `schema.yaml` when schema information is available.
3. Resolve references that need index context, such as shorthand object IDs and date-note aliases.
4. Compile predicates into parameterized SQL over the SQLite index and map rows back to model objects.

`internal/querysvc` is the command-facing façade around those layers. It owns
saved-query expansion, run-option validation, index readiness and refresh,
execution, query hints, and typed bulk-apply planning. `internal/commandimpl`
maps the canonical request into that façade, dispatches a planned nested
mutation when needed, and shapes the response envelope; it does not parse or
execute RQL directly.

The index is a derived cache. Query code should never treat SQLite rows as durable source data; Markdown files and schema definitions remain the source of truth.

## Query roots

Every parsed query has exactly one root kind:

| Root | AST shape | Primary index rows |
|------|-----------|--------------------|
| `type:<name>` | object query with `TypeName` set to the schema type | `objects` |
| `trait:<name>` | trait query with `TypeName` set to the trait name | `traits` |
| `section` | section query with no type name | `sections` |
| `ref` | reference-edge query with no type name | `refs` |
| `link` | link-edge query with no type name | `links` |

The root kind determines which predicates are legal, which SQL builder runs, and what the command response contains. `ref` and `link` are leaf roots: their rows are edges rather than file entities, and source scoping uses indexed source IDs/positions. `ref` covers Raven wikilinks and frontmatter ref fields. Each ref row includes `.resolution` from `refs.resolution_status`: `resolved`, `ambiguous`, or `missing`. `link` covers external files and URLs only. Avoid adding predicates that silently change the result kind; compose them through nested queries instead.

`sort(.field)` / `sort(.field, asc|desc)` is not a predicate. The parser
collects repeatable top-level clauses onto `Query.OrderBy` (`[]SortField` in
`ast.go`) and rejects negation, parenthesized groups, `|` branches, and
nested subqueries. The validator checks each sort field against the root
(schema scalars vs arrays, trait `.value`, section/link built-ins, duplicate
fields). The executor compiles `OrderBy` into type-aware `ORDER BY`
expressions with `NULLS LAST` in `entity_query.go` / `sort_sql.go`, then
appends the root's canonical `spec.orderBy` as a deterministic tie-breaker so
`--limit`/`--offset` paging is stable. `buildEntityCountSQL` does not emit
`ORDER BY`. When `OrderBy` is empty, the existing identity `ORDER BY` is
unchanged.

The `link` root and `contains(link ...)` / `at(link ...)` predicates must consume the single link-field
vocabulary and SQL compiler in `link_fields.go` / `sql_predicates_link.go`.
That vocabulary includes target, source, and numeric location columns.
The `ref` root and `contains(ref ...)` / `at(ref ...)` / `referenced(ref ...)`
use `ref_fields.go` / `sql_predicates_ref.go`.

## Layer boundaries

The parser only understands syntax. It should build AST nodes, preserve literal values, and produce clear parse errors. It should not decide whether a type, trait, field, or reference exists.

The validator owns schema-aware checks. It rejects unknown object types, traits, fields, and invalid predicate/root combinations before execution. When adding a predicate that depends on field type, put those checks in the validator rather than the parser.

The executor owns index-aware behavior. It resolves query-time references with the resolver, snapshots `today`/`now` for one execution, prepares SQL, and scans rows. Execution errors should be reserved for problems that require index state, such as ambiguous reference resolution. `Executor.Run` is the single execution entry point.

`internal/querysvc` owns command-flow semantics around saved queries,
pagination, `--ids`, `--count-only`, `--project`, `--apply`, refresh, and
query-specific errors. `internal/commandimpl` owns only transport adaptation and JSON payload
shaping. Keep RQL language semantics in `internal/query`; keep invocation
orchestration in `internal/querysvc`.

## Predicate implementation

Most predicates need changes in several places:

| Concern | Typical location |
|---------|------------------|
| AST node | `internal/query/ast.go` (`FieldPath`, `CompareRHS`) |
| Lexer/parser support | `internal/query/lexer.go`, `internal/query/parser*.go`, `internal/query/path.go` |
| Schema validation | `internal/query/validator.go`, `internal/query/validator_path.go` |
| SQL generation | `internal/query/sql_predicates_*.go`, `internal/query/sort_sql.go` |
| Execution coverage | `internal/query/*_test.go` |
| User docs | `docs/querying/query-language.md` |

Keep SQL builders parameterized. Do not interpolate user query values into SQL strings; return SQL fragments plus argument slices.

Object-field and trait `.value` date/datetime comparisons share one SQL helper.
Values that look like dates or datetimes but fail to parse must fail the query;
do not fall back to string comparison. Non-temporal values may still use numeric
or string comparison.

Outgoing refs and links use `has` for direct source scope and `contains` for
file or subtree scope. Objects are 1:1 with files and every edge stores its
`file_path`, so `contains` on an object matches the file. Section `contains`
covers the subtree line range. Trait queries use `at` for the source line.
Incoming matches use `referenced(ref ...)`, which joins `refs` on the
identity-first target rule.

Allocate a distinct SQL alias with `Executor.nextAlias` for each nested
subject. Reusing an alias can silently turn a parent comparison into a
self-comparison. `referenced(ref ...)` always joins the reference index.

## Named bindings

`as $name` after a root sets `Query.Binding`. Uses appear in the AST as
`FieldPath.Var` (field paths and identity comparisons) and as `TargetVar` on
`in`, `within`, `has`, `contains`, `to`, `from`, `referenced`, and `at`.

- The validator keeps a `bindingScope` chain on `validateCtx`. Entering a
  query that declares a binding pushes a scope; lookups walk outward and mark
  the binding used. The validator rejects unbound names, rebinding a name an
  enclosing query already binds, and binding kinds a predicate cannot target
  (`validateBindingTarget`). Bindings never used produce
  `QUERY_BINDING_UNUSED` warnings from `Validator.Warnings()`.
- The executor pushes a `subjectFrame` carrying the binding name for every
  query subject it compiles. `bindingSubject(name)` finds the frame by name,
  and binding targets compile to identity conditions against that frame's
  alias, for example `inner.id = bound.id` for `contains($t)`, or the bound
  trait's file and line for `at($t)`.
- Literal targets in `in`, `within`, `to`, and `from` go through
  `resolvePredicateTarget`, which records `QUERY_TARGET_UNRESOLVED` on the
  run's `warningCollector` when the target is not an object or section.

## Projections

Projections are an execution option, not RQL syntax. `query.Projection` is a
name, a parsed projection query, and a select field. `querysvc` parses the
projection queries from `ExecuteRequest.Projections`, and
`Validator.ValidateWithProjections` validates each one nested under the
primary query's context, so the primary binding is in scope. It requires each
projection to use the primary binding (it resets and checks the binding's
`used` flag around each projection), rejects `sort()`, and checks `select`
against the projection root's fields.

`Executor.Run` with `RunRequest.Projections` first runs the page as usual, so
totals, order, and pagination are unchanged. `runProjections` then runs one
statement per projection per batch of up to 500 primary keys:

```sql
SELECT p.id, <selected field of c>
FROM <primary table> p
CROSS JOIN <projection table> c ON <projection WHERE, with p pushed as the bound frame>
WHERE p.id IN (<page keys>)
ORDER BY <projection root's file/line order>, c.rowid
```

`CROSS JOIN` fixes the loop order: SQLite takes each primary row, then looks
up its candidates. See [SQL performance](#sql-performance) for how predicates
make that lookup indexed.

`buildEntityWhereClauseAs` compiles the projection query against a fresh
alias, so a root can appear twice in one statement. Primary rows are keyed by
`id` (link rows by `links.id`, carried on `model.Link.RowID` and never
serialized). `RunResult.Projected` is aligned with the returned rows. Null
selected values are dropped; object fields decode from JSON, so numbers,
booleans, and arrays keep their types.

The page query and the projection statements are separate reads. The index
connection pool and the resolver use the shared `*sql.DB`, so execution does
not hold a read transaction across them. A reindex from another process
between those statements could change trait positional IDs.

`oneof(<reference>, type:...)` parses to `MembershipPredicate`; the literal
list form still expands to equality predicates. The executor compiles one
correlated `EXISTS` (`sql_predicates_membership.go`): the left operand selects
refs rows in the caller's scope (a named field via `fieldRefCondition`, or the
trait occurrence's line and raw value), each row joins `objects` on its
resolved `target_id`, and the inner query filters that object. Unresolved and
ambiguous rows have no `target_id`, so they never match. The inner query is
compiled after the left operand. Each `subjectFrame` on the query stack
records the `as $name` binding of the query that pushed it, and
`bindingSubject(name)` resolves `$name` by searching the stack for that frame,
so array element frames and nesting depth do not affect which row a binding
names.

## SQL performance

A relationship predicate runs once per candidate row, so a table scan inside it
makes the query quadratic in vault size. `query_plan_test.go` fails when a
predicate scans a table per row. Add new relationship predicates to its list.

Rules the builders follow:

- **Compare bare columns.** SQLite cannot use an index through
  `COALESCE(col, ...) = ?`, `instr(col, ...)`, or `LOWER(col)`. For example,
  `directSectionParentCondition` picks the parent column from the parent's kind.
- **Use the file for object scopes.** `contains` and `within` on an object
  compare `file_path`. Only section scopes walk the section tree.
- **Collect closed subqueries once.** A subquery is closed when it uses no
  binding from an enclosing query (`compileSubquery` reports this). SQLite
  evaluates a closed `IN (SELECT ...)` once per statement. `contains` on
  sections, `referenced`, and `contains(link ...)` use this form.
  `contains(ref to(type:...))` does not: a source row has few references, but
  a type can have most of the table.
- **Let projections find their candidates.** In a projection, a predicate that
  relates the candidate to a binding compiles to
  `candidate.key IN (SELECT ... <bound row>)`, which SQLite can use to drive an
  index lookup. `drivesCandidate` selects this form. It is off under `!` and
  `|`, where the predicate does not restrict candidates by itself.

- **Index text comparisons between rows on the fly.** `.status==$p.status`
  ignores case, so no stored index applies. When nothing else relates a
  projection to its primary row, `candidateValuesSQL` computes the compared
  value once per candidate, and SQLite builds a temporary index on it. The
  comparison must be made directly on the candidate, outside `!` and `|`.

The set forms must never contain `NULL`, because `x NOT IN (..., NULL)` drops
rows that `NOT EXISTS` keeps. Section walks use `UNION`, which visits each
section once and terminates even if the index holds a parent cycle.

Literal targets are resolved once per execution. An exact ID takes a fast path;
any other target builds a resolver over every ID in the vault.

## Reference semantics

Reference-like syntax can mean either a literal target or a nested query result set:

```text
contains(ref to([[project/raven]]))
contains(ref to(type:project .status==active))
trait:todo within([[project/raven]])
```

Direct targets are resolved during execution, because ambiguity depends on
indexed objects, sections, schema, and the configured daily directory. Missing
targets intentionally match nothing instead of creating implicit objects.

For schema `ref` and `ref[]` fields, field comparisons use reference-aware semantics. Preserve explicit ambiguity errors for shorthand values that could match multiple objects.

Wikilink target matching for field-ref equality, `to(...)`, and `referenced(ref ...)`
uses one identity-first rule in `refResolvedIDPreferredMatchSQL`: match
`target_id` when the refs row resolved; compare `target_raw` only when
`target_id` is NULL. Do not OR both columns on resolved rows. When the refs row
is already known, `refTargetJoinSQL` expresses the same rule as one lookup.

## Testing guidance

Add tests at the lowest layer that owns the behavior:

- Parser tests for syntax shape and parse errors.
- Validator tests for schema and root/predicate legality.
- Executor tests for SQL-backed semantics, reference resolution, dates, array fields, and nested predicates.
- CLI integration tests only when command flags, JSON shape, saved-query behavior, or apply/preview behavior changes.

Prefer focused table-driven cases over broad fixtures. Query behavior has many interacting dimensions, so tests should name the root kind, predicate shape, and expected edge case explicitly.

## Change checklist

Before changing RQL behavior, check:

- Does the parser preserve enough information for validation and execution?
- Does validation reject unsupported root/predicate combinations before SQL generation?
- Are reference, date, and array semantics covered by executor tests?
- Does the public query-language doc need a syntax or example update?
- If command behavior changed, did `internal/commands/registry.go` and MCP-facing docs stay in sync?

## Related docs

- [Query language](query-language.md) is the canonical user-facing RQL
  reference.
- [MCP reference](../agents/mcp.md) documents compact-surface query invocation.
- [Bulk operations](../vault-management/bulk-operations.md) documents
  query-driven mutation behavior.
- [Documentation map](../getting-started/documentation-map.md) lists the full
  docs tree.
