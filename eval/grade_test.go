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

func TestContainsFactHarborBoundary(t *testing.T) {
	t.Parallel()
	if containsFact("Harborlight is paused", "Harbor") {
		t.Fatal("Harbor should not match Harborlight")
	}
	if !containsFact("Harbor is active", "Harbor") {
		t.Fatal("Harbor should match Harbor")
	}
}
