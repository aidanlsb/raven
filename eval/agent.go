package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const maxAgentTurns = 12

// AgentResult is one answered question plus cost counters.
type AgentResult struct {
	Answer       AgentAnswer
	ToolCalls    int
	QueryCalls   int
	InputTokens  int
	OutputTokens int
	Raw          string
}

// Runner answers cases with either a built-in tool loop or an external command.
type Runner struct {
	LLM          *LLM
	ExternalCmd  string
	Tools        Toolset
	ReferenceDay string
	Model        string
}

// Answer asks the configured agent one question.
func (r *Runner) Answer(c Case) (AgentResult, error) {
	if r.ExternalCmd != "" {
		return r.answerExternal(c)
	}
	if r.LLM == nil {
		return AgentResult{}, fmt.Errorf("no agent configured: set EVAL_LLM_MODEL and EVAL_LLM_API_KEY, or EVAL_AGENT_CMD")
	}
	return r.answerLoop(c)
}

// AgentPrompt is the only text the agent under evaluation receives besides
// tool results. It contains the question, the pinned date, and tool rules.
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

func (r *Runner) answerLoop(c Case) (AgentResult, error) {
	system, user := AgentPrompt(c.Question, r.ReferenceDay, r.Tools.Mode)
	messages := []ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
	tools := r.Tools.Specs()
	var result AgentResult
	for turn := 0; turn < maxAgentTurns; turn++ {
		msg, usage, err := r.LLM.Complete(messages, tools)
		if err != nil {
			return result, err
		}
		result.InputTokens += usage.InputTokens
		result.OutputTokens += usage.OutputTokens
		if len(msg.ToolCalls) == 0 {
			result.Raw = msg.Content
			result.Answer = parseAgentAnswer(msg.Content)
			return result, nil
		}
		messages = append(messages, msg)
		for _, call := range msg.ToolCalls {
			result.ToolCalls++
			if call.Function.Name == "rvn_query" {
				result.QueryCalls++
			}
			args := map[string]any{}
			if strings.TrimSpace(call.Function.Arguments) != "" {
				_ = json.Unmarshal([]byte(call.Function.Arguments), &args)
			}
			out, err := r.Tools.Call(call.Function.Name, args)
			if err != nil {
				out = "error: " + err.Error()
			}
			messages = append(messages, ChatMessage{
				Role:       "tool",
				ToolCallID: call.ID,
				Content:    out,
			})
		}
	}
	return result, fmt.Errorf("agent exceeded %d turns", maxAgentTurns)
}

func (r *Runner) answerExternal(c Case) (AgentResult, error) {
	cmd := exec.Command("sh", "-c", r.ExternalCmd)
	cmd.Env = append(os.Environ(),
		"EVAL_VAULT_PATH="+r.Tools.VaultPath,
		"EVAL_MODE="+r.Tools.Mode,
		"EVAL_QUESTION="+c.Question,
		"EVAL_REFERENCE_DATE="+r.ReferenceDay,
		"EVAL_RVN="+r.Tools.RvnPath,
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
		ToolCalls    int  `json:"tool_calls"`
		QueryCalls   int  `json:"query_calls"`
		UsedRQL      bool `json:"used_rql"`
		InputTokens  int  `json:"input_tokens"`
		OutputTokens int  `json:"output_tokens"`
	}
	_ = json.Unmarshal([]byte(extractJSON(raw)), &extra)
	result.ToolCalls = extra.ToolCalls
	result.QueryCalls = extra.QueryCalls
	if extra.UsedRQL && result.QueryCalls == 0 {
		result.QueryCalls = 1
	}
	result.InputTokens = extra.InputTokens
	result.OutputTokens = extra.OutputTokens
	return result, nil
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

// Judge asks a small model whether a free-form answer matches the case.
func Judge(llm *LLM, c Case, ans AgentAnswer) (bool, Usage, error) {
	if llm == nil {
		return false, Usage{}, fmt.Errorf("judge requested but no LLM is configured")
	}
	prompt := fmt.Sprintf(`You grade a vault question. Reply with JSON only: {"pass":true} or {"pass":false}.
Question: %s
Required facts: %s
Forbidden facts: %s
Answer: %s
Pass only if the answer includes the required facts, avoids the forbidden facts, and does not invent vault content.`,
		c.Question, strings.Join(c.RequiredFacts, "; "), strings.Join(c.ForbiddenFacts, "; "), ans.Answer)
	msg, usage, err := llm.Complete([]ChatMessage{
		{Role: "system", Content: "You are a strict grader. JSON only."},
		{Role: "user", Content: prompt},
	}, nil)
	if err != nil {
		return false, usage, err
	}
	var parsed struct {
		Pass bool `json:"pass"`
	}
	if err := json.Unmarshal([]byte(extractJSON(msg.Content)), &parsed); err != nil {
		return false, usage, fmt.Errorf("judge reply: %w", err)
	}
	return parsed.Pass, usage, nil
}
