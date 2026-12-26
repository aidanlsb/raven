//go:build integration

package cli_test

import (
	"net/http"
	"testing"

	"github.com/aidanlsb/raven/internal/testutil"
)

// TestIntegration_SemanticSearch runs the real binary against a fake embedding
// server: reindex, embed, hybrid search, and both provider-failure paths.
func TestIntegration_SemanticSearch(t *testing.T) {
	t.Parallel()
	embedder := testutil.NewFakeEmbedder(t)
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		WithRavenYAML(embedder.VaultConfig()).
		WithFile("notes/money.md", "What each customer should cost.\n").
		WithFile("notes/pets.md", "The cat sat.\n").
		Build()

	v.RunCLI("reindex").MustSucceed(t)
	v.RunCLI("embed").MustSucceed(t)

	result := v.RunCLI("search", "pricing")
	result.MustSucceed(t)
	items := result.DataList("items")
	if len(items) == 0 {
		t.Fatal("hybrid search found nothing for a synonym")
	}
	first := items[0].(map[string]interface{})
	if first["object_id"] != "notes/money" || first["score"] == nil || result.DataString("mode") != "hybrid" {
		t.Fatalf("first item = %v, mode = %q", first, result.DataString("mode"))
	}

	embedder.SetStatus(http.StatusServiceUnavailable)
	fallback := v.RunCLI("search", "customer")
	fallback.MustSucceed(t)
	if fallback.DataString("mode") != "keyword" || len(fallback.DataList("items")) != 1 {
		t.Fatalf("fallback = %s", fallback.RawJSON)
	}
	v.RunCLI("search", "customer", "--mode", "semantic").MustFail(t, "EMBEDDING_FAILED")
}

func TestIntegration_EmbedConcurrencyFlag(t *testing.T) {
	t.Parallel()
	embedder := testutil.NewFakeEmbedder(t)
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		WithRavenYAML(embedder.VaultConfig()).
		WithFile("notes/money.md", "What each customer should cost.\n").
		Build()

	v.RunCLI("reindex").MustSucceed(t)
	v.RunCLI("embed", "--concurrency", "0").MustFail(t, "INVALID_INPUT")
	v.RunCLI("embed", "--concurrency", "-1").MustFail(t, "INVALID_INPUT")
	v.RunCLI("embed", "--concurrency", "2").MustSucceed(t)
}
