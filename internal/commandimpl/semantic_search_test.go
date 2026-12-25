package commandimpl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/indexschema"
	"github.com/aidanlsb/raven/internal/readsvc"
	"github.com/aidanlsb/raven/internal/testutil"
)

func newSemanticVault(t *testing.T) (*testutil.TestVault, *testutil.FakeEmbedder) {
	t.Helper()
	embedder := testutil.NewFakeEmbedder(t)
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		WithRavenYAML(embedder.VaultConfig()).
		WithFile("projects/plan.md", "---\ntype: project\ntitle: Plan\n---\n# Plan\n\n## Money\n\nWhat each customer should cost.\n\n## People\n\nWho to recruit first.\n").
		WithFile("people/alice.md", "---\ntype: person\nname: Alice\n---\nBooks every flight early.\n").
		WithFile("notes/pricing.md", "The word pricing appears here.\n").
		Build()
	return v, embedder
}

func runSearch(t *testing.T, v *testutil.TestVault, args map[string]any) commandexec.Result {
	t.Helper()
	return HandleSearch(context.Background(), commandexec.Request{VaultPath: v.Path, Args: args})
}

func runReindex(t *testing.T, v *testutil.TestVault, args map[string]any) commandexec.Result {
	t.Helper()
	result := HandleReindex(context.Background(), commandexec.Request{VaultPath: v.Path, Args: args})
	if !result.OK {
		t.Fatalf("HandleReindex(%v) failed: %#v", args, result.Error)
	}
	return result
}

func runEmbed(t *testing.T, v *testutil.TestVault, args map[string]any) commandexec.Result {
	t.Helper()
	result := HandleEmbed(context.Background(), commandexec.Request{VaultPath: v.Path, Args: args})
	if !result.OK {
		t.Fatalf("HandleEmbed(%v) failed: %#v", args, result.Error)
	}
	return result
}

func searchIDs(t *testing.T, result commandexec.Result) []string {
	t.Helper()
	if !result.OK {
		t.Fatalf("search failed: %#v", result.Error)
	}
	var ids []string
	for _, item := range result.Data.(readsvc.SearchResult).Items {
		ids = append(ids, item.ObjectID)
	}
	return ids
}

func warningCodes(result commandexec.Result) string {
	var out []string
	for _, warning := range result.Warnings {
		out = append(out, string(warning.Code))
	}
	return strings.Join(out, ",")
}

func embeddingCounts(t *testing.T, result commandexec.Result) string {
	t.Helper()
	counts, ok := result.Data.(map[string]interface{})
	if !ok {
		t.Fatalf("embed data has unexpected shape: %#v", result.Data)
	}
	return fmt.Sprintf("cached=%v embedded=%v missing=%v", counts["cached"], counts["embedded"], counts["missing"])
}

func embeddingsDBPath(v *testutil.TestVault) string {
	return filepath.Join(v.Path, ".raven", "embeddings.db")
}

func indexHasEmbeddingsTable(t *testing.T, vaultPath string) bool {
	t.Helper()
	db, err := sqlOpenIndex(t, vaultPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	err = db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name='embeddings'`).Scan(&name)
	return err == nil
}

func TestSemanticSearchModes(t *testing.T) {
	t.Parallel()
	v, _ := newSemanticVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)

	keyword := runSearch(t, v, map[string]any{"query": "fee", "mode": "keyword"})
	if ids := searchIDs(t, keyword); len(ids) != 0 {
		t.Fatalf("keyword ids = %v, want none", ids)
	}
	semantic := runSearch(t, v, map[string]any{"query": "fee", "mode": "semantic", "limit": 2})
	ids := searchIDs(t, semantic)
	if len(ids) != 2 || strings.Join(ids, ",") != "notes/pricing,projects/plan#money" &&
		strings.Join(ids, ",") != "projects/plan#money,notes/pricing" {
		t.Fatalf("semantic ids = %v, want the two pricing texts first", ids)
	}

	hybrid := runSearch(t, v, map[string]any{"query": "pricing"})
	if ids := searchIDs(t, hybrid); ids[0] != "notes/pricing" || ids[1] != "projects/plan#money" {
		t.Fatalf("hybrid ids = %v", ids)
	}
	payload := hybrid.Data.(readsvc.SearchResult)
	if payload.Mode != "hybrid" || warningCodes(hybrid) != "" {
		t.Fatalf("mode = %q warnings = %q", payload.Mode, warningCodes(hybrid))
	}

	raw, err := json.Marshal(payload.Items[1])
	if err != nil {
		t.Fatal(err)
	}
	var item map[string]any
	if err := json.Unmarshal(raw, &item); err != nil {
		t.Fatal(err)
	}
	if rank, present := item["rank"]; !present || rank != nil {
		t.Errorf("semantic-only rank = %v (present %v), want null", rank, present)
	}
	if item["score"] == nil || item["snippet"] != "What each customer should cost." ||
		item["line_start"] != float64(7) || item["file_object_id"] != "projects/plan" {
		t.Errorf("semantic-only item = %s", raw)
	}
}

func TestSemanticSearchTypeFilterAndPaging(t *testing.T) {
	t.Parallel()
	v, _ := newSemanticVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)

	result := runSearch(t, v, map[string]any{"query": "fee", "type": "project"})
	if ids := searchIDs(t, result); len(ids) != 1 || ids[0] != "projects/plan" {
		t.Fatalf("typed ids = %v, want [projects/plan]", ids)
	}
	if title := result.Data.(readsvc.SearchResult).Items[0].Title; title != "Plan" {
		t.Fatalf("title = %q, want the note title", title)
	}

	all := searchIDs(t, runSearch(t, v, map[string]any{"query": "pricing"}))
	var paged []string
	for offset := range all {
		page := runSearch(t, v, map[string]any{"query": "pricing", "limit": 1, "offset": offset})
		if total := page.Data.(readsvc.SearchResult).Total; total != len(all) {
			t.Fatalf("total = %d, want %d", total, len(all))
		}
		paged = append(paged, searchIDs(t, page)...)
	}
	if strings.Join(paged, ",") != strings.Join(all, ",") {
		t.Fatalf("paged = %v, want %v", paged, all)
	}
}

func TestSemanticSearchWithoutProviderConfig(t *testing.T) {
	t.Parallel()
	v := newReadPayloadVault(t)

	for _, mode := range []string{"semantic", "hybrid"} {
		result := runSearch(t, v, map[string]any{"query": "roadmap", "mode": mode})
		if result.OK || result.Error.Code != codes.ErrEmbeddingsNotConfigured {
			t.Fatalf("%s error = %#v, want EMBEDDINGS_NOT_CONFIGURED", mode, result.Error)
		}
	}
	bad := runSearch(t, v, map[string]any{"query": "roadmap", "mode": "fuzzy"})
	if bad.OK || bad.Error.Code != codes.ErrInvalidInput {
		t.Fatalf("unknown mode error = %#v, want INVALID_INPUT", bad.Error)
	}
	if ids := searchIDs(t, runSearch(t, v, map[string]any{"query": "roadmap", "mode": "keyword"})); len(ids) != 2 {
		t.Fatalf("keyword ids = %v", ids)
	}
	if index.EmbeddingsExist(v.Path) {
		t.Fatal("embeddings.db was created without search.embeddings")
	}
	embed := HandleEmbed(context.Background(), commandexec.Request{VaultPath: v.Path})
	if embed.OK || embed.Error.Code != codes.ErrEmbeddingsNotConfigured {
		t.Fatalf("embed error = %#v, want EMBEDDINGS_NOT_CONFIGURED", embed.Error)
	}
}

func TestSemanticSearchProviderDown(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)
	embedder.SetStatus(http.StatusServiceUnavailable)

	fallback := runSearch(t, v, map[string]any{"query": "pricing"})
	if ids := searchIDs(t, fallback); len(ids) != 1 || ids[0] != "notes/pricing" {
		t.Fatalf("fallback ids = %v, want the keyword match", ids)
	}
	if fallback.Data.(readsvc.SearchResult).Mode != "keyword" || warningCodes(fallback) != "EMBEDDINGS_UNAVAILABLE" {
		t.Fatalf("mode = %q warnings = %q", fallback.Data.(readsvc.SearchResult).Mode, warningCodes(fallback))
	}
	for _, mode := range []string{"semantic", "hybrid"} {
		result := runSearch(t, v, map[string]any{"query": "pricing", "mode": mode})
		if result.OK || result.Error.Code != codes.ErrEmbeddingFailed {
			t.Fatalf("%s error = %#v, want EMBEDDING_FAILED", mode, result.Error)
		}
	}
	if result := runSearch(t, v, map[string]any{"query": "pricing", "mode": "keyword"}); warningCodes(result) != "" {
		t.Fatalf("keyword warnings = %q, want none", warningCodes(result))
	}
}

func TestSearchDoesNotEmbedVaultText(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)
	embedder.TakeTexts()

	v.WriteFile("notes/lager.md", "A crisp lager.\n")
	fresh := runSearch(t, v, map[string]any{"query": "ipa"})
	if texts := embedder.TakeTexts(); len(texts) != 1 {
		t.Fatalf("search embedded %q, want only the query", texts)
	}
	if warningCodes(fresh) != "EMBEDDINGS_INCOMPLETE" {
		t.Fatalf("warnings = %q, want EMBEDDINGS_INCOMPLETE", warningCodes(fresh))
	}

	runEmbed(t, v, nil)
	found := runSearch(t, v, map[string]any{"query": "ipa"})
	if ids := searchIDs(t, found); ids[0] != "notes/lager" || warningCodes(found) != "" {
		t.Fatalf("ids = %v warnings = %q, want the new note first", ids, warningCodes(found))
	}
}

func TestSearchRequiresEmbedForMissingVectors(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)

	fallback := runSearch(t, v, map[string]any{"query": "pricing"})
	if ids := searchIDs(t, fallback); len(ids) != 1 || warningCodes(fallback) != "EMBEDDINGS_INCOMPLETE" {
		t.Fatalf("ids = %v warnings = %q, want keyword fallback", ids, warningCodes(fallback))
	}
	explicit := runSearch(t, v, map[string]any{"query": "pricing", "mode": "semantic"})
	if explicit.OK || explicit.Error.Code != codes.ErrEmbeddingFailed || !strings.Contains(explicit.Error.Suggestion, "rvn embed") {
		t.Fatalf("explicit error = %#v", explicit.Error)
	}
	if texts := embedder.TakeTexts(); len(texts) != 0 {
		t.Fatalf("search embedded %d texts, want 0", len(texts))
	}
	if index.EmbeddingsExist(v.Path) {
		t.Fatal("search created embeddings.db")
	}
}

func TestEmbedReusesAndInvalidatesEmbeddings(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)

	steps := []struct {
		name    string
		before  func()
		args    map[string]any
		reindex bool
		want    string
	}{
		{name: "first run", want: "cached=0 embedded=5 missing=0"},
		{name: "unchanged", want: "cached=5 embedded=0 missing=0"},
		{name: "one section edited", before: func() {
			v.WriteFile("projects/plan.md", "---\ntype: project\ntitle: Plan\n---\n# Plan\n\n## Money\n\nA new fee.\n\n## People\n\nWho to recruit first.\n")
			later := time.Now().Add(2 * time.Second)
			if err := os.Chtimes(filepath.Join(v.Path, "projects/plan.md"), later, later); err != nil {
				t.Fatal(err)
			}
		}, reindex: true, want: "cached=4 embedded=1 missing=0"},
		{name: "full", args: map[string]any{"full": true}, want: "cached=0 embedded=5 missing=0"},
		{name: "model changed, files unchanged", before: func() {
			embedder.SetModel("fake-2")
		}, want: "cached=0 embedded=5 missing=0"},
	}
	for _, step := range steps {
		if step.before != nil {
			step.before()
		}
		if step.reindex {
			runReindex(t, v, nil)
		}
		if got := embeddingCounts(t, runEmbed(t, v, step.args)); got != step.want {
			t.Fatalf("%s: %s, want %s", step.name, got, step.want)
		}
	}
	if texts := embedder.TakeTexts(); len(texts) != 18 {
		t.Fatalf("provider embedded %d texts in total, want 18", len(texts))
	}
}

func TestReindexDoesNotEmbedOrWipeVectors(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	if texts := embedder.TakeTexts(); len(texts) != 0 {
		t.Fatalf("reindex embedded %q", texts)
	}
	if index.EmbeddingsExist(v.Path) {
		t.Fatal("reindex created embeddings.db")
	}
	if indexHasEmbeddingsTable(t, v.Path) {
		t.Fatal("index.db still has an embeddings table")
	}

	runEmbed(t, v, nil)
	embedder.TakeTexts()
	runReindex(t, v, map[string]any{"full": true})
	if texts := embedder.TakeTexts(); len(texts) != 0 {
		t.Fatalf("full reindex embedded %q", texts)
	}
	if !index.EmbeddingsExist(v.Path) {
		t.Fatal("full reindex removed embeddings.db")
	}
	if got := embeddingCounts(t, runEmbed(t, v, nil)); got != "cached=5 embedded=0 missing=0" {
		t.Fatalf("after full reindex: %s", got)
	}
}

func TestIndexSchemaUpgradeKeepsEmbeddings(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)
	embedder.TakeTexts()

	db, err := sqlOpenIndex(t, v.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE meta SET value = ? WHERE key = 'version'`, indexschema.CurrentDBVersion-1); err != nil {
		t.Fatal(err)
	}
	db.Close()

	runReindex(t, v, nil)
	if texts := embedder.TakeTexts(); len(texts) != 0 {
		t.Fatalf("schema rebuild embedded %q", texts)
	}
	if got := embeddingCounts(t, runEmbed(t, v, nil)); got != "cached=5 embedded=0 missing=0" {
		t.Fatalf("after schema rebuild: %s", got)
	}
}

func TestEmbedSurvivesProviderFailure(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	embedder.SetStatus(http.StatusInternalServerError)

	failed := runEmbed(t, v, map[string]any{"full": true})
	if warningCodes(failed) != "EMBEDDINGS_UNAVAILABLE" || embeddingCounts(t, failed) != "cached=0 embedded=0 missing=5" {
		t.Fatalf("warnings = %q, %s", warningCodes(failed), embeddingCounts(t, failed))
	}
	if ids := searchIDs(t, runSearch(t, v, map[string]any{"query": "pricing", "mode": "keyword"})); len(ids) != 1 {
		t.Fatalf("keyword search after failure = %v", ids)
	}

	embedder.SetStatus(0)
	if got := embeddingCounts(t, runEmbed(t, v, nil)); got != "cached=0 embedded=5 missing=0" {
		t.Fatalf("recovery: %s", got)
	}
}

func TestEmbedSkipsRejectedText(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	embedder.RejectText("flight")

	result := runEmbed(t, v, nil)
	if warningCodes(result) != "EMBEDDINGS_INCOMPLETE" || embeddingCounts(t, result) != "cached=0 embedded=4 missing=1" {
		t.Fatalf("warnings = %q, %s", warningCodes(result), embeddingCounts(t, result))
	}
	again := runEmbed(t, v, nil)
	if warningCodes(again) != "EMBEDDINGS_INCOMPLETE" || embeddingCounts(t, again) != "cached=4 embedded=0 missing=1" {
		t.Fatalf("second run: warnings = %q, %s", warningCodes(again), embeddingCounts(t, again))
	}
	search := runSearch(t, v, map[string]any{"query": "pricing"})
	if searchIDs(t, search)[0] != "notes/pricing" || warningCodes(search) != "EMBEDDINGS_INCOMPLETE" {
		t.Fatalf("search warnings = %q", warningCodes(search))
	}
}

func TestSearchReportsChangedVectorLength(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)
	embedder.GrowVectors()

	result := runSearch(t, v, map[string]any{"query": "pricing"})
	if ids := searchIDs(t, result); len(ids) != 1 || warningCodes(result) != "EMBEDDINGS_INCOMPLETE" ||
		!strings.Contains(result.Warnings[0].Ref, "--full") {
		t.Fatalf("ids = %v warnings = %#v", ids, result.Warnings)
	}
}

func TestSearchRequiresEmbedWhenProviderChangesModel(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, nil)
	runEmbed(t, v, nil)
	embedder.SetModel("fake-2")

	result := runSearch(t, v, map[string]any{"query": "fee", "mode": "semantic", "limit": 2})
	if result.OK || result.Error.Code != codes.ErrEmbeddingFailed {
		t.Fatalf("search after model change = %#v, want EMBEDDING_FAILED until embed", result.Error)
	}

	runEmbed(t, v, nil)
	found := runSearch(t, v, map[string]any{"query": "fee", "mode": "semantic", "limit": 2})
	ids := searchIDs(t, found)
	if len(ids) != 2 || warningCodes(found) != "" {
		t.Fatalf("ids = %v warnings = %q, want semantic matches after embed", ids, warningCodes(found))
	}
}

func TestReindexDryRunDoesNotEmbed(t *testing.T) {
	t.Parallel()
	v, embedder := newSemanticVault(t)
	runReindex(t, v, map[string]any{"dry-run": true})
	if texts := embedder.TakeTexts(); len(texts) != 0 {
		t.Fatalf("dry run embedded %q", texts)
	}
	if _, err := os.Stat(embeddingsDBPath(v)); !os.IsNotExist(err) {
		t.Fatalf("dry run created embeddings.db: %v", err)
	}
}
