package mcp

import (
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/testutil"
)

func TestExecuteToolDirectUnknownTool(t *testing.T) {
	t.Parallel()
	_, err := ExecuteToolDirect("", "not_real", nil)
	if err == nil {
		t.Fatal("expected unknown command error")
	}
	if !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("expected unknown command error, got: %v", err)
	}
}

func TestExecuteToolDirectEmbedRemoved(t *testing.T) {
	t.Parallel()
	_, err := ExecuteToolDirect("", "embed", nil)
	if err == nil {
		t.Fatal("expected unknown command error for removed embed")
	}
	if !strings.Contains(err.Error(), "semantic search was removed") {
		t.Fatalf("expected semantic search was removed, got: %v", err)
	}
}

func TestExecuteToolDirectUpsertRemoved(t *testing.T) {
	t.Parallel()
	_, err := ExecuteToolDirect("", "upsert", nil)
	if err == nil {
		t.Fatal("expected unknown command error for removed upsert")
	}
	if !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("expected unknown command error for upsert, got: %v", err)
	}
}

func TestExecuteToolDirectSuccess(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		Build()

	envelope, err := ExecuteToolDirect(v.Path, "new", map[string]interface{}{
		"type":  "person",
		"title": "Alice",
	})
	if err != nil {
		t.Fatalf("ExecuteToolDirect returned error: %v", err)
	}

	ok, _ := envelope["ok"].(bool)
	if !ok {
		t.Fatalf("expected ok=true envelope, got: %#v", envelope)
	}
	if !v.FileExists("people/alice.md") {
		t.Fatal("expected people/alice.md to exist")
	}
}

func TestExecuteToolDirectToolError(t *testing.T) {
	t.Parallel()
	v := testutil.NewTestVault(t).
		WithSchema(testutil.PersonProjectSchema()).
		Build()

	_, err := ExecuteToolDirect(v.Path, "new", map[string]interface{}{
		"title": "Missing Type",
	})
	if err == nil {
		t.Fatal("expected tool error")
	}
	if !strings.Contains(err.Error(), "returned error") {
		t.Fatalf("expected envelope tool error, got: %v", err)
	}
}

func TestExecuteToolDirectRejectsNonInvokableCommands(t *testing.T) {
	t.Parallel()

	_, err := ExecuteToolDirect("", "mcp_serve", nil)
	if err == nil {
		t.Fatal("expected non-invokable command error")
	}
	if !strings.Contains(err.Error(), "COMMAND_NOT_INVOKABLE") {
		t.Fatalf("expected COMMAND_NOT_INVOKABLE error, got: %v", err)
	}
}
