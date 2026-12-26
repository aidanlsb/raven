# Configuration

This guide covers global and vault-level configuration. 
- global machine config in `config.toml`
- vault-level behavior config in `raven.yaml`

For schema details, see:
- [Schema introduction](../types-and-traits/schema-intro.md)
- [Schema reference](../types-and-traits/schema.md)

## Configuration layers

| File | Scope | Purpose |
|------|-------|---------|
| `~/.config/raven/config.toml` | machine | Global defaults and vault registry |
| `~/.config/raven/state.toml` | machine | Mutable runtime state (`active_vault`) |
| `raven.yaml` (vault root) | per vault | Vault behavior and operational config |

Rule of thumb:
- Put cross-vault machine settings in `config.toml`.
- Put vault behavior that should travel with the vault in `raven.yaml`.
- Put structure and validation in `schema.yaml` (separate docs).

---

## Global config: `config.toml`

`config.toml` controls how Raven resolves vaults and launches your editor.

### Typical example

```toml
# Managed by: rvn vault pin work
default_vault = "work"
editor = "cursor"
editor_mode = "auto"

[vaults]
work = "/Users/you/work-notes"
personal = "/Users/you/personal-notes"

[ui]
markdown_style = "auto"
```

### Keys

| Key | Type | Default | Notes |
|-----|------|---------|-------|
| `default_vault` | string | none | Name from `[vaults]` used as fallback when no explicit vault is provided |
| `editor` | string | `$EDITOR` | Used by commands that open files |
| `editor_mode` | string | `auto` behavior in caller logic | One of `auto`, `terminal`, `gui` |
| `[vaults]` | table | empty | Name -> absolute path mapping |
| `[ui].markdown_style` | string | `auto` | Glamour Markdown style: `auto`, a stock built-in style name such as `dark`/`light`/`notty`/`ascii`, or a custom style JSON path |

### UI options in detail

`[ui]` controls human-facing terminal presentation. It does not affect JSON payloads (`--json`).

#### `[ui].markdown_style`

Purpose:
- Selects the full Glamour style used for rendered Markdown output.

Accepted values:
- `auto` or unset: Glamour detects a light or dark style from the terminal background.
- A Glamour built-in style name, such as `dark`, `light`, `notty`, or `ascii`.
- A path to a custom Glamour style JSON file.

Behavior details:
- Invalid configured styles fall back to `auto` at render time.
- If `NO_COLOR` is set, Raven renders Markdown with a plain no-color style and ignores `[ui].markdown_style`.

Examples:

```bash
rvn config set ui.markdown_style=dark --json
rvn config set ui.markdown_style=/Users/you/.config/glamour/light.json --json
rvn config unset ui.markdown_style --json
```

#### Custom style example

```toml
[ui]
markdown_style = "/Users/you/.config/glamour/custom.json"
```

### Removed single-path migration

The vault registry is `default_vault` plus `[vaults]`. Raven no longer exposes
the old top-level `vault = "/path"` setting.

When Raven loads an old config containing that key and no `[vaults]` entries, it
migrates the path in memory to a real `vaults.default` entry and sets
`default_vault = "default"`. The next successful config or vault write persists
the canonical registry and removes the old key. If `[vaults]` already contains
entries, Raven ignores the stale key and removes it on the next save.

Old configs may also contain `state_file`. Raven ignores that key;
`state.toml` always lives beside `config.toml`, and the stale key disappears on
the next config save.

### Path resolution

- Config path:
  - `--config` flag wins if provided.
  - Otherwise Raven uses its default config location.
- `state.toml` always lives beside the resolved `config.toml`.

### Vault resolution order at runtime

For commands that operate on a vault:
1. `--vault-path`
2. `--vault <name>` (resolved via `[vaults]`)
3. `active_vault` from `state.toml`
4. `default_vault` from `config.toml`

If `active_vault` is set but its name is missing from `[vaults]`, CLI vault
resolution fails instead of falling back to `default_vault`. Run
`rvn vault list` to inspect configured names, then use `rvn vault use <name>` to
replace the active selection or `rvn vault clear` to clear it and resume using
`default_vault`. An explicit `--vault` or `--vault-path` still takes priority.

An additional `rvn init` updates `active_vault` to the newly initialized vault and reports
the previous routing plus an exact switch-back command. The existing `default_vault` is
left unchanged.

### Manage global vault config via CLI

Instead of editing `config.toml` manually, you can manage vault entries directly:

```bash
rvn vault add personal /Users/you/personal-notes --pin --json
rvn vault use personal --json
rvn vault pin personal --json
rvn vault list --json
rvn vault list --path-only --json
rvn vault remove personal --clear-default --clear-active --json
rvn vault focus personal --json
```

`rvn vault pin <name>` is the only command that sets `default_vault`.
`rvn config unset default_vault` can clear it. `rvn vault list` is the
canonical inspection surface: its JSON includes the configured `vaults`,
`default_vault`, `active_vault`, and the resolved `current_vault` object
(`name`, `path`, and `source`). `current_vault` is `null` when no valid active
or default selection exists. Use `--path-only` when a script needs only the
resolved path.

In `rvn vault list --json`, `active_missing: true` means `active_vault` no
longer names a configured vault; repair it with `rvn vault use <name>` or `rvn
vault clear`. `rvn vault focus` invoked directly in a shell only validates and
describes an MCP focus target. To change a running server's in-memory focus,
invoke the `vault_focus` command through that server's `raven_invoke`.

### Manage global config fields via CLI

Use dotted `config.toml` keys with `rvn config set key=value` and
`rvn config unset key`. Multiple settings can be changed in one invocation.
The supported set keys are `editor`, `editor_mode`, and `ui.markdown_style`.

```bash
rvn config init --json
rvn config show --json
rvn config set editor=cursor editor_mode=auto --json
rvn config set ui.markdown_style=auto --json
rvn config unset editor ui.markdown_style --json
```

`rvn config show` returns resolved/effective values in both human and JSON
output. In particular, unset `editor_mode` and `ui.markdown_style` appear as
`auto`, `editor` falls back to `$EDITOR`, and `state_path` shows the fixed
`state.toml` sibling path.

---

## Vault config: `raven.yaml`

`raven.yaml` controls per-vault behavior: directories, auto-reindexing, capture, deletion, saved queries, and protected paths.

Use structured CLI commands when available instead of editing `raven.yaml` manually:

```bash
rvn vault config show --json
rvn vault config auto-reindex set --value=false --json
rvn vault config auto-reindex unset --json
rvn vault config protected-prefixes list --json
rvn vault config protected-prefixes add private --json
rvn vault config protected-prefixes remove private/ --json
rvn vault config directories set --daily journal --type types --template templates/custom --json
rvn vault config directories unset --template --json
rvn vault config capture set --destination inbox.md --heading "## Captured" --json
rvn vault config capture unset --heading --json
rvn vault config deletion set --behavior permanent --trash-dir archive/trash --json
rvn vault config deletion unset --trash-dir --json
```

### Practical baseline

```yaml
auto_reindex: true

directories:
  daily: daily/
  type: type/
  page: page/
  template: templates/

capture:
  destination: daily
  heading: "## Captured"
```

### Full example (current canonical shape)

```yaml
directories:
  daily: daily/
  type: type/
  page: page/
  template: templates/

auto_reindex: true

capture:
  destination: daily
  heading: "## Captured"

deletion:
  behavior: trash
  trash_dir: .trash

queries:
  overdue:
    query: "trait:due .value<today"
    description: "Items due before today"
  project-todos:
    query: "trait:todo refs([[{{args.project}}]])"
    args: [project]
    description: "Todos linked to a project"

protected_prefixes:
  - templates/
  - private/
```

## `raven.yaml` reference

### `auto_reindex`

Keep the derived index in sync: incremental reindex after CLI commands that
modify vault content, and before index-backed reads (`query`, `search`,
`backlinks`, and related commands).

| Type | Default |
|------|---------|
| boolean | `true` |

When disabled, Raven still records changed paths in
`.raven/index-dirty.json`, but it intentionally leaves their derived index work
pending and skips the pre-read refresh. Index-backed reads emit
`DATABASE_OUTDATED` while work is pending. Run `rvn reindex` to project those
paths and clear the journal, or pass `query --refresh` to refresh once. The
journal is disposable cache metadata, not durable knowledge.

### `directories`

Directory roots used by Raven.

| Key | Type | Default | Notes |
|-----|------|---------|-------|
| `daily` | string | `daily/` | Daily note files are `<daily>/YYYY-MM-DD.md` |
| `type` | string | unset | Root for typed items |
| `page` | string | unset, but defaults to `type` when `type` is set and `page` is omitted | Root for untyped pages |
| `template` | string | `templates/` | Root for template files referenced by schema |

Behavior notes:
- Paths are normalized as vault-relative paths.
- `template` is normalized with trailing `/`.
- `daily` is normalized and used as a directory name (no trailing `/` in resolved internal value).
- If the entire `directories` block is missing, Raven uses a flat layout (no `type`/`page` roots).

Compatibility notes:
- Canonical keys are `type`, `page`, and `template`.
- Legacy `directories.object` and `directories.objects` are rejected. Use `directories.type` instead.
- Legacy plural `pages` and `templates` are still accepted.
- If both singular and plural are present for `page` or `template`, singular wins.
- `daily_directory` is no longer supported and causes a config error.

### `capture`

Quick capture defaults for `rvn add`.

| Key | Type | Default | Notes |
|-----|------|---------|-------|
| `destination` | string | `daily` | `"daily"` or a vault-relative file path like `inbox.md` |
| `heading` | string | unset | If set, appends under that existing literal Markdown heading |

`capture.heading` does not create a missing heading. Create it explicitly with
`rvn section create <file> "<title>" --level N`; a subsequent `rvn add` can then
use the configured heading. For per-call section targeting, prefer
`rvn add <text> --to file#section`. The removed `add --heading` and
`add --create-heading` flags are hard errors.

### `deletion`

Behavior for `rvn delete`, `rvn trash list`, `rvn restore`, and `rvn trash empty`.

| Key | Type | Default | Notes |
|-----|------|---------|-------|
| `behavior` | string | `trash` | `trash` or `permanent` |
| `trash_dir` | string | `.trash` | Vault-relative trash location when `behavior: trash` |

`rvn delete` mirrors a deleted file's vault-relative path beneath `trash_dir`.
`rvn trash list` inspects that configured location, `rvn restore` moves an
entry back to its mirrored path after an explicit `--confirm`, and
`rvn trash empty` permanently removes matching trash entries after
`--confirm`. Listing, restoring, and emptying existing entries remain
available if `behavior` is later changed to `permanent`. The configured trash
directory is always excluded from managed content indexing.

### `search`

`search.embeddings` turns on semantic search. Without it, `rvn search` is
keyword only.

```yaml
search:
  embeddings:
    endpoint: http://localhost:8080/v1
    api_key_env: EMBEDDING_API_KEY
```

| Key | Type | Default | Notes |
|-----|------|---------|-------|
| `endpoint` | string | required | Base URL of an embedding service. Raven posts to `<endpoint>/embeddings` |
| `api_key_env` | string | unset | Name of the environment variable that holds the API key. Do not put the key itself in `raven.yaml`. Unset means Raven sends no `Authorization` header |

The endpoint must accept this request:

```json
{"input": ["..."], "input_type": "query"}
```

`input_type` is `query` for a search string and `document` for note text. The
response must include an opaque `model` identity and one embedding per input:

```json
{"model": "example-embed", "data": [{"index": 0, "embedding": [0.01, 0.02]}]}
```

Raven stores that `model` string with each vector in `.raven/embeddings.db`. If
the provider later returns a different identity or a different vector length,
Raven does not mix the old and new vectors. Run `rvn embed` so the vault is
embedded again.

**Privacy.** Raven sends the text of your notes and your search queries to the
endpoint. A local endpoint keeps that text on your machine. A hosted endpoint
receives all of it. Check this block before you open a vault that someone else
configured, because it decides where note text and the named API key go.

After you add or change this block, run `rvn reindex` and then `rvn embed`. The
first embed can be slow. Later `rvn embed` runs reuse vectors whose content hash
and model already exist, and send only new or changed text to the endpoint.
`rvn embed` sorts pending texts by length before batching, and `--concurrency`
(default 2, minimum 1) overlaps embedding requests. Writes to
`.raven/embeddings.db` stay serialized.

`rvn embed --full` discards `.raven/embeddings.db` and embeds the whole vault
again. `rvn reindex --full` rebuilds the index and leaves cached vectors in
place. Raven creates `.raven/embeddings.db` only when you run `rvn embed`.

Raven embeds the type, name, body, and the `string`, `enum`, and `ref` fields of
each note. It leaves out other field types and keys the schema does not define.

### `queries`

Saved query registry used by `rvn query <name>`.

Each query entry supports:

| Key | Type | Required | Notes |
|-----|------|----------|-------|
| `query` | string | yes | Raven Query Language string |
| `args` | string[] | no | Declares accepted placeholder names and positional order |
| `description` | string | no | Human-readable description |

For parameterized saved queries, use placeholders like `{{args.project}}` and declare `args`.

Saved queries contain definitions only. Runtime flags such as pagination,
output mode, refresh, browse, and bulk `apply`/`confirm` belong on each
`rvn query <name>` invocation and are not persisted. Legacy `options` blocks
from older Raven versions are ignored when loading and removed the next time
Raven rewrites `raven.yaml`.

### `protected_prefixes`

Additional vault-relative prefixes treated as protected/system-managed by Raven mutation commands and automation features.

| Type | Default |
|------|---------|
| string[] | empty |

This is additive. Raven always protects:
- `.raven/`
- `.trash/`
- `.git/`
- `raven.yaml`
- `schema.yaml`

### `exclude`

Vault-root-relative `.gitignore`-style patterns for files and directories that Raven should not manage.

| Type | Default |
|------|---------|
| string[] | empty |

Excluded paths are not indexed, checked, queried after reindex, or mutated by Raven content commands. Use this for repository support files that live beside your notes but are not Raven content, such as `AGENTS.md` or `.cursor/` plan files.

```yaml
exclude:
  - AGENTS.md
  - .cursor/
  - "*.plan.md"
```

`exclude` is separate from `protected_prefixes`: protected paths can still be managed/read/indexed by Raven but cannot be changed by mutation commands; excluded paths are outside Raven's managed content model.

You can manage the exclude list from the CLI instead of editing `raven.yaml` directly:

```bash
rvn vault config exclude list
rvn vault config exclude add '*.plan.md'
rvn vault config exclude remove '*.plan.md'
```

### `daily_template` (legacy)

`daily_template` remains in the config model for backward compatibility, but daily templating is schema-driven in current Raven. Use `schema.yaml` (`types.date.templates` and `types.date.default_template`) instead.

---

## Defaults from `rvn init`

`rvn init` creates a default `raven.yaml` with:
- `directories.daily`, `directories.type`, `directories.page`, `directories.template`
- `auto_reindex: true`
- starter `queries`

It also creates the default folders.

Beyond the vault-local files, `rvn init` also registers the new vault in global
`config.toml`. If it is the first vault on the machine, init sets it as `default_vault`
and `active_vault` as well; when another vault already exists, init registers the new vault
and makes it active while leaving the default unchanged. See
[Vault Creation & Management](../getting-started/first-vault.md) for the full first-run policy.

---

## What belongs in `schema.yaml` (and not here)

Keep these out of `raven.yaml`:
- type definitions
- field definitions and validation
- trait definitions
- template ID definitions and type template bindings

Use:
- [Schema introduction](../types-and-traits/schema-intro.md) for concepts.
- [Schema reference](../types-and-traits/schema.md) for the complete format.
- [First vault](../getting-started/first-vault.md) for vault registration and
  routing.
- [Documentation map](../getting-started/documentation-map.md) for every topic.
