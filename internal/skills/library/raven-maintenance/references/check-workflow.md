# Check Workflow

Use this page for a scoped check → repair → verify loop.

## Common issue types

| Issue | Meaning | Typical fix |
|-------|---------|-------------|
| `unknown_type` | File declares a type not in schema | `rvn reclassify` to a schema type, or `rvn schema add type`. If the current type is unknown, `rvn reclassify <id> page --force`. To demote a still-defined type, `rvn schema remove type <name> --force` |
| `missing_reference` | `[[ref]]` target doesn't exist | Preview `rvn check create-missing`, then confirm or fix/remove it |
| `broken_file_link` | Indexed Markdown file-link target is missing on disk | Restore the file or update/remove the link; URLs are not checked |
| `unknown_frontmatter_key` | Field not defined on the type | `rvn schema add field` or remove the key |
| `undefined_trait` | `@trait` not in schema | `rvn schema add trait` or remove from file |
| `missing_required_field` | Required field is absent | `rvn set <reference> --field field=value` |
| `invalid_field_value` | Value doesn't match field type/enum | `rvn set <reference> --field field=correct_value` |
| `short_ref_could_be_full_path` | Short ref can use its canonical object ID | `rvn check fix --confirm` |
| `non_canonical_path` | File is outside the configured directory root for its type | `rvn check fix --confirm` |
| `non_canonical_ref` | Wikilink includes a configured root prefix | `rvn check fix --confirm` |

This is a triage subset. Use `rvn docs types-and-traits schema --json` or the
MCP `raven://guide/issue-types` resource for the complete issue list.

Paths matched by `raven.yaml` `exclude` are outside Raven's managed content and
are intentionally absent from `rvn check`; they are not hidden check failures.

## Scoped check patterns

```bash
# After editing a single file
rvn check type/project/website.md --json

# After schema migration affecting a type
rvn check --type project --json

# After bulk trait operations
rvn check --trait todo --json

# Focus on specific issues
rvn check --issues missing_reference,broken_file_link,unknown_type --json

# Exclude noisy warnings
rvn check --exclude unused_type,unused_trait --json

# Group findings by file for triage
rvn check --by-file --json

# Show full issue details
rvn check --verbose --json
```

## Fix → verify loop

```bash
# 1. Discover issues
rvn check --errors-only --json

# 2. Preview auto-fixes
rvn check fix --json

# 3. Apply fixes
rvn check fix --confirm --json

# 4. Handle missing references
rvn check create-missing --json
rvn check create-missing --confirm --json

# 5. Verify
rvn check --errors-only --json
```

`rvn check fix` applies only unambiguous safe fixes. Use `fix_command` and `fix_hint` as guidance for other issues, but ask the user when the correct fix depends on intent.

## When to reindex

Index-backed reads refresh hand-edited Markdown automatically. Run an
explicit reindex when `auto_reindex` is false, after non-Markdown copies,
or when `check` reports `stale_index`:

```bash
# After unmanaged file changes (git pull of non-Markdown, auto_reindex off)
rvn reindex --dry-run --json
rvn reindex --json

# After schema renames or bulk moves
rvn reindex --full --json
```

## Related guidance

- [Back to Raven Maintenance](../body.md)
- [Import guide](import-guide.md)
- Canonical command guidance:
  `rvn docs using-your-vault common-commands --json`
