# Common commands

Commands that don't have their own page. Each one gets a short description, key flags, and examples. Run `rvn help <command>` for the full flag list.

For daily notes and quick capture (`rvn daily`, `rvn add`), see
[Daily notes](daily-notes.md). For query syntax, see
[Query language](../querying/query-language.md). For bulk operations on query
results, see [Bulk operations](../vault-management/bulk-operations.md).

## JSON and exit status

With `--json`, Raven writes a compact (unindented) standard response envelope.
An `ok=false` response exits with status 1, including config, vault-resolution, and
fatal schema failures; successful commands exit 0. Scripts should check the
exit status and parse `error.code` for the specific failure. Without a TTY,
confirmation prompts are never treated as a successful no-op: they fail with
`CONFIRMATION_REQUIRED` (exit 1) unless you pass the command's confirm-skip
flag (`--force`, `--confirm`, or `--skip-type-check`).

`rvn check` follows lint-style conventions and can exit 1 with `ok=true` when it
finds issues (or warnings with `--strict`). Cancelling `rvn pick` exits 130.

## Interactive pickers

When Raven is running in an interactive terminal, a few commands open a Raven picker when you omit the target argument:

```bash
rvn read   # Pick an indexed vault file to read
rvn open   # Pick an indexed vault file to open
rvn search # Pick an indexed vault file
```

Interactive pickers are disabled for `--json` output and other non-interactive/scripted contexts. Pass the target path explicitly in scripted use.

Target-omission pickers start in insert mode, so you can type immediately to filter. Press `Esc` to switch to normal mode for Vim-style shortcuts.

In file-backed picker rows, press `p` to open a preview overlay, then press `p`, `Esc`, or `q` to close it.

If an explicit reference is ambiguous, interactive `rvn read`, `rvn open`, `rvn backlinks`, and `rvn outlinks` prompt you to choose the intended target in the Raven picker.

`rvn docs` uses the same Raven picker for section and topic navigation. In the docs picker, use `l` to move forward into a section/topic and `h` to go back.

`rvn query ... --browse` opens this picker on query results and opens the
selection in your editor. For pipeline selection, use
`rvn query ... --pipe | rvn pick [--multi]`.

---

## Reading content

### `rvn read`

Display an object's content. By default, Raven renders wiki-links and appends
backlinks. Use `--raw` for plain file content (recommended when preparing
edits). Use your editor or operating system tools to view non-Markdown files.

```bash
rvn read person/freya                     # Enriched output with backlinks
rvn read person/freya --raw               # Plain markdown, no extras
rvn read project/website --raw --start-line 10 --end-line 40   # Line range
rvn read project/website#tasks            # Just the Tasks section (subtree)
rvn read project/website --sections       # Section outline (no content)
rvn read                                  # Interactive Raven picker
```

Key flags:
- `--raw`: raw file content only (no backlinks, no rendered links)
- `--start-line`, `--end-line`: read a specific line range (with `--raw`)
- `--lines`: include line numbers (useful for agents preparing edits)
- `--sections`: list the file's headings with section IDs, levels, and line ranges instead of content

JSON (and the local HTTP API) add a `links` array on the enriched read payload.
Each entry locates a `[[wikilink]]` in the returned `content` string: UTF-8
`byte_start`/`byte_end` and UTF-16 `utf16_start`/`utf16_end` (0-based,
end-exclusive), the raw `text`, the `target` as written, and identity-first
resolution (`status` is `resolved`, `unresolved`, or `ambiguous`; `object_id`
when resolved). Offsets match `content` exactly, including section slices.
Wikilinks inside code are omitted, as they are when indexing. `--raw` and
`--sections` do not include `links`. Human terminal output is unchanged.

JSON also includes `data.content_hash`, the hex SHA-256 of the full file
bytes. Pass that value as `--if-match` on a later mutation of the same file.
`--raw` and `--sections` include the same hash.

Section references (`file#slug`) limit output to that section's subtree: the section itself plus any nested child sections. Use `--sections` first to discover a file's section IDs.

### `rvn open`

Open a file in your configured editor (`editor` in `config.toml` or `$EDITOR`).
The `editor_mode` setting controls launch behavior: `auto` (detect GUI vs
terminal), `terminal` (always inline), or `gui` (always detached). See
[Configuration](configuration.md) for details.

```bash
rvn open project/website
rvn open                                  # Interactive Raven picker
```

---

## Finding content

### `rvn objects`

List every indexed object as `id`, `type`, a display `name`, and `file_path`.
Bodies and field maps are omitted. Use this as a cheap vault-wide corpus for
fuzzy pickers; use `rvn query` when you need structured filters.

```bash
rvn objects --json
rvn objects --limit 200 --offset 0 --json
```

`--limit 0` (the default) returns the complete list. JSON includes `total`,
`returned`, `offset`, `limit`, and `has_more` (plus `next_offset` when more
remain), the same pagination contract as `query`.

### `rvn query`

Structured filtering by type, section, trait, or link. See
[Query language](../querying/query-language.md) for RQL syntax.

```bash
rvn query 'type:project .status==active'
rvn query 'type:issue .status==open' --browse
rvn query 'trait:todo .value==todo' --pipe | rvn pick --multi | rvn update --stdin todo done --confirm
rvn query 'trait:todo as $t .value==todo' --project '{"due": {"query": "trait:due at($t)", "select": "value"}}'
```

Key flags:
- `--project`: add values from related rows to each result, shown as extra columns (see [Projections](../querying/query-language.md#projections))
- `--browse`: open results in the interactive picker and open the selection in your editor
- `--pipe`: emit tab-separated rows for `rvn pick` and other pipe workflows
- `--ids`: emit one ID per row for `--stdin` bulk commands
- `--json`: structured JSON envelope (use this in scripts and agents)

### `rvn search`

Search file text by relevance. Use `rvn query` when you already know the type, trait, or link structure.

```bash
rvn search "meeting notes"                # Simple search
rvn search '"team meeting"'               # Exact phrase (quote inside quotes)
rvn search "meeting AND notes"            # Boolean query
rvn search "rollout" --type project       # Filter by type
rvn search "auth" --limit 5              # Limit results
```

Search syntax:

| Syntax | Meaning | Example |
|--------|---------|---------|
| `word` | Term search | `rollout` |
| `"phrase"` | Exact phrase match | `"team meeting"` |
| `A AND B` | Both terms required | `meeting AND notes` |
| `A OR B` | Either term | `design OR redesign` |
| `NOT A` | Exclude term | `meeting NOT standup` |

JSON includes `total`, `returned`, `offset`, `limit`, and `has_more` (plus
`next_offset` when more matches remain). Page with `--limit` / `--offset`.

Key flags:
- `--type` / `-t`: filter results to a specific type
- `--limit` / `-n`: maximum results (default 20)
- `--offset`: number of matches to skip
- `--mode`: `keyword`, `semantic`, or `hybrid`
- `--filter`: an RQL query or saved query name; search only the text of what it returns

#### Search within query results

`--filter` runs a query first and searches only the text of its results. The
results come back in the same shape as any other search.

```bash
rvn search "pricing" --filter 'type:meeting refs([[project/website]])'
rvn search "open risks" --filter 'section .title==Risks'
rvn search "launch" --filter active-projects    # a saved query
```

An object result covers the whole note, sections included. A section result
covers that section and its subsections. Search indexes notes and sections, not
single lines, so the filter must return objects or sections; a `trait:` or
`link` query fails with `INVALID_INPUT`. To search notes that contain a trait,
wrap it: `--filter 'type:meeting contains(trait:todo)'`.

`--filter` works with `--type` and with every `--mode`.

#### Semantic search

If `raven.yaml` sets [`search.embeddings`](configuration.md#search), search
adds semantic search.

```bash
rvn search "how do we decide pricing"                  # Hybrid (default)
rvn search "how do we decide pricing" --mode semantic  # Semantic only
rvn search '"team meeting"' --mode keyword             # Keyword only
```

Semantic search ignores quotes, `NOT`, and `*`. Use `--mode keyword` when you
need that syntax.

If the embedding provider is down, a search without `--mode` falls back to
keywords and warns you. A search with `--mode semantic` or `--mode hybrid` fails.

Search embeds only the query. After notes change, run `rvn embed` so semantic
matches stay current. If some text has no vector, search warns with
`EMBEDDINGS_INCOMPLETE`.

### `rvn backlinks`

Find all incoming Raven references to an object or section.

```bash
rvn backlinks person/freya
rvn backlinks project/website
rvn backlinks person/freya --browse     # Pick and open one incoming reference
rvn query 'type:project .status==active' --ids | rvn backlinks --stdin --json
```

Use `--stdin` to traverse multiple targets at once. JSON output is grouped under `items_by_target`, with per-input failures in `errors`.

### `rvn outlinks`

Find all outgoing Raven references from an object. Query standard Markdown
file and URL links through the `link` root instead.

```bash
rvn outlinks project/website
rvn outlinks meeting/kickoff
rvn outlinks project/website --browse   # Pick and open one outgoing reference
rvn query 'type:project .status==active' --ids | rvn outlinks --stdin --json
```

Use `--stdin` to traverse multiple sources at once. JSON output is grouped under `items_by_source`, with per-input failures in `errors`.

---

## Editing content

### `rvn edit`

Surgical string replacement in vault content files. The target string must appear exactly once in the file. Changes apply immediately; pass `--dry-run` to preview without writing.

Use `rvn edit` for markdown content such as objects, pages, and daily notes. Do not use it for `raven.yaml`, `schema.yaml`, or template files; those have dedicated command surfaces.

```bash
# Apply a replacement
rvn edit project/website "Status: draft" "Status: published"

# Preview without writing
rvn edit project/website "Status: draft" "Status: published" --dry-run

# Batch edits via JSON
rvn edit project/website --edits-json '{"edits":[{"old_str":"draft","new_str":"published"}]}'
```

Key flags:
- `--dry-run`: preview the edit without writing (default is to apply)
- `--edits-json`: multiple ordered replacements in one call
- `--if-match`: abort with `CONFLICT` if the file hash no longer matches
  `content_hash` from `rvn read --json`

### `rvn set`

Set frontmatter fields on an existing object. Values are validated against the schema.

```bash
rvn set project/website status=published
rvn set person/freya email=freya@example.com role=lead
rvn set project/website --field status=published
rvn set person/freya --field email=freya@example.com --field role=lead
rvn set person/freya --fields-json '{"email":"true"}'
rvn set project/website --field status=published --dry-run   # Preview without writing
```

> **Tip:** `rvn set` accepts both positional `key=value` arguments and
> `--field key=value`. `rvn new`, `rvn write`, and `rvn reclassify` require
> `--field` or `--fields-json`.

Single-object updates apply immediately; pass `--dry-run` to preview the result without writing. Use `--fields-json` when you need exact type control, such as preserving the string `"true"` instead of coercing it to a boolean.

Pass `--if-match <content_hash>` to abort with `CONFLICT` when the file changed
since the last `rvn read --json`. The same optional flag works on `unset`,
`update`, `edit`, `write`, `add`, `delete`, `reclassify`, and `section`
mutations of an existing file. Bulk `--stdin` writes do not accept `--if-match`.

For bulk field updates, pipe IDs from a query:

```bash
rvn query 'type:project .status==active' --ids | rvn set --stdin --field reviewed=true --confirm
rvn query 'type:person' --ids | rvn set --stdin --confirm --fields-json '{"email":"true"}'
```

### `rvn unset`

Remove frontmatter fields from an object entirely (they are not set to null). Useful after schema migrations when removed fields still exist on older objects and show up as `unknown_frontmatter_key` issues in `rvn check`.

```bash
rvn unset docs/cleanup date link
rvn unset docs/cleanup --fields date --fields link --json
```

`unset` can remove optional schema fields and unknown frontmatter keys. The reserved `type` field cannot be unset; use `rvn reclassify` to change an object's type.

### `rvn update`

Set a named trait (create-or-replace) on a trait line, file line, section, or
object. The trait name is always required; omit the value for valueless traits.
Line refs are `file.md:42` (1-based), the same path:line form used by editor
open targets and picker locations.

```bash
# Replace or add a trait on a trait line
rvn update daily/2026-12-06.md:trait:0 todo done
rvn update daily/2026-12-06.md:trait:0 due 2026-12-10

# Replace or add a trait on a specific file line
rvn update daily/2026-12-06.md:42 due 2026-12-10

# Set a trait on a section or object
rvn update project/raven#launch due 2026-12-10
rvn update project/raven priority high

# Bulk update (trait name required in bulk too)
rvn query 'trait:todo' --ids | rvn update --stdin todo done --confirm

# Bulk update from an explicit ref list
rvn update --trait-id daily/2026-12-06.md:trait:0 --trait-id daily/2026-12-07.md:trait:0 todo done --confirm
```

If a section or object already has that named trait elsewhere in its direct
content, the command fails with `TRAIT_EXISTS` and `existing_trait_ids` (every
match in document order). Bulk and `--dry-run` previews set `added` when the
trait is being created; human preview shows `@due: (new) → 2026-12-10`.

### `rvn write`

Create an object if it does not exist, or replace it if it does. This is the
canonical idempotent write. `rvn new` is the interactive create-only path: it
fails if the object already exists instead of replacing it. There is no `upsert`
command.

```bash
rvn write project "Website Redesign" --field status=active
rvn write person "Freya" --field email=freya@example.com --content "# Freya\n\nProject lead."
rvn write person "Freya" --fields-json '{"email":"true"}'
```

Use `--field` for shell-friendly literal values. Use `--fields-json` when you need exact type control, such as preserving the string `"true"` instead of coercing it to a boolean.

Key flags:
- `--field`: set field values
- `--fields-json`: set fields as a JSON object
- `--content`: set the markdown body
- `--object-path`: explicit object path (defaults to slugified title)
- `--if-match`: when replacing an existing object, abort with `CONFLICT` if
  the file hash does not match

---

## Organizing content

### Copying non-Markdown files

Copy external non-Markdown files into the vault with normal filesystem tools,
then reindex:

```bash
cp ~/Downloads/paper.pdf ~/notes/files/paper.pdf
rvn reindex
```

Link to the file with normal Markdown, for example
`[Paper](../files/paper.pdf)`. Non-Markdown files are not Raven reference
identities, so do not use `[[...]]` for them.

### `rvn move`

Move or rename an object or file. References are updated automatically by
default, including Raven wikilinks and Markdown links/images that point at the
moved file.

```bash
rvn move inbox/idea project/idea              # Rename/relocate
rvn move project/old-name project/new-name    # Rename
rvn move files/draft.pdf files/final.pdf
```

Non-Markdown destinations must include a file extension. Raven rewrites inbound
file links through the link edge index.

Section IDs (`file#slug`) are not valid `rvn move` sources. Single and bulk
object moves reject them; use `rvn section move` to reorder/reparent a section
or `rvn section rename` to change its heading identity.

Single-object moves apply immediately; pass `--dry-run` to preview without writing. Bulk moves (`--stdin`) preview by default and require `--confirm`.

Key flags:
- `--update-refs`: update all references to the moved file (default: true)
- `--dry-run`: preview a single-object move without applying it
- `--force`: skip confirmation
- `--stdin`: bulk move from piped IDs
- `--confirm`: apply a bulk move

### `rvn section create`

Create an empty section heading with an explicit level:

```bash
rvn section create project/website "Notes" --level 2
rvn section create project/website "Follow-up" --level 3 --under project/website#tasks
rvn section create project/website "Archive" --level 2 --after project/website#tasks
rvn section create project/website "Overview" --level 2 --before project/website#tasks --dry-run
```

The title is plain text. Pass `"Notes"` with `--level 2`, not `"## Notes"`.
`--after`, `--before`, and `--under` are mutually exclusive. `--after` inserts
after the anchor's complete subtree, `--before` inserts before its heading, and
`--under` inserts as its last direct child. With no anchor, creation appends at
end of file. If the previous line is non-empty body text, Raven inserts one
blank line before the new heading. It does not insert a blank line after the
heading; body still lands with `rvn add --to file#section`.

Sibling placement requires the same level as the anchor; child placement
requires exactly the anchor level plus one. Raven never silently changes the
requested level. It also rejects slug collisions or placements that would shift
another section's slug. The command applies immediately; use `--dry-run` to
preview and receive the canonical new `file#slug` ID without writing.

### `rvn section move`

Reorder or reparent a section without renaming it:

```bash
rvn section move project/website#notes --after project/website#tasks
rvn section move project/website#follow-up --under project/website#tasks
rvn section move project/website#archive --before project/website#notes --dry-run
rvn section move project/website#appendix   # Move to end of file
```

The source section's complete subtree moves with it. Heading text, levels,
slugs, and section IDs remain unchanged; use `section rename` for identity
changes. `--before`/`--after` require equal source and anchor levels, while
`--under` requires the source to be exactly one level deeper. Cross-file
anchors, missing anchors, depth mismatches, and anchors inside the source
subtree are hard errors.

### `rvn section delete`

Delete a heading and its complete subtree:

```bash
rvn section delete project/website#tasks             # Preview only
rvn section delete project/website#tasks --confirm   # Apply
```

This destructive command previews by default. The JSON preview includes the
inclusive `line_start`/`line_end`, exact `removed_content`, all
`deleted_sections`, and `backlinks` that point at any section in the subtree.
The command accepts only a section reference; file/object and non-Markdown file
references are rejected.

Raven leaves reported inbound references unchanged because deleting a section
does not provide a safe replacement target. Repair or remove those references
explicitly after applying. Parent and sibling sections remain in place. A
deletion that would shift a surviving duplicate heading's slug is rejected.

### `rvn section rename`

Rename a section heading without breaking inbound fragment references:

```bash
rvn section rename project/website#tasks "Completed Tasks"
rvn section rename project/website#tasks "Completed Tasks" --dry-run
```

The destination is plain heading text without a leading `#`. Raven preserves the heading level, derives the new slug, and rewrites every inbound `[[...#old-slug]]` reference. The command fails without writing if the rename would duplicate a slug or shift another section's slug.

Section lifecycle placement/deletion and body appends use different boundaries:
`section create`/`section move` place headings using complete subtrees, and
`section delete` removes a complete subtree. By contrast,
`rvn add <text> --to file#section` appends at the end of that section's direct
body, before its first child heading. `add` rejects Markdown heading content;
create headings with `section create` first.

### `rvn reclassify`

Change an object's type. Raven updates frontmatter, applies defaults for the new type, and optionally moves the file to the new type's default directory.

Built-in types (`page`, `section`, `date`) are not valid reclassify targets,
except `page` when the object's current type is not in the schema. That is the
recovery path for files left with an unknown type: extra keys not defined on
`page` are dropped and require `--force`, and the file is moved to the page
directory. To demote every object of a still-defined type, use
`rvn schema remove type` instead.

```bash
rvn reclassify inbox/meeting-notes meeting --field name="Q1 Planning"
rvn reclassify person/freya company --fields-json '{"legal_name":"false"}'
rvn reclassify page/scratch note --field title="Research Notes" --no-move
rvn query 'type:note' --ids | rvn reclassify doc --stdin --json
rvn query 'type:note' --ids | rvn reclassify doc --stdin --confirm --force --json
```

Key flags:
- `--field`: supply field values for the new type using Raven field literals
- `--fields-json`: supply exact typed field values as JSON
- `--no-move`: keep the file in its current location
- `--update-refs`: update references if the file moves (default: true)
- `--force`: skip confirmation for dropped fields
- `--stdin`: read references (one per line) for a bulk reclassification; the target type is the only positional argument
- `--confirm`: apply a bulk reclassification (bulk runs preview by default)

Bulk previews include each planned move, added/dropped fields, required-field
failures, and references that would be rewritten. `--confirm` applies eligible
items; objects that would drop fields also require `--force`.

### `rvn delete`

Remove an object or an explicit non-Markdown file path. Files are moved to
`.trash/` by default. Raven objects report backlink warnings. Deletion is a
four-step lifecycle: `rvn delete` moves a file into trash, `rvn trash list`
shows what is there, `rvn restore` puts a file back, and `rvn trash empty`
permanently removes trash entries. Use those commands instead of moving or
deleting vault files by hand.

```bash
rvn delete project/old-project                 # Interactive TTY: preview, then confirm prompt
rvn delete project/old-project --force         # Skip the confirmation prompt (required without a TTY)
rvn delete project/old-project --dry-run       # Preview without deleting
rvn delete project/old-project --json          # Applies immediately (non-interactive)
rvn delete files/old-paper.pdf --dry-run --json
rvn trash list --json
rvn restore project/old-project                # Preview only
rvn restore project/old-project --confirm      # Restore and heal the index
rvn trash empty --json                         # Preview a full wipe
rvn trash empty --confirm --json               # Permanently delete trash entries
rvn trash empty --older-than 30d --confirm --json
```

Bulk deletion previews by default and only applies with `--confirm`. Section IDs
remain unsupported by this file-level command: single deletes reject them,
while bulk deletes skip them. Use preview-first
`rvn section delete <file#section>` for a heading and its complete subtree.

Check backlinks before deleting to avoid broken references:

```bash
rvn backlinks project/old-project
```

### `rvn trash list`, `rvn restore`, and `rvn trash empty`

`rvn trash list` reads the configured `deletion.trash_dir` and returns each
entry's canonical `reference`, current `trash_path`, destination `restore_path`,
and `kind` (`markdown` or `file`). Filter by an exact reference or with
`--kind markdown|file`.

`rvn restore <trash-reference-or-path>` previews by default and requires
`--confirm` to apply. It accepts the `reference` or exact paths returned by
`trash list`. Restore never overwrites an occupied destination; resolve the
collision and retry. On success, Raven updates the index and re-runs reference
resolution, making the restored object queryable and healing incoming
references when possible.

`rvn trash empty` permanently deletes matching trash entries. Preview is the
default; `--confirm` applies. It never touches live vault objects. JSON output
lists the matching `trash_path` values and the total count for both preview and
apply. `--older-than` limits the operation to trash files whose modification
time is at least the given duration in the past. Durations use Go's syntax
(`24h`, `1h30m`) plus `d` for days (`7d`, `30d`). Omit the flag to include
every trash entry.

If the same path is deleted more than once, `trash list` returns multiple rows
with the same `reference`; restore one by its exact `trash_path`. Raven keeps a
small hidden metadata sidecar next to versioned collision entries so every row
retains its original restore path. These sidecars are internal to the existing
configured trash layout and are omitted from list results. Emptying trash
removes the matching files and their sidecars.

```bash
rvn trash list
rvn trash list people/freya --json
rvn trash list --kind file --json
rvn restore people/freya --json
rvn restore .trash/people/freya.md --confirm --json
rvn trash empty --json
rvn trash empty --older-than 30d --json
rvn trash empty --confirm --json
```

---

## Validating content

### `rvn check`

Validate managed Markdown files against the schema and link index. Reports
issues like unknown types, missing required fields, broken references, broken
file links, and undefined traits. Paths matched by `raven.yaml` `exclude`
patterns are not checked.

```bash
rvn check                                       # Entire vault
rvn check project/website                       # One file or directory
rvn check --type project                         # Only project-type objects
rvn check --issues missing_reference,unknown_type  # Specific issue types
rvn check --errors-only                          # Errors only, skip warnings
rvn check --by-file                              # Group output by file
rvn check --verbose                              # Full details for every issue
```

Auto-fix capabilities:

```bash
rvn check fix                                    # Preview auto-fixes
rvn check fix --confirm                          # Apply fixes
rvn check create-missing                         # Preview creating missing referenced pages
rvn check create-missing --confirm               # Create them
```

`rvn check fix` handles these unambiguous fixes:

- **`short_ref_could_be_full_path`**: replace short refs with canonical object IDs
- **`invalid_enum_value`**: remove unnecessary quotes around enum trait values when the unquoted value is valid
- **`non_canonical_ref`**: strip the configured root prefix from wikilink targets (e.g. `[[type/person/freya]]` → `[[person/freya]]`)
- **`non_canonical_path`**: move files into the configured directory root for their type and rewrite all references that point at them

Key flags:
- `--type` / `-t`: check only objects of a specific type
- `--issues`: only report specific issue types (comma-separated)
- `--exclude`: exclude specific issue types
- `--errors-only`: only report errors, skip warnings
- `--by-file`: group issues by file path
- `--strict`: treat warnings as errors
- `--verbose` / `-V`: full details for every issue

Repairs are separate subcommands, not flags on `rvn check`:
- `rvn check fix`: preview/apply safe auto-fixes for unambiguous check issues
- `rvn check create-missing`: preview/create pages for unresolved references

### `rvn resolve`

Debug reference resolution. Shows how Raven resolves a reference string to an
object or section ID.

```bash
rvn resolve person/freya                         # Canonical object ID
rvn resolve "The Queen"                          # Alias
rvn resolve 2026-03-15                           # Date reference
rvn resolve project/website#tasks               # Section reference
rvn resolve freya                                # Inspect short-form resolution
```

Returns whether the reference resolved, the canonical target ID, and the match
source (alias, name_field, object_id, short_name, etc.). Use the
returned ID when authoring references. Short forms remain accepted as resolution
sugar but are not the preferred authoring form.

---

## Maintaining the vault

### `rvn reindex`

Rebuild the SQLite index from managed Markdown files. Paths matched by
`raven.yaml` `exclude` patterns are skipped and removed from the index during
incremental reindexing. Normally Raven reindexes automatically after commands
(`auto_reindex: true` in `raven.yaml`). Index-backed reads (`query`, `search`,
`backlinks`, `objects`, and related commands) also refresh those pending files
before they run, so a note you saved in your editor shows up without a manual
`rvn reindex`. Opt out of that pre-read refresh with `--no-refresh`, or set
`auto_reindex: false` to manage the index yourself.

Manual `rvn reindex` is still the right tool after:

- Copying, moving, or deleting non-Markdown files that Markdown links point at
- Schema changes that affect indexing, if you did not use `rvn schema ...`
- Recovering from index corruption (`--full`)
- `DATABASE_OUTDATED` warnings when `auto_reindex` is disabled

```bash
rvn reindex                                      # Incremental (changed files only)
rvn reindex --full                               # Complete rebuild of .raven/index.db
rvn reindex --dry-run                            # Show what would be reindexed
```

Reindex never contacts an embedding endpoint and never writes
`.raven/embeddings.db`. After content or schema changes, run `rvn embed` when
`search.embeddings` is configured.

### `rvn embed`

Refresh semantic-search vectors in `.raven/embeddings.db`. Run this after
`rvn reindex` when `raven.yaml` sets `search.embeddings`. Incremental embed
reuses vectors whose content hash and model already exist, embeds only new or
changed text, and prunes stale rows. Pending texts are sorted by length before
batching so a local transformer is not padded across short and long notes.
`--concurrency` (default 2) bounds how many batches are requested at once.

```bash
rvn embed                                        # Embed missing or changed text
rvn embed --full                                 # Rebuild .raven/embeddings.db
rvn embed --concurrency 4                        # Request up to 4 batches at once
```

Applied Raven mutations are guarded by a disposable changed-file journal at
`.raven/index-dirty.json`. The guard is written before supported content
mutations start, refined to concrete paths after the filesystem write, and
cleared path-by-path only after successful index projection. If a process stops
before the paths are known, the journal requests one full scan. Incremental
`rvn reindex` consumes this journal even when mtimes are unchanged; `--dry-run`
never clears it. With `auto_reindex: false`, entries intentionally remain until
manual reindexing succeeds.

If Raven cannot create the write-ahead guard under `.raven/`, guarded content
commands fail before changing vault files. A failure after dispatch retains an
unknown entry because a multi-file operation may already have written some
files.

The version-1 journal is a small JSON object containing operation IDs,
monotonic operation revisions, and either `unknown: true` or a `paths` array of
normalized vault-relative paths. It is internal cache state and should not be
edited by hand.

Incremental reindexing uses SQLite WAL and can run while `rvn lsp` or another
reader holds the index open. `--full` and incompatible-schema replacement are
destructive rebuild paths and still require exclusive access; stop the LSP or
wait for the other process if Raven reports that the index is locked.

Index schema upgrades use wipe-and-rebuild because the SQLite database is a
derived cache. Raven blocks index-backed commands until the replacement full
reindex completes, so an interrupted upgrade cannot silently serve an empty
index. Run `rvn reindex --full` again to recover. `--dry-run` reports an
incompatible index without replacing it.

---

## Browsing documentation

### `rvn docs`

Browse Raven's documentation from the CLI. Bare `rvn docs` opens the interactive
picker; with `--json`, the same command returns the sections list for scripted
access.

```bash
rvn docs                                         # Interactive section/topic picker
rvn docs --json                                  # List sections and their commands
rvn docs getting-started                         # List topics in a section
rvn docs search "saved query"                    # Full-text search across docs
rvn docs search "exclude" --section using-your-vault --limit 10
rvn docs fetch                                   # Force-refresh the global docs cache
rvn docs fetch --ref v0.5.0                      # Pin docs to a release tag
```

Docs are cached in a global directory (fetched during `rvn init`). After an
upgrade, the next docs read lazily refreshes an existing older cache from the
installed CLI version tag, including caches whose `cli_version` is missing,
`dev`, `(devel)`, `unknown`, or a Go pseudo-version. If that fetch fails, Raven
emits `DOCS_FETCH_FAILED` and continues serving the existing cache. Development
builds cannot pick a source tag; if the cache was not fetched for the running
CLI version, Raven emits `DOCS_CACHE_STALE` and continues serving the cache.
Missing caches still require `rvn docs fetch`; use that command explicitly to
force a refresh or pin `--ref`.

Key flags (`docs search`):
- `--limit` / `-n`: maximum matches (default 20)
- `--offset`: skip matches for pagination
- `--section` / `-s`: restrict search to one section

---

## Related docs

- [Query language](../querying/query-language.md): full RQL syntax.
- [File links](file-links.md): linking and moving non-Markdown files.
- [Bulk operations](../vault-management/bulk-operations.md): `--apply` and
  `--ids` piping.
- [Import](../vault-management/import.md): bulk importing from JSON.
- [References](../types-and-traits/references.md): reference syntax,
  resolution, and maintenance.
- [Configuration](configuration.md): `raven.yaml` and `config.toml`.
- [Documentation map](../getting-started/documentation-map.md): every topic.
