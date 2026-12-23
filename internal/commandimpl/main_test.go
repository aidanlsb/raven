package commandimpl

import (
	"os"
	"testing"
)

// TestMain clears $EDITOR so handlers that open files (such as HandleOpen)
// never launch the developer's editor. config.GetEditor falls back to $EDITOR
// when no editor is configured, and a terminal editor would block the test
// until it exits. Parallel tests cannot use t.Setenv, so clear it once here.
func TestMain(m *testing.M) {
	if err := os.Unsetenv("EDITOR"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
