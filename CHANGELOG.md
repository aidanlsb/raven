# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed
- `rvn mcp serve` speaks MCP `2026-07-28`. Modern requests carry the protocol
  version and client capabilities in `_meta`. The server implements
  `server/discover`, returns `resultType` on results, and includes `ttlMs` and
  `cacheScope` on `server/discover`, `tools/list`, `resources/list`, and
  `resources/read`. Tools stay in a stable order. Clients that still send the
  older `initialize` handshake keep working: Raven negotiates
  `2024-11-05`, `2025-03-26`, `2025-06-18`, or `2025-11-25` and serves that
  handshake-era dialect. The three MCP tools and their Raven behavior are
  unchanged.
- After `notifications/cancelled`, `rvn mcp serve` sends no response for that
  in-flight request, including no tool error result. Concurrent requests such
  as `ping` are still answered.
- **Breaking:** Retired RQL syntax fails as ordinary unknown or invalid input.
  This includes `refs(...)`, `refd(...)`, `links(...)`, `notnull()`,
  `isnull()`, brace subqueries, `object:` roots, `.field==*`, `_` as a
  navigation target, keyword-style predicates such as `has:todo`, and the
  `|>` pipeline operator.
  Use `contains(ref to(...))` or `at(ref to(...))` for outgoing references,
  `referenced(ref from(...))` for incoming references, and `contains(link ...)`
  or `at(link ...)` for outgoing file and URL links.
  Query docs, the MCP agent guide, and the `raven-query` skill no longer
  describe retired forms or name replacements. Bumped shipped skill
  `raven-query` to 8.
- `rvn backlinks` and `rvn outlinks` run `ref to([[id]])` and
  `ref from([[id]])`. JSON still returns reference items. `--apply` is not
  supported for `ref` queries, matching `link` queries.
- Trait-line reverse queries such as `type:person refd(trait:related)` are
  gone. Find the trait lines with `trait:related at(ref to(...))`, or filter
  the mention with `referenced(ref .field==related)`.
- Query docs, the MCP agent guide, and the `raven-query` skill now describe
  the `ref` root, `contains(ref ...)`, `at(ref ...)`, `referenced(ref ...)`,
  `.field` filtering, `.resolution`, and `link in(...)`. Bumped shipped skill
  `raven-query` to 10.

### Added
- RQL has a `ref` root. Each row is one Raven reference mention: a body
  wikilink or a frontmatter `ref`/`ref[]` field. Rows expose `.source_id`,
  `.source_type`, `.file_path`, `.line`, `.position_start`, `.position_end`,
  `.field`, `.raw_target`, `.display`, `.target_id`, and `.target_type`.
  Filter the target with `to(...)`, the source with `from(...)`, and source
  scope with `in(...)` or `within(...)`.
- Objects and sections accept `has(ref ...)`, `contains(ref ...)`,
  `has(link ...)`, and `contains(link ...)`. Traits accept `at(ref ...)` and
  `at(link ...)` for same-line matches. The `link` root accepts `in(...)`.
- Objects and sections accept `referenced(ref ...)`, true when some matching
  ref edge points at the row. Example:
  `type:person referenced(ref from(type:meeting))`.
- Ref rows expose `.resolution`: `resolved`, `ambiguous`, or `missing`.
  Query broken or ambiguous mentions with `ref .resolution==missing` or
  `type:project contains(ref .resolution!=resolved)`. `rvn backlinks` and
  `rvn outlinks` JSON include the same `resolution` field.

### Removed
- **Breaking:** Semantic search is removed. `rvn embed`, `rvn search --mode`,
  `search.embeddings` in `raven.yaml`, the HTTP embeddings client, and
  `.raven/embeddings.db` are gone. `rvn search` is keyword search again.
  Keyword search and `rvn reindex` are unchanged. If a vault still has
  `.raven/embeddings.db`, Raven leaves that file alone; you can delete it.
  The index version is now 20, so Raven rebuilds `.raven/index.db` the first
  time you use it after upgrading. The `raven-query` skill no longer describes
  semantic search. Bumped shipped skill `raven-query` to 9.

## [v0.4.0] - 2026-12-25

### Added
- `rvn search` can find notes by meaning. Set `search.embeddings.endpoint` in
  `raven.yaml` to an embedding service, run `rvn reindex`, then `rvn embed`.
  Search then merges keyword and semantic matches. `--mode keyword|semantic|hybrid`
  picks one. Vaults without this setting keep keyword search and never contact
  an endpoint.
- `rvn embed` refreshes `.raven/embeddings.db`. Incremental runs reuse vectors
  whose content hash and model already exist. `rvn embed --full` rebuilds that
  cache from scratch.
- `rvn search --filter <query>` searches only the text of what an RQL query or
  saved query returns. Object results cover the whole note, sections included;
  section results cover the section and its subsections. Trait and link queries
  fail with `INVALID_INPUT`. Works in keyword, semantic, and hybrid modes.
- New error codes `EMBEDDINGS_NOT_CONFIGURED` and `EMBEDDING_FAILED`, and warning
  codes `EMBEDDINGS_UNAVAILABLE` and `EMBEDDINGS_INCOMPLETE`.
- `rvn read --json` includes `data.content_hash`, the hex SHA-256 of the full
  file. Mutations of an existing file accept optional `--if-match <hash>`
  (`if-match` in MCP and `rvn api`). A mismatch returns `CONFLICT` with
  `current_hash` and leaves the file unchanged. `--if-match` is optional, so
  interactive CLI use is unchanged.
- Markdown writes use a same-directory temp file, sync, and rename. Concurrent
  `rvn` writers serialize on a short vault/file lock so read-modify-write
  updates are not lost.

### Changed
- The index version is now 19. Raven rebuilds `.raven/index.db` the first time
  you use it after upgrading. Vectors live in sibling `.raven/embeddings.db`,
  keyed by content hash and the provider's opaque model identity. Index schema
  upgrades and `rvn reindex --full` leave cached vectors in place.
- `rvn reindex` and `rvn reindex --full` update structural and FTS indexing only.
  They never call the embedding endpoint. Run `rvn embed` to refresh vectors.
- `search.embeddings` now takes only `endpoint` and optional `api_key_env`. Raven
  posts `{"input":[...],"input_type":"query"|"document"}` to `<endpoint>/embeddings`
  and stores the provider's opaque `model` identity with each vector. A change of
  model identity or vector length requires `rvn embed`; incompatible vectors are
  never mixed.
- `.raven/index.db` and `.raven/embeddings.db` keep SQLite WAL mode and a
  busy timeout so concurrent `rvn` processes wait instead of failing with
  `SQLITE_BUSY`.

## [v0.3.1] - 2026-12-23

### Changed
- RQL relationship predicates are much faster in large vaults. `contains`,
  `has`, `refs`, `refd`, `links`, and `--project` queries that use them no
  longer scan a whole index table for each result row. On a vault with 6,000
  objects and 12,000 sections, queries that took from half a second to over
  eight seconds now take milliseconds. Results are unchanged.
- `--project` queries that relate rows by comparing text fields, such as
  `type:issue .status==$p.status`, compute each candidate's value once instead
  of once per result row.
- `exists(.field)` on a reference field, and exact `[[id]]` targets, no longer
  repeat reference resolution work.
- The index gains a small partial index on unresolved references. Existing
  indexes add it the next time they are opened, without a reindex.

## [v0.3.0] - 2026-12-23

### Breaking
- RQL replaces the `this` keyword with named bindings. Name a query's row with
  `as $name` immediately after its root and use `$name` or `$name.field`
  inside: `type:person refd(type:task .owner==this)` becomes
  `type:person as $p refd(type:task .owner==$p)`. `this` is now an ordinary
  word, so a leftover `within(this)` is an unresolved literal target.
- RQL `refd(...)` always requires an incoming reference, including when
  its filter compares with an enclosing row. Rewrite shared-field comparisons
  such as `type:doc refd(type:issue .project==this.project .status==open)` as
  `type:doc oneof(.project, type:project as $p refd(type:issue .project==$p .status==open))`,
  and chain `refd(... .field==$p)` for multi-hop reverse paths.
  Section sources now include the whole subtree in both directions.

### Security
- Bumped the Go toolchain from 1.26.11 to 1.26.12, which fixes reachable
  `net/http` findings GO-2026-7049 (HTTPS proxy HTTP/2 connection pooling),
  GO-2026-7051 (excessive CPU in IDNA processing), and GO-2026-7052
  (excessive CPU in ReverseProxy trailer handling).

### Added
- `rvn query --project` (MCP: `project`) attaches values from related rows to
  each result. Bind the primary root and map each name to an RQL query that
  uses the binding plus a bare field to select:
  `rvn query 'trait:todo as $t' --project '{"due": {"query": "trait:due at($t)", "select": "value"}}'`.
  Each item gets `projected.<name>` as an array. Projections work on every
  root, leave totals and pagination unchanged, appear as table columns in
  human output, and append tab-separated columns in `--pipe` output.
- RQL named bindings work on every root (`type:`, `trait:`, `section`,
  `link`) and reach any depth. `in`, `within`, `refs`, and `refd` accept an
  object or section binding as their target, `has` and `contains` accept a
  section or trait binding, and `at` accepts a trait binding, as in
  `trait:todo as $t within(section contains(trait:priority at($t)))`.
- Query warnings `QUERY_TARGET_UNRESOLVED` (a literal `in`/`within`/`refs`/
  `refd` target resolves to nothing) and `QUERY_BINDING_UNUSED` (a declared
  binding is never used).
- RQL `oneof()` accepts a type query as its second argument to test where a
  reference points: `type:doc oneof(.project, type:project .status==active)`.
  It works on `ref` field paths, a `ref` trait's `.value`, and `_` inside
  `any()`/`all()`/`none()`. The literal list form is unchanged.
- Compare reference array elements with their containing object using
  `type:task as $t any(.collaborators, _==$t.owner)`.

### Fixed
- `rvn schema remove type` now rewrites each object as a `page`, moves it to
  the page directory (updating inbound refs the same way as `rvn move`),
  removes the now-empty type directory, and refreshes the index. Preview lists
  every file that would be rewritten; `--force` applies. Type-specific
  frontmatter keys are dropped so `rvn check` passes (`page` only defines
  `title`; extra keys are `unknown_frontmatter_key`). `rvn reclassify <obj>
  page` is allowed only when the object's current type is not in the schema.
  Bumped shipped skills `raven-schema` to 3, `raven-maintenance` to 5, and
  `raven-core` to 8.
- Nested scope and same-line predicates, literal IDs containing SQL wildcard
  characters, reference-valued traits and multi-hop field comparisons now
  preserve the intended subject.

## [v0.2.0] - 2026-12-07

### Breaking
- `rvn update` is now `rvn update <ref> <trait> [value]`: create-or-replace a
  named schema trait on a trait line, file line, section, or object. The old
  `update <trait_id> <value>` form is removed with no alias. Bulk and
  `query --apply` require the trait name too
  (`rvn query 'trait:todo' --ids | rvn update --stdin todo done --confirm`,
  `--apply "update todo done"`). Unknown traits fail with `TRAIT_NOT_FOUND`.
  Setting a trait that already exists elsewhere in a section or object's
  direct content fails with `TRAIT_EXISTS` and `existing_trait_ids` (all
  matches in document order; no singular `existing_trait_id` alias).
  Line refs use the `file.md:42` path:line form (1-based; same convention as
  editor open targets and picker locations). Heading, blank, frontmatter,
  fenced-code, and out-of-range lines fail with `INVALID_LINE`.
  Bulk and `--dry-run` preview items include `added` (true when creating the
  named trait). Human preview shows `@due: (new) → 2026-12-10` for adds.
  Bumped shipped skills `raven-core` to 7 and `raven-query` to 6.

### Security
- Bumped the Go toolchain from 1.26.10 to 1.26.11, which fixes the `net/http`
  HTTP/1 MaxBytesReader header race (GO-2026-6859).

### Added
- RQL named-edge paths and `this` cover the vault graph. `.` is always a
  property of the current subject (`type:task .project.status==active`,
  multi-hop `.project.company.tier==1`). Inside `any`/`all`/`none` the subject
  is the element (`any(.collaborators, .team==infra)`); `_` is still the
  element (`_==this`). `this` is the immediately enclosing query subject, valid
  only when nested, and is itself a path root (`this.lead`). Comparison RHS
  values may be literals, current-subject paths (`.due>.created`), or
  `this`/`this.field`. `refs()`/`refd()` stay “any edge”; named-edge reverse
  uses `refd(type:task .owner==this)`, and multi-hop reverse flattens to one
  `refd` plus a forward path. `includes`/`exists`/`oneof` walk valid paths.
  `sort()` remains a root-subject field only. Top-level `this` and hops through
  non-ref fields are validation errors.
- Bumped shipped skill `raven-query` to 5 for named-edge paths and `this`.

### Fixed
- Nested `refs(...)` / `refd(...)` no longer compile with hardcoded SQL aliases
  that shadowed the outer query and silently returned no rows.
- `.due==.created` is a field-to-field comparison, not a comparison against the
  literal string `".created"`. Quote dotted literals (`.ext==".pdf"`). This is
  a bug fix, not a compatibility shim.
- Schema `ref`/`ref[]` traits, including the bare form `@related(person/bob)`
  without `[[...]]`, now write refs index rows so `refs()`/`refd()` see those
  edges.

### Internal / Refactor
- Remaining untyped command handlers (`docs`, `skills`, `config`/`vault`,
  schema reads, `backlinks`/`outlinks`/`resolve`/`open`, `date`, `daily`,
  `vault stats`, saved queries) now return `*svc` `Payload()` types. Duplicate
  `Warning` structs collapse onto `commandexec.Warning`. `bulkops.Error` is
  folded into `svcerr`. CLI/MCP/`rvn api` JSON and error codes are unchanged.
- Collapsed `objectsvc` Preview/Apply entrypoints into one function per
  operation with a `Preview` flag (delete, restore, empty trash, and bulk
  add/set/delete/move/reclassify). File-level helpers (`setObjectFile`,
  `deleteFile`, `reclassify`, …) are unexported; command handlers go through
  the ByReference/`Add`/`Write` path. JSON envelopes are unchanged.
- Mutation handlers that still assembled envelopes (`edit`, `import`,
  `section`, bulk objects, reclassify, check fix/create-missing, trash) now
  return `*svc` `Payload()`/`Envelope()` types. Wire format is unchanged.
- Folded `internal/parseopts` into `vaultruntime.ParseOptionsFromVaultConfig`.
- Removed `internal/commandpayload`. Command JSON `data` is now the `*svc`
  result type (json tags on the service structs) instead of a field-by-field
  copy into a parallel payload package. Wire format is unchanged; a golden
  contract test pins representative envelopes.
- Vault command setup, read-time index refresh, mutation journal begin/abandon,
  and post-mutation projection now live in `internal/vaultsession`. Command
  handlers open a session instead of the previous runtime constructors; there
  is no user-visible CLI/MCP/JSON change.

## [v0.1.0] - 2026-11-01

First 0.1 release. Raven is still pre-1.0 and minor releases may include
breaking changes, which are always marked **Breaking** here.

### Security
- GitHub Actions workflow lockfile (`.github/workflows/actions.lock`) pins
  reviewed actions and their transitive dependencies to exact commits.
  Workflows use empty top-level `permissions` with per-job `contents`
  grants; `HOMEBREW_TAP_TOKEN` remains scoped to the GoReleaser step.
  After publishing, a read-only job verifies `checksums.txt` and that the
  linux/amd64 archive's `rvn version` matches the tag. CODEOWNERS covers
  agent/editor config, GitHub automation, bundled skills, and GoReleaser
  config. Dependabot version updates wait 7 days (`cooldown.default-days`).

### Added
- RQL `sort(.field)` / `sort(.field, asc|desc)` orders query results. Repeat
  `sort(...)` for multi-field priority. Sort is top-level only, type-aware
  (numeric vs case-insensitive string), and places missing values last in both
  directions. `--limit`/`--offset` pages through the sort order.

### Changed
- **Breaking:** CLI `--json` output is compact (no indentation), matching MCP
  and `rvn api`. Pretty-printed JSON is no longer emitted.
- **Breaking:** Without a TTY, confirmation prompts no longer print "Cancelled."
  and exit 0. They fail with `CONFIRMATION_REQUIRED` (exit 1) and name the skip
  flag (`--force`, `--confirm`, or `--skip-type-check`). Interactive TTYs still
  prompt; JSON `delete` still applies immediately.
- **Breaking:** `rvn new` without a TTY never prompts for optional schema
  fields. Missing required fields fail with `REQUIRED_FIELD_MISSING` and suggest
  `--field name=value`.
- CLI usage errors no longer dump full help. A bad flag prints a short error,
  the closest valid flag when one is close, and `Run 'rvn <cmd> --help'`.
  Dash-terminator advice is only shown for dash-prefixed values.
- `rvn search --json` includes `total`, `returned`, `offset`, `limit`, and
  `has_more` (plus `next_offset` when more matches remain). Human query/search
  headers show `N of TOTAL` when results are capped.
- Pipe-mode `query` object rows show the object's display name in the content
  column (IDs stay IDs for `| rvn pick`).
- Deduped `(default 20)` in `search` / `docs search` `--help`.
- Bumped shipped skill `raven-core` to 6 and `raven-query` to 4 for the agent
  ergonomics contract above.
- Index-backed reads (`query`, `search`, `backlinks`, `outlinks`, `objects`,
  `resolve`, `read`, `open`, `date`, and `vault stats`) incrementally reindex
  changed, new, and deleted Markdown files before running, using the same
  staleness path as `rvn reindex`. Opt out with `--no-refresh` or
  `auto_reindex: false`. `query --refresh` still forces a refresh when
  auto-reindex is off. A missing or schema-mismatched index falls back to a
  full rebuild. Empty `query` and `search` human output prints `No results`
  (stdout, exit 0); JSON stays an empty list, and `--pipe`/`--ids` stay empty.
- Bumped shipped skill `version` values whose library content has drifted:
  `raven-core` to 5, `raven-maintenance` to 4, `raven-query` to 3, and
  `raven-onboarding`, `raven-schema`, `raven-templates`, and
  `raven-vault-admin` to 2.
- Documented template variable substitution (`{{title}}`, `{{slug}}`,
  `{{type}}`, `{{date}}`, `{{datetime}}`, `{{year}}`, `{{month}}`, `{{day}}`,
  `{{weekday}}`, `{{field.<name>}}`, and `\{{...}}` escaping) and corrected the
  claim that template content is static.
- Documented positional `rvn set <ref> key=value` alongside `--field` /
  `--fields-json`. MCP agent guides now use the canonical `field` parameter
  on `set` (legacy `fields` still works).
- Completed the `rvn check` issue table and flags (`--errors-only`,
  `--by-file`, `--verbose`) in the schema reference.
- Documented `rvn objects`, `rvn query --browse` / `--pipe` with `rvn pick`,
  and `rvn update --trait-id`.
- Aligned `refd(...)` docs (`type:` and `section` roots; `[[target]]`,
  `type:...`, `trait:...`, or `section ...` sources) and added `sort(...)` /
  `link` / `links(...)` to query quick references.
- Clarified multi-vault `rvn init`: additional vaults are registered and
  activated immediately while `default_vault` is left unchanged (`switch_back`
  / `rvn vault pin`). README documentation index now includes the
  documentation map, file links, and RQL internals pages.

### Fixed
- README, user docs, MCP agent guides, and the `raven-maintenance` skill now
  match the `rvn init` vault layout (`type/<type>/`, `page/`, `daily/`,
  `templates/`, `.gitignore`) instead of type folders at the vault root.
  Following the old README path produced `non_canonical_path`. Bumped shipped
  `raven-maintenance` skill version to 3.
- `rvn docs` now treats a cached `cli_version` that is missing, empty, `dev`,
  `(devel)`, `unknown`, or a Go pseudo-version as stale when the running CLI is
  a release tag, and refreshes from that tag. Non-release CLIs still skip the
  fetch; if the cache was not recorded for the running version, docs reads
  return `DOCS_CACHE_STALE` (with the cached `cli_version` and `fetched_at`
  when present) and keep serving the cache until `rvn docs fetch`.
- `rvn skill doctor` compares receipt-managed installs with the shipped catalog
  and reports outdated, locally modified or missing files, unmanaged
  directories, and skills that are no longer shipped.

## [v0.0.41] - 2026-10-26

### Changed
- `rvn api` is a fully featured command API. `GET /v1/commands` lists the same invokable registry catalog as MCP discovery, and `POST /v1/invoke` accepts any command the registry policy marks invokable. Companion clients choose which commands to call. Runtime, bootstrap, and grouping commands return `COMMAND_NOT_INVOKABLE`; unknown IDs return `COMMAND_NOT_FOUND`. Writes, schema and template mutations, saved-query edits, and `reindex` go through the same invoker, index, and revision path as CLI and MCP.
- Command policy no longer distinguishes discoverable-from-invokable: after removing the hidden vault aliases, those flags are the same. `GET /v1/commands` and MCP discovery both list invokable commands.

### Removed
- The Perch MVP command allowlist on `rvn api`. Previously only 18 read commands plus `set`, `unset`, `new`, and `move` were accepted, and everything else returned `COMMAND_NOT_ALLOWED`.
- Compatibility aliases `vault current` / `vault_current` and `vault path` / `vault_path`. Use `rvn vault list` and `rvn vault list --path-only` (`vault_list` with `path-only`).
- Unused `BulkStdinArgAliases` registry field for bulk stdin argument compatibility names.
- `editor_mode` config aliases (`tui`, `tty`, `cli`, `background`, `nonblocking`, `non-blocking`). Only `auto`, `terminal`, and `gui` are recognized; other values behave as `auto`.

### Performance
- Full and incremental `rvn reindex` parse Markdown files in parallel, then write SQLite rows in batched transactions with prepared statements. Resolver-generation triggers are suspended for the transaction so generation bumps once per batch instead of once per object/section row.
- Opening an existing compatible index skips `CREATE TABLE/INDEX/TRIGGER/VIRTUAL TABLE IF NOT EXISTS` (including FTS5 setup). Connection PRAGMAs still apply on every open.
- `rvn check` inherits the parallel vault walk and folds index-staleness detection into that same pass, so it no longer stats every indexed file a second time.
- Canonical object and section IDs on `rvn read`, `rvn resolve`, `rvn set`, and other ref-resolving commands use a targeted primary-key lookup instead of loading every object and section into the in-memory resolver.
- Resolver construction loads aliases in one query and treats a missing `sections` table as a query error fallback instead of `PRAGMA table_info` on every build.
- `content("...")` matches FTS rows once as a list subquery (`id IN (SELECT object_id ...)`) instead of a correlated scan per outer row.
- Canonical object and section IDs in `[[references]]` resolve with a targeted primary-key lookup. Name-field resolver maps use `json_extract` instead of unmarshalling every object's fields JSON.
- Paginated queries skip the extra `COUNT(*)` when the returned page cannot have been truncated.
- `within(type:...)` on sections, traits, and links joins the containing file object directly instead of walking a recursive ancestor CTE. `within(section ...)` stays recursive.

### Fixed
- `content("...")` and `rvn search` no longer crash SQLite FTS5 on punctuation such as `type:project`, URLs, leading hyphens, `@todo`, and similar tokens. Remaining FTS syntax errors from `rvn query` now return `QUERY_INVALID` instead of a `DATABASE_ERROR` reindex hint.
- Unquoted decimal numbers (`4.5`, `-0.5`) and dotted values (`v0.0.40`, `.pdf`) parse as comparison values instead of a new `.field` predicate.
- `!(...)` is a true boolean complement: rows with an unset scalar field no longer vanish from both `P` and `!P`. Direct `.field != value` still requires the field to be present.
- Nested `object:` subqueries (`within(object:...)`, `refs(object:...)`, and similar) now emit the legacy-root migration error instead of `expected ')'`. `refd(link ...)` is rejected by the validator rather than a parenthesis parse error.
- `--apply` is rejected for section queries up front, with a pointer to `rvn section move <file#slug>`.
- Query help no longer shows invalid `type:page matches(.path, ...)` examples, and the `| sort` shell-pipe hint uses `--json` because `--pipe` is TSV.

## [v0.0.40] - 2026-10-22

### Changed
- Bumped the Go toolchain from 1.26.9 to 1.26.10, which adds a `crypto/x509` denylist for the compromised eMudhra/emSign intermediate certificates (CVE-2026-111943 / GO-2026-6809).
- Bumped the `govulncheck` pin used by `make vuln` from v1.6.0 to v1.9.0.

### Security
- CI and release checkouts now set `persist-credentials: false`, so the default `GITHUB_TOKEN` is not written into `.git/config`. The release job has a 30-minute timeout and restates `contents: write` at job scope (Homebrew tap updates still use a dedicated `HOMEBREW_TAP_TOKEN`).
- Editor launch (`rvn open`, `template write --edit`) now parses `$EDITOR` / `config.toml` `editor` into argv and execs the binary directly. A compound editor such as `open -a Cursor` still works; `;`, `|`, and `$(...)` in the editor string are no longer interpreted by a shell.
- Content mutations, permanent deletes, edits, and import body appends refuse paths that resolve outside the vault, including directory symlinks. Relative `../` destinations are rejected as `FILE_OUTSIDE_VAULT`.
- The vault watcher uses `Lstat` and a vault-boundary check before watching a newly created directory, so a directory symlink cannot enroll an outside tree.
- `rvn mcp serve` logs JSON-RPC method, id, and tool name only. Request bodies (note text, tokens, import JSON) stay off stderr.
- `rvn api` sets read, write, and idle timeouts and a 1MiB header cap on the loopback server.
- `schema.yaml`, `raven.yaml`, YAML frontmatter, import JSON, and import mapping files now have size limits (1–32MiB depending on the input).

## [v0.0.39] - 2026-10-17

### Added
- Disposable index revision `{generation, counter}`. Generation is random and created when the index is built from scratch (fresh database or full rebuild). Counter is bumped in the same transaction as every index projection. Deleting the index discards both. Exposed as `revision` on `GET /v1/session`, on cheap `GET /v1/revision`, and in `rvn reindex --json` / `rvn vault stats --json`.
- `rvn api` watches the vault (recursive, skipping `.raven/` and excluded paths), debounces ~200ms, and reindexes editor, git, and other-process writes through the existing journal and projection path so the revision moves. Overflow or a large burst runs incremental reindex. Own writes that already match the stored mtime or content hash are skipped.

## [v0.0.38] - 2026-10-15

### Added
- `GET /v1/session` now includes `daily: { directory, today_id, today_path, today_exists }`, resolved with the same daily-note directory, object ID, and host-local "today" rules as `rvn daily` / `rvn date`. Session never creates the file.
- Local HTTP `POST /v1/invoke` documents and tests saved-query `inputs` maps (`{{args.*}}`), matching MCP. `GET /v1/schema` and `query_saved_list` / `query_saved_get` always expose each saved query's declared `args` as an array so clients can prompt for them.
- New read-only `objects` command (`rvn objects`, MCP, and allowlisted on `rvn api`) lists every indexed object as `id`, `type`, `name`, and `file_path` with no bodies. Pagination uses the same `limit`/`offset`/`has_more` contract as `query`. This is the picker corpus; a dedicated `GET /v1/objects` route was not added because paging arguments already live on the command spine.

## [v0.0.37] - 2026-10-14

### Added
- Enriched `rvn read --json` (and the same payload on `rvn api` `POST /v1/invoke`) includes `data.links`: each body `[[wikilink]]` with UTF-8 byte and UTF-16 code-unit offsets into `data.content`, the raw span, the target as written, and identity-first resolution (`resolved` / `unresolved` / `ambiguous`). Offsets match section slices. Human output, `--raw`, and `--sections` are unchanged.
- `rvn api` serves a loopback-only HTTP API (`127.0.0.1`) for companion UIs such as Perch. Startup prints the URL and bearer token; `--json` emits one parseable envelope line. `POST /v1/invoke` runs through `commandexec.Invoker.Execute`. The MVP allowlist is read-only vault commands plus `set`, `unset`, `new`, and `move`. Disallowed commands return `COMMAND_NOT_ALLOWED`. `GET /v1/schema`, `GET /v1/commands` (registry-derived, with `api_version`), `GET /v1/health`, and `GET /v1/session` are included. `GET /v1/session` returns the absolute `vault_path` plus the `editor` and `editor_mode` that `rvn open` resolves (`config.toml`, then `$EDITOR`). On `INDEX_LOCKED` the API retries for about two seconds before returning the error.

### Changed
- **Breaking:** renamed `rvn serve` to `rvn mcp serve`. There is no alias; `rvn serve` is removed. Update MCP client configs (`rvn mcp install` now writes `mcp serve`) and any scripts or docs that launched the MCP server.
- Bumped the Go toolchain from 1.26.8 to 1.26.9 and `golang.org/x/net` to v0.60.0, addressing GO-2026-6603 through GO-2026-6617 (mostly net/http HTTP/2).
- If the automatic index refresh fails after a schema write, the command still succeeds and now returns `INDEX_UPDATE_FAILED` with a suggestion to run `rvn reindex`.

### Fixed
- `rvn set` again accepts positional `field=value` arguments (`rvn set project/perch name=Perch`), including after `--`. Registry arity from the command-spine parser allowed only the reference, so a second argument failed with `INVALID_INPUT`. Repeated `--field`, `--fields-json`, and `--stdin` bulk updates are unchanged.
- The LSP server no longer holds its session lock while reindexing on save, so other requests are not blocked; a non-blocking staleness check refreshes the index after external reindexes.

### Internal
- Split `reindexsvc.Run` into prepare, plan and apply stages, and routed vault config mutations through one shared helper.
- Bumped `golang.org/x/sys` and `modernc.org/sqlite`.

## [v0.0.36] - 2026-09-20

### Added
- Added preview-first `rvn trash empty` / `trash_empty` to permanently remove matching trash entries. `--confirm` applies; `--older-than` limits the wipe to files whose modification time is at least the given duration in the past (`24h`, `7d`, `30d`). Live vault objects are never touched.

### Changed
- Bumped the Go toolchain from 1.25.13 to 1.26.8 and refreshed module dependencies (including goldmark, golang.org/x/sys, and modernc.org/sqlite). 1.26.8 is required for `govulncheck` to clear reachable standard-library issues still present in 1.26.0 and 1.26.1.
- **Breaking (index):** Markdown wikilinks and schema-backed frontmatter references now share one `refs` table, with nullable `field_name` and a common `resolution_status`. The separate `field_refs` table is gone. Index schema version is 17; Raven rebuilds the derived database on the next open or `rvn reindex`.
- **Breaking:** renamed `rvn upsert` and the MCP command `upsert` to `rvn write` / `write`. There is no alias. `write` is create-or-replace: the canonical idempotent write. `new` is the interactive create-only path on the same create mutation; it still fails with `FILE_EXISTS` rather than replacing an existing object. Agents should call `write` for reruns. Humans creating one-offs should call `new`.
- Creating an object with `--content` (or MCP `content`) writes that body after frontmatter and skips the type template, so a broken template cannot block an explicit body.
- Body `refs()` now uses the same identity-first target matching as field refs and `refd()`: resolved rows match `target_id`; leftover `target_raw` is compared only while unresolved.
- Scalar-ref string functions (`includes()`, `startswith()`, and related) and `ref[]` `any`/`all`/`none` trees now compile against the unified `refs` table instead of stored JSON text. Queries that previously matched wikilink punctuation or unresolved shorthand in frontmatter JSON will see different results.
- MCP `rvn serve` now constructs the server from typed options (config path, vault pin, executable) instead of round-tripping Cobra flags through CLI argument strings. Launch pins from `--vault-path` and `--vault` report `vault_context.source` as `pinned`. The previous `base_args` source is gone.

### Fixed
- Object-root `links(...)` now matches file/URL links whose `source_id` is a section fragment (`objectId#slug`), the same source scope object-root `refs(...)` already uses for wikilinks. Trait and section `links()` stay line- and subtree-scoped.
- `--json` now prints a standard error envelope when flag parsing fails, instead of exiting 1 with empty stdout and stderr.
- Invalid date/datetime literals in trait `.value` comparisons now fail the query instead of falling back to string comparison.
- raven-core Safety now tells agents to mention trait tokens in backticks or fences. A slash prefix or italics still parse as traits.
- `rvn section create` inserts one blank line before a new heading when the previous line is non-empty body text. It does not insert a blank line after the heading.

### Removed
- **Breaking:** removed the `upsert` CLI command, registry ID, and MCP command name. Use `write`.

## [v0.0.35] - 2026-09-02

### Added
- Agent onboarding now starts with a single copy-paste prompt that installs `rvn`, installs shipped skills, and launches the `raven-onboarding` skill to set up your first vault.

### Changed
- **Breaking:** `rvn new` and `rvn upsert` now use `--object-path` instead of `--path`, with no alias. The flag explicitly expects an object ID (matches `data.id` from `rvn read`), not a file path.
- **Breaking:** `rvn set` now takes `--field key=value` for field arguments instead of accepting positional `key=value`. MCP `fields` object argument is unchanged.
- Query `--inputs` now accepts JSON objects for saved query input arguments. Positional `key=value` arguments still work.
- Schema mutations now trigger automatic index refresh when auto-reindex is enabled, keeping indexed data consistent with schema changes without manual reindex.
- Consolidated internal service boundaries, schema mutation handling, vault config management, and CLI identity remapping for clearer code organization.

### Fixed
- Date, datetime, and URL field validation errors now clearly distinguish type mismatches from format failures, matching pre-refactor error messages.

## [v0.0.34] - 2026-08-23

### Added
- Added preview-first `rvn section delete <file#section>` / `section_delete` to remove a heading's complete subtree with exact line/content previews and affected inbound-reference reporting; `--confirm` applies.
- Added `rvn trash list` and preview-first `rvn restore` with configured trash-directory support, overwrite protection, CLI/MCP parity, and post-restore index/reference healing.

### Changed
- Inlined internal command service-error pass-throughs at their call sites.
- **Breaking:** `rvn schema update field|trait` now rejects `--type` and `--values`; type and allowed-value remaps must use `rvn schema convert field|trait` with exhaustive `--map-json` preview/confirm migration.
- `rvn vault list` is now the single vault inspection surface, including `current_vault` and an optional `--path-only` mode; `vault current` / `vault_current` and `vault path` / `vault_path` remain thin, hidden compatibility aliases.
- **Breaking:** schema template defaults are now set with `schema template bind --default` and cleared while unbinding with `schema template unbind --clear-default`.
- Removed the internal `skillsvc` pass-through layer so skill commands call the shared skills implementation directly.
- Reference and ref-field post-index resolution now share batching and outcome handling, keeping resolved, missing, and ambiguous behavior aligned.
- Saved queries now persist only RQL, declared arguments, and descriptions; runtime flags are supplied per invocation, and legacy saved `options` blocks are ignored.

### Fixed
- Human-readable link query tables now make in-vault file targets clickable alongside source locations, with `--no-links` available to disable terminal hyperlinks.
- `rvn move --update-refs` now rewrites schema-typed frontmatter `ref` and `ref[]` fields, and previews identify the affected files and fields.
- Installation and docs-fetch examples now pin the current v0.0.33 release.
- Check auto-fixes now replace text only on each issue's reported line, so repeated or conflicting patterns are applied and counted independently.
- `rvn check --fix` now replaces modified vault notes atomically, preventing interrupted writes from truncating note content while preserving existing file permissions.
- Index writes now distinguish pre-commit failures from post-commit reference-resolution failures, reporting successful indexing with potentially stale backlinks and preserving the required recovery scope.
- Windows `IsVaultRelativeFileKey` now correctly identifies Unix-style absolute paths (e.g., `/tmp/report.pdf`) as absolute rather than vault-relative.
- Bumped Go toolchain from 1.25.12 to 1.25.13, addressing 5 standard library vulnerabilities.

### Removed
- Removed the internal read-runtime, reference-resolution, and CLI field-JSON compatibility facades so callers use the shared extracted packages directly.
- **Breaking:** Removed the redundant `rvn docs list` leaf and `docs_list` MCP command ID. Use `rvn docs --json` or `raven_invoke(command="docs")` for the same sections payload.
- **Breaking:** Removed the standalone `schema template default` CLI command and `schema_template_default` MCP command ID.
- **Breaking:** Removed `rvn skill sync` and the `skill_sync` MCP command ID; use `rvn skill install` to reconcile packaged skills. Bare install now adds missing shipped skills, aligns existing Raven-managed skills, and safely removes receipt-managed skills no longer shipped. The `--yes` alias was also removed; use `--confirm`.
- Removed the orphaned internal `rvnexec` subprocess helper.

## [v0.0.33] - 2026-07-28

### Added
- Added a lightweight link-edge index for Markdown links and images targeting external files and URLs, with source positions, conservative target normalization, and no duplication of Raven object or section references.
- `rvn check` now reports indexed file links missing on disk as `broken_file_link` without fetching URLs, and `rvn move` rewrites normalized-key-matched inbound file links while preserving their authored destination style.
- Added `links(...)` predicates for type, trait, and section queries, using the shared link-field grammar to filter outgoing non-Raven file and URL links.
- Added the `link` RQL root for querying indexed outgoing link/image edges by target metadata and source type/section scope.

### Changed
- Section `refs(...)` now searches the complete section subtree, matching `links(...)`; trait variants of both predicates remain source-line scoped.
- RQL `refs(...)` predicates now share one SQL builder across object, section, and trait roots while preserving each root's existing source scope.
- RQL now rejects the phantom `type:section` root, non-scope subqueries in `within(...)`/`refs(...)`, and `exists()` on always-present link fields with capability-specific guidance.
- Link equality preserves target identity: `.normalized_key` and `.raw_target` comparisons are now case-sensitive, while other string link fields remain case-insensitive.

### Fixed
- `trait ... within(...)` now includes traits attached directly to the matching object or section scope, including heading-free preamble traits.
- Fixed nested section containment queries returning no matches when a `section` query used `contains(section ...)`.
- `refd([[file]])` and `refd(type:...)` queries now include references originating in sections of matching source files, consistent with `refs(...)` and `rvn backlinks`.
- Invalid numeric values for built-in link and section fields now return `QUERY_INVALID` instead of a database error and reindex hint.
- Corrected MCP docs, embedded agent guides, and packaged skills for explicit post-`init` vault targeting, canonical hyphenated flag names, bulk argument arrays and retry details, and the body-only `add` contract.
- Corrected user docs for import mapping-file keys, core-type template placement, bulk reclassification, stale active-vault failures, and bare daily-note IDs.
- Clarified portable Markdown file-link rendering and conservative URL/file `normalized_key` behavior in user and agent documentation.
- `rvn check` now reports `markdown_link_to_vault_note` when inline Markdown link/image syntax targets an in-vault `.md` note that must use a wikilink to participate in the reference graph.

### Removed
- **Breaking:** Removed the first-class asset entity, including the `asset` query root, `rvn asset import`, file identities in the Raven reference resolver, asset check issue types, and the asset index schema. Use the link model for file links and copy non-Markdown files into the vault directly; reindex to upgrade, with nothing to migrate.

## [v0.0.32] - 2026-07-25

### Fixed
- MCP `initialize` now reports the GoReleaser-injected release version, matching `rvn version`.

## [v0.0.31] - 2026-07-24

### Added
- `rvn asset import <source> <destination>` copies (or `--move`s) an external non-Markdown file into the vault asset root, with `--force`, `--dry-run`, collision failure by default, and shared ChangeSet/post-mutation indexing.
- `rvn vault focus` sets or clears an MCP server's in-memory session vault pin, so agents can switch the default vault for subsequent calls without changing CLI `active_vault` or config `default_vault`.
- Bulk `rvn reclassify` supports `--stdin` preview and `--confirm` apply.
- Failed bulk mutation responses now retain the attempted input IDs (ordered) so agents can retry without losing the selection.
- LSP quick-fix code actions for reference diagnostics, and go-to-definition / navigation for frontmatter `[[refs]]` / ref field values.
- Incremental reindex can run under a shared index lock alongside the LSP (full rebuilds still take the exclusive lock).
- Index dirty-state journal tracks interrupted post-write projection work and heals on startup.
- Shared `mutation.ChangeSet` / post-mutation path, `internal/fieldvalue`, `internal/refresolve`, read-side catalog snapshots, and related import-graph cleanups for a clearer service layer.

### Changed
- **Breaking:** CLI/MCP target arguments standardize on `reference` / `references` (drop `object` / `object_id` from the surface). `trait_id` and move `source`/`destination` are unchanged. No aliases.
- **Breaking:** `rvn config set` now accepts one or more dotted `key=value` arguments, and `rvn config unset` accepts the same dotted keys as positional arguments. Setting `default_vault` is exclusive to `rvn vault pin`; it can still be cleared with `rvn config unset default_vault`.
- `rvn config show` now reports the full effective global configuration, including resolved defaults.
- Vault-scoped MCP operations always require a per-call `vault`/`vault_path`, a session focus, or a server launch pin. MCP no longer falls back to active/default vault state.
- CLI vault resolution fails when `active_vault` names an unconfigured vault instead of warning and falling back to `default_vault`.
- Old global configs with only the removed single-path `vault` key are migrated in memory to `vaults.default`; the next config write persists the canonical shape.
- `state.toml` always lives beside `config.toml`; stale `state_file` keys are ignored and dropped on the next save.

### Removed
- **Breaking:** the global `ui.accent` and `ui.code_theme` settings, Raven's built-in Markdown style, and their CLI flags and rendering hooks. Use a stock Glamour built-in style or a Glamour style JSON via `ui.markdown_style`.
- **Breaking:** the MCP `strict_vault` setting and `rvn serve --strict-vault` flag (explicit vault targeting is always enforced).
- **Breaking:** the top-level single-path `vault` config field and its synthetic resolution behavior. Use `[vaults]` plus `default_vault` via `rvn vault` commands.
- **Breaking:** the global `state_file` setting and user-facing `--state` overrides.

## [v0.0.30] - 2026-07-21

### Added
- `rvn section rename <file#section> "<new heading text>"` renames a heading in place and rewrites inbound `#slug` references. Heading level is preserved.
- `rvn section create <file> "<title>" --level N` creates headings at EOF or at explicit `--after` / `--before` / `--under` structural anchors, with dry-run previews, strict depth checks, and slug-stability validation. Title is plain text; `--level` is required.
- `rvn section move <file#section>` reorders or reparents a section's complete subtree without changing heading text, level, slug, or identity. `--after` uses the anchor's full subtree boundary; depth mismatches are hard errors (no promote/demote).
- `rvn delete` now accepts asset IDs (single and bulk), with the same dry-run, backlink warning, and trash recovery behavior as object deletes. Sections remain rejected.
- Docs commands (`rvn docs`, `docs list`, `docs search`) lazily refresh the global docs cache when the installed CLI is newer than the cached docs version, fetching the tag that matches the running binary. Offline/fetch failures warn and keep serving the existing cache.

### Changed
- `rvn add` is body-content only: section-targeted appends still use the direct-body boundary before child headings, while section lifecycle placement uses complete subtree boundaries. Markdown heading content is rejected. A configured `capture.heading` may still target an existing heading, but add never creates a missing one.
- Starter `@todo` is an enum with `[todo, done]` (matching docs), and schema version docs now say `version: 1` (matching implementation).
- Release toolchain upgrades Go to 1.25.12 and `golang.org/x/net` to v0.57.0, and CI/release preflight now run `govulncheck`.
- Custom-wired CLI leaves (`add`, `delete`, `import`, `new`, `move`, `reclassify`, `skill`, `upsert`) bind flags from registry metadata, with generalized CLI/registry flag-parity coverage.

### Fixed
- References written before their target existed are now healed automatically. Creating the target (`rvn new`, `rvn upsert`, etc.) re-resolves pending refs and ref fields across the vault, and `rvn reindex` runs its resolution pass even when no files need reindexing. Previously such refs stayed `missing` indefinitely unless a `rvn reindex --full` ran, which made objects invisible to canonical-ID queries (e.g. `.project==project/raven`) while still matching raw-literal queries (`.project==raven`).

### Removed
- **Breaking:** `rvn add --heading` and `rvn add --create-heading` have been removed. Create headings with `rvn section create`, then append body content with `rvn add --to file#section`.
- **Breaking:** `rvn move` no longer accepts section sources (`file#slug`). Use `rvn section rename` for heading renames and `rvn section move` for reorder/reparent.
- Dead `toolexec` / `toolargs` packages and unused CLI result DTOs were deleted.

## [v0.0.29] - 2026-07-20

### Added
- `rvn schema convert trait|field` migrates a trait or field to a new type and/or value set with an exhaustive `--map-json` mapping. Preview by default; `--confirm` applies schema.yaml plus matching annotations/frontmatter. Same-type remaps omit `--type`. Array-to-array maps member-wise; collection-to-scalar is rejected. `schema update --type/--values` remains schema-only.
- Every mutating command now reports a uniform `meta.mutation.phase` of `applied` or `preview` in its response envelope, so agents can tell whether a write actually happened without inferring it from heterogeneous `data` fields (`data.status`, `data.preview`, `data.needs_confirm`). The signal is consistent across content, schema, template, saved-query, `check fix`, and skill-install commands and across the CLI and MCP surfaces; it is present on successful mutations (including preview-only and confirmation-blocked results) and omitted on read-only commands and failures. `query` with `apply` carries the phase of the write it delegates to.
- `rvn skill install` installs shipped Raven skills in one command — the full catalog by default, or a narrowed set when skill names are given — so first-run setup no longer requires chaining named `rvn skill sync ... --confirm` calls. In an interactive terminal it prints the plan and prompts `Install these skills? [y/N]` before writing. In non-interactive or `--json` runs it does not prompt: pass `--yes` to apply (with `--confirm` accepted as an alias), otherwise it returns a preview with a top-level `needs_confirm` flag and per-skill plan so agents know a confirm is still required.
- Initializing an additional vault with `rvn init` now auto-activates it and discloses the previous active vault plus the `rvn vault use` command to switch back (CLI and agents).

### Changed
- **Breaking:** successful response envelopes now use `data.items` for their primary homogeneous collection across query/search, docs search, ambiguous `resolve`, imports, bulk preview/apply results, link traversal, and `raven_discover`. Empty primary collections serialize as `[]` instead of `null`.
- **Breaking for shell automation:** `rvn --json` commands that emit an `ok=false` envelope now exit with status 1, including startup failures, instead of reporting process success. Successful commands continue to exit 0.
- Daily notes now have a bare ISO date (`YYYY-MM-DD`) as their canonical object ID, regardless of `directories.daily`. Previously the configured daily directory was woven into the ID (e.g. `daily/2026-03-15`). `directories.daily` is now filesystem layout only: files still live under it (`daily/2026-03-15.md`, `journal/2026-03-15.md`, …), but the link/object identity is the bare date, so `[[2026-03-15]]` is unambiguous date identity across every vault layout. Legacy daily-directory-prefixed references — `[[daily/2026-03-15]]` and `[[<configured-daily-dir>/2026-03-15]]`, including section forms like `[[daily/2026-03-15#standup]]` — still resolve to the same bare-date object as compatibility aliases. Reindexing an existing vault rewrites indexed daily IDs to the bare form automatically.
- Permissive writes that introduce a reference to a missing target now emit the distinct `REF_TARGET_MISSING` warning code instead of reusing `REF_NOT_FOUND`. `REF_NOT_FOUND` remains the fatal error code for read/resolve failures, so agents can branch on the code alone. Each warning now also carries a structured `create_invoke` (`{command, args}`) alongside the existing `create_command` string, so agents can remediate via `raven_invoke` without shell-parsing.
- Agent skill commands now use the portable Agent Skills directories (`~/.agents/skills` for user scope and `.agents/skills` for project scope). The runtime-specific `--target` flag has been removed; use `--dest` for a custom install root.
- Agent setup documentation now leads with skill installation and describes all seven packaged Raven skills.
- Documentation and the LSP no longer advertise a frontmatter `id` key as an "object ID override". Object identity is path-derived and cannot be overridden in frontmatter; use `alias` to give an object an alternate name for reference resolution. `id` is no longer a reserved frontmatter key, so a stray `id:` value is now reported as `unknown_frontmatter_key` by `rvn check` instead of being silently accepted.

### Removed
- **Breaking:** the singular `--field-json` CLI flag and `field-json` MCP argument have been removed from `new`, `upsert`, and `reclassify`; use `--fields-json` / `fields-json` consistently on all field-writing commands. The former `data.results` and successful `data.matches` collection keys have also been removed; use `data.items`.
- `rvn check` no longer accepts the `--fix`, `--create-missing`, or `--confirm` flags. Repairs live solely on the subcommands `rvn check fix` and `rvn check create-missing` (and the equivalent `check_fix` / `check create-missing` MCP tools), removing the duplicate entry points and the ambiguity of parent-level `--confirm`. `rvn check` is now a read-only validation command.

## [v0.0.28] - 2026-07-08

### Added
- `rvn lsp` runs Raven as a Language Server Protocol server over stdio for editor integration: diagnostics (matching `rvn check` issue types), completion for `[[refs]]`, `@traits`, and frontmatter keys, go-to-definition, find-references, and hover. See the new "Editor Integration (LSP)" docs page for Neovim setup.
- `rvn backlinks` results include `position_start`/`position_end` column offsets when available.

### Changed
- The interactive picker now supports cursor movement while filtering (arrow keys, ctrl-n/ctrl-p, page up/down in insert mode).
- Picker rows are no longer separated by divider lines, roughly doubling the number of visible results.
- Picker table columns are sized from the full result set once, so they stay stable while filtering, and filtering large result sets is faster (search text is normalized once and extending a query narrows from the current matches).
- Picker table cells truncate by display width, keeping columns aligned with CJK and emoji content.
- A saved query with a `browse` default now degrades to normal output when run without an interactive terminal (piped output, scripts) instead of erroring; explicit `--browse` still requires a terminal.
- `rvn pick` exits with code 130 when the picker is cancelled, so pipelines can distinguish cancellation from an empty selection.

## [v0.0.27] - 2026-07-02

### Changed
- Single-object write commands now apply immediately by default while retaining explicit dry-run support.
- Picker item semantics and Cursor Cloud agent guidance are clearer.

### Fixed
- `rvn check create-missing` now infers date targets correctly.
- Wikilink targets preserve backticks.
- `rvn schema type` includes allowed enum values in human-readable output.
- `rvn add --heading` accepts visible single-word heading text.
- Query parse failures provide actionable syntax suggestions and complete query-root guidance.

## [v0.0.26] - 2026-06-19

### Added
- Writes stay permissive but now surface missing reference targets: `rvn new`, `upsert`, `set`, `add`, and `edit` succeed when a `ref` field or body `[[ref]]` points at a target that does not exist yet, returning a `REF_NOT_FOUND` warning plus `missing_refs`/`missing_ref_items`. The interactive CLI offers to create the missing pages, and `rvn check create-missing` remains the batch remediation path.
- `rvn backlinks` and `rvn outlinks` accept `--stdin` to traverse multiple targets/sources and return grouped results.

### Changed
- `rvn check` reports directory type mismatches for objects stored outside their configured directory.
- Type templates are enforced as body-only content.
- Interactive picker command adapters are consolidated and reference picker matching is improved.

### Fixed
- Resolved stale query index errors.
- Fixed interactive picker typing responsiveness and height handling.

## [v0.0.25] - 2026-06-14

### Added
- Interactive picker rows now support preview overlays, including `rvn pick --preview`.

### Fixed
- Picker styling now degrades cleanly when stdout is redirected.

## [v0.0.24] - 2026-06-14

### Added
- Raven's interactive picker now powers docs navigation, query browsing, reference disambiguation, backlinks/outlinks browsing, and pipe-friendly selection workflows.
- `rvn pick` provides a Raven-native selector for pipe-based workflows, including multi-select output for downstream commands.
- `rvn backlinks` and `rvn outlinks` support `--browse` to select and open a reference location.
- `ui.markdown_style` configures full Glamour Markdown rendering styles, with automatic light/dark styling as the default fallback.

### Changed
- Query browse and non-browse result tables now share dynamic, content-aware column sizing and row presentation.
- The Raven picker has modal filtering, Vim-style movement, forward/back navigation, shortcut gutters, multi-select support, and clearer selected-row styling.
- `rvn docs`, bare reference pickers, and ambiguous-reference flows no longer depend on fzf.

## [v0.0.23] - 2026-06-07

### Added
- Packaged `raven-onboarding` skill for guided first-session vault setup and Raven concepts walkthroughs.
- `rvn template write --edit` opens template content in the configured editor before writing it back through Raven's template validation flow.

## [v0.0.22] - 2026-06-07

### Added
- RQL now has first-class `asset` and `section` query roots, including section-aware scope predicates and inverse `refd(section)` matching.
- Trait value queries now support array-valued traits.
- `rvn unset` removes frontmatter fields from file-backed objects.
- Documentation search supports pagination.

### Changed
- Inline typed-object declarations have been removed in favor of file-backed typed objects plus heading-derived sections.
- The query vocabulary now uses `oneof(...)` for scalar membership and `includes(...)` for string containment, while scope predicates use `in(...)`, `within(...)`, `has(...)`, and `contains(...)`.
- Asset configuration is directory-only, and retrieval table rendering is centralized across output paths.
- Packaged Raven skills now provide clearer vault admin, maintenance, template, and schema migration guidance.

## [v0.0.21] - 2026-06-04

### Changed
- Interactive fzf pickers (`rvn read`, `rvn open`, `rvn docs`, ambiguous-reference selection) no longer hardcode their appearance. Raven's cosmetic defaults (`--layout=reverse --height=80% --border`) are now applied through `FZF_DEFAULT_OPTS`, so any `FZF_DEFAULT_OPTS` you set overrides them. Behavioral flags (`--select-1`, `--exit-0`) are preserved.

## [v0.0.20] - 2026-05-27

### Added
- Optional fzf-driven interactive selection for bare `rvn search` and ambiguous `rvn open` references, with deterministic non-interactive fallbacks.

## [v0.0.19] - 2026-05-17

### Added
- First-class asset resources for vault-local non-Markdown files, including `directories.assets` configuration, indexing, reference resolution, backlinks/outlinks, and RQL `refs(...)` graph support.
- Markdown links/images and Raven wikilinks can now reference assets, including unambiguous short asset references such as `[[paper]]`.
- `rvn check` now reports missing and orphaned assets; `rvn move` can relocate assets while updating Markdown links/images and wikilinks.

### Changed
- CLI and MCP documentation now describe assets consistently across core concepts, configuration, references, querying, common commands, and agent guidance.
- Stable response code definitions are centralized across CLI/MCP command execution paths.
- MCP command contracts now mark bulk-preview commands consistently.

## [v0.0.18] - 2026-05-04

### Changed
- `rvn skill install` has been replaced by `rvn skill sync`, including registry metadata and examples for syncing packaged Raven skills.
- Dependency update CI now groups Charmbracelet-related updates together.

### Fixed
- MCP validation errors now include argument schemas, making malformed `raven_invoke` calls easier to correct.
- MCP agent guidance now more clearly describes immediate delete semantics.

## [v0.0.17] - 2026-05-03

### Added
- `check` and `check fix` now detect and repair non-canonical layouts. New `non_canonical_path` (error) issues flag files that live outside the configured directory root for their type, and auto-fix moves them via the move service so all references stay in sync. New `non_canonical_ref` (warning) issues flag wikilinks that unnecessarily include the configured root prefix (e.g. `[[type/person/jane]]`); auto-fix rewrites them to canonical form only when the stripped target still resolves to the same object.
- `raven_describe` now exposes a `description` field alongside `summary`, surfacing the registry's long-form command guidance (such as RQL syntax examples for `query`) so agents can avoid an extra round trip for command-specific syntax.

### Changed
- The packaged Raven skills (`raven-core`, `raven-query`, `raven-maintenance`, `raven-schema`, `raven-templates`, `raven-vault-admin`) are now explicitly CLI-focused. "Prefer MCP when in-session" framing has been replaced with a short scoping note so skills consistently teach `rvn ... --json`. The `rvn docs *` pointer has been moved out of `raven-maintenance` and into `raven-core` as a small "look things up" section.
- `check fix` now splits text fixes and move fixes, and bulk moves continue past per-item failures so a single collision no longer aborts the batch.

### Fixed
- `rvn search` and RQL `content(...)` now handle identifiers with dots like `inputs.project` by quoting dotted literal tokens before passing search text to SQLite FTS, instead of failing with FTS syntax errors.
- Schema commands now accept array-form enum values from JSON callers (such as MCP `raven_invoke` payloads), matching the documented schema-edit shape.
- `TestOpenInEditorFallsBackToEditorEnv` now writes a `.cmd` batch script on Windows instead of a POSIX `.sh`, restoring the Windows CI test job.

## [v0.0.16] - 2026-04-14

### Changed
- Raven Query Language now uses `type:<name>` as the only type-root syntax. Legacy `object:<name>` roots, including nested subqueries and saved-query examples, are rejected with a targeted hint to switch to `type:`.
- Query results now report `query_kind: type|trait` instead of `query_type: object|trait`, and first-party CLI/MCP/docs guidance now consistently teaches `type:` plus item/type/trait terminology.
- Vault directory config now uses `directories.type` instead of `directories.object`; `rvn init`, vault-config output, and first-party docs now default to `type/`, and legacy `object` keys are rejected explicitly.

### Fixed
- Query trait date filters and object-field reference predicates now evaluate more reliably, including ambiguous ref-field checks across nested/grouped predicates and clearer errors for unsupported `_` self-reference usage.

## [v0.0.15] - 2026-04-10

### Added
- Support vault overrides when reading MCP resources, so resource fetches can target the same vault as command calls.
- Structured vault configuration commands for inspecting and updating config without hand-editing `config.toml`.

### Changed
- CLI and MCP execution paths now share more canonical planning and validation around query apply, object creation, schema field checks, and vault resolution.
- Query/date/reference internals now centralize more shared logic, reducing duplicated parsing and repeated resolver/index work.

### Fixed
- `rvn docs fetch` and `rvn docs list` no longer fail after successful execution in human-readable mode.
- Query pipe parse errors now point users toward shell pipelines and `jq` instead of surfacing a cryptic unexpected-token message.
- Schema updates reject null and unsupported field/trait definitions more consistently during validation.
- Reindex, read, and cleanup paths now preserve cancellation, transactional cleanup, and accurate rebuild bookkeeping more reliably.
- Several command/runtime error paths now preserve clearer, more stable failure codes and messages across add/read/reclassify flows.

## [v0.0.14] - 2026-04-04

### Added
- Dedicated saved-query management commands: `query saved list`, `query saved get`, `query saved set`, and `query saved remove`, along with support for running saved queries directly through `query`.
- `rvn mcp install`, `rvn mcp show`, and `rvn mcp remove` now support Codex client configuration alongside Claude Code, Claude Desktop, and Cursor.

### Changed
- `create` and `reclassify` now share the same typed field pipeline, so frontmatter writes preserve exact value semantics across object mutations. The extra create-then-rewrite pass is removed and `reclassify` gains a matching typed JSON field path.
- `raven_discover` now always returns the full command catalog; passing filter arguments (category/mode/risk) is an error. The command list is short enough that filtering added confusion without benefit.
- Query guidance, examples, and MCP error adaptation now steer ambiguous requests toward concrete follow-up queries more consistently.

### Fixed
- Query `list` contract and several `add`/`resolve` regressions introduced after the v0.0.13 refactor.
- Query issue regressions: error propagation, regexp handling, predicate evaluation for object fields, and split-query execution are all restored to correct behaviour.

## [v0.0.13] - 2026-03-31

### Removed
- Removed the workflows feature, including its dedicated runtime, command surface, default config, MCP resources, and user-facing documentation, to keep Raven focused on core knowledge-management primitives.

### Changed
- Restored the generic agent playbook as the `key-flows` guide after removing workflow-specific guidance.

### Fixed
- Unexpected reference-resolution failures now surface their underlying cause more clearly and map to a stable internal error code in `new` command responses.

## [v0.0.12] - 2026-03-29

### Fixed
- `move` now rolls file changes back when a post-move backlink rewrite or strict index update fails, instead of leaving the vault in a partially updated state.
- Move and reclassify rollback regression tests now use deterministic cross-platform failure injection, which restores Windows CI coverage for these cases.

## [v0.0.11] - 2026-03-22

### Added
- Canonical `commandexec`, `commandimpl`, and `bulkops` layers for registry-driven command execution across Raven surfaces.

### Changed
- CLI, MCP, and workflow command execution now share one canonical runtime and handler registry, including schema/template and workflow command families.
- `query --apply` now plans targets and delegates to canonical mutation commands instead of using query-local mutation paths.
- MCP direct tool compatibility aliases now resolve through shared command lookup rather than MCP-local dispatch metadata.

### Removed
- Removed the legacy MCP semantic/direct-dispatch layer and its per-command direct handler implementations.

## [v0.0.10] - 2026-03-20

### Changed
- MCP install/show client resolution now preserves explicit vault selection more reliably across CLI and generated client configs.

### Fixed
- Query `refs(...)` matching now tolerates rooted and unrooted object ID variants, which fixes missed results for project-linked refs when the index contains mixed forms.
- Object queries using `has(trait:...)` now apply the full nested trait predicate instead of only `.value` filters.

## [v0.0.9] - 2026-03-18

### Changed
- MCP vault resolution now uses the native config service directly instead of shelling out to the CLI, preserving `--vault-path`, `--vault`, and active/default vault selection semantics.
- Bundled Raven skills now acknowledge Raven MCP tool equivalents when already operating through MCP, instead of assuming a CLI-only execution path.
- The project release skill now points maintainers at the full release runbook and explicitly calls out changelog, GitHub release, and Homebrew verification steps.

## [v0.0.8] - 2026-03-18

### Added
- Command registry metadata now includes command category/access/risk and lightweight canonical CLI usage strings, which also surface through MCP `raven_describe` as `cli_usage`.

### Changed
- Simplified the CLI and MCP command surface by consolidating template management under `schema template ...`, moving `stats` and `path` under `vault`, and removing obsolete root commands.
- Renamed the internal MCP compact-surface implementation files to `surface.go` / `surface_test.go` now that the compact surface is the only MCP surface.

### Removed
- Removed `last` and all associated stateful tracking machinery, along with legacy `untyped` and `schema commands` surfaces.

## [v0.0.7] - 2026-03-17

### Added
- `raven_describe` now returns an explicit `invoke` contract block (envelope shape, notes, and example) to guide compact-surface invocation.
- Agent guide response contract now includes a compact flow (`discover -> describe -> invoke`) with nested-`args` examples.

### Changed
- `raven_invoke` now requires command arguments strictly under `args`; top-level command arguments are rejected.
- MCP docs and compact tool descriptions now consistently document nested-`args` invocation as the only supported argument shape.

### Fixed
- `raven_invoke` validation errors now include a targeted hint when agents pass command parameters at top level.

## [v0.0.6] - 2026-03-17

### Added
- Shared command policy layer (`invokable`, `discoverable`, `workflow_allowed`) with tests, used by MCP compact discovery/invoke and workflow validation.
- Strict compact MCP surface implementation (`raven_discover`, `raven_describe`, `raven_invoke`) with typed command contracts and schema hash support.

### Changed
- MCP `tools/list` now exposes only the compact 3-tool surface; direct legacy `raven_*` tool calls via `tools/call` are rejected.
- `raven_invoke` now enforces strict typed arguments (removed permissive structured-string coercions), with improved contract-driven errors.
- Workflow tool execution (CLI and MCP workflow runners) now uses shared in-process semantic dispatch instead of subprocess CLI execution.

### Fixed
- MCP server startup logging now correctly reports pinned vault mode when `--vault-path` or `--vault` is provided via base args.
- Added integration coverage for live `rvn serve` JSON-RPC behavior to ensure legacy tool-name calls return `UNKNOWN_TOOL`.

## [v0.0.5] - 2026-03-08

### Fixed
- Release workflow now installs `golangci-lint` with `GOTOOLCHAIN=auto`, fixing failures when the linter requires a newer Go toolchain than the runtime default.

## [v0.0.4] - 2026-03-08

### Added
- New MCP agent-guide topics for response contract, write patterns, workflow lifecycle, and large-vault query strategy.

### Changed
- Consolidated onboarding and teaching flow by removing the standalone lesson-plan guide.
- Restructured key workflow guidance into a concise operational playbook with cross-links to focused topic guides.
- Improved guide accuracy for query examples, issue-type coverage, and error-handling semantics.

## [v0.0.3] - 2026-03-02

### Added
- Release-time changelog validation in both local `make release*` flow and GitHub release workflow.

### Changed
- Release runbook now requires a matching `CHANGELOG.md` entry per version.
- Backfilled missing changelog sections for `v0.0.1` and `v0.0.2`.

## [v0.0.2] - 2026-02-28

### Changed
- Homebrew formula name updated to `rvn` for install consistency.

## [v0.0.1] - 2026-02-28

### Added
- Initial public release
- Core CLI commands: `init`, `reindex`, `check`, `query`, `backlinks`, `stats`
- Schema system with types and traits defined in `schema.yaml`
- SQLite-based index for fast queries
- Query language with object and trait queries
- Full-text search with FTS5
- MCP server for AI agent integration
- Daily notes with templates
- Bulk operations with `--apply` flag
- Automatic post-command reindexing
- Reference resolution and backlinks
- Comprehensive documentation

### Security
- Vault-scoped operations (no access outside vault)
- Symlink traversal protection
- Path validation for all file operations

### Fixed
- Release workflow tag annotation validation for tag-push events.

[Unreleased]: https://github.com/aidanlsb/raven/compare/v0.3.1...HEAD
[v0.3.1]: https://github.com/aidanlsb/raven/compare/v0.3.0...v0.3.1
[v0.3.0]: https://github.com/aidanlsb/raven/compare/v0.2.0...v0.3.0
[v0.2.0]: https://github.com/aidanlsb/raven/compare/v0.1.0...v0.2.0
[v0.1.0]: https://github.com/aidanlsb/raven/compare/v0.0.41...v0.1.0
[v0.0.36]: https://github.com/aidanlsb/raven/compare/v0.0.35...v0.0.36
[v0.0.35]: https://github.com/aidanlsb/raven/compare/v0.0.34...v0.0.35
[v0.0.34]: https://github.com/aidanlsb/raven/compare/v0.0.33...v0.0.34
[v0.0.33]: https://github.com/aidanlsb/raven/compare/v0.0.32...v0.0.33
[v0.0.32]: https://github.com/aidanlsb/raven/compare/v0.0.31...v0.0.32
[v0.0.31]: https://github.com/aidanlsb/raven/compare/v0.0.30...v0.0.31
[v0.0.30]: https://github.com/aidanlsb/raven/compare/v0.0.29...v0.0.30
[v0.0.29]: https://github.com/aidanlsb/raven/compare/v0.0.28...v0.0.29
[v0.0.28]: https://github.com/aidanlsb/raven/compare/v0.0.27...v0.0.28
[v0.0.27]: https://github.com/aidanlsb/raven/compare/v0.0.26...v0.0.27
[v0.0.26]: https://github.com/aidanlsb/raven/compare/v0.0.25...v0.0.26
[v0.0.25]: https://github.com/aidanlsb/raven/compare/v0.0.24...v0.0.25
[v0.0.24]: https://github.com/aidanlsb/raven/compare/v0.0.23...v0.0.24
[v0.0.23]: https://github.com/aidanlsb/raven/compare/v0.0.22...v0.0.23
[v0.0.22]: https://github.com/aidanlsb/raven/compare/v0.0.21...v0.0.22
[v0.0.21]: https://github.com/aidanlsb/raven/compare/v0.0.20...v0.0.21
[v0.0.20]: https://github.com/aidanlsb/raven/compare/v0.0.19...v0.0.20
[v0.0.19]: https://github.com/aidanlsb/raven/compare/v0.0.18...v0.0.19
[v0.0.18]: https://github.com/aidanlsb/raven/compare/v0.0.17...v0.0.18
[v0.0.17]: https://github.com/aidanlsb/raven/compare/v0.0.16...v0.0.17
[v0.0.16]: https://github.com/aidanlsb/raven/compare/v0.0.15...v0.0.16
[v0.0.15]: https://github.com/aidanlsb/raven/compare/v0.0.14...v0.0.15
[v0.0.14]: https://github.com/aidanlsb/raven/compare/v0.0.13...v0.0.14
[v0.0.13]: https://github.com/aidanlsb/raven/compare/v0.0.12...v0.0.13
[v0.0.12]: https://github.com/aidanlsb/raven/compare/v0.0.11...v0.0.12
[v0.0.11]: https://github.com/aidanlsb/raven/compare/v0.0.10...v0.0.11
[v0.0.10]: https://github.com/aidanlsb/raven/compare/v0.0.9...v0.0.10
[v0.0.9]: https://github.com/aidanlsb/raven/compare/v0.0.8...v0.0.9
[v0.0.8]: https://github.com/aidanlsb/raven/compare/v0.0.7...v0.0.8
[v0.0.7]: https://github.com/aidanlsb/raven/compare/v0.0.6...v0.0.7
[v0.0.6]: https://github.com/aidanlsb/raven/compare/v0.0.5...v0.0.6
[v0.0.5]: https://github.com/aidanlsb/raven/compare/v0.0.4...v0.0.5
[v0.0.4]: https://github.com/aidanlsb/raven/compare/v0.0.3...v0.0.4
[v0.0.3]: https://github.com/aidanlsb/raven/compare/v0.0.2...v0.0.3
[v0.0.2]: https://github.com/aidanlsb/raven/compare/v0.0.1...v0.0.2
[v0.0.1]: https://github.com/aidanlsb/raven/releases/tag/v0.0.1
