package schemasvc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/testutil"
)

func TestRemoveType_PreviewListsFilesAndDoesNotMutate(t *testing.T) {
	t.Parallel()

	vault := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		WithFile("projects/apollo.md", `---
type: project
title: Apollo
status: active
---
# Apollo
`).
		Build()

	result, err := RemoveType(schemaTestRuntime(t, vault.Path), RemoveTypeRequest{TypeName: "project"})
	if err != nil {
		t.Fatalf("RemoveType() error = %v", err)
	}
	if !result.Preview {
		t.Fatal("expected preview when objects exist and Force is false")
	}
	if len(result.Files) != 1 {
		t.Fatalf("files = %d, want 1", len(result.Files))
	}
	if result.Files[0].OldPath != "projects/apollo.md" {
		t.Fatalf("old_path = %q, want projects/apollo.md", result.Files[0].OldPath)
	}
	if result.Files[0].NewPath != "apollo.md" {
		t.Fatalf("new_path = %q, want apollo.md", result.Files[0].NewPath)
	}

	if !strings.Contains(vault.ReadFile("schema.yaml"), "project:") {
		t.Fatal("preview removed the type from schema.yaml")
	}
	if !vault.FileExists("projects/apollo.md") {
		t.Fatal("preview moved the object file")
	}
}

func TestRemoveType_ForceConvertsToPageAndRemovesTypeDir(t *testing.T) {
	t.Parallel()

	vault := testutil.NewTestVault(t).
		WithSchema(`version: 1
types:
  metric_snapshot:
    default_path: metric_snapshot/
    fields:
      title: { type: string }
      value: { type: number }
traits: {}
`).
		WithRavenYAML("directories:\n  type: type/\n  page: page/\n").
		WithFile("type/metric_snapshot/snap.md", `---
type: metric_snapshot
title: Snap
alias: snap-alias
value: 3
---
body
`).
		Build()

	result, err := RemoveType(schemaTestRuntime(t, vault.Path), RemoveTypeRequest{TypeName: "metric_snapshot", Force: true})
	if err != nil {
		t.Fatalf("RemoveType() error = %v", err)
	}
	if result.Preview {
		t.Fatal("expected apply with Force")
	}
	if !strings.Contains(vault.ReadFile("page/snap.md"), "type: page") {
		t.Fatalf("expected type: page, got:\n%s", vault.ReadFile("page/snap.md"))
	}
	if !strings.Contains(vault.ReadFile("page/snap.md"), "title: Snap") {
		t.Fatal("expected title to be kept")
	}
	if !strings.Contains(vault.ReadFile("page/snap.md"), "alias: snap-alias") {
		t.Fatal("expected alias to be kept")
	}
	if strings.Contains(vault.ReadFile("page/snap.md"), "value:") {
		t.Fatal("expected type-specific field value to be dropped")
	}
	if vault.FileExists("type/metric_snapshot/snap.md") {
		t.Fatal("expected source file to be moved")
	}
	if _, err := os.Stat(filepath.Join(vault.Path, "type/metric_snapshot")); !os.IsNotExist(err) {
		t.Fatalf("expected empty type directory to be removed, err=%v", err)
	}
	if strings.Contains(vault.ReadFile("schema.yaml"), "metric_snapshot:") {
		t.Fatal("expected type to be removed from schema.yaml")
	}
	if result.RemovedDirectory != "type/metric_snapshot/" {
		t.Fatalf("RemovedDirectory = %q, want type/metric_snapshot/", result.RemovedDirectory)
	}
}

func TestRemoveType_CollisionIsBlocked(t *testing.T) {
	t.Parallel()

	vault := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		WithFile("projects/apollo.md", `---
type: project
title: Apollo
---
`).
		WithFile("apollo.md", `---
type: page
title: Existing
---
`).
		Build()

	_, err := RemoveType(schemaTestRuntime(t, vault.Path), RemoveTypeRequest{TypeName: "project", Force: true})
	requireSchemaCode(t, err, codes.ErrDataIntegrityBlock)
	if !strings.Contains(vault.ReadFile("schema.yaml"), "project:") {
		t.Fatal("blocked removal changed schema.yaml")
	}
	if !vault.FileExists("projects/apollo.md") {
		t.Fatal("blocked removal moved the object")
	}
}
