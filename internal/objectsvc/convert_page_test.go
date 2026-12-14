package objectsvc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/config"
	"github.com/aidanlsb/raven/internal/svcerr"
)

func TestConvertToPageRewritesMovesAndDropsUnknownFields(t *testing.T) {
	t.Parallel()

	vaultPath := t.TempDir()
	writeTestSchema(t, vaultPath, `
types:
  metric_snapshot:
    default_path: metric_snapshot/
    fields:
      title:
        type: string
      value:
        type: number
traits: {}
`)
	rt := testRuntime(t, vaultPath)
	rt.VaultCfg.Directories = &config.DirectoriesConfig{
		Object: "type/",
		Page:   "page/",
	}

	sourcePath := filepath.Join(vaultPath, "type/metric_snapshot/snap.md")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(sourcePath, []byte("---\ntype: metric_snapshot\ntitle: Snap\nalias: snap-alias\nvalue: 3\n---\nbody\n"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	preview, err := ConvertToPage(rt, ConvertToPageRequest{
		ObjectID: "metric_snapshot/snap",
		FilePath: sourcePath,
		Preview:  true,
	})
	if err != nil {
		t.Fatalf("ConvertToPage(preview) error = %v", err)
	}
	if !preview.Moved || preview.NewPath != "page/snap.md" {
		t.Fatalf("preview dest = %#v, want moved to page/snap.md", preview)
	}
	if _, err := os.Stat(sourcePath); err != nil {
		t.Fatalf("preview removed source: %v", err)
	}

	result, err := ConvertToPage(rt, ConvertToPageRequest{
		ObjectID: "metric_snapshot/snap",
		FilePath: sourcePath,
	})
	if err != nil {
		t.Fatalf("ConvertToPage() error = %v", err)
	}
	if result.NewPath != "page/snap.md" {
		t.Fatalf("NewPath = %q, want page/snap.md", result.NewPath)
	}

	content, err := os.ReadFile(filepath.Join(vaultPath, "page/snap.md"))
	if err != nil {
		t.Fatalf("read dest: %v", err)
	}
	got := string(content)
	if !strings.Contains(got, "type: page") {
		t.Fatalf("expected type: page, got:\n%s", got)
	}
	if !strings.Contains(got, "title: Snap") || !strings.Contains(got, "alias: snap-alias") {
		t.Fatalf("expected title and alias kept, got:\n%s", got)
	}
	if strings.Contains(got, "value:") {
		t.Fatalf("expected value dropped, got:\n%s", got)
	}
	if _, err := os.Stat(sourcePath); !os.IsNotExist(err) {
		t.Fatalf("expected source removed, err=%v", err)
	}
}

func TestReclassifyUnknownTypeToPage(t *testing.T) {
	t.Parallel()

	vaultPath := t.TempDir()
	writeTestSchema(t, vaultPath, `
types:
  note:
    default_path: note/
    fields:
      title:
        type: string
traits: {}
`)
	rt := testRuntime(t, vaultPath)
	rt.VaultCfg.Directories = &config.DirectoriesConfig{
		Object: "type/",
		Page:   "page/",
	}

	sourcePath := filepath.Join(vaultPath, "type/metric_snapshot/orphaned.md")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(sourcePath, []byte("---\ntype: metric_snapshot\ntitle: Orphaned\nvalue: 7\n---\n"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	blocked, err := reclassify(rt, reclassifyRequest{
		ObjectID:    "metric_snapshot/orphaned",
		FilePath:    sourcePath,
		NewTypeName: "page",
	})
	if err != nil {
		t.Fatalf("reclassify() error = %v", err)
	}
	if !blocked.NeedsConfirm {
		t.Fatalf("expected needs_confirm for dropped fields, got %#v", blocked)
	}

	result, err := reclassify(rt, reclassifyRequest{
		ObjectID:    "metric_snapshot/orphaned",
		FilePath:    sourcePath,
		NewTypeName: "page",
		Force:       true,
		UpdateRefs:  true,
	})
	if err != nil {
		t.Fatalf("reclassify() error = %v", err)
	}
	if result.NewPath != "page/orphaned.md" {
		t.Fatalf("NewPath = %q, want page/orphaned.md", result.NewPath)
	}
}

func TestReclassifyKnownTypeToPageRejected(t *testing.T) {
	t.Parallel()

	vaultPath := t.TempDir()
	writeTestSchema(t, vaultPath, `
types:
  note:
    default_path: notes/
    fields: {}
traits: {}
`)
	rt := testRuntime(t, vaultPath)
	sourcePath := filepath.Join(vaultPath, "notes/my-note.md")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(sourcePath, []byte("---\ntype: note\ntitle: My Note\n---\n"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	_, err := reclassify(rt, reclassifyRequest{
		ObjectID:    "notes/my-note",
		FilePath:    sourcePath,
		NewTypeName: "page",
		Force:       true,
	})
	if err == nil {
		t.Fatal("expected reclassify to page to fail for a known type")
	}
	var svcErr *svcerr.Error
	if !errors.As(err, &svcErr) {
		t.Fatalf("error = %T %v, want *svcerr.Error", err, err)
	}
	if svcErr.Code != codes.ErrInvalidInput {
		t.Fatalf("error code = %s, want %s", svcErr.Code, codes.ErrInvalidInput)
	}
}
