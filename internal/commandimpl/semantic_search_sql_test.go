package commandimpl

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func sqlOpenIndex(t *testing.T, vaultPath string) (*sql.DB, error) {
	t.Helper()
	return sql.Open("sqlite", filepath.Join(vaultPath, ".raven", "index.db"))
}
