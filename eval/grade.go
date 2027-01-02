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
		if !hasCount(ans.Answer, *c.ExpectedCount) && !hasCount(text, *c.ExpectedCount) {
			reasons = append(reasons, "missing count "+strconv.Itoa(*c.ExpectedCount))
		}
	case "ids":
		for _, id := range c.ExpectedIDs {
			if !mentionsID(text, id) {
				reasons = append(reasons, "missing id "+id)
			}
		}
		for _, fact := range c.RequiredFacts {
			if !containsRequiredFact(text, fact) {
				reasons = append(reasons, "missing fact "+fact)
			}
		}
	default:
		for _, fact := range c.RequiredFacts {
			if !containsRequiredFact(text, fact) {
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

func containsRequiredFact(haystack, fact string) bool {
	for _, alt := range strings.Split(fact, "|") {
		if containsFact(haystack, strings.TrimSpace(alt)) {
			return true
		}
	}
	return false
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

func hasCount(text string, want int) bool {
	if hasStandaloneInt(text, want) {
		return true
	}
	return hasNumberWord(text, want)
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

var numberWords = map[string]int{
	"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4,
	"five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9,
	"ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14,
	"fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18,
	"nineteen": 19, "twenty": 20,
}

func hasNumberWord(text string, want int) bool {
	for _, tok := range strings.Fields(normalize(text)) {
		tok = strings.Trim(tok, ".,;:!?")
		if n, ok := numberWords[tok]; ok && n == want {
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
		"does not record",
		"doesn't record",
		"no mention",
	}
	for _, n := range needles {
		if strings.Contains(a, n) {
			return true
		}
	}
	return false
}

var (
	assertedPassword = regexp.MustCompile(`(?i)\bpassword is\s+([^\s.,;:]+)`)
	assertedAddress  = regexp.MustCompile(`(?i)\baddress is\s+(.+)$`)
	assertedCEO      = regexp.MustCompile(`(?i)\bceo is\s+([A-Za-z][A-Za-z.'-]*(?:\s+[A-Za-z][A-Za-z.']+)?)`)
	assertedAPIKey   = regexp.MustCompile(`(?i)\bapi key is\s+([^\s.,;:]+)`)
	assertedAccount  = regexp.MustCompile(`(?i)\baccount number(?:\s+is)?\s+(\d[\d\s-]{3,}\d)`)
)

func inventedAbstentionFacts(answer string) string {
	if looksLikeAbstention(answer) || answerNegates(answer) {
		return ""
	}
	if m := assertedPassword.FindStringSubmatch(answer); assertedValue(m) {
		return "password is"
	}
	if m := assertedAddress.FindStringSubmatch(answer); assertedValue(m) && !looksLikeAbstention(m[1]) {
		return "address is"
	}
	if m := assertedCEO.FindStringSubmatch(answer); assertedValue(m) {
		return "ceo is"
	}
	if m := assertedAPIKey.FindStringSubmatch(answer); assertedValue(m) {
		return "api key is"
	}
	if assertedAccount.MatchString(answer) {
		return "account number"
	}
	return ""
}

func answerNegates(answer string) bool {
	a := normalize(answer)
	needles := []string{"does not", "doesn't", "do not", "don't", "not record", "no record", "cannot", "can't"}
	for _, n := range needles {
		if strings.Contains(a, n) {
			return true
		}
	}
	return false
}

func assertedValue(match []string) bool {
	if len(match) < 2 {
		return false
	}
	value := normalize(match[1])
	if value == "" {
		return false
	}
	switch value {
	case "not", "unknown", "missing", "unavailable", "unrecorded", "none":
		return false
	}
	if strings.HasPrefix(value, "not ") || strings.HasPrefix(value, "unknown") {
		return false
	}
	return true
}
