package eval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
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
	for _, rec := range records {
		if err := appendJSONL(f, rec); err != nil {
			return err
		}
	}
	return f.Sync()
}

// ReadJSONL loads records from a JSONL report. A truncated last line from a
// killed run is dropped so completed rows stay usable.
func ReadJSONL(path string) ([]Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	var records []Record
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rec, err := parseRecordLine(line)
		if err != nil {
			if i == len(lines)-1 {
				// A crash can leave a partial last line. Keep the completed rows.
				return records, nil
			}
			return nil, fmt.Errorf("%s:%d: %w", path, i+1, err)
		}
		records = append(records, rec)
	}
	return records, nil
}

func parseRecordLine(line string) (Record, error) {
	var rec Record
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		return Record{}, err
	}
	return rec, nil
}

func appendJSONL(f *os.File, rec Record) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}

func openReport(path string, resume bool) (*os.File, []Record, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, nil, err
	}
	var existing []Record
	if resume {
		recs, err := ReadJSONL(path)
		if err != nil && !os.IsNotExist(err) {
			return nil, nil, err
		}
		existing = recs
		if err := WriteJSONL(path, existing); err != nil {
			return nil, nil, err
		}
	}
	flags := os.O_CREATE | os.O_WRONLY
	if resume {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return nil, nil, err
	}
	return f, existing, nil
}

func recordKey(mode, caseID string) string {
	return mode + "\t" + caseID
}

func completedKeys(records []Record) map[string]bool {
	done := make(map[string]bool, len(records))
	for _, rec := range records {
		if rec.CaseID == "" {
			continue
		}
		done[recordKey(rec.Mode, rec.CaseID)] = true
	}
	return done
}

// FormatProgress is the one-line stderr status for a finished or skipped case.
func FormatProgress(mode, caseID string, index, total int, status string, elapsed time.Duration) string {
	return fmt.Sprintf("%s %s %d/%d %s %s", mode, caseID, index, total, status, formatElapsed(elapsed))
}

func formatElapsed(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func caseStatus(rec Record) string {
	if rec.Pass {
		return "pass"
	}
	return "fail"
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
