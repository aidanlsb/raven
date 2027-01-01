package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// AgentResult is one answered question plus optional cost counters.
// Nil counters mean the agent CLI did not report that value.
type AgentResult struct {
	Answer       AgentAnswer
	ToolCalls    *int
	QueryCalls   *int
	UsedRQL      *bool
	InputTokens  *int
	OutputTokens *int
	Raw          string
}

// Runner answers cases with an external local agent command.
type Runner struct {
	ExternalCmd  string
	Tools        Toolset
	ReferenceDay string
}

// Answer asks the configured agent one question.
func (r *Runner) Answer(c Case) (AgentResult, error) {
	if strings.TrimSpace(r.ExternalCmd) == "" {
		return AgentResult{}, fmt.Errorf("EVAL_AGENT_CMD is required")
	}
	return r.answerExternal(c)
}

// AgentPrompt is the text a wrapper may give the agent. It contains the
// question, the pinned date, and tool rules. It does not contain case metadata.
func AgentPrompt(question, referenceDay, mode string) (system, user string) {
	var b strings.Builder
	b.WriteString("You answer questions about a Raven vault. ")
	b.WriteString("Today is ")
	b.WriteString(referenceDay)
	b.WriteString(". Treat that as the current date for due and overdue questions.\n")
	b.WriteString("Use the tools to inspect the vault. Do not invent facts.\n")
	switch mode {
	case ModeFiles:
		b.WriteString("Mode: files only. You may list, read, and grep Markdown files. rvn is not available.\n")
	case ModeKeyword:
		b.WriteString("Mode: rvn with keyword search. You may use rvn query, search, read, backlinks, outlinks, and objects. Search is keyword-only.\n")
	case ModeSemantic:
		b.WriteString("Mode: rvn with semantic search. You may use rvn query, search, read, backlinks, outlinks, and objects. Search can use meaning as well as keywords.\n")
	}
	b.WriteString("When finished, reply with JSON only:\n")
	b.WriteString(`{"answer":"...","sources":["type/doc/example.md"],"abstain":false}` + "\n")
	b.WriteString("If the vault does not contain the answer, set abstain to true and say the vault does not record it.\n")
	b.WriteString("Cite vault-relative source paths. Prefer current accepted decisions over superseded ones.\n")
	return b.String(), question
}

func (r *Runner) answerExternal(c Case) (AgentResult, error) {
	system, user := AgentPrompt(c.Question, r.ReferenceDay, r.Tools.Mode)
	rvnPath := r.Tools.RvnPath
	if r.Tools.Mode == ModeFiles {
		rvnPath = ""
	}
	cmd := agentShellCommand(r.ExternalCmd)
	cmd.Env = append(os.Environ(),
		"EVAL_VAULT_PATH="+r.Tools.VaultPath,
		"EVAL_MODE="+r.Tools.Mode,
		"EVAL_QUESTION="+c.Question,
		"EVAL_REFERENCE_DATE="+r.ReferenceDay,
		"EVAL_PROMPT="+system+"\nQuestion: "+user,
		"EVAL_RVN="+rvnPath,
	)
	cmd.Dir = r.Tools.VaultPath
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return AgentResult{}, fmt.Errorf("external agent: %w: %s", err, string(ee.Stderr))
		}
		return AgentResult{}, err
	}
	raw := strings.TrimSpace(string(out))
	result := AgentResult{Raw: raw, Answer: parseAgentAnswer(raw)}
	var extra struct {
		ToolCalls    *int  `json:"tool_calls"`
		QueryCalls   *int  `json:"query_calls"`
		UsedRQL      *bool `json:"used_rql"`
		InputTokens  *int  `json:"input_tokens"`
		OutputTokens *int  `json:"output_tokens"`
	}
	_ = json.Unmarshal([]byte(extractJSON(raw)), &extra)
	result.ToolCalls = extra.ToolCalls
	result.QueryCalls = extra.QueryCalls
	result.UsedRQL = extra.UsedRQL
	if result.UsedRQL == nil && extra.QueryCalls != nil {
		used := *extra.QueryCalls > 0
		result.UsedRQL = &used
	}
	result.InputTokens = extra.InputTokens
	result.OutputTokens = extra.OutputTokens
	return result, nil
}

func agentShellCommand(cmdline string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		// /S keeps the command line intact so a quoted script path is not
		// nested or rewritten by cmd.exe.
		return exec.Command("cmd", "/S", "/C", cmdline)
	}
	return exec.Command("sh", "-c", cmdline)
}

func parseAgentAnswer(raw string) AgentAnswer {
	js := extractJSON(raw)
	var ans AgentAnswer
	if err := json.Unmarshal([]byte(js), &ans); err == nil && (ans.Answer != "" || ans.Abstain || len(ans.Sources) > 0) {
		return ans
	}
	return AgentAnswer{Answer: strings.TrimSpace(raw)}
}

func extractJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```") {
		raw = strings.TrimPrefix(raw, "```json")
		raw = strings.TrimPrefix(raw, "```")
		if i := strings.LastIndex(raw, "```"); i >= 0 {
			raw = raw[:i]
		}
		raw = strings.TrimSpace(raw)
	}
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start >= 0 && end > start {
		return raw[start : end+1]
	}
	return raw
}
