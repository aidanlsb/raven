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
		t.Fatal("expected rvn embed to fail as an unknown command")
	}
	if result.ExitCode == 0 {
		t.Fatalf("expected non-zero exit for unknown embed command, got 0; out=%s", result.RawJSON)
	}
	raw := strings.ToLower(result.RawJSON)
	if result.Error != nil && result.Error.Code == "COMMAND_NOT_FOUND" {
		return
	}
	if strings.Contains(raw, "unknown command") {
		return
	}
	t.Fatalf("expected unknown command / COMMAND_NOT_FOUND for embed, got: %s", result.RawJSON)
}

func TestIntegration_LeftoverSearchConfigIsIgnored(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.MinimalSchema()).
		WithRavenYAML("search:\n  embeddings:\n    endpoint: http://localhost:8080/v1\n").
		WithFile("notes/hello.md", "Hello world.\n").
		Build()

	v.RunCLI("search", "Hello").MustSucceed(t)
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
