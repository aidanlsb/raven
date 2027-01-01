package eval

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
)

// Record is one JSONL row for a case in one mode.
type Record struct {
	GitSHA       string   `json:"git_sha"`
	Model        string   `json:"model"`
	Mode         string   `json:"mode"`
	CaseID       string   `json:"case_id"`
	Category     string   `json:"category"`
	Pass         bool     `json:"pass"`
	Skipped      bool     `json:"skipped,omitempty"`
	SkipReason   string   `json:"skip_reason,omitempty"`
	Answer       string   `json:"answer,omitempty"`
	Sources      []string `json:"sources,omitempty"`
	Abstain      bool     `json:"abstain,omitempty"`
	Reasons      []string `json:"reasons,omitempty"`
	HasRQL       bool     `json:"has_rql,omitempty"`
	UsedRQL      *bool    `json:"used_rql"`
	ToolCalls    *int     `json:"tool_calls"`
	InputTokens  *int     `json:"input_tokens"`
	OutputTokens *int     `json:"output_tokens"`
	WallMS       int64    `json:"wall_ms"`
	Error        string   `json:"error,omitempty"`
}

// WriteJSONL writes records as JSON lines.
func WriteJSONL(path string, records []Record) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, rec := range records {
		if err := enc.Encode(rec); err != nil {
			return err
		}
	}
	return nil
}

// Summary is pass rate and cost by mode and category.
type Summary struct {
	GitSHA string
	Model  string
	Modes  []ModeSummary
}

// ModeSummary aggregates one retrieval mode.
type ModeSummary struct {
	Mode         string
	Skipped      bool
	SkipReason   string
	Cases        int
	Passed       int
	ToolCalls    int
	InputTokens  int
	OutputTokens int
	WallMS       int64
	RQLCases     int
	RQLUsed      int
	ByCategory   map[string]CategorySummary
}

// CategorySummary is pass rate for one category.
type CategorySummary struct {
	Cases    int
	Passed   int
	RQLCases int
	RQLUsed  int
}

// Summarize builds a summary from JSONL records.
func Summarize(records []Record) Summary {
	var sum Summary
	if len(records) > 0 {
		sum.GitSHA = records[0].GitSHA
		sum.Model = records[0].Model
	}
	byMode := map[string]*ModeSummary{}
	var order []string
	for _, rec := range records {
		ms, ok := byMode[rec.Mode]
		if !ok {
			ms = &ModeSummary{Mode: rec.Mode, ByCategory: map[string]CategorySummary{}}
			byMode[rec.Mode] = ms
			order = append(order, rec.Mode)
		}
		if rec.Skipped {
			ms.Skipped = true
			ms.SkipReason = rec.SkipReason
			continue
		}
		ms.Cases++
		if rec.Pass {
			ms.Passed++
		}
		if rec.ToolCalls != nil {
			ms.ToolCalls += *rec.ToolCalls
		}
		if rec.InputTokens != nil {
			ms.InputTokens += *rec.InputTokens
		}
		if rec.OutputTokens != nil {
			ms.OutputTokens += *rec.OutputTokens
		}
		ms.WallMS += rec.WallMS
		cat := ms.ByCategory[rec.Category]
		cat.Cases++
		if rec.Pass {
			cat.Passed++
		}
		if rec.HasRQL {
			ms.RQLCases++
			cat.RQLCases++
			if rec.UsedRQL != nil && *rec.UsedRQL {
				ms.RQLUsed++
				cat.RQLUsed++
			}
		}
		ms.ByCategory[rec.Category] = cat
	}
	for _, mode := range order {
		sum.Modes = append(sum.Modes, *byMode[mode])
	}
	return sum
}

// WriteSummary prints a short table.
func WriteSummary(w io.Writer, sum Summary) {
	fmt.Fprintf(w, "git %s  model %s\n", sum.GitSHA, sum.Model)
	fmt.Fprintf(w, "%-10s %8s %8s %8s %10s %10s %8s\n", "mode", "pass", "cases", "tools", "in_tok", "out_tok", "wall_s")
	for _, m := range sum.Modes {
		if m.Skipped {
			fmt.Fprintf(w, "%-10s skipped (%s)\n", m.Mode, m.SkipReason)
			continue
		}
		rate := 0.0
		if m.Cases > 0 {
			rate = 100 * float64(m.Passed) / float64(m.Cases)
		}
		fmt.Fprintf(w, "%-10s %7.1f%% %8d %8d %10d %10d %8.1f\n",
			m.Mode, rate, m.Cases, m.ToolCalls, m.InputTokens, m.OutputTokens, float64(m.WallMS)/1000)
		if m.Mode != ModeFiles && m.RQLCases > 0 {
			fmt.Fprintf(w, "  rql use           %d/%d\n", m.RQLUsed, m.RQLCases)
		}
		cats := make([]string, 0, len(m.ByCategory))
		for cat := range m.ByCategory {
			cats = append(cats, cat)
		}
		sort.Strings(cats)
		for _, cat := range cats {
			c := m.ByCategory[cat]
			if m.Mode != ModeFiles && c.RQLCases > 0 {
				fmt.Fprintf(w, "  %-16s %d/%d  rql %d/%d\n", cat, c.Passed, c.Cases, c.RQLUsed, c.RQLCases)
				continue
			}
			fmt.Fprintf(w, "  %-16s %d/%d\n", cat, c.Passed, c.Cases)
		}
	}
}
