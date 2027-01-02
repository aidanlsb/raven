package eval

import (
	"path/filepath"
	"testing"
)

func TestRegradeUpdatesPassWithoutAgent(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	path := filepath.Join(t.TempDir(), "report.jsonl")
	records := []Record{
		{
			Mode:    ModeFiles,
			CaseID:  "abstain-aws",
			Answer:  "The vault does not record the studio's AWS account number",
			Pass:    false,
			Reasons: []string{"invented fact on abstention: account number"},
			WallMS:  12,
		},
		{
			Mode:    ModeFiles,
			CaseID:  "structured-active-projects",
			Answer:  "Four projects",
			Pass:    false,
			Reasons: []string{"missing count 4"},
			WallMS:  8,
		},
	}
	if err := WriteJSONL(path, records); err != nil {
		t.Fatal(err)
	}
	got, err := Regrade(filepath.Join(root, "eval", "cases.yaml"), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("records = %d", len(got))
	}
	for _, rec := range got {
		if !rec.Pass {
			t.Fatalf("%s still failing: %v", rec.CaseID, rec.Reasons)
		}
		if rec.WallMS == 0 {
			t.Fatalf("%s lost wall time", rec.CaseID)
		}
	}
}
