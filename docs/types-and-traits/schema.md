# `schema.yaml` reference

`schema.yaml` defines the structure of your vault:
- **Types**: what objects are (e.g., `person`, `project`)
- **Traits**: inline annotations (e.g., `@due`, `@priority`)

It lives at the root of your vault.
For first-session schema setup, start with
[Schema introduction](schema-intro.md).
This page is lookup-oriented and intentionally exhaustive.

## Schema version

The top-level `version` key declares the schema format version. The current version is `1`. Raven uses this when the schema format changes so older files still load. If omitted, Raven assumes version 1 and emits a warning.

## Complete example

```yaml
version: 1

types:
  person:
    description: People and contacts
    name_field: name
    default_path: person/
    fields:
      name: { type: string, required: true, description: Full name used for display and references }
      email: { type: string, description: Primary contact email }
      company: { type: ref, target: company }
      tags: { type: string[] }

  project:
    name_field: title
    default_path: project/
    templates: [project_standard]
    default_template: project_standard
    fields:
      title: { type: string, required: true }
      status: { type: enum, values: [active, paused, done, archived], default: active }
      priority: { type: number, min: 1, max: 5 }
      owner: { type: ref, target: person }

  meeting:
    default_path: meeting/
    fields:
      time: { type: datetime }
      attendees: { type: ref[], target: person }

core:
  date:
    templates: [daily_default]
    default_template: daily_default

templates:
  project_standard:
    file: templates/project.md
  daily_default:
    file: templates/daily.md

traits:
  due:
    type: date
  priority:
    type: enum
    values: [low, medium, high]
    default: medium
  highlight:
    type: boolean
  todo:
    type: enum
    values: [todo, done]
    default: todo
```

---

## Built-in types

Raven has three built-in types that are always available and cannot be modified or removed:

### `page`

The fallback type for files without an explicit `type:` in frontmatter.

```markdown
---
title: Random Note
---

# Random Note
This file has no type, so it's a "page".
```

**Behavior:**
- Any markdown file without `type:` becomes a `page`
- Has the built-in optional `title` field; other frontmatter keys are reported
  as `unknown_frontmatter_key`
- When directory organization is enabled, pages go to the directory configured under `directories.page` (defaults to `directories.type` when only `type` is set)

### `section`

Auto-generated for every markdown heading.

```markdown
## Tasks
This heading creates a section with ID "file-id#tasks"
```

**Fields:**

| Field | Type | Description |
|-------|------|-------------|
| `title` | string | The heading text |
| `level` | number (1-6) | The heading level (`#` = 1, `##` = 2, etc.) |

Queries expose additional structural fields on section rows: `.slug`, `.file_object_id`, `.file_path`, `.line_start`, `.line_end`, `.subtree_line_end`, and `.parent_section_id`.

**Behavior:**
- Created automatically when parsing documents
- Object ID is `<file-id>#<slugified-heading>`
- Can be referenced like `[[project/website#tasks]]`
- Queried with the `section` keyword (e.g., `rvn query "section .title==Tasks"`), not `type:section`
- Created with `rvn section create project/website "Tasks" --level 2`
- Reordered or reparented with `rvn section move project/website#tasks`; the complete subtree moves and identity stays unchanged
- Renamed safely with `rvn section rename project/website#tasks "New Heading"`, which rewrites inbound refs
- Deleted with preview-first `rvn section delete project/website#tasks`; the complete subtree is removed with `--confirm`, and affected inbound refs are reported

### `date`

Used for daily notes.

```markdown
---
type: date
---

# Friday, January 10
```

**Behavior:**
- Created automatically by `rvn daily`
- Has no authored fields (use traits for metadata)
- Exposes a generated query-only `.date` value derived from the daily note ID
- Date references (`[[2026-01-10]]`) resolve to daily notes
- Files are stored under `directories.daily` (from `raven.yaml`)

Non-Markdown files are not schema-backed objects. Link to them with standard
Markdown and query their outgoing edges through the link model.

---

## Type definitions

### Type properties

| Property | Type | Description |
|----------|------|-------------|
| `description` | string | Optional human/agent context for the type |
| `name_field` | string | Field used as the display name |
| `default_path` | string | Directory where new files are created |
| `templates` | string[] | Template IDs this type can use |
| `default_template` | string | Default template ID for this type |
| `fields` | object | Field definitions for frontmatter |

### `name_field`

Names the field used as the display name for objects of this type.

```yaml
types:
  person:
    name_field: name
    fields:
      name: { type: string, required: true }

  book:
    name_field: title
    fields:
      title: { type: string, required: true }
```

**Benefits:**

1. **Auto-population:** The title argument to `rvn new` automatically populates this field
   ```bash
   rvn new person "Freya"  # Sets name: Freya
   ```

2. **Reference resolution:** `[[Display Name]]` can resolve to objects by their name_field value
   ```markdown
   [[The Prose Edda]]  # Can resolve to book/the-prose-edda if it has title: The Prose Edda
   ```

**Setting via CLI:**

```bash
rvn schema add type book --name-field title
rvn schema update type person --name-field name
rvn schema update type person --name-field -  # Remove name_field
```

### `default_path`

Directory where `rvn new` creates files of this type.

```yaml
types:
  person:
    default_path: person/
```

With `directories` configured in `raven.yaml` (the `rvn init` default is `directories.type: type/`), `default_path` is resolved relative to `directories.type` for typed objects (or `directories.page` for the built-in `page` type). `default_path: person/` therefore creates files in `type/person/`.

### `templates` and `default_template`

Types reference template IDs defined in top-level `templates`.

```yaml
types:
  meeting:
    templates: [meeting_standard, meeting_retro]
    default_template: meeting_standard

templates:
  meeting_standard:
    file: templates/meeting/standard.md
  meeting_retro:
    file: templates/meeting/retro.md
```

Rules:
- Every ID in `types.<type>.templates` must exist in top-level `templates`.
- `default_template`, when set, must be included in `types.<type>.templates`.
- If `default_template` is unset, new objects are created without template content unless one is explicitly selected.
- Templates are file-backed only and files must be under `directories.template` in `raven.yaml` (default: `templates/`).

For the full lifecycle (file lifecycle, schema lifecycle, and type/core
bindings), see [Templates](templates.md).

---

## Field definitions

### Field properties

| Property | Type | Description | Applies to |
|----------|------|-------------|------------|
| `type` | string | [Field type](#field-types) | All |
| `description` | string | Optional human/agent context for the field | All |
| `required` | boolean | Whether field must be present | All |
| `default` | any | Default value | All |
| `values` | string[] | Allowed values | enum, enum[] |
| `target` | string | Referenced type | ref, ref[] |
| `min` | number | Minimum value | number |
| `max` | number | Maximum value | number |

### Field types

#### `string`

Plain text value.

```yaml
fields:
  name: { type: string }
  name: { type: string, required: true }
  nickname: { type: string, default: "" }
```

#### `number`

Numeric value with optional range constraints.

```yaml
fields:
  priority: { type: number }
  priority: { type: number, min: 1, max: 5 }
  score: { type: number, min: 0, max: 100, default: 0 }
```

#### `url`

URL/link value. Must include a scheme (for example, `https://`).

```yaml
fields:
  website: { type: url }
  docs: { type: url }
```

#### `date`

Date in `YYYY-MM-DD` format.

```yaml
fields:
  due: { type: date }
  birthday: { type: date }
```

#### `datetime`

Date and time in RFC3339-ish format (e.g., `2026-01-10T09:00`).

```yaml
fields:
  time: { type: datetime }
  created_at: { type: datetime }
```

#### `bool`

Boolean value (`true` or `false`).

```yaml
fields:
  active: { type: bool }
  archived: { type: bool, default: false }
```

#### `enum`

Single value from a predefined list.

```yaml
fields:
  status:
    type: enum
    values: [active, paused, done, archived]
    default: active
```

#### `ref`

Reference to another object by ID.

```yaml
fields:
  owner: { type: ref, target: person }
  company: { type: ref, target: company }
```

In frontmatter, ref values are object IDs:

```yaml
---
type: project
owner: person/freya
company: company/stark-industries
---
```

#### Array types

Add `[]` suffix for array fields:

```yaml
fields:
  tags: { type: string[] }
  links: { type: url[] }
  collaborators: { type: ref[], target: person }
  milestones: { type: date[] }
  priorities: { type: enum[], values: [low, medium, high] }
```

In frontmatter:

```yaml
---
type: project
tags: [web, frontend, urgent]
collaborators:
  - person/freya
  - person/thor
---
```

---

## Trait definitions

Traits are inline annotations in content, written as `@name` or `@name(value)`.
Traits inside inline code spans (`` `like this` ``) and fenced code blocks are ignored.
Traits have one value slot, but that value can use the same scalar or array
types as object frontmatter fields.

### Trait properties

| Property | Type | Description |
|----------|------|-------------|
| `type` | string | [Trait type](#trait-types) |
| `values` | string[] | Allowed values (for enum) |
| `default` | any | Default value |

### Trait types

Traits support the same value types as fields:

- Scalars: `string`, `number`, `url`, `date`, `datetime`, `enum`, `bool`, `ref`
- Arrays: `string[]`, `number[]`, `url[]`, `date[]`, `datetime[]`, `enum[]`, `bool[]`, `ref[]`

The legacy trait type `boolean` is accepted as an alias for `bool`.

#### `string`

Free-form text value.

```yaml
traits:
  note:
    type: string
```

Usage: `@note(Remember to follow up)`

#### `number`

Numeric value.

```yaml
traits:
  score:
    type: number
```

Usage: `@score(3.5)`

#### `url`

URL/link value.

```yaml
traits:
  source:
    type: url
```

Usage: `@source(https://example.com/article)`

#### `ref`

Reference to another object. Unlike `ref` fields, trait references do not have a
schema-level target constraint.

```yaml
traits:
  related:
    type: ref
```

Usage: `@related([[project/raven]])` or `@related(project/raven)`

#### `date`

Date value with temporal semantics.

```yaml
traits:
  due:
    type: date
```

Usage: `@due(2026-01-15)` or `@due(tomorrow)`

**Special date values for queries:**
- `today`: Today
- `tomorrow`: Tomorrow
- `yesterday`: Yesterday

Date fields and date traits normalize relative inputs to the stable
`YYYY-MM-DD` calendar date when written through Raven commands.

Fields declared as `ref` with `target: date` use the same calendar-date
semantics for input, but resolve to the matching daily note when queried or
used as references:

```yaml
types:
  brief:
    fields:
      date:
        type: ref
        target: date
```

For example, `rvn set brief/today --field date=today` stores `date: 2026-01-15`
and `rvn query 'type:brief .date==today'` matches that daily-note reference.

#### `datetime`

Date and time value.

```yaml
traits:
  remind:
    type: datetime
```

Usage: `@remind(2026-01-15T09:00)`

Datetime comparisons use datetime semantics when the query value is a datetime
literal, for example `trait:remind .value>="2026-01-15T09:00"`.

#### `enum`

Single value from a predefined list.

```yaml
traits:
  priority:
    type: enum
    values: [low, medium, high]
    default: medium

  todo:
    type: enum
    values: [todo, done]
    default: todo
```

Usage: `@priority(high)`, `@todo` (defaults to `todo`), `@todo(done)`

#### Array types

Add `[]` to any scalar type to allow an array value:

```yaml
traits:
  tags:
    type: string[]
  reviewers:
    type: ref[]
  states:
    type: enum[]
    values: [todo, blocked, done]
```

Usage: `@tags([raven, skills])`, `@reviewers([[[person/freya]], [[person/thor]]])`

#### `bool` / `boolean`

Boolean trait (presence = true).

```yaml
traits:
  highlight:
    type: boolean
```

Usage: `@highlight` (no value needed)

---

## Schema evolution

What happens when you change the schema.

### Updating metadata vs. converting values

`schema update` changes metadata that does not remap existing field or trait
values. Examples include field descriptions, required status, defaults and
reference targets; trait defaults; and type-level settings such as descriptions
and default paths.

Changing an existing field or trait's declared type or allowed enum values is a
data migration. `schema update field|trait` rejects `--type` and `--values`.
Use `schema convert field|trait` with the required exhaustive `--map-json`
mapping. Conversion previews the schema and live-data changes by default and
applies them only with `--confirm`.

### Removing a type

```bash
rvn schema remove type old-type          # Preview when objects exist
rvn schema remove type old-type --force  # Rewrite objects as pages and remove the type
```

**Effect:**
- Each object of the type is rewritten as a `page`: `type` becomes `page`,
  fields not defined on `page` are dropped (`title` and reserved keys such as
  `alias` are kept), and the file is moved into the page directory
- Inbound refs are updated the same way as `rvn move`
- The now-empty type directory is removed
- The index is refreshed after the schema write

Without `--force`, this is a preview: JSON lists every file that would be
rewritten and moved, and nothing is written. `--force` applies that plan. If
no objects of the type exist, the type is removed immediately.

Page only defines `title`. Extra keys on a page are `unknown_frontmatter_key`
errors in `rvn check`, so type-specific fields are dropped during conversion
rather than left behind. Preview lists `dropped_fields` per file.

To recover files that already have an unknown type, use
`rvn reclassify <id> page --force`. Reclassify still rejects `page` as a
target when the object's current type is in the schema; use
`schema remove type` for that demotion.

### Removing a trait

```bash
rvn schema remove trait old-trait
```

**Effect:**
- Existing `@trait` annotations remain in files
- Annotations are no longer indexed or queryable
- Warns about affected instances before removal

The annotations become inert text until you either:
- Re-add the trait to the schema
- Manually remove the annotations from files

### Adding a required field

```bash
rvn schema update field person email --required=true
```

**Effect:**
- Existing objects without this field become invalid
- `rvn check` reports `missing_required_field` issues

**Protection:**
- Raven **blocks** making a field required if any objects lack it
- You must first add the field to all objects, then make it required

```bash
# First, add the field to all objects
rvn query "type:person !exists(.email)" --ids | rvn set --stdin --field email="" --confirm

# Then make it required
rvn schema update field person email --required=true
```

### Removing a required field

**Protection:**
- Raven blocks removing a field if it's marked required
- First make it optional, then remove it

```bash
rvn schema update field person email --required=false
rvn schema remove field person email
```

### Changing enum values

Use `schema convert` when existing data must move with the schema:

```bash
rvn schema convert trait priority \
  --map-json '{"urgent":"critical","high":"high","medium":"medium","low":"low"}' # Preview
rvn schema convert trait priority \
  --map-json '{"urgent":"critical","high":"high","medium":"medium","low":"low"}' \
  --confirm
```

**Effect:**
- Replaces the enum allow-list in `schema.yaml`
- Rewrites the schema default when it maps from an old value
- Rewrites every matching `@trait(value)` annotation
- For fields, rewrites matching frontmatter on objects of the selected type
- Previews by default; `--confirm` applies the same migration plan

The mapping must be exhaustive. It must include every value allowed by the
current schema, the current default, and every value found in live vault data,
including stale outliers that are already invalid. Raven refuses the entire
conversion if an entry is missing.

```bash
# A missing "low" entry is rejected, even if no current annotation uses it
rvn schema convert trait priority \
  --type bool \
  --map-json '{"high":true,"medium":true}'
```

`schema update field|trait --values` is rejected. This prevents a schema-only
allow-list edit from silently leaving invalid values in frontmatter or trait
annotations.

### Changing value types

`schema convert` also performs mapped type changes:

```bash
# enum trait -> bool
rvn schema convert trait priority --type bool \
  --map-json '{"high":true,"medium":true,"low":false}' --confirm

# bool field -> enum
rvn schema convert field project status --type enum \
  --map-json '{"true":"done","false":"todo"}' --confirm
```

Map values use the target type's JSON representation: strings are quoted,
numbers and booleans are JSON primitives, and collection outputs are arrays.
For array-to-array conversions, Raven maps each member independently. For
example, an `enum[]` value `[todo, blocked]` uses one map entry for `todo` and
one for `blocked`. Scalar-to-array conversion maps each old scalar to an
explicit JSON array. Collection-to-scalar conversion is rejected because there
is no unambiguous reduction rule.

For fields, ref/ref[] conversions preserve an existing `target`. Raven rejects
conversion from a non-reference field to ref/ref[] because `schema convert`
does not guess a reference target.

After applying a conversion, run `rvn reindex --full`, then `rvn check`.

### After schema changes

Validate the schema first, then check vault content:

```bash
rvn schema validate
rvn check
```

## Related docs

- [Schema introduction](schema-intro.md) for a safer first customization.
- [File format](file-format.md) for how schema-backed fields and traits appear
  in Markdown.
- [Templates](templates.md) for template definitions and bindings.
- [Query language](../querying/query-language.md) for querying schema-defined
  fields and traits.
- [Documentation map](../getting-started/documentation-map.md) for every topic.

Run `rvn reindex` after schema changes that affect indexed types, fields, or
traits. Use `rvn reindex --full` after rename-heavy migrations or broad
out-of-band file changes.

---

## Validation

### `rvn schema validate`

Checks schema.yaml for internal consistency:
- Valid field types
- Valid trait types
- Enum fields have `values` defined
- Ref fields have valid `target` types

### `rvn check`

Validates managed vault files against the schema. Paths matched by
`raven.yaml` `exclude` patterns are outside Raven management and are not
checked.

```bash
rvn check
rvn check --errors-only
rvn check --by-file
rvn check --verbose
rvn check --issues missing_reference,unknown_type
rvn check --exclude unused_type,unused_trait
rvn check fix                  # Preview unambiguous auto-fixes
rvn check fix --confirm        # Apply them
rvn check create-missing       # Preview pages for missing references
rvn check create-missing --confirm
```

Key flags:
- `--errors-only`: report errors only, skip warnings
- `--by-file`: group issues by file path
- `--verbose` / `-V`: show every issue with full details
- `--issues`: only these issue types (comma-separated)
- `--exclude`: skip these issue types
- `--strict`: treat warnings as errors
- `--type` / `-t`: check only objects of a specific type
- `--trait`: check only usages of a specific trait

`rvn check fix --confirm` auto-fixes `short_ref_could_be_full_path`,
`invalid_enum_value` (unnecessary quotes), `non_canonical_ref`, and
`non_canonical_path`. `rvn check create-missing --confirm` creates
deterministic typed targets for `missing_reference`.

| Issue Type | Description | Fix |
|------------|-------------|-----|
| `unknown_type` | File uses a type not in schema | Add/rename the type, or `rvn reclassify` to a schema type. Unknown current type: `rvn reclassify <id> page --force`. Defined type: `rvn schema remove type <name> --force` |
| `missing_reference` | Link points to a missing object or section | Preview `rvn check create-missing`, then confirm, or update/remove the reference |
| `markdown_link_to_vault_note` | Inline Markdown link/image targets a `.md` note in the vault | Convert it to a Raven `[[wikilink]]` |
| `broken_file_link` | Markdown file link/image target is missing on disk | Restore the target or update/remove the link; URLs are not checked |
| `local_fragment_ref` | Wikilink uses unsupported `[[#fragment]]` syntax | Rewrite as a global section ref (`[[object#fragment]]`) |
| `stale_fragment` | Link points at an existing object but a missing section fragment | Update the fragment, or rename the heading with `rvn section rename` |
| `ambiguous_reference` | Link matches multiple objects, aliases, or short names | Use a canonical object ID |
| `duplicate_object_id` | A file defines the same object ID more than once | Rename one of the duplicates |
| `missing_required_field` | Required type field is missing | Set the field |
| `missing_required_trait` | Required trait is missing | Add the trait or change the schema requirement |
| `unknown_frontmatter_key` | Field is not defined for the object type | Add the schema field or remove the key |
| `invalid_field_value` | Field value violates schema | Correct the value |
| `invalid_enum_value` | Enum trait value is not allowed | Use a valid value; `rvn check fix --confirm` can remove unnecessary quotes |
| `invalid_trait_value` | Trait value is missing, invalid, or the trait schema is invalid | Add/fix the value, or fix the schema definition |
| `invalid_date_format` | Date or datetime trait value has the wrong format | Use `YYYY-MM-DD`, `YYYY-MM-DDTHH:MM`, or `YYYY-MM-DDTHH:MM:SS` |
| `wrong_target_type` | Ref points to an object of the wrong type | Replace with a ref targeting the correct type |
| `missing_target_type` | Schema ref field targets a type that does not exist | Add the target type or change the field target |
| `parse_error` | File could not be parsed as valid Raven markdown/frontmatter | Fix the YAML frontmatter or markdown syntax |
| `duplicate_alias` | Multiple objects define the same alias | Rename one of the conflicting aliases |
| `alias_collision` | Alias conflicts with an object ID or short name | Rename the alias or use canonical object IDs |
| `non_canonical_path` | File lives outside the configured directory root for its type | `rvn check fix --confirm` moves it |
| `directory_type_mismatch` | File lives in a directory that implies a different type | Reclassify the object to the expected type |
| `undefined_trait` | Trait used but not in schema | Add the trait definition or remove the usage |
| `unused_type` | Type defined but unused | Remove the type or create instances |
| `unused_trait` | Trait defined but unused | Remove the trait or start using it |
| `stale_index` | Index may be stale | Run `rvn reindex` |
| `check_incomplete` | An index-backed check subsystem failed | Fix the named subsystem (often `rvn reindex`) and re-run check |
| `unknown_field_type` | Schema field has an unrecognized field type | Change the schema field to a supported type |
| `self_referential_required` | Required ref field points at the same type | Make the field optional or add a default |
| `id_collision` | Short name matches multiple objects and is used in a reference | Use canonical object IDs |
| `short_ref_could_be_full_path` | Short ref is not the preferred canonical authoring form | `rvn check fix --confirm` rewrites it |
| `non_canonical_ref` | Wikilink target includes the configured root prefix | `rvn check fix --confirm` strips the prefix |

For reference resolution details and ambiguity behavior, see
[File format: References](file-format.md#references). Full issue-type triage
for agents is in `raven://guide/issue-types`.

---

## Reserved keys

These frontmatter keys are always allowed regardless of type:

| Key | Description |
|-----|-------------|
| `type` | Object type (defaults to `page` if omitted) |
| `alias` | Alternative name for reference resolution |

> **Object IDs are path-derived and cannot be overridden.** There is no `id`
> frontmatter key. An object's ID always comes from its file path (see
> [File format](file-format.md)). To give an object an alternate name for
> references, use `alias` instead. A stray `id:` key in frontmatter is treated
> as an undeclared field and reported as `unknown_frontmatter_key` by
> `rvn check`.

### `alias`

The `alias` field enables alternative reference resolution. Any object can have an alias without needing to declare it in the schema:

```yaml
# type/person/freya.md
---
type: person
name: Freya
alias: The Queen
---
```

Now `[[The Queen]]` resolves to `person/freya`.

Aliases are matched case-insensitively and also in slugified form (e.g., `[[the-queen]]` also works).

---

## CLI commands

```bash
# View schema
rvn schema types
rvn schema type person
rvn schema traits
rvn schema trait due

# Add to schema
rvn schema add type book --name-field title --default-path book/
rvn schema add type book --description "Books and long-form reading material"
rvn schema add trait priority --type enum --values high,medium,low
rvn schema add field person email --type string --required
rvn schema add field person email --description "Primary contact email"

# Update schema
rvn schema update type person --name-field name
rvn schema update type person --description "People and contacts"
rvn schema update trait priority --default high
rvn schema update field person email --required=true
rvn schema update field person email --description -

# Convert values/types and migrate data
rvn schema convert trait priority --type bool --map-json '{"high":true,"medium":true,"low":false}' # Preview
rvn schema convert trait priority --type bool --map-json '{"high":true,"medium":true,"low":false}' --confirm
rvn schema convert field project status --type enum --map-json '{"true":"done","false":"todo"}' --confirm

# Rename a type (updates all files)
rvn schema rename type event meeting          # Preview
rvn schema rename type event meeting --description "Meetings and calls" # Also update description
rvn schema rename type event meeting --confirm # Apply
rvn schema rename type event meeting --confirm --rename-default-path # Also rename default_path dir + move files

# Rename a field on a type (updates all downstream uses)
rvn schema rename field person email email_address          # Preview
rvn schema rename field person email email_address --confirm # Apply

# Remove from schema
rvn schema remove type old-type          # Preview
rvn schema remove type old-type --force  # Convert objects to pages, then remove
rvn schema remove trait old-trait
rvn schema remove field person nickname

# Validate
rvn schema validate
rvn check
```
