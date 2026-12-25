package contenthash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/svcerr"
)

func TestSumDeterministic(t *testing.T) {
	t.Parallel()

	got := Sum([]byte("hello\n"))
	if got != Sum([]byte("hello\n")) {
		t.Fatalf("Sum is not deterministic: %q", got)
	}
	if got == Sum([]byte("hello")) {
		t.Fatal("Sum ignored trailing newline")
	}
	if len(got) != 64 {
		t.Fatalf("Sum length = %d, want 64", len(got))
	}
}

func TestCheckMatchAndMismatch(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(path, []byte("alpha\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	hash, err := File(path)
	if err != nil {
		t.Fatalf("File: %v", err)
	}

	if err := Check(path, ""); err != nil {
		t.Fatalf("empty expected should be a no-op: %v", err)
	}
	if err := Check(path, hash); err != nil {
		t.Fatalf("matching hash: %v", err)
	}
	if err := Check(path, strings.ToUpper(hash)); err != nil {
		t.Fatalf("uppercase hash should match: %v", err)
	}

	err = Check(path, Sum([]byte("other\n")))
	svcErr, ok := svcerr.AsError(err)
	if !ok {
		t.Fatalf("mismatch error type = %T, want *svcerr.Error", err)
	}
	if svcErr.Code != codes.ErrConflict {
		t.Fatalf("code = %s, want CONFLICT", svcErr.Code)
	}
	if svcErr.Details["current_hash"] != hash {
		t.Fatalf("current_hash = %v, want %s", svcErr.Details["current_hash"], hash)
	}
}
