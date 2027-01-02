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
	rvnPath := fs.String("rvn", "", "path to the rvn binary")
	resume := fs.Bool("resume", false, "skip cases already present in the report")
	regrade := fs.Bool("regrade", false, "re-grade an existing report against the current cases; do not call the agent")
	if err := fs.Parse(args); err != nil {
		return err
	}

	root, err := findRepoRoot()
	if err != nil {
		return err
	}
	opts := eval.Options{
		RepoRoot:           root,
		VaultSrc:           filepath.Join(root, "eval", "vault"),
		CasesPath:          filepath.Join(root, "eval", "cases.yaml"),
		ReferenceDatePath:  filepath.Join(root, "eval", "REFERENCE_DATE"),
		OutPath:            *out,
		Modes:              splitModes(*modes),
		ExternalCmd:        os.Getenv("EVAL_AGENT_CMD"),
		EmbeddingsEndpoint: strings.TrimSpace(os.Getenv("EVAL_EMBEDDINGS_ENDPOINT")),
		Model:              strings.TrimSpace(os.Getenv("EVAL_AGENT_NAME")),
		Resume:             *resume,
		Progress:           os.Stderr,
	}
	if opts.OutPath == "" {
		opts.OutPath = filepath.Join(root, "eval", "out", "report.jsonl")
	}
	if *rvnPath != "" {
		opts.RvnPath = *rvnPath
	} else {
		opts.RvnPath = filepath.Join(root, "rvn")
	}

	if *regrade {
		if err := eval.RegradeFile(opts.CasesPath, opts.OutPath); err != nil {
			return err
		}
		records, err := eval.ReadJSONL(opts.OutPath)
		if err != nil {
			return err
		}
		eval.WriteSummary(os.Stdout, eval.Summarize(records))
		fmt.Printf("regraded %s\n", opts.OutPath)
		return nil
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

	if strings.TrimSpace(opts.ExternalCmd) == "" {
		return fmt.Errorf("set EVAL_AGENT_CMD to a local agent command")
	}

	if _, err := os.Stat(opts.RvnPath); err != nil {
		return fmt.Errorf("rvn binary not found at %s; run make build", opts.RvnPath)
	}

	_, runErr := eval.Run(opts)
	records, readErr := eval.ReadJSONL(opts.OutPath)
	if readErr != nil && runErr == nil {
		return readErr
	}
	if len(records) > 0 {
		eval.WriteSummary(os.Stdout, eval.Summarize(records))
		fmt.Printf("wrote %s\n", opts.OutPath)
	}
	if runErr != nil {
		return runErr
	}
	return readErr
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
