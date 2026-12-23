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
| `link` | link-edge query with no type name | `links` |

The root kind determines which predicates are legal, which SQL builder runs, and what the command response contains. `link` is an outgoing-only leaf root: its rows are edges rather than file entities, and source scoping uses indexed source IDs/positions. Avoid adding predicates that silently change the result kind; compose them through nested queries instead.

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

The `link` root and `links(...)` predicate must consume the single link-field
vocabulary and SQL compiler in `link_fields.go` / `sql_predicates_link.go`.
That vocabulary includes target, source, and numeric location columns.

## Layer boundaries

The parser only understands syntax. It should build AST nodes, preserve literal values, and produce clear parse errors. It should not decide whether a type, trait, field, or reference exists.

The validator owns schema-aware checks. It rejects unknown object types, traits, fields, and invalid predicate/root combinations before execution. When adding a predicate that depends on field type, put those checks in the validator rather than the parser.

The executor owns index-aware behavior. It resolves query-time references with the resolver, snapshots `today`/`now` for one execution, prepares SQL, and scans rows. Execution errors should be reserved for problems that require index state, such as ambiguous reference resolution. `Executor.Run` is the single execution entry point.

`internal/querysvc` owns command-flow semantics around saved queries,
pagination, `--ids`, `--count-only`, `--apply`, refresh, and query-specific
errors. `internal/commandimpl` owns only transport adaptation and JSON payload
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

Forward and reverse references share `edgeSourceCondition` with `links(...)`.
Match object IDs literally, including the fragment separator for section
sources. SQL LIKE would treat underscores and percent signs as wildcards.
Section sources cover their subtree line range. Trait sources cover their
line. Comparisons of a reference-valued trait use its own raw value to
identify the indexed reference on that line.

Allocate a distinct SQL alias with `Executor.nextAlias` for each nested
subject. Reusing an alias can silently turn a parent comparison into a
self-comparison. `refd` always joins the reference index. Nested queries
introduce their own binding, while a reference array inherits the existing
binding or uses the outermost query object when there is no enclosing query.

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

## Reference semantics

Reference-like syntax can mean either a literal target or a nested query result set:

```text
refs([[project/raven]])
refs(type:project .status==active)
trait:todo within([[project/raven]])
```

Direct targets are resolved during execution, because ambiguity depends on
indexed objects, sections, schema, and the configured daily directory. Missing
targets intentionally match nothing instead of creating implicit objects.

For schema `ref` and `ref[]` fields, field comparisons use reference-aware semantics. Preserve explicit ambiguity errors for shorthand values that could match multiple objects.

Wikilink target matching for field-ref equality, body `refs()`, and `refd()`
uses one identity-first rule in `refResolvedIDPreferredMatchSQL`: match
`target_id` when the refs row resolved; compare `target_raw` only when
`target_id` is NULL. Do not OR both columns on resolved rows.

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
