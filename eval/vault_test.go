package eval

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFixtureVaultSizeAndSources(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	vault := filepath.Join(root, "eval", "vault")
	n, err := CountNotes(vault)
	if err != nil {
		t.Fatal(err)
	}
	if n < MinNotes || n > MaxNotes {
		t.Fatalf("notes = %d, want %d-%d", n, MinNotes, MaxNotes)
	}
	opts := Options{
		VaultSrc:          vault,
		CasesPath:         filepath.Join(root, "eval", "cases.yaml"),
		ReferenceDatePath: filepath.Join(root, "eval", "REFERENCE_DATE"),
	}
	if rvn := filepath.Join(root, "rvn"); fileExists(rvn) {
		opts.RvnPath = rvn
	}
	if err := Check(opts); err != nil {
		t.Fatal(err)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestCopyVaultSkipsIndex(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, ".raven"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "note.md"), []byte("# n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, ".raven", "index.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "copy")
	if err := CopyVault(src, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "note.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".raven")); !os.IsNotExist(err) {
		t.Fatal("copied derived index")
	}
}
