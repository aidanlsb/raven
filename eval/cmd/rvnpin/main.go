package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	realRvn := strings.TrimSpace(os.Getenv("EVAL_PIN_RVN"))
	vault := strings.TrimSpace(os.Getenv("EVAL_PIN_VAULT"))
	configPath := strings.TrimSpace(os.Getenv("EVAL_PIN_CONFIG"))
	if realRvn == "" || vault == "" {
		fmt.Fprintln(os.Stderr, "rvn is pinned to the evaluation vault, but the pin is not configured")
		os.Exit(2)
	}
	args, err := pinnedArgs(os.Args[1:], vault, configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cmd := exec.Command(realRvn, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func pinnedArgs(args []string, vault, configPath string) ([]string, error) {
	vault = filepath.Clean(vault)
	if err := rejectRetarget(args, vault, configPath); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(args)+2)
	out = append(out, "--vault-path", vault)
	out = append(out, args...)
	return out, nil
}

func rejectRetarget(args []string, vault, configPath string) error {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := splitFlag(arg)
		switch name {
		case "--vault-path":
			if !hasValue {
				if i+1 >= len(args) {
					return fmt.Errorf("rvn is pinned to the evaluation vault")
				}
				i++
				value = args[i]
			}
			if !samePath(value, vault) {
				return fmt.Errorf("rvn is pinned to the evaluation vault")
			}
		case "--vault":
			return fmt.Errorf("rvn is pinned to the evaluation vault")
		case "--config":
			if !hasValue {
				if i+1 >= len(args) {
					return fmt.Errorf("rvn is pinned to the evaluation vault")
				}
				i++
				value = args[i]
			}
			if configPath == "" || !samePath(value, configPath) {
				return fmt.Errorf("rvn is pinned to the evaluation vault")
			}
		}
	}
	cmd, sub := commandWords(args)
	switch cmd {
	case "", "help", "query", "search", "read", "backlinks", "outlinks", "objects":
		return nil
	case "vault":
		if sub == "" || sub == "list" {
			return nil
		}
	}
	return fmt.Errorf("rvn is pinned to the evaluation vault")
}

func splitFlag(arg string) (name, value string, hasValue bool) {
	if !strings.HasPrefix(arg, "-") {
		return "", "", false
	}
	name, value, hasValue = strings.Cut(arg, "=")
	return name, value, hasValue
}

func commandWords(args []string) (string, string) {
	var words []string
	skipNext := false
	for _, arg := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if strings.HasPrefix(arg, "-") {
			name, _, hasValue := splitFlag(arg)
			if !hasValue && flagTakesValue(name) {
				skipNext = true
			}
			continue
		}
		words = append(words, arg)
		if len(words) == 2 {
			break
		}
	}
	if len(words) == 0 {
		return "", ""
	}
	if len(words) == 1 {
		return words[0], ""
	}
	return words[0], words[1]
}

func flagTakesValue(name string) bool {
	switch name {
	case "--vault-path", "--vault", "--config", "--mode", "--limit", "--offset":
		return true
	}
	return false
}

func samePath(got, want string) bool {
	gotAbs, err1 := filepath.Abs(got)
	wantAbs, err2 := filepath.Abs(want)
	if err1 != nil || err2 != nil {
		return filepath.Clean(got) == filepath.Clean(want)
	}
	return filepath.Clean(gotAbs) == filepath.Clean(wantAbs)
}
