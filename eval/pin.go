package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type vaultPin struct {
	realRvn    string
	vaultPath  string
	configPath string
	wrapper    string
	home       string
	env        []string
}

func buildRvnPin(dir string) (string, error) {
	name := "rvnpin"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", out, "github.com/aidanlsb/raven/eval/cmd/rvnpin")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build rvn pin wrapper: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return out, nil
}

func setupVaultPin(work, realRvn, vault, pinBin string) (*vaultPin, error) {
	vaultAbs, err := filepath.Abs(vault)
	if err != nil {
		return nil, err
	}
	realAbs, err := filepath.Abs(realRvn)
	if err != nil {
		return nil, err
	}
	home := filepath.Join(work, "home")
	configDir := filepath.Join(home, ".config", "raven")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return nil, err
	}
	configPath := filepath.Join(configDir, "config.toml")
	configBody := fmt.Sprintf("default_vault = \"eval\"\n\n[vaults]\neval = %q\n", vaultAbs)
	if err := os.WriteFile(configPath, []byte(configBody), 0o644); err != nil {
		return nil, err
	}
	stateBody := "version = 1\nactive_vault = \"eval\"\n"
	if err := os.WriteFile(filepath.Join(configDir, "state.toml"), []byte(stateBody), 0o644); err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		winDir := filepath.Join(home, "AppData", "Roaming", "raven")
		if err := os.MkdirAll(winDir, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(winDir, "config.toml"), []byte(configBody), 0o644); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(winDir, "state.toml"), []byte(stateBody), 0o644); err != nil {
			return nil, err
		}
	}

	binDir := filepath.Join(work, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return nil, err
	}
	wrapperName := "rvn"
	if runtime.GOOS == "windows" {
		wrapperName = "rvn.exe"
	}
	wrapper := filepath.Join(binDir, wrapperName)
	if err := copyExecutable(pinBin, wrapper); err != nil {
		return nil, err
	}

	pin := &vaultPin{
		realRvn:    realAbs,
		vaultPath:  vaultAbs,
		configPath: configPath,
		wrapper:    wrapper,
		home:       home,
	}
	pin.env = pinEnviron(os.Environ(), pin)
	if err := pin.preflight(); err != nil {
		return nil, err
	}
	return pin, nil
}

func pinEnviron(base []string, pin *vaultPin) []string {
	binDir := filepath.Dir(pin.wrapper)
	out := append([]string{}, base...)
	out = append(out,
		"HOME="+pin.home,
		"USERPROFILE="+pin.home,
		"XDG_CONFIG_HOME="+filepath.Join(pin.home, ".config"),
		"APPDATA="+filepath.Join(pin.home, "AppData", "Roaming"),
		"LOCALAPPDATA="+filepath.Join(pin.home, "AppData", "Local"),
		"EVAL_PIN_RVN="+pin.realRvn,
		"EVAL_PIN_VAULT="+pin.vaultPath,
		"EVAL_PIN_CONFIG="+pin.configPath,
		"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	return out
}

func (p *vaultPin) preflight() error {
	cmd := exec.Command(p.wrapper, "vault", "list", "--json")
	cmd.Env = p.env
	cmd.Dir = p.vaultPath
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("eval vault preflight: %w: %s", err, strings.TrimSpace(string(out)))
	}
	got, err := vaultPathFromCurrent(out)
	if err != nil {
		return fmt.Errorf("eval vault preflight: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if !sameResolvedPath(got, p.vaultPath) {
		return fmt.Errorf("eval vault preflight: rvn resolved %s, want temp vault %s", got, p.vaultPath)
	}

	query := exec.Command(p.wrapper, "query", "type:person", "--count-only", "--json")
	query.Env = p.env
	query.Dir = p.vaultPath
	if out, err := query.CombinedOutput(); err != nil {
		return fmt.Errorf("eval vault preflight query: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func vaultPathFromCurrent(raw []byte) (string, error) {
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Path         string `json:"path"`
			CurrentVault *struct {
				Path string `json:"path"`
			} `json:"current_vault"`
			Current *struct {
				Path string `json:"path"`
			} `json:"current"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", err
	}
	if env.Data.CurrentVault != nil && env.Data.CurrentVault.Path != "" {
		return env.Data.CurrentVault.Path, nil
	}
	if env.Data.Current != nil && env.Data.Current.Path != "" {
		return env.Data.Current.Path, nil
	}
	if env.Data.Path != "" {
		return env.Data.Path, nil
	}
	return "", fmt.Errorf("vault list did not report a current path")
}

func sameResolvedPath(got, want string) bool {
	gotAbs, err1 := filepath.Abs(got)
	wantAbs, err2 := filepath.Abs(want)
	if err1 != nil || err2 != nil {
		return filepath.Clean(got) == filepath.Clean(want)
	}
	gotEval, err1 := filepath.EvalSymlinks(gotAbs)
	wantEval, err2 := filepath.EvalSymlinks(wantAbs)
	if err1 == nil {
		gotAbs = gotEval
	}
	if err2 == nil {
		wantAbs = wantEval
	}
	return filepath.Clean(gotAbs) == filepath.Clean(wantAbs)
}

func copyExecutable(src, dest string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0o755)
}
