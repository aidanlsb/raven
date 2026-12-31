package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aidanlsb/raven/eval"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "validate the fixture vault and cases; do not call a model")
	out := fs.String("out", "", "JSONL report path (default eval/out/report.jsonl)")
	modes := fs.String("modes", "files,keyword,semantic", "comma-separated modes: files, keyword, semantic")
	judge := fs.Bool("judge", false, "run the optional LLM judge on free-form cases")
	rvnPath := fs.String("rvn", "", "path to the rvn binary")
	if err := fs.Parse(args); err != nil {
		return err
	}

	root, err := findRepoRoot()
	if err != nil {
		return err
	}
	opts := eval.Options{
		RepoRoot:            root,
		VaultSrc:            filepath.Join(root, "eval", "vault"),
		CasesPath:           filepath.Join(root, "eval", "cases.yaml"),
		ReferenceDatePath:   filepath.Join(root, "eval", "REFERENCE_DATE"),
		OutPath:             *out,
		Modes:               splitModes(*modes),
		Judge:               *judge || os.Getenv("EVAL_JUDGE") == "1",
		ExternalCmd:         os.Getenv("EVAL_AGENT_CMD"),
		EmbeddingsEndpoint:  firstEnv("EVAL_EMBEDDINGS_ENDPOINT", "EMBEDDING_ENDPOINT"),
		EmbeddingsAPIKeyEnv: os.Getenv("EVAL_EMBEDDINGS_API_KEY_ENV"),
		Model:               firstEnv("EVAL_LLM_MODEL", "OPENAI_MODEL"),
	}
	if opts.OutPath == "" {
		opts.OutPath = filepath.Join(root, "eval", "out", "report.jsonl")
	}
	if *rvnPath != "" {
		opts.RvnPath = *rvnPath
	} else {
		opts.RvnPath = filepath.Join(root, "rvn")
	}

	if *checkOnly {
		if _, err := os.Stat(opts.RvnPath); err != nil {
			return fmt.Errorf("rvn binary not found at %s; run make build", opts.RvnPath)
		}
		if err := eval.Check(opts); err != nil {
			return err
		}
		cases, err := eval.LoadCases(opts.CasesPath)
		if err != nil {
			return err
		}
		n, _ := eval.CountNotes(opts.VaultSrc)
		rqlCases := 0
		for _, c := range cases {
			if len(c.RQL) > 0 {
				rqlCases++
			}
		}
		fmt.Printf("eval check ok: %d notes, %d cases, %d with reference RQL\n", n, len(cases), rqlCases)
		for cat, count := range eval.CategoryCounts(cases) {
			fmt.Printf("  %s: %d\n", cat, count)
		}
		return nil
	}

	if opts.ExternalCmd == "" {
		base := firstEnv("EVAL_LLM_BASE_URL", "OPENAI_BASE_URL")
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		key := firstEnv("EVAL_LLM_API_KEY", "OPENAI_API_KEY")
		if opts.Model == "" || key == "" {
			return fmt.Errorf("set EVAL_LLM_MODEL and EVAL_LLM_API_KEY (or OPENAI_API_KEY), or set EVAL_AGENT_CMD")
		}
		opts.LLM = &eval.LLM{BaseURL: base, APIKey: key, Model: opts.Model}
	}

	if _, err := os.Stat(opts.RvnPath); err != nil {
		return fmt.Errorf("rvn binary not found at %s; run make build", opts.RvnPath)
	}

	records, err := eval.Run(opts)
	if err != nil {
		return err
	}
	sum := eval.Summarize(records)
	eval.WriteSummary(os.Stdout, sum)
	fmt.Printf("wrote %s\n", opts.OutPath)
	return nil
}

func splitModes(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func findRepoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "eval", "cases.yaml")); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find repo root from %s", wd)
		}
		dir = parent
	}
}
