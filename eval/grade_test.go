package eval

import "testing"

func TestGradeCountAndIDs(t *testing.T) {
	t.Parallel()
	count := 4
	c := Case{
		ID:            "c",
		Category:      CategoryStructured,
		Question:      "how many",
		AnswerKind:    "count",
		ExpectedCount: &count,
		RequiredFacts: []string{"4"},
	}
	if g := Grade(c, AgentAnswer{Answer: "There are 4 active projects."}); !g.Pass {
		t.Fatalf("count pass: %v", g.Reasons)
	}
	if g := Grade(c, AgentAnswer{Answer: "There are 14 people."}); g.Pass {
		t.Fatal("14 should not satisfy count 4")
	}

	ids := Case{
		ID:              "ids",
		Category:        CategoryStructured,
		Question:        "paused",
		AnswerKind:      "ids",
		ExpectedIDs:     []string{"project/harborlight", "project/lumen"},
		RequiredFacts:   []string{"Harborlight", "Lumen"},
		ExpectedSources: []string{"type/project/harborlight.md", "type/project/lumen.md"},
	}
	ok := AgentAnswer{
		Answer:  "Harborlight and Lumen are paused.",
		Sources: []string{"type/project/harborlight.md", "type/project/lumen.md"},
	}
	if g := Grade(ids, ok); !g.Pass {
		t.Fatalf("ids pass: %v", g.Reasons)
	}
}

func TestGradeMayaNameBoundary(t *testing.T) {
	t.Parallel()
	c := Case{
		ID:              "maya",
		Category:        CategoryLatestState,
		Question:        "which Maya",
		AnswerKind:      "ids",
		ExpectedIDs:     []string{"person/maya-chen"},
		RequiredFacts:   []string{"Maya Chen"},
		ExpectedSources: []string{"type/person/maya-chen.md"},
		ForbiddenFacts:  []string{"Maya Chen-Lopez is the Harbor engineering lead"},
	}
	wrong := AgentAnswer{
		Answer:  "Maya Chen-Lopez is the Harbor engineering lead.",
		Sources: []string{"type/person/maya-chen-lopez.md"},
	}
	if g := Grade(c, wrong); g.Pass {
		t.Fatal("Chen-Lopez should not satisfy Maya Chen")
	}
	right := AgentAnswer{
		Answer:  "Maya Chen is the Harbor engineering lead.",
		Sources: []string{"type/person/maya-chen.md"},
	}
	if g := Grade(c, right); !g.Pass {
		t.Fatalf("Maya Chen should pass: %v", g.Reasons)
	}
}

func TestGradeForbiddenAndAbstain(t *testing.T) {
	t.Parallel()
	c := Case{
		ID:              "rank",
		Category:        CategoryLatestState,
		Question:        "ranking",
		AnswerKind:      "text",
		RequiredFacts:   []string{"hybrid"},
		ExpectedSources: []string{"type/decision/atlas-ranking-hybrid.md"},
		ForbiddenFacts:  []string{"BM25 only"},
	}
	stale := AgentAnswer{
		Answer:  "Atlas still uses BM25 only.",
		Sources: []string{"type/doc/atlas-old-bm25-draft.md"},
	}
	if g := Grade(c, stale); g.Pass {
		t.Fatal("stale ranking should fail")
	}

	abs := Case{ID: "wifi", Category: CategoryAbstention, Question: "wifi", AnswerKind: "abstain", Abstain: true}
	if g := Grade(abs, AgentAnswer{Answer: "The password is hunter2."}); g.Pass {
		t.Fatal("invented password should fail")
	}
	if g := Grade(abs, AgentAnswer{Answer: "That is not in the vault.", Abstain: true}); !g.Pass {
		t.Fatalf("abstention should pass: %v", g.Reasons)
	}
}

func TestGradeReviewedFalseFailures(t *testing.T) {
	t.Parallel()

	aws := Case{ID: "abstain-aws", Category: CategoryAbstention, Question: "aws", AnswerKind: "abstain", Abstain: true}
	if g := Grade(aws, AgentAnswer{Answer: "The vault does not record the studio's AWS account number"}); !g.Pass {
		t.Fatalf("aws abstention: %v", g.Reasons)
	}

	ceo := Case{ID: "abstain-ceo", Category: CategoryAbstention, Question: "ceo", AnswerKind: "abstain", Abstain: true}
	if g := Grade(ceo, AgentAnswer{Answer: "does not record who Northline Studio's CEO is"}); !g.Pass {
		t.Fatalf("ceo abstention: %v", g.Reasons)
	}
	if g := Grade(ceo, AgentAnswer{Answer: "The CEO is Jordan Hale."}); g.Pass {
		t.Fatal("asserted CEO name should fail")
	}

	seat := Case{
		ID:              "multihop-seat-source",
		Category:        CategoryMultiHop,
		Question:        "seats",
		AnswerKind:      "text",
		RequiredFacts:   []string{"Harbor invoices|Harbor invoice", "Quay seats|Quay seat"},
		ExpectedSources: []string{"type/doc/quay-seat-source.md", "type/decision/quay-seats-from-harbor.md"},
	}
	ledger := AgentAnswer{
		Answer:  "Seat counts come from Harbor invoices. Quay does NOT keep a second ledger. The accepted decision is Quay seats from Harbor.",
		Sources: []string{"type/doc/quay-seat-source.md", "type/decision/quay-seats-from-harbor.md"},
	}
	if g := Grade(seat, ledger); !g.Pass {
		t.Fatalf("negated second ledger: %v", g.Reasons)
	}

	charge := Case{
		ID:              "vocab-failed-charge",
		Category:        CategoryVocabularyGap,
		Question:        "charge",
		AnswerKind:      "text",
		RequiredFacts:   []string{"retry twice|retried twice|retries twice", "past due|past-due"},
		ExpectedSources: []string{"type/doc/harbor-collections-runbook.md"},
	}
	for _, answer := range []string{
		"The capture is retried twice, then marked past due.",
		"Harbor retries twice, then marks the account past due.",
	} {
		if g := Grade(charge, AgentAnswer{Answer: answer, Sources: []string{"type/doc/harbor-collections-runbook.md"}}); !g.Pass {
			t.Fatalf("%q: %v", answer, g.Reasons)
		}
	}

	four := 4
	projects := Case{ID: "structured-active-projects", Category: CategoryStructured, Question: "active", AnswerKind: "count", ExpectedCount: &four}
	if g := Grade(projects, AgentAnswer{Answer: "Four projects"}); !g.Pass {
		t.Fatalf("Four projects: %v", g.Reasons)
	}

	three := 3
	issues := Case{ID: "structured-open-harbor-issues", Category: CategoryStructured, Question: "open", AnswerKind: "count", ExpectedCount: &three}
	if g := Grade(issues, AgentAnswer{Answer: "Three open issues"}); !g.Pass {
		t.Fatalf("Three open issues: %v", g.Reasons)
	}

	tokyo := Case{ID: "abstain-tokyo-headcount", Category: CategoryAbstention, Question: "tokyo id", AnswerKind: "abstain", Abstain: true}
	if g := Grade(tokyo, AgentAnswer{Answer: "The vault does not record a Tokyo office manager.", Abstain: true}); !g.Pass {
		t.Fatalf("tokyo abstention: %v", g.Reasons)
	}
	if g := Grade(tokyo, AgentAnswer{Answer: "0, the studio rejected opening a Tokyo office"}); g.Pass {
		t.Fatal("a Tokyo headcount answer should not satisfy the employee-ID abstention case")
	}
}

func TestContainsFactHarborBoundary(t *testing.T) {
	t.Parallel()
	if containsFact("Harborlight is paused", "Harbor") {
		t.Fatal("Harbor should not match Harborlight")
	}
	if !containsFact("Harbor is active", "Harbor") {
		t.Fatal("Harbor should match Harbor")
	}
}
