package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesModeHidesRvn(t *testing.T) {
	t.Parallel()
	tools := Toolset{Mode: ModeFiles, VaultPath: t.TempDir()}
	for _, spec := range tools.Specs() {
		if strings.HasPrefix(spec.Name, "rvn_") {
			t.Fatalf("files mode exposed %s", spec.Name)
		}
	}
	if _, err := tools.Call("rvn_query", map[string]any{"query": "type:person"}); err == nil {
		t.Fatal("expected rvn to be unavailable")
	}
}

func TestKeywordModeExposesRvn(t *testing.T) {
	t.Parallel()
	tools := Toolset{Mode: ModeKeyword, VaultPath: t.TempDir()}
	found := false
	for _, spec := range tools.Specs() {
		if spec.Name == "rvn_search" {
			found = true
			if !strings.Contains(spec.Description, "keyword") {
				t.Fatalf("keyword search help = %q", spec.Description)
			}
		}
	}
	if !found {
		t.Fatal("keyword mode missing rvn_search")
	}
}

func TestToolPathEscape(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte("hello harbor\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tools := Toolset{Mode: ModeFiles, VaultPath: dir}
	if _, err := tools.Call("read_file", map[string]any{"path": "../secret"}); err == nil {
		t.Fatal("expected path escape to fail")
	}
	got, err := tools.Call("grep", map[string]any{"pattern": "harbor"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "note.md") {
		t.Fatalf("grep = %q", got)
	}
}
