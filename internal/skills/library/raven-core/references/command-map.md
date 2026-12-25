# Command Map

Use this page as the compact CLI chooser for day-to-day Raven work.

## Creating content

- Create a brand-new typed item: `rvn new <type> <title> --json`
- Append notes or capture text: `rvn add <text> --json` or `rvn add <text> --to <path> --json`
- Write idempotent canonical output: `rvn write <type> <title> --json`

## Reading content

- Inspect exact file text before editing: `rvn read <reference> --raw --json`
  (`data.content_hash` is the `--if-match` token for a later mutation)
- List indexed objects (`id`, `type`, `name`, `file_path`; no bodies):
  `rvn objects --json` (page with `--limit` / `--offset`)
- Resolve any accepted reference input to its canonical object ID:
  `rvn resolve <reference> --json`. Use the returned ID when authoring links.

## Updating content

- Update frontmatter fields: `rvn set <reference> key=value --json` or
  `rvn set <reference> --field key=value --json` (applies immediately; add
  `--dry-run` to preview). `--fields-json` is also accepted. `new` / `write` /
  `reclassify` require `--field` or `--fields-json`.
- Surgical body replacement: `rvn edit <reference> <old> <new> --json` (applies immediately; add `--dry-run` to preview)
- Set a named trait (create-or-replace) on a trait line, file line (`file.md:42`), section, or object: `rvn update <ref> <trait> [value] --json`
  (applies immediately; add `--dry-run` to preview). Repeat `--trait-id <id>`
  for an explicit list without `--stdin`.

## Organizing content

- Change an object's type safely: `rvn reclassify <reference> <new-type> --json`. `page` is allowed only when the current type is not in the schema (`--force` if fields would drop).
- Copy an external non-Markdown file into the vault, then run `rvn reindex --json`
- Safe move or rename with ref updates: `rvn move <source> <dest> --json` (applies immediately; add `--dry-run` to preview). Bulk `--stdin` moves require `--confirm`.
- Create a section: `rvn section create <file> "<title>" --level N [--after|--before|--under <section>] --json`.
- Reorder/reparent a complete section subtree: `rvn section move <file#section> [--after|--before|--under <section>] --json`.
- Rename a section heading with ref updates: `rvn section rename <file#section> "<new heading text>" --json`.
- Delete a complete section subtree: `rvn section delete <file#section> --json` previews exact bounds/content and affected backlinks; add `--confirm` to apply.
- Safe delete with backlink warnings: `rvn delete <reference> --json` (applies immediately; add `--dry-run` to preview). Human delete without a TTY requires `--force`. Bulk `--stdin` deletes require `--confirm`.
- Recover a trashed file: `rvn trash list --json`, then preview-first `rvn restore <reference> --json` and `--confirm` to apply.
- Permanently empty trash: `rvn trash empty --json` previews matching entries; add `--confirm` to delete. `--older-than 7d` limits the wipe.

## Daily notes

- Open or create today's daily note: `rvn daily --json`
- Open a specific date's note: `rvn daily <date> --json`
- View all activity for a date: `rvn date <date> --json`
- Open a file in configured editor: `rvn open <reference> --json`

## Related guidance

- [Back to Raven Core](../body.md)
- Canonical long-form command guide:
  `rvn docs using-your-vault common-commands --json`
