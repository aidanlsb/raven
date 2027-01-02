package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type queryEnvelope struct {
	OK   bool `json:"ok"`
	Data struct {
		Total int `json:"total"`
		Items []struct {
			ID       string         `json:"id"`
			FilePath string         `json:"file_path"`
			Fields   map[string]any `json:"fields"`
		} `json:"items"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// CheckReferenceQueries runs each case's reference RQL against a temp copy of
// the fixture vault and fails if the live result disagrees with the case.
func CheckReferenceQueries(opts Options, cases []Case) error {
	if strings.TrimSpace(opts.RvnPath) == "" {
		return fmt.Errorf("rvn path is required to check reference queries")
	}
	if _, err := os.Stat(opts.RvnPath); err != nil {
		return fmt.Errorf("rvn binary not found at %s; run make build", opts.RvnPath)
	}
	work, err := os.MkdirTemp("", "raven-eval-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	vault := filepath.Join(work, "vault")
	if err := CopyVault(opts.VaultSrc, vault); err != nil {
		return err
	}
	if err := runRvn(opts.RvnPath, "reindex", "--vault-path", vault, "--json"); err != nil {
		return fmt.Errorf("reindex fixture: %w", err)
	}
	for _, c := range cases {
		for i, check := range c.RQL {
			if err := runRQLCheck(opts.RvnPath, vault, c, i, check); err != nil {
				return err
			}
		}
	}
	return nil
}

func runRQLCheck(rvnPath, vault string, c Case, idx int, check RQLCheck) error {
	args := []string{"query", check.Query, "--json", "--vault-path", vault}
	if check.ExpectCount != nil && len(check.ExpectIDs) == 0 && len(check.ExpectSources) == 0 && len(check.ExpectFields) == 0 {
		args = append(args, "--count-only")
	}
	cmd := exec.Command(rvnPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("case %s rql[%d]: %w: %s", c.ID, idx, err, strings.TrimSpace(string(out)))
	}
	var env queryEnvelope
	if err := json.Unmarshal(out, &env); err != nil {
		return fmt.Errorf("case %s rql[%d]: decode: %w", c.ID, idx, err)
	}
	if !env.OK {
		msg := "query failed"
		if env.Error != nil {
			msg = env.Error.Message
		}
		return fmt.Errorf("case %s rql[%d]: %s", c.ID, idx, msg)
	}
	if check.ExpectCount != nil && env.Data.Total != *check.ExpectCount {
		return fmt.Errorf("case %s rql[%d]: count %d, want %d", c.ID, idx, env.Data.Total, *check.ExpectCount)
	}
	if len(check.ExpectIDs) > 0 {
		got := make([]string, 0, len(env.Data.Items))
		for _, item := range env.Data.Items {
			got = append(got, item.ID)
		}
		if !sameStringSet(got, check.ExpectIDs) {
			return fmt.Errorf("case %s rql[%d]: ids %v, want %v", c.ID, idx, got, check.ExpectIDs)
		}
	}
	if len(check.ExpectSources) > 0 {
		got := make([]string, 0, len(env.Data.Items))
		for _, item := range env.Data.Items {
			got = append(got, item.FilePath)
		}
		if !sameStringSet(got, check.ExpectSources) {
			return fmt.Errorf("case %s rql[%d]: sources %v, want %v", c.ID, idx, got, check.ExpectSources)
		}
	}
	if len(check.ExpectFields) > 0 {
		if len(env.Data.Items) != 1 {
			return fmt.Errorf("case %s rql[%d]: field check needs one result, got %d", c.ID, idx, len(env.Data.Items))
		}
		fields := env.Data.Items[0].Fields
		for key, want := range check.ExpectFields {
			got := stringifyField(fields[key])
			if got != want {
				return fmt.Errorf("case %s rql[%d]: field %s = %q, want %q", c.ID, idx, key, got, want)
			}
		}
	}
	return nil
}

func stringifyField(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, stringifyField(item))
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(t)
	}
}

func sameStringSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	a := append([]string(nil), got...)
	b := append([]string(nil), want...)
	sort.Strings(a)
	sort.Strings(b)
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
