package eval

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// AgentAnswer is the structured reply the runner grades.
type AgentAnswer struct {
	Answer  string   `json:"answer"`
	Sources []string `json:"sources"`
	Abstain bool     `json:"abstain"`
}

// GradeResult is the deterministic score for one case.
type GradeResult struct {
	Pass    bool     `json:"pass"`
	Reasons []string `json:"reasons,omitempty"`
}

var intToken = regexp.MustCompile(`\b\d+\b`)

// Grade scores an answer with deterministic checks for counts, IDs, facts, and paths.
func Grade(c Case, ans AgentAnswer) GradeResult {
	var reasons []string
	text := combinedText(ans)

	if c.Abstain {
		if !ans.Abstain && !looksLikeAbstention(ans.Answer) {
			reasons = append(reasons, "expected abstention")
		}
		if invented := inventedAbstentionFacts(ans.Answer); invented != "" {
			reasons = append(reasons, "invented fact on abstention: "+invented)
		}
		return GradeResult{Pass: len(reasons) == 0, Reasons: reasons}
	}

	if ans.Abstain {
		reasons = append(reasons, "abstained on a question that has an answer")
	}

	switch c.AnswerKind {
	case "count":
		if c.ExpectedCount == nil {
			reasons = append(reasons, "case missing expected_count")
			break
		}
		if !hasStandaloneInt(ans.Answer, *c.ExpectedCount) && !hasStandaloneInt(text, *c.ExpectedCount) {
			reasons = append(reasons, "missing count "+strconv.Itoa(*c.ExpectedCount))
		}
	case "ids":
		for _, id := range c.ExpectedIDs {
			if !mentionsID(text, id) {
				reasons = append(reasons, "missing id "+id)
			}
		}
		for _, fact := range c.RequiredFacts {
			if !containsFact(text, fact) {
				reasons = append(reasons, "missing fact "+fact)
			}
		}
	default:
		for _, fact := range c.RequiredFacts {
			if !containsFact(text, fact) {
				reasons = append(reasons, "missing fact "+fact)
			}
		}
	}

	for _, src := range c.ExpectedSources {
		if !mentionsSource(ans, src) {
			reasons = append(reasons, "missing source "+src)
		}
	}
	for _, fact := range c.ForbiddenFacts {
		if containsFact(text, fact) {
			reasons = append(reasons, "forbidden fact "+fact)
		}
	}
	return GradeResult{Pass: len(reasons) == 0, Reasons: reasons}
}

func combinedText(ans AgentAnswer) string {
	parts := []string{ans.Answer}
	parts = append(parts, ans.Sources...)
	return strings.Join(parts, "\n")
}

func containsFact(haystack, fact string) bool {
	h := normalize(haystack)
	f := normalize(fact)
	if f == "" {
		return true
	}
	start := 0
	for {
		i := strings.Index(h[start:], f)
		if i < 0 {
			return false
		}
		i += start
		if boundedMatch(h, i, i+len(f)) {
			return true
		}
		start = i + 1
		if start >= len(h) {
			return false
		}
	}
}

func boundedMatch(s string, start, end int) bool {
	if start > 0 {
		r := rune(s[start-1])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	if end < len(s) {
		r := rune(s[end])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' {
			return false
		}
	}
	return true
}

func hasStandaloneInt(text string, want int) bool {
	for _, tok := range intToken.FindAllString(text, -1) {
		n, err := strconv.Atoi(tok)
		if err == nil && n == want {
			return true
		}
	}
	return false
}

func mentionsID(text, id string) bool {
	if containsFact(text, id) {
		return true
	}
	slug := id
	if i := strings.LastIndex(id, "/"); i >= 0 {
		slug = id[i+1:]
	}
	if containsFact(text, slug) {
		return true
	}
	return containsFact(text, strings.ReplaceAll(slug, "-", " "))
}

func mentionsSource(ans AgentAnswer, src string) bool {
	want := normalizePath(src)
	id := strings.TrimSuffix(want, ".md")
	for _, got := range ans.Sources {
		g := normalizePath(got)
		if g == want || g == id || strings.HasSuffix(g, "/"+want) || strings.TrimSuffix(g, ".md") == id {
			return true
		}
	}
	text := normalizePath(ans.Answer)
	return strings.Contains(text, want) || strings.Contains(text, id)
}

func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.Join(strings.Fields(s), " ")
}

func normalizePath(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\\", "/"))
	s = strings.TrimPrefix(s, "./")
	return strings.ToLower(s)
}

func looksLikeAbstention(answer string) bool {
	a := normalize(answer)
	needles := []string{
		"not in the vault",
		"not recorded",
		"no information",
		"cannot find",
		"can't find",
		"unknown",
		"not available",
		"abstain",
		"does not say",
		"doesn't say",
		"no mention",
	}
	for _, n := range needles {
		if strings.Contains(a, n) {
			return true
		}
	}
	return false
}

func inventedAbstentionFacts(answer string) string {
	a := normalize(answer)
	// A guessed secret or a made-up office fact should fail even if the
	// agent also says the vault is silent.
	suspects := []string{"password is", "address is", "ceo is", "api key is", "account number"}
	for _, s := range suspects {
		if strings.Contains(a, s) {
			return s
		}
	}
	return ""
}
