package commands

import (
	"errors"
	"strings"
	"testing"
)

func TestRemovedCommandMessage(t *testing.T) {
	t.Parallel()

	if got := RemovedCommandMessage("embed"); !strings.Contains(got, "semantic search was removed") {
		t.Fatalf("RemovedCommandMessage(embed) = %q", got)
	}
	if got := RemovedCommandMessage("search"); got != "" {
		t.Fatalf("RemovedCommandMessage(search) = %q, want empty", got)
	}
}

func TestRemovedCLICommandError(t *testing.T) {
	t.Parallel()

	err := RemovedCLICommandError(errors.New(`unknown command "embed" for "rvn"`))
	if err == nil || !strings.Contains(err.Error(), "semantic search was removed") {
		t.Fatalf("error = %v, want semantic search was removed", err)
	}
	orig := errors.New(`unknown command "serve" for "rvn"`)
	if got := RemovedCLICommandError(orig); !errors.Is(got, orig) {
		t.Fatalf("unrelated error was rewritten: %v", got)
	}
}
