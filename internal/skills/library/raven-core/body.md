# Raven Core

Use this skill for day-to-day Raven operations: creating, reading, editing, moving, and deleting vault content.

This skill is CLI-first. Use MCP as a fallback when CLI access is unavailable, preserving the same JSON and preview/apply expectations.

## Operating rules

- Use `rvn` with `--json` for deterministic machine-readable output.
- Read the primary homogeneous result collection from `data.items`; an empty
  collection is `[]`, not `null`.
- Prefer `rvn` commands over direct file writes or shell text manipulation (`echo`, `cat >`, `sed`, `awk`).
- Choose the smallest mutation primitive that matches the user's intent.
- Read with `rvn read --raw` before constructing `rvn edit` replacements.
- `rvn read --json` returns `data.content_hash`. When another writer may race,
  pass `--if-match <content_hash>` on `set`, `unset`, `edit`, `update`, `write`,
  `add`, `delete`, `reclassify`, and `section` mutations. `CONFLICT` means the
  file changed; re-read and retry with the new hash. Omit `--if-match` for
  ordinary single-writer use.
- Author `[[references]]` and `ref` fields with canonical object IDs. After
  `new`/`write`/`daily`, use the returned `data.id` (the human CLI's
  `link as <id>` value); do not generate bare short forms.
- Single-object writes (`rvn set`/`add`/`update`/`edit`, `rvn section create`/`move`/`rename`, and single `rvn move`/`rvn delete`) apply immediately in `--json`; pass `--dry-run` to preview without writing. Human `rvn delete` without a TTY returns `CONFIRMATION_REQUIRED` unless `--force` is set. Human type-mismatch `rvn move` without a TTY returns `CONFIRMATION_REQUIRED` unless `--skip-type-check` is set. `rvn section delete`, `rvn restore`, and `rvn trash empty` are preview-first and require `--confirm`. Bulk operations (`--stdin`), `query --apply`, `schema rename`, `rvn check fix`, and `rvn check create-missing` also stay preview-first and require `--confirm`.
- `rvn new` without a TTY never prompts for optional fields; missing required fields fail with `REQUIRED_FIELD_MISSING`. Pass `--field name=value` (repeatable).

## Choose the right write command

- Create a brand-new object identity: `rvn new`
- Append a log entry or capture text: `rvn add`
- Idempotent generated output (briefs, reports): `rvn write`
- Update frontmatter fields only: `rvn set <reference> key=value --json` or `rvn set <reference> --field key=value --json`
- Exact body text replacement: `rvn edit`
- Set a named trait (create-or-replace) on a trait line, file line (`file.md:42`), section, or object: `rvn update <ref> <trait> [value]` (repeat `--trait-id` for an explicit list without `--stdin`)
- Copy an external non-Markdown file into the vault, then run `rvn reindex`
- Relocate a non-Markdown file already in the vault: `rvn move` (updates file links)
- Create/reorder/rename/delete headings: `rvn section create` / `rvn section move` / `rvn section rename` / `rvn section delete`

Key distinctions:
- `write` vs `add`: use `write` when reruns should converge to one canonical state. Use `add` when history should accumulate.
- `set` vs `edit`: use `set` for structured metadata (frontmatter). Use `edit` for body content changes.
- `set` accepts positional `key=value` pairs and `--field key=value`, for
  example `rvn set project/raven status=active --json`. `new`, `write`, and
  `reclassify` require `--field` or `--fields-json`.
- Use `--fields-json '{...}'` on `new`, `write`, `set`, and `reclassify` when
  exact JSON typing matters.
- `new` vs `write`: use `new` only when creating a genuinely new object identity (it fails if the target exists). Use `write` when the same agent action might run again.
- Use `data.id` for references and follow-up commands; never derive an ID from
  `data.file`, because configured directory roots and daily-note paths can make
  them differ.

Writes remain permissive when a new `[[reference]]` target does not exist. An
`ok=true` response can include `REF_TARGET_MISSING`, `data.missing_refs`,
`data.missing_ref_items`, and a structured `create_invoke`. This differs from
fatal `REF_NOT_FOUND` on reads. Create appropriate targets with preview-first
`rvn check create-missing --json`, then `--confirm`.

## Daily notes

- Open or create today's daily note: `rvn daily --json`
- Open a specific date: `rvn daily 2026-04-05 --json` or `rvn daily yesterday --json`
- Quick capture to today's note: `rvn add "text" --json`
- Capture to a specific date: `rvn add "text" --to tomorrow --json`
- View all activity for a date: `rvn date today --json`

## Typical flow

1. Inspect context: `rvn schema`, `rvn resolve`, `rvn read --raw`.
2. Choose a write primitive (see command chooser above).
3. For edits, always read the file raw first, then construct the exact `old_str` match.
4. For lifecycle changes: `rvn reclassify` to change type, `rvn move` to rename/relocate files, `rvn section create`/`move`/`rename`/`delete` for headings, and `rvn delete` to remove files.
5. After mutations, verify with `rvn read` or `rvn check`.

After a trashed delete, recover through `rvn trash list`, preview
`rvn restore <reference>`, then repeat with `--confirm`. Permanently remove
trash with preview-first `rvn trash empty`; add `--older-than 30d` to limit
the wipe, then `--confirm` to apply. Bulk reclassification
can require both `--confirm` and `--force` when the preview reports dropped
fields.

## Look things up

Raven ships its own long-form documentation. Use these when you need usage details or examples beyond what `rvn <command> --help` shows.

- List doc sections: `rvn docs --json`
- Read a topic: `rvn docs <section> <topic> --json`
- Search docs: `rvn docs search "<query>" --json` (continue with `--offset` when `has_more` is true)
- Existing stale caches refresh lazily on those docs reads; a failed refresh returns `DOCS_FETCH_FAILED` while serving cached content. Non-release CLIs that serve a cache recorded for a different version return `DOCS_CACHE_STALE` and keep serving that cache until `rvn docs fetch`.
- Fetch a missing cache, force a refresh, or pin a ref: `rvn docs fetch --json`

## Cross-references

- Use `raven-query` for structured retrieval, search, link traversal, and saved queries.
- Use `raven-maintenance` for vault health checks (`rvn check`) and reindexing.
- Use `raven-schema` when the user needs to modify type, field, or trait definitions.

## Safety

- Avoid shell-level `rm`, `mv`, `sed`, or `awk` for managed vault content when
  Raven commands exist. Copying a new external non-Markdown file into the vault
  is supported; run `rvn reindex` afterward. Use `rvn move` for in-vault
  relocation.
- Use `rvn section create` for headings; `rvn add` is body-only and rejects heading content.
- Keep path operations vault-relative where possible.
- If `reclassify` reports dropped fields or missing required values, stop and resolve explicitly.
- `rvn reclassify <id> page` is allowed only when the current type is not in the schema. Demote a still-defined type with `rvn schema remove type`.
- Check `rvn backlinks` before deleting objects to avoid orphaned references.
- Wrap trait names in backticks when you are naming them rather than creating
  them. `` `@todo` `` documents the token and does not create a todo. Bare
  names (`todo`, `due`, `priority`) remain fine in comments, footers, and
  prose. The parser skips inline code and fenced code blocks; a slash prefix
  or italics still parse as traits.

## Load references as needed

- [Command chooser and CLI snippets](references/command-map.md)
- Canonical long-form command guide:
  `rvn docs using-your-vault common-commands --json`
