package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/testutil"
)

func TestSchemaRemoveType_PreviewDoesNotRewriteFiles(t *testing.T) {
	v := metricSnapshotVault(t)

	beforeSchema := v.ReadFile("schema.yaml")
	beforeSnap := v.ReadFile("type/metric_snapshot/self-serve-paid-wau-2026-06-28.md")
	beforeIndex := v.ReadFile("type/note/index.md")

	res := v.RunCLI("schema", "remove", "type", "metric_snapshot")
	res.MustSucceed(t)
	if got := res.Data["preview"]; got != true {
		t.Fatalf("expected preview=true, got %v\n%s", got, res.RawJSON)
	}
	files := res.DataList("files")
	if len(files) != 1 {
		t.Fatalf("expected 1 file in preview, got %d: %s", len(files), res.RawJSON)
	}

	if got := v.ReadFile("schema.yaml"); got != beforeSchema {
		t.Fatal("preview changed schema.yaml")
	}
	if got := v.ReadFile("type/metric_snapshot/self-serve-paid-wau-2026-06-28.md"); got != beforeSnap {
		t.Fatal("preview changed the typed file")
	}
	if got := v.ReadFile("type/note/index.md"); got != beforeIndex {
		t.Fatal("preview changed inbound refs")
	}
	v.AssertDirExists("type/metric_snapshot")
}

func TestSchemaRemoveType_ForceRewritesMovesAndRemovesEmptyDir(t *testing.T) {
	v := metricSnapshotVault(t)

	res := v.RunCLI("schema", "remove", "type", "metric_snapshot", "--force")
	res.MustSucceed(t)
	if _, ok := res.Data["preview"]; ok {
		t.Fatalf("applied result should not include preview: %s", res.RawJSON)
	}
	if got := res.DataString("removed"); got != "type" {
		t.Fatalf("removed = %q, want type", got)
	}
	if got := res.DataString("name"); got != "metric_snapshot" {
		t.Fatalf("name = %q, want metric_snapshot", got)
	}
	files := res.DataList("files")
	if len(files) != 1 {
		t.Fatalf("expected 1 converted file, got %d: %s", len(files), res.RawJSON)
	}

	v.AssertFileNotContains("schema.yaml", "metric_snapshot:")
	v.AssertFileExists("page/self-serve-paid-wau-2026-06-28.md")
	v.AssertFileNotExists("type/metric_snapshot/self-serve-paid-wau-2026-06-28.md")
	v.AssertFileContains("page/self-serve-paid-wau-2026-06-28.md", "type: page")
	v.AssertFileContains("page/self-serve-paid-wau-2026-06-28.md", "title: Self-serve paid WAU")
	v.AssertFileContains("page/self-serve-paid-wau-2026-06-28.md", "alias: wau-snap")
	v.AssertFileNotContains("page/self-serve-paid-wau-2026-06-28.md", "value:")
	v.AssertFileContains("type/note/index.md", "[[self-serve-paid-wau-2026-06-28]]")
	v.AssertFileNotContains("type/note/index.md", "metric_snapshot/self-serve-paid-wau-2026-06-28")

	if v.FileExists("type/metric_snapshot") {
		t.Fatal("expected empty type directory type/metric_snapshot/ to be removed")
	}

	check := v.RunCLI("check", "page/self-serve-paid-wau-2026-06-28.md", "--issues", "unknown_type,unknown_frontmatter_key,directory_type_mismatch,non_canonical_path")
	if strings.Contains(check.RawJSON, "unknown_type") {
		t.Fatalf("converted page still has unknown_type: %s", check.RawJSON)
	}
	if strings.Contains(check.RawJSON, "unknown_frontmatter_key") {
		t.Fatalf("converted page has unknown_frontmatter_key: %s", check.RawJSON)
	}
	if strings.Contains(check.RawJSON, "directory_type_mismatch") {
		t.Fatalf("converted page has directory_type_mismatch: %s", check.RawJSON)
	}
	if strings.Contains(check.RawJSON, "non_canonical_path") {
		t.Fatalf("converted page has non_canonical_path: %s", check.RawJSON)
	}
}

func TestSchemaRemoveType_EmptyTypeAppliesWithoutForce(t *testing.T) {
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		Build()

	res := v.RunCLI("schema", "remove", "type", "project")
	res.MustSucceed(t)
	if _, ok := res.Data["preview"]; ok {
		t.Fatalf("empty type removal should apply immediately: %s", res.RawJSON)
	}
	v.AssertFileNotContains("schema.yaml", "project:")
}

func TestReclassifyUnknownTypeToPage(t *testing.T) {
	v := testutil.NewTestVault(t).
		WithSchema(`version: 1
types:
  note:
    default_path: note/
    fields:
      title: { type: string }
traits: {}
`).
		WithRavenYAML("directories:\n  type: type/\n  page: page/\n").
		WithFile("type/metric_snapshot/orphaned.md", `---
type: metric_snapshot
title: Orphaned snapshot
value: 7
---
# Orphaned
`).
		Build()

	v.RunCLI("reindex", "--full").MustSucceed(t)

	preview := v.RunCLI("reclassify", "metric_snapshot/orphaned", "page")
	preview.MustSucceed(t)
	if preview.Data["needs_confirm"] != true {
		t.Fatalf("expected needs_confirm for dropped page-unknown fields, got %s", preview.RawJSON)
	}
	v.AssertFileExists("type/metric_snapshot/orphaned.md")
	v.AssertFileNotExists("page/orphaned.md")

	res := v.RunCLI("reclassify", "metric_snapshot/orphaned", "page", "--force")
	res.MustSucceed(t)
	v.AssertFileExists("page/orphaned.md")
	v.AssertFileNotExists("type/metric_snapshot/orphaned.md")
	v.AssertFileContains("page/orphaned.md", "type: page")
	v.AssertFileContains("page/orphaned.md", "title: Orphaned snapshot")
	v.AssertFileNotContains("page/orphaned.md", "value:")
}

func TestReclassifyKnownTypeToPageStillRejected(t *testing.T) {
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		WithFile("projects/apollo.md", `---
type: project
title: Apollo
---
`).
		Build()

	res := v.RunCLI("reclassify", "projects/apollo", "page", "--force")
	res.MustFail(t, "INVALID_INPUT")
	if !strings.Contains(res.Error.Message, "built-in type") {
		t.Fatalf("expected built-in type rejection, got %s", res.RawJSON)
	}
}

func metricSnapshotVault(t *testing.T) *testutil.TestVault {
	t.Helper()
	v := testutil.NewTestVault(t).
		WithSchema(`version: 1
types:
  metric_snapshot:
    default_path: metric_snapshot/
    name_field: title
    fields:
      title:
        type: string
        required: true
      value:
        type: number
  note:
    default_path: note/
    fields:
      title: { type: string }
traits: {}
`).
		WithRavenYAML("directories:\n  type: type/\n  page: page/\n").
		WithFile("type/metric_snapshot/self-serve-paid-wau-2026-06-28.md", `---
type: metric_snapshot
title: Self-serve paid WAU
alias: wau-snap
value: 42
---

# Self-serve paid WAU
`).
		WithFile("type/note/index.md", `---
type: note
title: Index
---

See [[metric_snapshot/self-serve-paid-wau-2026-06-28]].
`).
		Build()
	v.RunCLI("reindex", "--full").MustSucceed(t)
	return v
}

func TestSchemaRemoveType_LeavesTypeDirWhenNotEmpty(t *testing.T) {
	v := metricSnapshotVault(t)
	extra := filepath.Join(v.Path, "type/metric_snapshot/keep.txt")
	if err := os.WriteFile(extra, []byte("not markdown\n"), 0o644); err != nil {
		t.Fatalf("write extra file: %v", err)
	}

	v.RunCLI("schema", "remove", "type", "metric_snapshot", "--force").MustSucceed(t)
	v.AssertFileExists("type/metric_snapshot/keep.txt")
}
