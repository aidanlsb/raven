# Error Handling

Use this guide to recover from tool failures predictably.

For envelope semantics, see `raven://guide/response-contract`.

## 1. Read the envelope first

- If `ok=true`, inspect `warnings`.
- If `ok=false`, branch on `error.code` and use `error.details`.
- Prefer `error.details.retry_with` when present.

## 2. Warning handling

- Surface warnings that affect correctness.
- For write operations, include warnings before asking to continue.
- If warning indicates stale derived state, run `reindex` and retry.

## 3. Transport failures

If there is no Raven JSON payload at all:
1. Retry once with identical arguments.
2. Re-check required args and command ID.
3. Do not assume data/schema corruption without a Raven envelope.

CLI `--json` is not a silent transport: flag-parse failures (including a
markdown bullet that starts with `-`) return `ok=false` with `INVALID_INPUT`.
An empty stdout on a non-zero exit is a bug, not a successful no-op.
Unknown flags suggest the closest valid flag and `rvn <cmd> --help`. The
`--` dash-terminator advice is only for dash-prefixed values, not typos.
Without a TTY, confirmation prompts fail with `CONFIRMATION_REQUIRED` (exit 1)
instead of printing "Cancelled." and exiting 0. Pass the named skip flag
(`--force`, `--confirm`, or `--skip-type-check`).

## 4. Schema validation failures

When `new`, `write`, `set`, `import`, or schema commands fail because a value does not match the schema:
1. Inspect `error.details`, especially `retry_with`, `field`, `expected`, and `actual` when present.
2. Read the live schema before retrying:
   ```text
   raven_invoke(command="schema", args={"subcommand":"type", "name":"<type>"})
   ```
3. Retry with schema-valid fields and values. Prefer command arguments such as `fields-json` over raw content edits.
4. If the user intent requires changing the schema, ask before adding fields, changing enum values, or relaxing required fields.

Do not bypass validation by editing frontmatter manually. Unknown frontmatter keys and invalid values will be reported by `check` and may not be indexed.

If a write fails because the path is excluded, treat that as a vault-management
boundary. Excluded files are not Raven-managed; ask whether to change
`raven.yaml` `exclude` before retrying as a Raven content mutation.

## 4a. Optimistic concurrency conflicts

`CONFLICT` means `--if-match` / `if-match` did not match the current file hash.
The file was not modified. Read `error.details.current_hash`, re-read the file,
and retry with the new hash. Do not retry the same stale hash.

## 5. Vault targeting failures

- `VAULT_AMBIGUOUS`: the call has no per-call `vault`/`vault_path`, session
  focus, or server launch pin. Retry with an explicit target or invoke
  `vault_focus`. MCP never falls back to `active_vault` or `default_vault`.
- `VAULT_NOT_FOUND` / `VAULT_RESOLUTION_FAILED`: the requested vault could not be
  resolved. Verify the name/path and that the vault exists.

## 6. Schema/config load failures

A missing `schema.yaml` or `raven.yaml` is not a failure — Raven falls back to defaults. A load *failure* means the file exists but is unreadable or invalid, and it is handled per operation:

- Safety-sensitive mutations (`delete`, `edit`, `move`, and mutations needing validation/ref checks) fail with `SCHEMA_INVALID` (or `CONFIG_INVALID`). They never proceed with a corrupt schema. Fix the file and retry.
- Read/render paths continue in a degraded mode and attach a `SCHEMA_LOAD_FAILED` warning; type-aware output may be incomplete until the schema is fixed.

Treat either signal as a prompt to repair `schema.yaml`/`raven.yaml` before relying on validation, missing-reference warnings, or delete safety.

## 7. Pending index updates

`DATABASE_OUTDATED` means Raven found pending derived index work recorded after
an interrupted mutation, a projection failure, or a write made while
`auto_reindex` was disabled. Run:

```text
raven_invoke(command="reindex")
```

Then retry the read. The journal lives under `.raven/` and is disposable cache
metadata; do not treat it as vault knowledge or edit it as a recovery method.

## 8. Index rebuild failures

`DATABASE_VERSION_MISMATCH` means the derived SQLite index has an incompatible
schema or a required full rebuild was interrupted. Index-backed reads rebuild
automatically unless `no-refresh` is set or `auto_reindex` is false. If a read
still returns this error, run:

```text
raven_invoke(command="reindex", args={"full":true})
```

Retry the original command only after reindex succeeds. `reindex` uses
wipe-and-rebuild for index schema upgrades; `dry-run` reports the required work
without replacing the on-disk index.

## 9. Embedding failures

These apply only to vaults that use, or are asked to use, `search.embeddings`:

- `EMBEDDINGS_NOT_CONFIGURED`: a search named `semantic` or `hybrid`, but the vault
  has no `search.embeddings.endpoint`. Retry with `mode` set to `keyword`, or
  without `mode`.
- `EMBEDDING_FAILED`: the endpoint failed, or the vault has no embeddings yet. Read
  the suggestion. Use `mode` `keyword` if you need an answer now.
- `EMBEDDINGS_UNAVAILABLE` warning: the endpoint failed. Search returned keyword
  matches only, or `embed` left some text without embeddings.
- `EMBEDDINGS_INCOMPLETE` warning: some text has no usable embedding, so matches by
  meaning may be missing. This includes a provider model or dimension change.
  Run `embed`, or `embed` with `full` if the warning says so. `full` embeds
  the whole vault again, which can cost money, so ask the user first.
  `concurrency` defaults to 2 and must be at least 1.

## 10. Trait update failures

- `TRAIT_NOT_FOUND`: the named trait is not in `schema.yaml`, or a trait ID
  target is gone from the index. For the old two-argument form
  (`update <trait_id> <value>`), retry as `update <ref> <trait> [value]`.
- `TRAIT_EXISTS`: the section or object already has that named trait elsewhere
  in its direct content. `error.details.existing_trait_ids` lists every matching
  trait ID in document order (no singular `existing_trait_id`). With one match,
  update that ID. With several, update by trait ID (pipe IDs to
  `rvn update --stdin <trait> <value> --confirm`).
- `INVALID_LINE`: a line ref (`file.md:42`) is out of range, inside
  frontmatter, inside a fenced code block, a heading, or blank.
  `error.details.reason` is `out_of_range`, `frontmatter`, `fenced_code`,
  `heading`, or `blank`. Use a different body line, or a section/object ref to
  insert a new trait line.

## 11. Recovery loop for check/repair tasks

```text
raven_invoke(command="check")
```

Then:
1. Prioritize issues by impact.
2. Apply a targeted fix with user confirmation.
3. Re-run a scoped check.

## Related topics

- `raven://guide/issue-types`
- `raven://guide/response-contract`
- `raven://guide/critical-rules`
