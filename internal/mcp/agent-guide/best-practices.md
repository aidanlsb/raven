# Best Practices

1. Start with structure, not file scanning.
- Use `raven_invoke(command="schema", ...)`, `raven_invoke(command="vault_stats")`, and targeted `raven_invoke(command="query", ...)` first.
- Read files only after narrowing candidates.

2. Treat vault files as source of truth.
- Index is rebuildable. Index-backed reads refresh stale Markdown automatically.
  Use `raven_invoke(command="reindex")` when `auto_reindex` is false, a
  `DATABASE_OUTDATED` warning remains, or `check` reports `stale_index`.
  When `search.embeddings` is configured, run `embed` after reindex to refresh
  `.raven/embeddings.db`. Pass `concurrency` to bound overlapping batches
  (default 2, minimum 1).

3. Prefer explicit, schema-safe writes.
- Use `raven_invoke` with commands like `new`, `write`, `set`, `edit`, `move`, `section_create`, `section_move`, `section_rename`, `section_delete`, and `delete`.
- Use `move` for in-vault relocation so references and file links are rewritten.
- See `raven://guide/critical-rules` and `raven://guide/write-patterns`.

4. Use the command's documented mutation flow.
- Single-object writes (`set`, `add`, `update`, `edit`, `section_create`, `section_move`, `section_rename`, single `delete`/`move`) apply immediately; use `dry-run=true` to preview when you want to verify first.
- High-blast-radius operations (`section_delete`, `restore`, `trash_empty`, bulk writes, `query` apply, `schema rename`, `schema convert`, `check` fixes) preview first; show the preview, ask for approval, then apply with `confirm=true`. `schema_remove_type` previews when objects exist; apply with `force=true`.
- Because single-object writes apply on the first call, only invoke them when intent is clear.

5. Author canonical references and surface ambiguity.
- Use canonical object IDs in generated references. Take new object IDs from `data.id` (the human CLI's `link as <id>` value); do not generate short forms.
- If user-supplied or existing reference sugar is ambiguous, or destructive intent is unclear, ask a focused clarifying question.

6. Prefer one strong query over many weak queries.
- Compose with predicates and relationships (`within`, `contains`, `refs`, `refd`).
- Use `count-only` to size large sets, then `limit`/`offset` to page; loop while `has_more` is `true`, advancing `offset` to the returned `next_offset`.

7. Use issue-driven repair loops.
- `raven_invoke(command="check")` -> prioritize issue types -> apply fixes -> re-check scope.

8. Keep agent sessions state-aware.
- Check for existing objects or notes before creating duplicates.
- Prefer `write` when reruns should converge on one canonical object.

9. Report both results and risk.
- Include what changed, what was validated, and any residual uncertainty.

## Related topics

- `raven://guide/critical-rules`
- `raven://guide/write-patterns`
- `raven://guide/querying`
- `raven://guide/error-handling`
