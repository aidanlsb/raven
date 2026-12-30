package eval

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	ModeFiles    = "files"
	ModeKeyword  = "keyword"
	ModeSemantic = "semantic"
)

// Toolset is the mode-limited tool surface given to the agent.
type Toolset struct {
	Mode      string
	VaultPath string
	RvnPath   string
}

// Specs returns the tool schemas for this mode.
func (t Toolset) Specs() []ToolSpec {
	common := []ToolSpec{
		{Name: "list_dir", Description: "List files and directories under a vault-relative path. Use . for the vault root.", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string", "description": "Vault-relative directory"},
			},
		}},
		{Name: "read_file", Description: "Read a vault file by relative path.", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
			"required": []string{"path"},
		}},
		{Name: "grep", Description: "Search vault files for a regular expression. Returns matching paths and lines.", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern": map[string]any{"type": "string"},
				"path":    map[string]any{"type": "string", "description": "Optional vault-relative subdirectory"},
			},
			"required": []string{"pattern"},
		}},
	}
	if t.Mode == ModeFiles {
		return common
	}
	rvn := []ToolSpec{
		{Name: "rvn_query", Description: "Run an RQL query with rvn query --json.", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":      map[string]any{"type": "string"},
				"count_only": map[string]any{"type": "boolean"},
			},
			"required": []string{"query"},
		}},
		{Name: "rvn_search", Description: t.searchHelp(), Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string"},
			},
			"required": []string{"query"},
		}},
		{Name: "rvn_read", Description: "Read a Raven object by ID or path with rvn read --json.", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"target": map[string]any{"type": "string"},
			},
			"required": []string{"target"},
		}},
		{Name: "rvn_backlinks", Description: "List incoming references with rvn backlinks --json.", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"target": map[string]any{"type": "string"},
			},
			"required": []string{"target"},
		}},
		{Name: "rvn_outlinks", Description: "List outgoing references with rvn outlinks --json.", Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"target": map[string]any{"type": "string"},
			},
			"required": []string{"target"},
		}},
		{Name: "rvn_objects", Description: "List vault objects (id, type, name, path) with rvn objects --json.", Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		}},
	}
	return append(common, rvn...)
}

func (t Toolset) searchHelp() string {
	if t.Mode == ModeSemantic {
		return "Search vault text with rvn search. Semantic search is available; default hybrid mode is used."
	}
	return "Search vault text with rvn search --mode keyword. Semantic search is not available in this mode."
}

// Call runs one tool and returns text for the model.
func (t Toolset) Call(name string, args map[string]any) (string, error) {
	switch name {
	case "list_dir":
		return t.listDir(stringArg(args, "path"))
	case "read_file":
		return t.readFile(stringArg(args, "path"))
	case "grep":
		return t.grep(stringArg(args, "pattern"), stringArg(args, "path"))
	case "rvn_query":
		if t.Mode == ModeFiles {
			return "", fmt.Errorf("rvn is not available in files mode")
		}
		q := stringArg(args, "query")
		cmdArgs := []string{"query", q, "--json", "--vault-path", t.VaultPath}
		if boolArg(args, "count_only") {
			cmdArgs = append(cmdArgs, "--count-only")
		}
		return t.runRvn(cmdArgs...)
	case "rvn_search":
		if t.Mode == ModeFiles {
			return "", fmt.Errorf("rvn is not available in files mode")
		}
		cmdArgs := []string{"search", stringArg(args, "query"), "--json", "--vault-path", t.VaultPath}
		if t.Mode == ModeKeyword {
			cmdArgs = append(cmdArgs, "--mode", "keyword")
		}
		return t.runRvn(cmdArgs...)
	case "rvn_read":
		if t.Mode == ModeFiles {
			return "", fmt.Errorf("rvn is not available in files mode")
		}
		return t.runRvn("read", stringArg(args, "target"), "--json", "--vault-path", t.VaultPath)
	case "rvn_backlinks":
		if t.Mode == ModeFiles {
			return "", fmt.Errorf("rvn is not available in files mode")
		}
		return t.runRvn("backlinks", stringArg(args, "target"), "--json", "--vault-path", t.VaultPath)
	case "rvn_outlinks":
		if t.Mode == ModeFiles {
			return "", fmt.Errorf("rvn is not available in files mode")
		}
		return t.runRvn("outlinks", stringArg(args, "target"), "--json", "--vault-path", t.VaultPath)
	case "rvn_objects":
		if t.Mode == ModeFiles {
			return "", fmt.Errorf("rvn is not available in files mode")
		}
		return t.runRvn("objects", "--json", "--vault-path", t.VaultPath)
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

func (t Toolset) resolve(rel string) (string, error) {
	if rel == "" {
		rel = "."
	}
	clean := filepath.Clean(rel)
	if filepath.IsAbs(clean) {
		return "", fmt.Errorf("path must be vault-relative")
	}
	full := filepath.Join(t.VaultPath, clean)
	relToVault, err := filepath.Rel(t.VaultPath, full)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(relToVault, "..") {
		return "", fmt.Errorf("path escapes the vault")
	}
	return full, nil
}

func (t Toolset) listDir(rel string) (string, error) {
	full, err := t.resolve(rel)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, e := range entries {
		name := e.Name()
		if name == ".raven" || name == ".trash" {
			continue
		}
		if e.IsDir() {
			name += "/"
		}
		b.WriteString(name)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func (t Toolset) readFile(rel string) (string, error) {
	full, err := t.resolve(rel)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	if len(data) > 32_000 {
		data = data[:32_000]
	}
	return string(data), nil
}

func (t Toolset) grep(pattern, rel string) (string, error) {
	if strings.TrimSpace(pattern) == "" {
		return "", fmt.Errorf("pattern is required")
	}
	root, err := t.resolve(rel)
	if err != nil {
		return "", err
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".raven" || name == ".trash" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), ".md") && info.Name() != "raven.yaml" && info.Name() != "schema.yaml" {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		relPath, relErr := filepath.Rel(t.VaultPath, path)
		if relErr != nil {
			relPath = path
		}
		for i, line := range strings.Split(string(data), "\n") {
			if re.MatchString(line) {
				fmt.Fprintf(&b, "%s:%d:%s\n", filepath.ToSlash(relPath), i+1, line)
				if b.Len() > 16_000 {
					b.WriteString("[truncated]\n")
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if b.Len() == 0 {
		return "no matches", nil
	}
	return b.String(), nil
}

func (t Toolset) runRvn(args ...string) (string, error) {
	cmd := exec.Command(t.RvnPath, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	text := out.String()
	if len(text) > 24_000 {
		text = text[:24_000] + "\n[truncated]"
	}
	if err != nil && strings.TrimSpace(text) == "" {
		return "", err
	}
	return text, nil
}

func stringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func boolArg(args map[string]any, key string) bool {
	if args == nil {
		return false
	}
	v, ok := args[key]
	if !ok {
		return false
	}
	b, _ := v.(bool)
	return b
}
