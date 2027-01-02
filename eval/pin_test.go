package eval

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRvnPinIgnoresHostDefaultVault(t *testing.T) {
	root := repoRoot(t)
	rvn := buildTestRvn(t, root)
	hostHome := t.TempDir()
	hostVault := filepath.Join(t.TempDir(), "host-vault")
	initHostVault(t, rvn, hostHome, hostVault, 3)

	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(hostHome, ".config"))

	unpinned := exec.Command(rvn, "query", "type:person", "--count-only", "--json")
	unpinned.Env = os.Environ()
	out, err := unpinned.CombinedOutput()
	if err != nil {
		t.Fatalf("unpinned query: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), `"total":3`) && !strings.Contains(string(out), `"total": 3`) {
		t.Fatalf("host vault was not the default; query = %s", out)
	}

	agent := writeAgentScript(t, `import json, os, subprocess
rvn = os.environ["EVAL_RVN"]
raw = subprocess.check_output([rvn, "query", "type:person", "--count-only", "--json"], text=True)
data = json.loads(raw)
total = data.get("data", {}).get("total", data.get("total"))
print(json.dumps({"answer": str(total), "sources": [], "abstain": False}))
`)
	opts := filesRunOptions(t, root, filepath.Join(t.TempDir(), "report.jsonl"), agent, io.Discard)
	opts.Modes = []string{ModeKeyword}
	opts.RvnPath = rvn
	records, err := Run(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 45 {
		t.Fatalf("records = %d, want 45", len(records))
	}
	for _, rec := range records {
		if rec.Error != "" {
			t.Fatalf("case %s: %s", rec.CaseID, rec.Error)
		}
		if rec.CaseID == "structured-person-count" && rec.Answer != "14" {
			t.Fatalf("person count = %q, want 14 from the temp vault", rec.Answer)
		}
	}
}

func TestRvnPinRejectsForeignVaultPath(t *testing.T) {
	root := repoRoot(t)
	rvn := buildTestRvn(t, root)
	work := t.TempDir()
	vault := filepath.Join(work, "vault")
	if err := CopyVault(filepath.Join(root, "eval", "vault"), vault); err != nil {
		t.Fatal(err)
	}
	pinBin, err := buildRvnPin(work)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := setupVaultPin(work, rvn, vault, pinBin)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	cmd := exec.Command(pin.wrapper, "query", "type:person", "--vault-path", other, "--json")
	cmd.Env = pin.env
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected foreign vault path to fail, got %s", out)
	}
	if !strings.Contains(string(out), "pinned to the evaluation vault") {
		t.Fatalf("reject message = %s", out)
	}
}

func TestVaultCurrentPathParse(t *testing.T) {
	t.Parallel()
	got, err := vaultPathFromCurrent([]byte(`{"ok":true,"data":{"current_vault":{"name":"eval","path":"/tmp/eval-vault"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got != "/tmp/eval-vault" {
		t.Fatalf("path = %q", got)
	}
}

func buildTestRvn(t *testing.T, root string) string {
	t.Helper()
	name := "rvn"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", out, "./cmd/rvn")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build rvn: %v\n%s", err, output)
	}
	return out
}

func initHostVault(t *testing.T, rvn, home, vault string, people int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(home, ".config", "raven"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(rvn, "init", vault, "--json")
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init host vault: %v\n%s", err, out)
	}
	for i := 0; i < people; i++ {
		path := filepath.Join(vault, "person", "host-"+string(rune('a'+i))+".md")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		body := "---\ntype: person\nname: Host Person\n---\n# Host\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reindex := exec.Command(rvn, "reindex", "--vault-path", vault, "--json")
	reindex.Env = cmd.Env
	if out, err := reindex.CombinedOutput(); err != nil {
		t.Fatalf("reindex host vault: %v\n%s", err, out)
	}
}
