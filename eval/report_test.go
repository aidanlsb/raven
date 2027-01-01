package eval

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func intPtr(n int) *int    { return &n }
func boolPtr(v bool) *bool { return &v }

func TestSummarizeAndJSONL(t *testing.T) {
	t.Parallel()
	records := []Record{
		{GitSHA: "abc", Model: "m", Mode: ModeKeyword, CaseID: "a", Category: CategoryStructured, Pass: true, HasRQL: true, UsedRQL: boolPtr(true), ToolCalls: intPtr(2), InputTokens: intPtr(10), OutputTokens: intPtr(4), WallMS: 100},
		{GitSHA: "abc", Model: "m", Mode: ModeKeyword, CaseID: "b", Category: CategoryAbstention, Pass: false, WallMS: 50},
		{GitSHA: "abc", Model: "m", Mode: ModeSemantic, Skipped: true, SkipReason: "unused"},
	}
	path := filepath.Join(t.TempDir(), "report.jsonl")
	if err := WriteJSONL(path, records); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"tool_calls":null`) {
		t.Fatalf("missing stats should be null, got %s", raw)
	}
	sum := Summarize(records)
	if len(sum.Modes) != 2 {
		t.Fatalf("modes = %d", len(sum.Modes))
	}
	if sum.Modes[0].Passed != 1 || sum.Modes[0].Cases != 2 {
		t.Fatalf("keyword summary = %+v", sum.Modes[0])
	}
	if sum.Modes[0].RQLUsed != 1 || sum.Modes[0].RQLCases != 1 {
		t.Fatalf("rql summary = %+v", sum.Modes[0])
	}
	if sum.Modes[0].ToolCalls != 2 {
		t.Fatalf("tool calls = %d", sum.Modes[0].ToolCalls)
	}
	var buf bytes.Buffer
	WriteSummary(&buf, sum)
	out := buf.String()
	if !strings.Contains(out, "keyword") || !strings.Contains(out, "rql") {
		t.Fatalf("summary = %s", out)
	}
}

func TestParseAgentAnswerJSON(t *testing.T) {
	t.Parallel()
	ans := parseAgentAnswer("```json\n{\"answer\":\"Adyen\",\"sources\":[\"type/decision/harbor-processor-adyen.md\"],\"abstain\":false}\n```")
	if ans.Answer != "Adyen" || len(ans.Sources) != 1 {
		t.Fatalf("parsed = %+v", ans)
	}
}

func TestExternalAgentContract(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := filepath.Join(dir, "agent.py")
	body := `import json, os
print(json.dumps({
    "answer": os.environ.get("EVAL_QUESTION", ""),
    "sources": [],
    "abstain": False,
    "tool_calls": 3,
    "used_rql": True,
}))
`
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &Runner{
		ExternalCmd:  pythonCommand(t, script),
		ReferenceDay: "2026-03-18",
		Tools:        Toolset{Mode: ModeKeyword, VaultPath: dir, RvnPath: "rvn"},
	}
	result, err := runner.Answer(Case{Question: "How many people?"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer.Answer != "How many people?" {
		t.Fatalf("answer = %q", result.Answer.Answer)
	}
	if result.ToolCalls == nil || *result.ToolCalls != 3 {
		t.Fatalf("tool calls = %v", result.ToolCalls)
	}
	if result.InputTokens != nil || result.OutputTokens != nil {
		t.Fatal("unreported tokens should stay nil")
	}
	if result.UsedRQL == nil || !*result.UsedRQL {
		t.Fatal("used_rql should be true")
	}

	missing := &Runner{Tools: Toolset{VaultPath: dir}}
	if _, err := missing.Answer(Case{Question: "q"}); err == nil {
		t.Fatal("expected EVAL_AGENT_CMD requirement")
	}
}

func pythonCommand(t *testing.T, script string) string {
	t.Helper()
	candidates := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		candidates = []string{"python", "python3"}
	}
	for _, name := range candidates {
		if _, err := exec.LookPath(name); err == nil {
			return name + " " + quoteCmdArg(script)
		}
	}
	t.Fatal("python is required for the external-agent contract test")
	return ""
}

func quoteCmdArg(path string) string {
	if runtime.GOOS == "windows" {
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'"'"'`) + "'"
}

func TestJSONNullStats(t *testing.T) {
	t.Parallel()
	rec := Record{CaseID: "x", Mode: ModeFiles}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"input_tokens":null`) {
		t.Fatalf("json = %s", data)
	}
}
