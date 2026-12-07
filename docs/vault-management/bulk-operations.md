# Bulk operations reference

Bulk operations let you act on many objects, sections, files, or trait
instances selected by a query. Bulk writes preview by default. Add `--confirm`
to apply changes.

Use the [query language](../querying/query-language.md) for RQL syntax and
[configuration](../using-your-vault/configuration.md) for saved query
definitions.

## Overview

There are two ways to do it:

1. **`--apply`.** Run an operation directly on query results.
2. **Piping with `--ids`.** Get IDs and pipe to another command with `--stdin`.

---

## `--apply` operations

The `--apply` flag runs an operation on all query results.

### Syntax

```bash
rvn query "<query>" --apply "<command> [args...]" [--confirm]
```

### Supported commands

| Query type | `--apply` commands |
|------------|--------------------|
| `type:...` | `set field=value...`, `add <text...>`, `delete`, `move <destination/>` |
| `trait:...` | `update <trait> [value]` |
| `section` | None; use `rvn section move <file#slug>` |
| `link` | None |

### Preview vs apply

```bash
# Preview (default) - shows what would change
rvn query "type:project .status==active" --apply "set reviewed=true"

# Apply - actually makes the changes
rvn query "type:project .status==active" --apply "set reviewed=true" --confirm
```

---

## Set fields

Update frontmatter fields on matching objects.

### Examples

```bash
# Set single field
rvn query "type:project .status==active" --apply "set reviewed=true" --confirm

# Set multiple fields
rvn query "type:person !exists(.status)" --apply "set status=active role=member" --confirm

# Clear a field (set to empty)
rvn query "type:project .status==archived" --apply "set priority=" --confirm
```

### Behavior

- Works on file-level objects only
- Fields are validated against the schema
- New fields can be added (if allowed by schema)

---

## Update traits

Use trait queries when you want to set a named trait on each matching line.

### Examples

```bash
# Mark all open todos as done
rvn query "trait:todo .value==todo" --apply "update todo done" --confirm

# Promote urgent priority traits to critical
rvn query "trait:priority .value==urgent" --apply "update priority critical" --confirm
```

### Behavior

- Works on trait query results (`trait:...`)
- Requires the trait name (create-or-replace on each result line)
- Validates the trait name and value against schema trait constraints

---

## Add text

Append text to the end of matching files.

### Examples

```bash
# Add a note
rvn query "type:project .status==active" --apply "add Reviewed on $(date +%Y-%m-%d)" --confirm

# Add a trait
rvn query "type:project .status==active" --apply "add @reviewed(2026-01-10)" --confirm

# Add with reference
rvn query "type:meeting" --apply "add See also: [[project/website]]" --confirm
```

### Behavior

- Only works on file-level objects (section IDs are skipped)
- Text is appended to the end of the file
- Markdown heading content is rejected; create headings with `rvn section create`
- Respects the file's existing formatting

---

## Delete

Delete matching objects or explicit file paths (moves to trash by default).

### Examples

```bash
# Delete archived projects
rvn query "type:project .status==archived" --apply "delete" --confirm

# Delete old daily notes (be careful!)
rvn query "type:date" --ids | head -100 | rvn delete --stdin --confirm

```

### Behavior

- Files are moved to `.trash/` by default (configurable)
- Works on file-level objects and explicit non-Markdown file paths (section IDs are skipped)
- Does NOT automatically update backlinks
- Recover deleted files with `rvn trash list` and preview-first `rvn restore`
- Permanently remove trash with preview-first `rvn trash empty`

**Warning:** Always check backlinks before deleting:

```bash
# Check what references these objects first
for id in $(rvn query "type:project .status==archived" --ids); do
  echo "=== $id ==="
  rvn backlinks "$id"
done
```

To recover one of the deleted references:

```bash
rvn trash list --json
rvn restore project/old-project --json             # Preview
rvn restore project/old-project --confirm --json   # Apply and heal the index
```

To permanently remove trash instead of restoring it:

```bash
rvn trash empty --json
rvn trash empty --confirm --json
rvn trash empty --older-than 30d --confirm --json
```

If multiple deleted versions share a reference, select one by the exact
`trash_path` returned by `trash list`.

---

## Move

Move matching objects to a directory.

### Examples

```bash
# Archive old projects
rvn query "type:project .status==archived" --apply "move archive/project/" --confirm

# Reorganize people
rvn query "type:person .role==contractor" --apply "move contractor/" --confirm
```

### Behavior

- Destination must end with `/` (it's a directory)
- Only works on file-level objects (section IDs are skipped)
- References are updated automatically
- Creates destination directory if needed

---

## Interactive selection

Open query results in the Raven picker and open the selection in your editor:

```bash
rvn query "type:project .status==active" --browse
```

Or select interactively in a pipeline. `--pipe` emits tab-separated rows;
`rvn pick` opens the picker and writes selected IDs to stdout:

```bash
rvn query "trait:todo .value==todo" --pipe | rvn pick --multi | rvn update --stdin todo done --confirm
rvn query "type:project .status==archived" --pipe | rvn pick | rvn delete --stdin --confirm
```

`--multi` allows more than one selection. Cancelling `rvn pick` exits 130.

Update several traits from an explicit ID list (no stdin):

```bash
rvn update --trait-id daily/2026-03-15.md:trait:0 --trait-id daily/2026-03-16.md:trait:0 todo done --confirm
```

---

## Piping with `--ids`

For complex operations, get IDs and pipe to other commands.

### `--ids` Flag

Outputs one ID per line for piping:

```bash
# Type query - outputs item IDs
rvn query "type:project .status==active" --ids

# Trait query - outputs trait IDs
rvn query "trait:due .value<today" --ids
```

### Piping examples

```bash
# Set fields via pipe
rvn query "type:project .status==active" --ids | rvn set --stdin --field priority=high --confirm

# Update trait values via pipe
rvn query "trait:todo .value==todo" --ids | rvn update --stdin todo done --confirm

# Update explicit trait IDs without stdin
rvn update --trait-id daily/2026-03-15.md:trait:0 --trait-id daily/2026-03-16.md:trait:0 todo done --confirm

# Delete via pipe
rvn query "type:project .status==archived" --ids | rvn delete --stdin --confirm

# Move via pipe
rvn query "type:project .status==archived" --ids | rvn move --stdin archive/project/ --confirm

# Preview a bulk reclassification, then apply it
rvn query "type:page" --ids | rvn reclassify note --stdin
rvn query "type:page" --ids | rvn reclassify note --stdin --confirm
```

### Combining with shell tools

```bash
# Process first 10 results
rvn query "type:project" --ids | head -10 | rvn set --stdin --field reviewed=true --confirm

# Filter with grep
rvn query "type:person" --ids | grep "team-" | rvn set --stdin --field department=engineering --confirm
```

---

## Commands supporting `--stdin`

| Command | Behavior |
|---------|----------|
| `rvn set` | Set fields on each object (file-level only) |
| `rvn update` | Set a named trait on each ref (trait ID, line ref, section, or object; also supports repeated `--trait-id`) |
| `rvn add` | Append text to each file or section (section IDs append inside the section) |
| `rvn delete` | Delete each object or explicit file path (file-level only) |
| `rvn move` | Move each object (file-level only) |
| `rvn reclassify` | Change each file-level Markdown object to the positional target type |
| `rvn backlinks` | Read-only grouped incoming references for each target |
| `rvn outlinks` | Read-only grouped outgoing references for each source |

Write commands require `--confirm` to apply changes (preview by default). Read-only commands such as `backlinks` and `outlinks` return grouped results immediately.

---

## Object type limitations

### File-level objects

Full path like `person/freya`:

- All operations work
- Can be deleted, moved, have text appended

### Section IDs

Path with fragment like `project/website#tasks`:

- `rvn add` accepts section IDs, both as `--to project/website#tasks` and via `--stdin`. Text is appended inside the targeted section instead of at the end of the file:

```bash
# Append a line inside every matching section
rvn query "section .title==Tasks" --ids | rvn add "Review backlog" --stdin --confirm
```

- Object mutation commands such as `set` and file-level `delete` skip section
  IDs because sections are derived from Markdown headings, not editable schema
  objects. Skipped IDs are reported with a `SECTION_SKIPPED` warning:

```
Skipped 1 section ID(s) - bulk operations only support file-level objects
```

- To remove one heading and its complete subtree, use preview-first
  `rvn section delete <file#section>` and apply with `--confirm`. Section
  deletion does not have a bulk `--stdin` mode.

- `move` is stricter: if any bulk source is a section ID, the entire move request
  fails. Reorder/reparent one section at a time with
  `rvn section move <file#section>`, or change heading identity with
  `rvn section rename <file#section> "<new heading text>"`. A section query
  combined with `--apply "move ..."` fails for the same reason.

---

## Error handling

Bulk operations collect errors and continue processing:

```bash
$ rvn query "type:project" --apply "set status=invalid-value" --confirm
Updated: project/alpha (status=invalid-value) [ERROR: invalid enum value]
Updated: project/beta (status=invalid-value) [ERROR: invalid enum value]
Updated: project/gamma (status=invalid-value) [ERROR: invalid enum value]

3 errors occurred. See above for details.
```

If a bulk mutation fails before it can produce a preview or apply result, JSON
output preserves the parsed inputs in `error.details` in their original order,
plus `total`. The input key follows the command contract: `references` for
`set`, `delete`, and `reclassify`; `trait_ids` for `update`; and `object_ids`
for bulk `add` and `move`. Use that retained list to inspect or retry the exact
selection.

### Rollback

For `rvn delete`, use Raven's supported recovery flow. This restores the file
through the configured trash directory and heals the index and references:

```bash
rvn trash list --json
rvn restore person/freya --json
rvn restore person/freya --confirm --json
```

When recovery is not wanted, permanently remove trash entries with
preview-first `rvn trash empty`:

```bash
rvn trash empty --json
rvn trash empty --confirm --json
```

Other bulk mutations do not have built-in rollback. Use git when the affected
files are tracked:

```bash
# Inspect what changed
git status
git diff

# Restore specific files
git restore type/person/freya.md type/project/website.md

# Restore all tracked files in the working tree (use with care)
git restore .
```

---

## Common patterns

### Mark items as reviewed

```bash
# Add a reviewed trait to all active projects
rvn query "type:project .status==active" --apply "add @reviewed($(date +%Y-%m-%d))" --confirm
```

### Archive old content

```bash
# Move archived projects to archive folder
rvn query "type:project .status==archived" --apply "move archive/project/" --confirm
```

### Fix missing fields

```bash
# Find objects missing a field and set a default
rvn query "type:person !exists(.status)" --apply "set status=active" --confirm
```

### Update enum values after schema change

```bash
# After adding "critical" to priority enum, update old "urgent" values
rvn query "type:project .priority==urgent" --ids | rvn set --stdin --field priority=critical --confirm
```

### Clean up overdue items

```bash
# Mark projects with overdue items
rvn query "type:project has(trait:due .value<today)" --apply "set status=overdue" --confirm
```

### Batch create tags

```bash
# Add a reviewed marker to all frontend projects
rvn query "type:project .category==frontend" --apply "add @reviewed(2026-01-10)" --confirm
```

---

## Safety checklist

Before running bulk operations:

1. **Preview first.** Run without `--confirm` to see what will change.
2. **Check the count.** Make sure the number of affected objects is expected.
3. **Verify the query.** Run `rvn query "..." --json` to inspect full results.
4. **Commit first.** `git commit -am "Before bulk operation"` so you can roll back.
5. **Start small.** Use `| head -5` to test on a few objects first.

```bash
# Safe flow
git add -A && git commit -m "Before bulk update"
rvn query "type:project .status==archived" --apply "move archive/"
# Review preview...
rvn query "type:project .status==archived" --apply "move archive/" --confirm
```

---

## Related docs

- [Import](import.md): bulk importing from external JSON.
- [Query language](../querying/query-language.md): full RQL syntax.
- [Common commands](../using-your-vault/common-commands.md): individual
  mutation commands.
- [Documentation map](../getting-started/documentation-map.md): every topic.
