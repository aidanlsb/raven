package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// CLICommand returns an exec.Cmd that runs the rvn binary in an isolated
// environment, so integration tests never depend on the developer's machine:
//
//   - HOME (and USERPROFILE and XDG_CONFIG_HOME) point at a fresh temporary
//     directory, so the binary does not read the user's global Raven config,
//     vault registry, or active vault.
//   - EDITOR and VISUAL are removed, so commands that open files after
//     creating them (such as `new` in human mode) never launch an editor and
//     block the test.
//
// Tests that need a global config pass --config explicitly.
func CLICommand(t testing.TB, binary string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = isolatedCLIEnv(t.TempDir())
	return cmd
}

func isolatedCLIEnv(home string) []string {
	drop := map[string]bool{
		"HOME":            true,
		"USERPROFILE":     true,
		"XDG_CONFIG_HOME": true,
		"EDITOR":          true,
		"VISUAL":          true,
	}
	env := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if drop[strings.ToUpper(key)] {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"HOME="+home,
		"USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
	)
}
