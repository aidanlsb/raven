package eval

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRunRejectsUnknownMode(t *testing.T) {
	root := repoRoot(t)
	opts := filesRunOptions(t, root, filepath.Join(t.TempDir(), "report.jsonl"), abstainAgentCmd(t), io.Discard)
	opts.Modes = []string{"semantic"}
	if _, err := Run(opts); err == nil {
		t.Fatal("expected unknown mode to fail")
	}
}

func TestRunWritesReportIncrementally(t *testing.T) {
	root := repoRoot(t)
	out := filepath.Join(t.TempDir(), "report.jsonl")
	var progress bytes.Buffer
	opts := filesRunOptions(t, root, out, abstainAgentCmd(t), &progress)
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
	}
	got, err := ReadJSONL(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 45 {
		t.Fatalf("report rows = %d, want 45", len(got))
	}
	sum := Summarize(got)
	if len(sum.Modes) != 1 || sum.Modes[0].Cases != 45 {
		t.Fatalf("summary from file = %+v", sum)
	}
	lines := strings.Split(strings.TrimSpace(progress.String()), "\n")
	if len(lines) != 45 {
		t.Fatalf("progress lines = %d, want 45\n%s", len(lines), progress.String())
	}
	if !strings.HasPrefix(lines[0], "files ") || !strings.Contains(lines[0], " 1/45 ") {
		t.Fatalf("first progress = %q", lines[0])
	}
}

func TestRunResumeSkipsCompletedCases(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "report.jsonl")
	logPath := filepath.Join(dir, "asked.txt")
	opts := filesRunOptions(t, root, out, loggingAbstainAgentCmd(t, logPath), io.Discard)
	firstRecords, err := Run(opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range firstRecords {
		if rec.Error != "" {
			t.Fatalf("case %s: %s", rec.CaseID, rec.Error)
		}
	}
	first, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(first), "\n"); n != 45 {
		t.Fatalf("first run asked %d questions, want 45", n)
	}

	if err := os.WriteFile(logPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Resume = true
	var progress bytes.Buffer
	opts.Progress = &progress
	records, err := Run(opts)
	if err != nil {
		t.Fatal(err)
	}
	asked, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(asked)) != "" {
		t.Fatalf("resume re-asked questions:\n%s", asked)
	}
	got, err := ReadJSONL(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 45 || len(records) != 45 {
		t.Fatalf("resume rows = %d records = %d, want 45", len(got), len(records))
	}
	if !strings.Contains(progress.String(), " skip ") {
		t.Fatalf("resume progress = %s", progress.String())
	}
}

func TestKilledRunKeepsCompletedRows(t *testing.T) {
	if os.Getenv("EVAL_HELPER_RUN") == "1" {
		runHelperEval(t)
		return
	}
	root := repoRoot(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "report.jsonl")
	cmd := exec.Command(os.Args[0], "-test.run=^TestKilledRunKeepsCompletedRows$", "-test.v")
	cmd.Env = append(os.Environ(),
		"EVAL_HELPER_RUN=1",
		"EVAL_HELPER_ROOT="+root,
		"EVAL_HELPER_OUT="+out,
		"EVAL_HELPER_AGENT="+slowAbstainAgentCmd(t),
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		recs, err := ReadJSONL(out)
		if err == nil && len(recs) >= 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	got, err := ReadJSONL(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 1 {
		t.Fatal("killed run left no completed rows")
	}
	if got[0].CaseID == "" || got[0].Mode != ModeFiles {
		t.Fatalf("first row = %+v", got[0])
	}
}

func runHelperEval(t *testing.T) {
	t.Helper()
	root := os.Getenv("EVAL_HELPER_ROOT")
	opts := filesRunOptions(t, root, os.Getenv("EVAL_HELPER_OUT"), os.Getenv("EVAL_HELPER_AGENT"), io.Discard)
	if _, err := Run(opts); err != nil {
		t.Fatal(err)
	}
}

func filesRunOptions(t *testing.T, root, out, agent string, progress io.Writer) Options {
	t.Helper()
	return Options{
		RepoRoot:          root,
		VaultSrc:          filepath.Join(root, "eval", "vault"),
		CasesPath:         filepath.Join(root, "eval", "cases.yaml"),
		ReferenceDatePath: filepath.Join(root, "eval", "REFERENCE_DATE"),
		OutPath:           out,
		Modes:             []string{ModeFiles},
		ExternalCmd:       agent,
		GitSHA:            "test",
		Model:             "test",
		Progress:          progress,
	}
}

func abstainAgentCmd(t *testing.T) string {
	t.Helper()
	return writeAgentScript(t, `import json
print(json.dumps({"answer":"","sources":[],"abstain":True}))
`)
}

func loggingAbstainAgentCmd(t *testing.T, logPath string) string {
	t.Helper()
	return writeAgentScript(t, fmt.Sprintf(`import json
with open(%q, "a", encoding="utf-8") as f:
    f.write("asked\n")
print(json.dumps({"answer":"","sources":[],"abstain":True}))
`, filepath.ToSlash(logPath)))
}

func slowAbstainAgentCmd(t *testing.T) string {
	t.Helper()
	return writeAgentScript(t, `import json, time
time.sleep(0.4)
print(json.dumps({"answer":"","sources":[],"abstain":True}))
`)
}

func writeAgentScript(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "agent.py")
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		return pythonCommand(t) + ` "` + script + `"`
	}
	return pythonCommand(t) + " '" + strings.ReplaceAll(script, "'", `'"'"'`) + "'"
}
