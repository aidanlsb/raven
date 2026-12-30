package eval

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadFixtureCases(t *testing.T) {
	t.Parallel()
	cases, err := LoadCases(filepath.Join(repoRoot(t), "eval", "cases.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	counts := CategoryCounts(cases)
	for _, cat := range []string{CategoryStructured, CategoryMultiHop, CategoryVocabularyGap, CategoryLatestState, CategoryAbstention} {
		if counts[cat] == 0 {
			t.Errorf("missing category %s", cat)
		}
	}
}

func TestValidateCasesRejectsShortList(t *testing.T) {
	t.Parallel()
	if err := ValidateCases([]Case{{ID: "a", Category: CategoryStructured, Question: "q", AnswerKind: "count"}}); err == nil {
		t.Fatal("expected error for short case list")
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), ".."))
}
