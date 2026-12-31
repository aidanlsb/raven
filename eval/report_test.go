package eval

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestSummarizeAndJSONL(t *testing.T) {
	t.Parallel()
	records := []Record{
		{GitSHA: "abc", Model: "m", Mode: ModeKeyword, CaseID: "a", Category: CategoryStructured, Pass: true, HasRQL: true, UsedRQL: true, ToolCalls: 2, InputTokens: 10, OutputTokens: 4, WallMS: 100},
		{GitSHA: "abc", Model: "m", Mode: ModeKeyword, CaseID: "b", Category: CategoryAbstention, Pass: false, ToolCalls: 1, InputTokens: 8, OutputTokens: 3, WallMS: 50},
		{GitSHA: "abc", Model: "m", Mode: ModeSemantic, Skipped: true, SkipReason: "no embeddings endpoint configured"},
	}
	path := filepath.Join(t.TempDir(), "report.jsonl")
	if err := WriteJSONL(path, records); err != nil {
		t.Fatal(err)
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
	if !sum.Modes[1].Skipped {
		t.Fatal("semantic should be skipped")
	}
	var buf bytes.Buffer
	WriteSummary(&buf, sum)
	out := buf.String()
	if !strings.Contains(out, "keyword") || !strings.Contains(out, "skipped") || !strings.Contains(out, "rql") {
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
