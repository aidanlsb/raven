package traitsvc

import (
	"errors"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/reindexsvc"
	"github.com/aidanlsb/raven/internal/schema"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/testutil"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

func updateTestSchema() string {
	return `version: 1
types:
  project:
    default_path: projects/
    name_field: title
    fields:
      title:
        type: string
        required: true
traits:
  due:
    type: date
  priority:
    type: enum
    values: [low, medium, high]
  todo:
    type: enum
    values: [open, done]
  highlight:
    type: bool
`
}

func TestResolveTraitIDs(t *testing.T) {
	t.Parallel()
	db, err := index.OpenInMemory()
	if err != nil {
		t.Fatalf("failed to open in-memory db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.DB().Exec(`
		INSERT INTO objects (id, file_path, type, line_start, fields) VALUES
			('page/task-list', 'notes/tasks.md', 'page', 1, '{}')
	`)
	if err != nil {
		t.Fatalf("failed to seed object: %v", err)
	}
	_, err = db.DB().Exec(`
		INSERT INTO traits (id, trait_type, value, content, file_path, line_number, parent_object_id) VALUES
			('notes/tasks.md:trait:0', 'todo', 'open', 'Task A', 'notes/tasks.md', 1, 'page/task-list')
	`)
	if err != nil {
		t.Fatalf("failed to seed trait: %v", err)
	}

	traits, skipped, err := ResolveTraitIDs(db, []string{
		"bad-id",
		"notes/missing.md:trait:0",
		"notes/tasks.md:trait:0",
	})
	if err != nil {
		t.Fatalf("ResolveTraitIDs returned error: %v", err)
	}

	if len(traits) != 1 || traits[0].ID != "notes/tasks.md:trait:0" {
		t.Fatalf("unexpected resolved traits: %#v", traits)
	}
	if len(skipped) != 2 {
		t.Fatalf("expected 2 skipped ids, got %d (%#v)", len(skipped), skipped)
	}
	if skipped[0].Reason != "invalid trait ID format" {
		t.Fatalf("unexpected first skip reason: %q", skipped[0].Reason)
	}
	if !strings.Contains(skipped[1].Reason, "trait not found") {
		t.Fatalf("unexpected second skip reason: %q", skipped[1].Reason)
	}
}

func TestResolvedAndValidatedTraitValueValidationError(t *testing.T) {
	t.Parallel()
	sch := schema.New()
	sch.Traits["priority"] = &schema.TraitDefinition{
		Type:   schema.FieldTypeEnum,
		Values: []string{"high", "low"},
	}

	_, err := resolvedAndValidatedTraitValue("medium", "priority", sch.Traits["priority"], sch)
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	var valueErr *ValueValidationError
	if !errors.As(err, &valueErr) {
		t.Fatalf("expected ValueValidationError, got %T: %v", err, err)
	}
	if valueErr.TraitType != "priority" {
		t.Fatalf("trait type = %q, want %q", valueErr.TraitType, "priority")
	}
	if !strings.Contains(valueErr.Suggestion(), "@priority") {
		t.Fatalf("unexpected suggestion: %q", valueErr.Suggestion())
	}
}

func TestResolvedAndValidatedTraitValueOmitsBoolean(t *testing.T) {
	t.Parallel()
	def := &schema.TraitDefinition{Type: schema.FieldTypeBool}
	got, err := resolvedAndValidatedTraitValue("", "highlight", def, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Fatalf("value = %q, want empty", got)
	}
}

func TestResolvedAndValidatedTraitValueRequiresNonBoolean(t *testing.T) {
	t.Parallel()
	def := &schema.TraitDefinition{Type: schema.FieldTypeDate}
	_, err := resolvedAndValidatedTraitValue("", "due", def, nil)
	if err == nil {
		t.Fatal("expected validation error")
	}
	var valueErr *ValueValidationError
	if !errors.As(err, &valueErr) {
		t.Fatalf("expected ValueValidationError, got %T: %v", err, err)
	}
}

func TestUpdateTraitIDReplaceAndAdd(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "notes/tasks.md", `---
type: page
---
# Tasks

- [ ] First @todo(open)
- [ ] Second @todo(open)
`)

	replace, err := Update(rt, UpdateRequest{
		Refs:      []string{"notes/tasks.md:trait:0"},
		TraitName: "todo",
		Value:     "done",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if replace.Summary == nil || replace.Summary.Modified != 1 {
		t.Fatalf("replace summary = %#v", replace.Summary)
	}
	if got := v.ReadFile("notes/tasks.md"); !strings.Contains(got, "@todo(done)") {
		t.Fatalf("expected replaced todo, got:\n%s", got)
	}
	if replace.Summary.Results[0].ID != "notes/tasks.md:trait:0" {
		t.Fatalf("trait id = %q", replace.Summary.Results[0].ID)
	}

	add, err := Update(rt, UpdateRequest{
		Refs:      []string{"notes/tasks.md:trait:1"},
		TraitName: "due",
		Value:     "2026-12-10",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if add.Summary == nil || add.Summary.Modified != 1 {
		t.Fatalf("add summary = %#v", add.Summary)
	}
	got := v.ReadFile("notes/tasks.md")
	if !strings.Contains(got, "@todo(open) @due(2026-12-10)") {
		t.Fatalf("expected appended due on second line, got:\n%s", got)
	}
}

func TestUpdateValuelessTrait(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "notes/tasks.md", `---
type: page
---
A note.
`)

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"notes/tasks"},
		TraitName: "highlight",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Summary == nil || result.Summary.Modified != 1 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	got := v.ReadFile("notes/tasks.md")
	if !strings.Contains(got, "@highlight") {
		t.Fatalf("expected valueless @highlight, got:\n%s", got)
	}
	if strings.Contains(got, "@highlight(") {
		t.Fatalf("did not expect parentheses on valueless trait:\n%s", got)
	}
}

func TestUpdateFileObjectWithNoBody(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "projects/empty.md", `---
type: project
title: Empty
---
`)

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/empty"},
		TraitName: "priority",
		Value:     "high",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Summary == nil || result.Summary.Modified != 1 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	got := v.ReadFile("projects/empty.md")
	if !strings.Contains(got, "---\n@priority(high)\n") && !strings.Contains(got, "---\r\n@priority(high)") {
		if !strings.HasSuffix(strings.TrimSpace(got), "@priority(high)") {
			t.Fatalf("expected trait below frontmatter, got:\n%s", got)
		}
	}
	fm, err := parser.ParseFrontmatter(got)
	if err != nil {
		t.Fatalf("parse frontmatter: %v", err)
	}
	lines := strings.Split(got, "\n")
	if fm == nil || fm.EndLine >= len(lines) || strings.TrimSpace(lines[fm.EndLine]) != "@priority(high)" {
		t.Fatalf("trait should be immediately below frontmatter, got:\n%s", got)
	}
}

func TestUpdateSectionWithChildHeadingsNoDirectContent(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "projects/raven.md", `---
type: project
title: Raven
---
# Raven

## Launch

### Checklist

- ship it
`)

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/raven#launch"},
		TraitName: "due",
		Value:     "2026-12-10",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Summary == nil || result.Summary.Modified != 1 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	got := v.ReadFile("projects/raven.md")
	if !strings.Contains(got, "## Launch\n@due(2026-12-10)\n") {
		t.Fatalf("expected trait immediately below heading, got:\n%s", got)
	}
	if strings.Contains(got, "## Launch @due") {
		t.Fatal("trait must not be on the heading line")
	}
	dueIdx := strings.Index(got, "@due(2026-12-10)")
	childIdx := strings.Index(got, "### Checklist")
	if dueIdx < 0 || childIdx < 0 || dueIdx > childIdx {
		t.Fatalf("trait should sit before the child heading, got:\n%s", got)
	}
}

func TestUpdateExistingTraitOnlyFirstLine(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "projects/raven.md", `---
type: project
title: Raven
---
# Raven

## Launch

@priority(high)

Body text.
`)

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/raven#launch"},
		TraitName: "due",
		Value:     "2026-12-10",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Summary == nil || result.Summary.Modified != 1 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	got := v.ReadFile("projects/raven.md")
	if !strings.Contains(got, "@priority(high) @due(2026-12-10)") {
		t.Fatalf("expected trait appended to first trait-only line, got:\n%s", got)
	}
}

func TestUpdateEmbeddedFileObject(t *testing.T) {
	t.Parallel()
	// Raven indexes one object per file. Object-ID placement uses that file
	// object's body (below frontmatter, before the first heading).
	v, rt := setupUpdateVault(t, "projects/nested.md", `---
type: project
title: Nested
---
Intro paragraph.

## Child

Section body.
`)

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/nested"},
		TraitName: "priority",
		Value:     "high",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Summary == nil || result.Summary.Modified != 1 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	got := v.ReadFile("projects/nested.md")
	if !strings.Contains(got, "---\n@priority(high)\nIntro paragraph.") {
		t.Fatalf("expected trait at top of object body, got:\n%s", got)
	}
	if strings.Contains(got, "## Child\n@priority") {
		t.Fatal("object update must not place the trait in a child section")
	}
}

func TestUpdateDuplicateElsewhereError(t *testing.T) {
	t.Parallel()
	_, rt := setupUpdateVault(t, "projects/raven.md", `---
type: project
title: Raven
---
Intro.

@due(2026-01-01)

More body.
`)

	_, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/raven"},
		TraitName: "due",
		Value:     "2026-12-10",
		Confirm:   true,
	})
	if err == nil {
		t.Fatal("expected TRAIT_EXISTS")
	}
	svcErr, ok := svcerr.AsError(err)
	if !ok || svcErr.Code != codes.ErrTraitExists {
		t.Fatalf("error = %v, want TRAIT_EXISTS", err)
	}
	ids := existingTraitIDs(t, svcErr)
	if len(ids) != 1 || ids[0] == "" {
		t.Fatalf("expected one existing_trait_ids entry: %#v", svcErr.Details)
	}
	if _, ok := svcErr.Details["existing_trait_id"]; ok {
		t.Fatalf("singular existing_trait_id must not be present: %#v", svcErr.Details)
	}
	if !strings.Contains(err.Error(), ids[0]) {
		t.Fatalf("error %q should include existing trait id %q", err, ids[0])
	}
}

func TestUpdateDuplicateMultipleError(t *testing.T) {
	t.Parallel()
	_, rt := setupUpdateVault(t, "projects/raven.md", `---
type: project
title: Raven
---
Intro.

@todo(open)

@todo(open)

@todo(open)
`)

	_, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/raven"},
		TraitName: "todo",
		Value:     "done",
		Confirm:   true,
	})
	if err == nil {
		t.Fatal("expected TRAIT_EXISTS")
	}
	svcErr, ok := svcerr.AsError(err)
	if !ok || svcErr.Code != codes.ErrTraitExists {
		t.Fatalf("error = %v, want TRAIT_EXISTS", err)
	}
	ids := existingTraitIDs(t, svcErr)
	wantIDs := []string{
		"projects/raven.md:trait:0",
		"projects/raven.md:trait:1",
		"projects/raven.md:trait:2",
	}
	if len(ids) != len(wantIDs) {
		t.Fatalf("existing_trait_ids = %#v, want %v", ids, wantIDs)
	}
	for i, want := range wantIDs {
		if ids[i] != want {
			t.Fatalf("existing_trait_ids = %#v, want %v", ids, wantIDs)
		}
	}
	if _, ok := svcErr.Details["existing_trait_id"]; ok {
		t.Fatalf("singular existing_trait_id must not be present: %#v", svcErr.Details)
	}
	if !strings.Contains(err.Error(), "already exists 3 times:") {
		t.Fatalf("error %q should report 3 matches", err)
	}
	for _, id := range ids {
		if !strings.Contains(err.Error(), id) {
			t.Fatalf("error %q should include %q", err, id)
		}
	}
	if !strings.Contains(svcErr.Suggestion, "rvn update --stdin todo <value> --confirm") {
		t.Fatalf("suggestion %q should mention bulk update by trait ID", svcErr.Suggestion)
	}
}

func existingTraitIDs(t *testing.T, svcErr *svcerr.Error) []string {
	t.Helper()
	raw, ok := svcErr.Details["existing_trait_ids"]
	if !ok {
		t.Fatalf("expected existing_trait_ids in details: %#v", svcErr.Details)
	}
	ids, ok := raw.([]string)
	if !ok {
		t.Fatalf("existing_trait_ids = %#v, want []string", raw)
	}
	return ids
}

func TestUpdateUnknownTrait(t *testing.T) {
	t.Parallel()
	_, rt := setupUpdateVault(t, "projects/raven.md", `---
type: project
title: Raven
---
Body.
`)

	_, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/raven"},
		TraitName: "bogus",
		Value:     "x",
		Confirm:   true,
	})
	if err == nil {
		t.Fatal("expected TRAIT_NOT_FOUND")
	}
	svcErr, ok := svcerr.AsError(err)
	if !ok || svcErr.Code != codes.ErrTraitNotFound {
		t.Fatalf("error = %v, want TRAIT_NOT_FOUND", err)
	}
}

func TestUpdateDryRunDoesNotWrite(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "projects/raven.md", `---
type: project
title: Raven
---
Body.
`)
	before := v.ReadFile("projects/raven.md")

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/raven"},
		TraitName: "priority",
		Value:     "high",
		Confirm:   false,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Preview == nil || len(result.Preview.Items) != 1 {
		t.Fatalf("preview = %#v", result.Preview)
	}
	if result.Preview.Items[0].ID == "" {
		t.Fatal("preview item missing trait id")
	}
	if !result.Preview.Items[0].Added {
		t.Fatal("expected added=true for a new trait")
	}
	if v.ReadFile("projects/raven.md") != before {
		t.Fatal("dry-run mutated the file")
	}
}

func TestUpdatePreviewReplaceNotAdded(t *testing.T) {
	t.Parallel()
	_, rt := setupUpdateVault(t, "notes/tasks.md", `---
type: page
---
# Tasks

- [ ] First @todo(open)
`)

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"notes/tasks.md:trait:0"},
		TraitName: "todo",
		Value:     "done",
		Confirm:   false,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Preview == nil || len(result.Preview.Items) != 1 {
		t.Fatalf("preview = %#v", result.Preview)
	}
	item := result.Preview.Items[0]
	if item.Added {
		t.Fatal("expected added=false when replacing an existing trait")
	}
	if item.OldValue != "open" || item.NewValue != "done" {
		t.Fatalf("preview values = %#v", item)
	}
}

func TestUpdateReplaceOnTraitOnlyLine(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "projects/raven.md", `---
type: project
title: Raven
---
@priority(low)
Body.
`)

	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"projects/raven"},
		TraitName: "priority",
		Value:     "high",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result.Summary == nil || result.Summary.Modified != 1 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	got := v.ReadFile("projects/raven.md")
	if strings.Count(got, "@priority") != 1 || !strings.Contains(got, "@priority(high)") {
		t.Fatalf("expected single replaced priority, got:\n%s", got)
	}
}

func setupUpdateVault(t *testing.T, relPath, content string) (*testutil.TestVault, *vaultruntime.Runtime) {
	t.Helper()
	v := testutil.NewTestVault(t).
		WithSchema(updateTestSchema()).
		WithFile(relPath, content).
		Build()
	rt := testutil.NewVaultRuntime(t, v.Path, vaultruntime.Options{RequireSchema: true})
	if _, err := reindexsvc.Run(rt, reindexsvc.RunRequest{Full: true}); err != nil {
		t.Fatalf("reindex: %v", err)
	}
	if err := rt.OpenDB(); err != nil {
		t.Fatalf("open db: %v", err)
	}
	return v, rt
}

func TestUpdateLineRefReplaceAndAdd(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "notes/tasks.md", `---
type: page
---
# Tasks

- [ ] First @todo(open)
- [ ] Second @todo(open)
`)

	replace, err := Update(rt, UpdateRequest{
		Refs:      []string{"notes/tasks.md:6"},
		TraitName: "todo",
		Value:     "done",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if replace.Summary == nil || replace.Summary.Modified != 1 {
		t.Fatalf("replace summary = %#v", replace.Summary)
	}
	if got := v.ReadFile("notes/tasks.md"); !strings.Contains(got, "@todo(done)") {
		t.Fatalf("expected replaced todo, got:\n%s", got)
	}

	add, err := Update(rt, UpdateRequest{
		Refs:      []string{"notes/tasks.md:7"},
		TraitName: "due",
		Value:     "2026-12-10",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if add.Summary == nil || add.Summary.Modified != 1 {
		t.Fatalf("add summary = %#v", add.Summary)
	}
	got := v.ReadFile("notes/tasks.md")
	if !strings.Contains(got, "@todo(open) @due(2026-12-10)") {
		t.Fatalf("expected appended due, got:\n%s", got)
	}
	if add.Summary.Results[0].ID == "" {
		t.Fatal("expected trait id of the set trait")
	}
}

func TestUpdateLineRefRejectsInvalidTargets(t *testing.T) {
	t.Parallel()
	content := "---\ntype: page\n---\n# Tasks\n\n- item\n\n```\ncode\n```\n"
	_, rt := setupUpdateVault(t, "notes/tasks.md", content)

	tests := []struct {
		ref    string
		reason string
	}{
		{ref: "notes/tasks.md:99", reason: lineReasonOutOfRange},
		{ref: "notes/tasks.md:2", reason: lineReasonFrontmatter},
		{ref: "notes/tasks.md:4", reason: lineReasonHeading},
		{ref: "notes/tasks.md:5", reason: lineReasonBlank},
		{ref: "notes/tasks.md:9", reason: lineReasonFencedCode},
	}
	for _, tt := range tests {
		t.Run(tt.reason, func(t *testing.T) {
			_, err := Update(rt, UpdateRequest{
				Refs:      []string{tt.ref},
				TraitName: "priority",
				Value:     "high",
				Confirm:   true,
			})
			if err == nil {
				t.Fatal("expected INVALID_LINE")
			}
			svcErr, ok := svcerr.AsError(err)
			if !ok || svcErr.Code != codes.ErrInvalidLine {
				t.Fatalf("error = %v, want INVALID_LINE", err)
			}
			if got, _ := svcErr.Details["reason"].(string); got != tt.reason {
				t.Fatalf("reason = %q, want %q (%v)", got, tt.reason, err)
			}
		})
	}
}

func TestUpdateLineRefDoesNotParseTraitID(t *testing.T) {
	t.Parallel()
	v, rt := setupUpdateVault(t, "notes/tasks.md", `---
type: page
---
# Tasks

- [ ] First @todo(open)
`)
	result, err := Update(rt, UpdateRequest{
		Refs:      []string{"notes/tasks.md:trait:0"},
		TraitName: "todo",
		Value:     "done",
		Confirm:   true,
	})
	if err != nil {
		t.Fatalf("trait id update: %v", err)
	}
	if result.Summary == nil || result.Summary.Modified != 1 {
		t.Fatalf("summary = %#v", result.Summary)
	}
	if got := v.ReadFile("notes/tasks.md"); !strings.Contains(got, "@todo(done)") {
		t.Fatalf("expected trait-id path, got:\n%s", got)
	}
}

func TestSplitTraitID(t *testing.T) {
	t.Parallel()
	file, n, ok := splitTraitID("daily/2026-12-06.md:trait:0")
	if !ok || file != "daily/2026-12-06.md" || n != 0 {
		t.Fatalf("got %q %d %v", file, n, ok)
	}
	if isTraitID("projects/raven#launch") {
		t.Fatal("section id must not parse as trait id")
	}
	if isTraitID("projects/raven") {
		t.Fatal("object id must not parse as trait id")
	}
}

func TestSetupUpdateVaultIndexesFile(t *testing.T) {
	t.Parallel()
	_, rt := setupUpdateVault(t, "notes/tasks.md", "- @todo(open) item\n")
	trait, err := rt.DB.GetTrait("notes/tasks.md:trait:0")
	if err != nil {
		t.Fatalf("GetTrait: %v", err)
	}
	if trait == nil {
		t.Fatal("expected indexed trait")
	}
}
