package commands

var queryRegistry = map[string]Meta{
	"query": {
		Name:        "query",
		Use:         "query <query_string|saved-query> [inputs...]",
		Description: "Run a query using the Raven query language",
		LongDesc: `Query items, sections, traits, reference edges, or outgoing link edges using the Raven query language.

Prefer query when the structure is known and you need real Raven items or
trait instances, or when you need indexed reference or file/URL link metadata. Use search for broad
text discovery when you do not yet know the right type, trait, or structural
context. Search returns file/snippet matches; query returns schema-aware item
rows, section rows, real trait rows, reference-edge rows, or outgoing link-edge rows.

Choose the right retrieval tool:
- query — structured filtering by type/section/trait/ref/link, field values, scope,
  and references. Returns real items you can filter and bulk-apply to.
- search — free-text discovery when you do not know the structure yet. Returns
  file/snippet matches only. search "@todo" finds the text "@todo", NOT real
  todo traits; use query 'trait:todo' for real traits.
- backlinks <reference> — all incoming references to one specific object or section.
  (Equivalent query: ref to([[reference]]); read also appends backlinks.)
- outlinks <reference> — all outgoing references from one specific object.
  (Equivalent query: ref from([[reference]]).)
- read <reference> — full file content after you already identified the object.
- objects — cheap index-backed corpus of every object (id, type, name, path; no
  bodies). Page with --limit/--offset. Use for fuzzy pickers, not structured filters.
- resolve <reference> — turn an accepted reference input into its canonical target ID
  without reading content; use that ID when authoring references.
- date <date> / daily <date> — everything for one date. In queries, use
  type:date .date==<date> for daily-note objects, or trait:due .value==<date>
  for due items on that date.

Query syntax:
- Type queries: type:<type> [predicates...]
  Examples: type:project .status==active, type:meeting contains(ref to([[people/freya]]))
- Section queries: section [predicates...]
  Examples: section .title==Tasks, section within(type:project),
  section within(type:meeting) has(ref to(type:person))
  The section root is always bare; type:section is invalid.
- Trait queries: trait:<name> [predicates...]
  Examples: trait:due .value<today, trait:highlight in(type:book)
- Ref queries: ref [predicates...]
  Examples: ref to([[person/x]]) within(type:meeting), ref from(type:task) .field==owner
- Link queries: link [predicates...]
  Examples: link .ext==pdf within(type:project), link .is_image==true in(type:project)
- Result sorting: sort(.field) or sort(.field, desc). Repeatable in priority
  order, top-level only (not inside |, groups, negation, or subqueries).
  Examples: type:project sort(.title), type:issue .status==open
  sort(.priority, desc) sort(.title, asc). Strings are case-insensitive;
  missing values sort last in both directions. Page with --limit/--offset.

Common predicates:
- .field==value — Filter by field (.status==active, .priority==high)
- in(type:...|section...) — Direct containing scope matches subquery
- within(type:...|section...) — Any containing scope matches subquery
- has(section...|trait:...|ref ...|link ...) — Directly contains a matching section, trait, ref, or link
- contains(section...|trait:...|ref ...|link ...) — Recursively contains a matching section, trait, ref, or link
- .field.hop — Named ref path on the current subject (type:task .project.status==active)
- as $name — Name a query's row right after its root, then use $name,
  $name.field, or $name as a target anywhere inside: type:task as $t
  any(.collaborators, _==$t.owner). in/within/to/from take object or
  section bindings, has/contains take section, trait, ref, or link bindings,
  and at takes a trait, ref, or link binding.
- referenced(ref ...) — Require an incoming reference edge. Section sources
  include their entire subtree. Example: type:person as $p
  referenced(ref from(type:task) .field==owner)
  Quote dotted literals (.ext==".pdf"). Use .due>.created to compare fields.
- contains(ref to(...)) — Object or section references a target
  (contains(ref to([[people/freya]])))
- at(ref to(...)) — Trait line references a target
- contains(link ...) / at(link ...) — Outgoing non-Raven file or URL link
  matching the shared link fields. Links are outgoing-only: external files
  and URLs are leaves, so there is no inverse link predicate.
- has(ref)/has(link) match edges sourced directly on the object or section.
  contains(ref)/contains(link) inspect the whole file for type roots and the
  complete subtree for section roots. Trait queries use at(ref)/at(link) for
  same-line matches.
- Prefer canonical object IDs in direct reference targets; bare short forms are
  resolution sugar and can become ambiguous.
- .value==X — Trait value equals X (.value==today, .value==high)
- oneof(.field, [a,b]) — Field/value is one of a set (this is set membership, NOT
  the scope predicate in(...); see below)
- oneof(.ref, type:...) — One reference points at an object matching the query.
  The left side is a scalar ref path, a ref trait's .value, or _ inside
  any()/all()/none(). Example: type:doc oneof(.project, type:project
  as $p referenced(ref from(type:issue) .project==$p .status==open)). Missing references never
  match; !oneof(...) includes them, so add exists(.project) when needed.
- content("text") — Full-text search within content (content("meeting notes"))

Link rows are outgoing Markdown links/images to non-Raven targets. They expose
.source_id, .source_type, .file_path, .line, .position_start, .position_end,
.raw_target, .display, .is_image, .scheme, .ext, and .normalized_key.
The link root and contains(link ...)/at(link ...) share this complete field vocabulary, including
numeric comparisons for line and positions. Equality on .normalized_key and
.raw_target is case-sensitive; equality on other string link fields is
case-insensitive. Every link field is present, so exists()/!exists() are
invalid; use an empty-value comparison such as .ext=="" when appropriate.
Use in(...) for direct source scope and within(...) for recursive source scope.
Link queries do not support content() or arrays. To find trait lines with
matching links, use trait:<name> at(link ...), not link within(trait:<name>).

Ref rows are Raven reference mentions: body wikilinks and frontmatter ref
fields. They expose .source_id, .source_type, .file_path, .line,
.position_start, .position_end, .field, .raw_target, .display, .target_id,
.target_type, and .resolution. .resolution is resolved, ambiguous, or missing.
Filter the target with to(...), the source with from(...), and the source
scope with in(...) or within(...). The link root keeps external URLs and
files only.

Projections (--project) return values from related rows alongside each result.
Bind the primary root with as $name, then map each output name to an RQL query
that uses the binding and a bare field of that query's root to select:
  rvn query 'trait:todo as $t .value==todo' --project
    '{"due": {"query": "trait:due at($t)", "select": "value"}}'
Each item gets "projected": {"due": [...]}. Every entry is an array in file and
line order: [] when nothing matches, and candidates without the field add
nothing. Express traversal in the projection query, not in select: the status
of an issue's project is {"query": "type:project as $q $i.project==$q",
"select": "status"}. Totals, order, and pagination are unchanged. --project
cannot be combined with --ids, --count-only, --apply, or --browse.

Scope predicates are root-dependent, and traits attach to the nearest section:
- Prefer the forgiving forms contains(...) and within(...) unless you specifically
  want a direct-only match. A @todo under a "## Tasks" heading is NOT directly on
  the project object, so type:project has(trait:todo) usually returns nothing;
  use type:project contains(trait:todo .value==todo) instead. From the trait side,
  use trait:todo within(type:project ...), not in(type:project ...).
- Downward (container -> contents), on type:/section: has() = direct child,
  contains() = anywhere in the section tree.
- Upward (contents -> container), on trait:/section: in() = direct parent scope,
  within() = any ancestor scope.
- Naming collision: in(...) is a SCOPE predicate (containment). Set membership is
  oneof(.field, [...]). They are unrelated despite the "in" wording.

Common agent patterns:
- Real open todos: trait:todo .value==todo
- Open todos in briefs: trait:todo .value==todo within(type:brief)
- Distinguish real traits from plain-text mentions: use trait:todo ... instead of search "@todo"
- Open todos under a section/topic heading: trait:todo .value==todo within(section includes(.title, "pricing"))
- Open todos in a daily-note range: trait:todo .value==todo within(type:date .date>=2026-05-01 .date<=2026-05-31)
- Projects that contain open todos anywhere: type:project contains(trait:todo .value==todo)
- Path + structure together: section matches(.file_path, "^pages/work/") contains(trait:todo .value==todo)

Special date values for trait, type:date .date, and date-target ref field comparisons:
- today, tomorrow, yesterday
Datetime literals compare as datetimes, for example .value>="2026-03-01T09:30".

Saved query inputs must be declared in the saved query definition when using {{args.<name>}}.
You can then pass inputs by position (in args order) or as key=value pairs.
Saved query definitions contain only RQL, declared args, and a description.
Pass runtime flags such as --no-refresh, --limit, --apply, and --confirm on each
query invocation; they are never persisted with the saved query.
Index-backed reads refresh stale files automatically (the same incremental
path as rvn reindex) unless --no-refresh is set or auto_reindex is false.

Use --ids to output just IDs (one per line) for piping to other commands.
For link and ref queries, --ids projects each matching edge's source_id.
Use --limit/--offset for paginated result windows.
Use --count-only to return only the total match count without items.

Results are unlimited by default (--limit 0). To batch a large result set
without pulling everything at once:
1. Probe the size with --count-only to get the total.
2. Page with --limit and --offset, looping while the JSON has_more field is
   true and starting each next request at the returned next_offset.
The JSON envelope includes total, returned, offset, limit, and has_more (plus
next_offset when has_more is true) so you can loop without guessing.
Use --browse to open an interactive Raven picker with filtering and editor
handoff for the selected result.
Use --no-links to disable clickable terminal hyperlinks in human-readable
results.
Use --apply to run a bulk operation directly on query results.
Do not combine --apply with --limit, --offset, or --count-only.
Section queries return stable IDs but do not support --apply; use
rvn section move <file#slug> to move a section.
Link and ref queries return edge rows and do not support --apply.
For sections, pipe IDs to add instead: query "section ..." --ids | rvn add <text> --stdin.

For type queries (type:...):
- Returns preview by default. Changes are NOT applied unless confirm=true.
- Supported commands: set, delete, add, move

For trait queries (trait:...):
- Returns preview by default. Changes are NOT applied unless confirm=true.
- Supported command: update <trait> [value] (create-or-replace the named trait on each result's line)
- Example: trait:todo .value==todo --apply "update todo done" marks todos as done`,
		Args: []ArgMeta{
			{Name: "query_string", Description: "Query string (e.g., 'type:project .status==active', 'link .ext==pdf', or saved query name) optionally followed by saved-query inputs.", Required: true},
		},
		Flags: []FlagMeta{
			{Name: "refresh", Description: "Force a refresh before querying, even when auto_reindex is false", Type: FlagTypeBool},
			noRefreshFlag,
			{Name: "ids", Description: "Output only result IDs; link queries output source IDs, one per edge", Type: FlagTypeBool},
			{Name: "limit", Description: "Maximum number of query results to return (0 means no limit)", Type: FlagTypeInt},
			{Name: "offset", Description: "Zero-based offset for query results", Type: FlagTypeInt},
			{Name: "count-only", Description: "Return only the total count of matches (no items or IDs)", Type: FlagTypeBool},
			{Name: "apply", Description: "Apply bulk operation to results (e.g., 'set status=done', 'delete', 'add @reviewed', 'update todo done')", Type: FlagTypeStringSlice},
			{Name: "confirm", Description: "Apply bulk changes (without this flag, shows preview only)", Type: FlagTypeBool},
			{Name: "pipe", Description: "Force pipe-friendly output for shell pipelines (jq, head, sort)", Type: FlagTypeBool},
			{Name: "no-pipe", Description: "Force human-readable output format", Type: FlagTypeBool},
			{Name: "browse", Description: "Interactively browse results in Raven's picker and open the selected result in the configured editor", Type: FlagTypeBool},
			{Name: "no-links", Description: "Disable clickable hyperlinks in terminal output", Type: FlagTypeBool},
			{Name: "inputs", Description: "Saved query inputs as JSON object", Type: FlagTypeJSON, Examples: []string{`{"project": "projects/raven"}`}},
			{Name: "project", Description: "Per-row projections as a JSON object mapping each name to {query, select}; each query must use the primary query's binding", Type: FlagTypeJSON, Examples: []string{`{"due": {"query": "trait:due at($t)", "select": "value"}}`}},
		},
		MutexGroups: [][]string{{"refresh", "no-refresh"}},
		Examples: []string{
			"rvn query 'type:project .status==active' --json",
			"rvn query 'type:project sort(.title, desc)' --json",
			"rvn query 'type:issue .status==open sort(.priority, desc) sort(.title)' --json",
			"rvn query 'type:project contains(trait:todo .value==todo)' --json",
			"rvn query 'type:meeting has(trait:due)' --json",
			"rvn query 'type:brief .date==today' --json",
			"rvn query 'trait:due .value<today' --json",
			"rvn query 'link .ext==pdf within(type:project)' --json",
			"rvn query 'link .is_image==true' --json",
			"rvn query 'trait:due .value<today' --ids",
			"rvn query 'trait:todo .value==todo' --limit 50 --offset 100 --json",
			"rvn query 'trait:todo .value==todo' --count-only --json",
			`rvn query 'trait:todo as $t .value==todo' --project '{"due": {"query": "trait:due at($t)", "select": "value"}}' --json`,
			`rvn query 'type:project as $p .status==active' --project '{"open_issues": {"query": "type:issue .project==$p .status==open", "select": "title"}}' --json`,
			"rvn query 'type:issue .status==open' --browse",
			"rvn query 'type:project .status==active' --apply 'set status=done' --confirm --json",
			"rvn query 'trait:todo .value==todo' --apply 'update todo done' --confirm --json",
			"rvn query tasks --json",
			"rvn query tasks --limit 100 --json",
			"rvn query project-todos raven --json",
			"rvn query project-todos project=projects/raven --json",
			"rvn query open-projects --apply 'set status=done' --confirm --json",
		},
		UseCases: []string{
			"Find items matching specific criteria",
			"Find traits with specific values",
			"Find outgoing file and URL links by target metadata and source scope",
			"Probe result size with --count-only before reading",
			"Page through large result sets with --limit/--offset while has_more is true",
			"Return related values per row with --project, such as each todo's due date or each project's open issues",
			"Bulk update query results with --apply",
			"Pipe query results to other commands with --ids",
		},
	},
	"objects": {
		Name:        "objects",
		Description: "List every indexed object as id, type, name, and path (no bodies)",
		LongDesc: `List every file-backed object in the vault index as a cheap picker corpus.

Each row is id, type, a display name, and the vault-relative file path. Bodies
and field maps are omitted. The display name is the schema name_field for that
type, then title, then name.

Results come from the derived SQLite index after an incremental refresh of
stale, new, and deleted Markdown files (skip with --no-refresh). Use
--limit/--offset to page large vaults. --limit 0 (the default) returns the
complete list. JSON includes total, returned, offset, limit, and has_more
(plus next_offset when has_more is true), the same pagination contract as query.

This is the general-purpose object catalog for fuzzy pickers and attach-only
UIs. Use query when you need structured filters, search when you only have a
text fragment, and read when you already have an id and need the body.`,
		Flags: []FlagMeta{
			noRefreshFlag,
			{Name: "limit", Description: "Maximum number of objects to return (0 means no limit)", Type: FlagTypeInt},
			{Name: "offset", Description: "Zero-based offset into the object list", Type: FlagTypeInt},
		},
		Examples: []string{
			"rvn objects --json",
			"rvn objects --limit 200 --offset 0 --json",
			"rvn objects --limit 200 --offset 200 --json",
		},
		UseCases: []string{
			"Load a vault-wide object corpus for a fuzzy picker",
			"Page through large vaults without reading file bodies",
			"Resolve display names for object ids from the index",
		},
	},
	"query_saved_list": {
		Name:        "query saved list",
		Description: "List saved queries",
		Examples: []string{
			"rvn query saved list --json",
		},
	},
	"query_saved_get": {
		Name:        "query saved get",
		Description: "Show one saved query definition",
		Args: []ArgMeta{
			{Name: "name", Description: "Saved query name", Required: true, DynamicComp: "queries"},
		},
		Examples: []string{
			"rvn query saved get overdue --json",
		},
	},
	"query_saved_set": {
		Name:        "query saved set",
		Description: "Create or replace a saved query in raven.yaml",
		LongDesc: `Create or replace a named RQL definition in raven.yaml.

Saved queries persist only the query string, declared args, and description.
Runtime execution flags belong on "rvn query <saved-query>" and cannot be saved
as part of the definition.`,
		Args: []ArgMeta{
			{Name: "name", Description: "Name for the saved query", Required: true},
			{Name: "query_string", Description: "Query string (e.g., 'type:project .status==active' or 'trait:due .value<today')", Required: true},
		},
		Flags: []FlagMeta{
			{Name: "description", Description: "Human-readable description", Type: FlagTypeString},
			{Name: "arg", Description: "Declare saved query input name (repeatable, sets positional order)", Type: FlagTypeStringSlice},
		},
		Examples: []string{
			"rvn query saved set tasks 'trait:due' --json",
			"rvn query saved set overdue 'trait:due .value<today' --json",
			"rvn query saved set active-projects 'type:project .status==active' --json",
			"rvn query saved set project-todos 'trait:todo at(ref to([[{{args.project}}]]))' --arg project --json",
		},
	},
	"query_saved_remove": {
		Name:        "query saved remove",
		Description: "Remove a saved query from raven.yaml",
		Args: []ArgMeta{
			{Name: "name", Description: "Name of the query to remove", Required: true, DynamicComp: "queries"},
		},
		Examples: []string{
			"rvn query saved remove overdue --json",
		},
	},
	"backlinks": {
		Name:        "backlinks",
		Use:         "backlinks [reference]",
		Description: "Find objects that reference a target object or section",
		LongDesc: `Find objects that reference a target object or section.

This command runs the equivalent of rvn query 'ref to([[reference]])'.

In an interactive terminal, bare 'rvn backlinks' launches Raven's picker
over indexed object and section references.
When an interactive backlinks reference is ambiguous, Raven prompts you to choose the reference.
Use --browse to browse incoming references interactively and open the selected reference location.
Use --stdin to read references from stdin and return grouped results for each reference.
Non-interactive use requires either a reference or --stdin input.` + barePickerInsertModeHelp,
		Args: []ArgMeta{
			{Name: "reference", Description: "Object or section reference (e.g., people/freya, projects/raven#status)", Required: false, CLIOptional: true},
		},
		Flags: []FlagMeta{
			noRefreshFlag,
			{Name: "browse", Description: "Interactively browse backlinks in Raven's picker and open the selected reference", Type: FlagTypeBool},
			{Name: "stdin", Description: "Read references from stdin and return grouped backlinks", Type: FlagTypeBool},
		},
		BulkStdinArgName: "references",
		Examples: []string{
			"rvn backlinks people/freya --json",
			"rvn backlinks people/freya --browse",
			"rvn query 'type:project .status==active' --ids | rvn backlinks --stdin --json",
		},
		UseCases: []string{
			"Find all files that reference an object or section",
			"Interactively pick a reference in Raven's picker",
			"Interactively disambiguate backlinks references in Raven's picker",
			"Browse incoming references and open one at the reference line",
			"Traverse backlinks for multiple references with grouped output",
			"Audit incoming links before moving or deleting content",
		},
	},
	"outlinks": {
		Name:        "outlinks",
		Use:         "outlinks [reference]",
		Description: "Find Raven references made by an object",
		LongDesc: `Find object and section references made by an object.

This command runs the equivalent of rvn query 'ref from([[reference]])'.

In an interactive terminal, bare 'rvn outlinks' launches Raven's picker
over indexed object and section references.
When an interactive outlinks reference is ambiguous, Raven prompts you to choose the reference.
Use --browse to browse outgoing references interactively and open the selected reference location.
Use --stdin to read references from stdin and return grouped results for each reference.
Non-interactive use requires either a reference or --stdin input.` + barePickerInsertModeHelp,
		Args: []ArgMeta{
			{Name: "reference", Description: "Object reference (e.g., projects/bifrost)", Required: false, CLIOptional: true},
		},
		Flags: []FlagMeta{
			noRefreshFlag,
			{Name: "browse", Description: "Interactively browse outlinks in Raven's picker and open the selected reference", Type: FlagTypeBool},
			{Name: "stdin", Description: "Read references from stdin and return grouped outlinks", Type: FlagTypeBool},
		},
		BulkStdinArgName: "references",
		Examples: []string{
			"rvn outlinks projects/bifrost --json",
			"rvn outlinks projects/bifrost --browse",
			"rvn query 'type:project .status==active' --ids | rvn outlinks --stdin --json",
		},
		UseCases: []string{
			"Inspect the outgoing links from an object",
			"Interactively pick a reference in Raven's picker",
			"Interactively disambiguate outlinks references in Raven's picker",
			"Browse outgoing references and open one at the reference line",
			"Traverse outlinks for multiple references with grouped output",
			"Follow references from a file to related objects and sections",
		},
	},
	"search": {
		Name:         "search",
		Use:          "search [query]",
		Description:  "Full-text search across all vault content",
		VariadicJoin: true,
		LongDesc: `Search for content across all files in the vault.

Use search for open-ended text discovery when you do NOT yet know the type,
trait, or structure. For structured retrieval of real items, traits, or links,
prefer 'rvn query' (see 'rvn query --help' for the full retrieval decision tree).

Important: search matches raw text, not Raven structure. search "@todo" finds the
literal text "@todo" and cannot distinguish a real @todo trait from prose that
merely mentions it. To find real todo traits, use: rvn query 'trait:todo'. The
same applies to any @trait token — reach for query 'trait:<name>' once you know
the structure.

When to use which:
- search — you only have a text fragment ("find files mentioning pricing").
- query ... content("term") — text match scoped to a type/section/trait root.
- backlinks <reference> / query 'ref to([[reference]])' — what references a specific object or section.
- resolve <reference> — map an accepted reference input to its canonical object ID.

Uses full-text search with relevance ranking. Supports:
  - Simple words: "meeting notes" (finds pages containing both words)
  - Phrases: '"team meeting"' (exact phrase match)
  - Prefix matching: "meet*" (matches meeting, meetings, etc.)
  - Boolean: "meeting AND notes", "meeting OR notes", "meeting NOT private"

Results are ranked by relevance with snippets showing matched content.
Use --type to filter results to specific object types.
Use --filter with an RQL query or saved query name to search only the text of
what that query returns. Object results cover the whole note, sections
included. Section results cover the section and its subsections. The filter
must return objects or sections; trait and link queries fail with
INVALID_INPUT. Results keep their usual shape, and --filter works in every
mode.
JSON includes total, returned, offset, limit, and has_more (plus next_offset
when has_more is true), the same pagination contract as query. Page with
--limit/--offset.

Semantic search: when raven.yaml sets search.embeddings, search is hybrid by
default, merging keyword and semantic matches. Use --mode to choose:
- keyword: full-text matches only. Use it for exact phrases, boolean operators,
  and prefix queries, because semantic matches ignore that syntax.
- semantic: the 100 closest notes and sections.
- hybrid: both, merged by rank.

A mode you name either runs or fails: EMBEDDINGS_NOT_CONFIGURED when the vault
has no embedding endpoint, EMBEDDING_FAILED when the endpoint fails or the vault
has no embeddings yet. Run rvn embed after reindex to refresh vectors. Without
--mode, those failures fall back to keyword search with an
EMBEDDINGS_UNAVAILABLE or EMBEDDINGS_INCOMPLETE warning. With
embeddings configured, JSON reports the mode that ran. Semantic and hybrid items add score (higher is better); rank is
null for semantic-only matches. Scores are not comparable between
modes or models.

In an interactive terminal, bare 'rvn search' launches Raven's picker over
indexed files. Non-interactive use still requires a query string.` + barePickerInsertModeHelp,
		Args: []ArgMeta{
			{Name: "query", Description: "Search query (words, phrases, or boolean expressions)", Required: true, CLIOptional: true, Variadic: true},
		},
		Flags: []FlagMeta{
			noRefreshFlag,
			{Name: "limit", Short: "n", Description: "Maximum number of results", Type: FlagTypeInt, Default: "20"},
			{Name: "offset", Description: "Number of matches to skip before returning results", Type: FlagTypeInt},
			{Name: "type", Short: "t", Description: "Filter by object type", Type: FlagTypeString},
			{Name: "filter", Description: "RQL query or saved query name; search only the text of the objects or sections it returns", Type: FlagTypeString, Examples: []string{"type:meeting contains(ref to([[project/website]]))", "active-projects"}},
			{Name: "mode", Description: "Search mode: keyword, semantic, or hybrid (default: hybrid when search.embeddings is configured, otherwise keyword)", Type: FlagTypeString, Examples: []string{"keyword", "semantic", "hybrid"}},
		},
		Examples: []string{
			"rvn search \"meeting notes\" --json",
			"rvn search \"how do we decide pricing\" --mode semantic --json",
			"rvn search \"project*\" --type project --json",
			"rvn search \"pricing\" --filter 'type:meeting contains(ref to([[project/website]]))' --json",
			"rvn search '\"world tree\"' --limit 5 --json",
			"rvn search \"freya OR thor\" --limit 20 --offset 20 --json",
		},
		UseCases: []string{
			"Find pages mentioning specific topics",
			"Interactively pick an indexed file in Raven's picker",
			"Search for content across the entire vault",
			"Locate pages by partial matches",
			"Find all mentions of a person or concept",
			"Search only within the notes or sections an RQL or saved query returns",
		},
	},
	"resolve": {
		Name:        "resolve",
		Use:         "resolve [reference]",
		Description: "Resolve a reference to its target object",
		LongDesc: `Resolve any accepted reference input and return information about
the canonical target object.

This is a pure query — it does not modify anything. The result always returns
"resolved": true/false to indicate whether the reference was successfully resolved.

In an interactive terminal, bare 'rvn resolve' launches Raven's picker
over indexed object and section references.
Non-interactive use still requires a reference.

Supports all reference formats:
- Canonical object IDs: "people/freya"
- File paths: "people/freya.md"
- Aliases: "The Queen" → people/freya
- Name field values: "The Prose Edda" → books/the-prose-edda
- Date references: "2025-02-01" → 2025-02-01
- Dynamic dates: "today", "yesterday", "tomorrow"
- Section references: "projects/website#tasks"
- Unambiguous short names: "freya" → people/freya

If the reference is ambiguous (matches multiple objects), returns all matches
with their match sources. Use the returned canonical ID when authoring
references. Short forms are supported as resolution sugar, not as the preferred
authoring form.` + barePickerInsertModeHelp,
		Args: []ArgMeta{
			{Name: "reference", Description: "Canonical object ID or other accepted reference input to resolve", Required: true, CLIOptional: true},
		},
		Flags: []FlagMeta{
			noRefreshFlag,
		},
		Examples: []string{
			"rvn resolve people/freya --json",
			"rvn resolve today --json",
			"rvn resolve \"The Prose Edda\" --json",
			"rvn resolve freya --json",
		},
		UseCases: []string{
			"Check if a reference resolves before using it",
			"Interactively pick a reference in Raven's picker",
			"Normalize an accepted reference input to its canonical object ID",
			"Inspect how an alias or legacy short form resolves",
			"Disambiguate references that might match multiple objects",
			"Validate references without side effects",
		},
	},
}
