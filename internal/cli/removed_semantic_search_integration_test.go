//go:build integration

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/testutil"
)

func TestIntegration_RemovedEmbedCommand(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		Build()

	result := v.RunCLI("embed")
	if result.OK {
		t.Fatal("expected rvn embed to fail after semantic search was removed")
	}
	raw := result.RawJSON
	if result.Error != nil {
		raw += result.Error.Message + result.Error.Suggestion
	}
	if !strings.Contains(raw, "semantic search was removed") {
		t.Fatalf("embed error = %s, want semantic search was removed", result.RawJSON)
	}
}

func TestIntegration_RemovedSearchEmbeddingsConfig(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		WithRavenYAML("search:\n  embeddings:\n    endpoint: http://localhost:8080/v1\n").
		Build()

	result := v.RunCLI("search", "notes")
	result.MustFail(t, "CONFIG_INVALID")
	if result.Error == nil || !strings.Contains(result.Error.Message, "semantic search was removed") {
		t.Fatalf("config error = %#v, want semantic search was removed", result.Error)
	}
}

func TestIntegration_LeftoverEmbeddingsDBIsUntouched(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		WithFile("notes/hello.md", "Hello world.\n").
		Build()

	ravenDir := filepath.Join(v.Path, ".raven")
	if err := os.MkdirAll(ravenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(ravenDir, "embeddings.db")
	payload := []byte("leftover-embeddings")
	if err := os.WriteFile(leftover, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	v.RunCLI("reindex").MustSucceed(t)
	v.RunCLI("search", "Hello").MustSucceed(t)

	got, err := os.ReadFile(leftover)
	if err != nil {
		t.Fatalf("leftover embeddings.db missing: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("leftover embeddings.db changed: %q", got)
	}
}
