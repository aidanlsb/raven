package eval

import (
	"fmt"
	"os"
)

// Regrade rescores an existing JSONL report against the current cases.
// It does not call the agent. Cost fields stay as recorded.
func Regrade(casesPath, reportPath string) ([]Record, error) {
	cases, err := LoadCases(casesPath)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Case, len(cases))
	for _, c := range cases {
		byID[c.ID] = c
	}
	records, err := ReadJSONL(reportPath)
	if err != nil {
		return nil, err
	}
	for i, rec := range records {
		if rec.Skipped {
			continue
		}
		c, ok := byID[rec.CaseID]
		if !ok {
			return nil, fmt.Errorf("report case %s is not in the current case list", rec.CaseID)
		}
		if rec.Error != "" {
			rec.Pass = false
			rec.Reasons = []string{rec.Error}
			records[i] = rec
			continue
		}
		grade := Grade(c, AgentAnswer{Answer: rec.Answer, Sources: rec.Sources, Abstain: rec.Abstain})
		rec.Pass = grade.Pass
		rec.Reasons = grade.Reasons
		rec.Category = c.Category
		rec.HasRQL = len(c.RQL) > 0
		records[i] = rec
	}
	if err := WriteJSONL(reportPath, records); err != nil {
		return records, err
	}
	return records, nil
}

// RegradeFile is a thin wrapper used by the CLI.
func RegradeFile(casesPath, reportPath string) error {
	if _, err := os.Stat(reportPath); err != nil {
		return err
	}
	_, err := Regrade(casesPath, reportPath)
	return err
}
