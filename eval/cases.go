package eval

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	CategoryStructured    = "structured"
	CategoryMultiHop      = "multi-hop"
	CategoryVocabularyGap = "vocabulary-gap"
	CategoryLatestState   = "latest-state"
	CategoryAbstention    = "abstention"
)

var knownCategories = map[string]bool{
	CategoryStructured:    true,
	CategoryMultiHop:      true,
	CategoryVocabularyGap: true,
	CategoryLatestState:   true,
	CategoryAbstention:    true,
}

// Case is one graded question against the fixture vault.
type Case struct {
	ID              string   `yaml:"id"`
	Category        string   `yaml:"category"`
	Question        string   `yaml:"question"`
	AnswerKind      string   `yaml:"answer_kind"`
	ExpectedCount   *int     `yaml:"expected_count"`
	ExpectedIDs     []string `yaml:"expected_ids"`
	RequiredFacts   []string `yaml:"required_facts"`
	ExpectedSources []string `yaml:"expected_sources"`
	ForbiddenFacts  []string `yaml:"forbidden_facts"`
	Abstain         bool     `yaml:"abstain"`
	Judge           bool     `yaml:"judge"`
}

type caseFile struct {
	Cases []Case `yaml:"cases"`
}

// LoadCases reads and validates the case list.
func LoadCases(path string) ([]Case, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file caseFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse cases: %w", err)
	}
	if err := ValidateCases(file.Cases); err != nil {
		return nil, err
	}
	return file.Cases, nil
}

// ValidateCases checks IDs, categories, and required grading fields.
func ValidateCases(cases []Case) error {
	if len(cases) < 40 || len(cases) > 50 {
		return fmt.Errorf("want 40-50 cases, got %d", len(cases))
	}
	seen := map[string]bool{}
	counts := map[string]int{}
	for i, c := range cases {
		if strings.TrimSpace(c.ID) == "" {
			return fmt.Errorf("case %d: missing id", i)
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate case id %q", c.ID)
		}
		seen[c.ID] = true
		if !knownCategories[c.Category] {
			return fmt.Errorf("case %s: unknown category %q", c.ID, c.Category)
		}
		counts[c.Category]++
		if strings.TrimSpace(c.Question) == "" {
			return fmt.Errorf("case %s: missing question", c.ID)
		}
		switch c.AnswerKind {
		case "count":
			if c.ExpectedCount == nil {
				return fmt.Errorf("case %s: count case needs expected_count", c.ID)
			}
		case "ids", "text":
			if len(c.RequiredFacts) == 0 {
				return fmt.Errorf("case %s: needs required_facts", c.ID)
			}
		case "abstain":
			if !c.Abstain {
				return fmt.Errorf("case %s: abstain kind must set abstain: true", c.ID)
			}
		default:
			return fmt.Errorf("case %s: unknown answer_kind %q", c.ID, c.AnswerKind)
		}
		if c.Category == CategoryAbstention && !c.Abstain {
			return fmt.Errorf("case %s: abstention category must abstain", c.ID)
		}
	}
	for _, cat := range []string{CategoryStructured, CategoryMultiHop, CategoryVocabularyGap, CategoryLatestState, CategoryAbstention} {
		if counts[cat] == 0 {
			return fmt.Errorf("no cases in category %s", cat)
		}
	}
	return nil
}

// CategoryCounts returns how many cases sit in each category.
func CategoryCounts(cases []Case) map[string]int {
	out := map[string]int{}
	for _, c := range cases {
		out[c.Category]++
	}
	return out
}
