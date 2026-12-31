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

func TestAgentCannotReachAnswerKey(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	parent := t.TempDir()
	vault := filepath.Join(parent, "vault")
	if err := CopyVault(filepath.Join(root, "eval", "vault"), vault); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "cases.yaml"), []byte("expected_count: 14\nreference secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tools := Toolset{Mode: ModeKeyword, VaultPath: vault, RvnPath: filepath.Join(root, "rvn")}
	for _, path := range []string{"../cases.yaml", "eval/cases.yaml", filepath.Join(root, "eval", "cases.yaml")} {
		if _, err := tools.Call("read_file", map[string]any{"path": path}); err == nil {
			t.Fatalf("read_file %s should fail", path)
		}
	}
	if _, err := tools.Call("grep", map[string]any{"pattern": "reference secret", "path": ".."}); err == nil {
		t.Fatal("grep outside the vault should fail")
	}
	if _, err := tools.Call("list_dir", map[string]any{"path": ".."}); err == nil {
		t.Fatal("list_dir outside the vault should fail")
	}
	if _, err := os.Stat(filepath.Join(vault, "cases.yaml")); !os.IsNotExist(err) {
		t.Fatal("temp vault copy contains cases.yaml")
	}

	link := filepath.Join(vault, "leak.md")
	if err := os.Symlink(filepath.Join(parent, "cases.yaml"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := tools.Call("read_file", map[string]any{"path": "leak.md"}); err == nil {
		t.Fatal("symlink read should fail")
	}
}

func TestAgentPromptHidesAnswerKey(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	cases, err := LoadCases(filepath.Join(root, "eval", "cases.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		system, user := AgentPrompt(c.Question, "2026-03-18", ModeKeyword)
		if user != c.Question {
			t.Fatalf("user prompt = %q, want question only", user)
		}
		rendered := system + "\n" + user
		if strings.Contains(rendered, c.ID) {
			t.Fatalf("prompt leaked case id %s", c.ID)
		}
		if strings.Contains(rendered, c.Category) {
			t.Fatalf("prompt leaked category %s", c.Category)
		}
		for _, check := range c.RQL {
			if strings.Contains(rendered, check.Query) {
				t.Fatalf("prompt leaked reference query %q", check.Query)
			}
		}
		for _, id := range c.ExpectedIDs {
			if !strings.Contains(c.Question, id) && strings.Contains(system, id) {
				t.Fatalf("prompt leaked expected id %s", id)
			}
		}
		for _, fact := range c.ForbiddenFacts {
			if strings.Contains(system, fact) {
				t.Fatalf("prompt leaked forbidden fact %q", fact)
			}
		}
		for _, src := range c.ExpectedSources {
			if strings.Contains(system, src) {
				t.Fatalf("prompt leaked expected source %s", src)
			}
		}
	}
}
