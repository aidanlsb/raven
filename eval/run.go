package eval

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultMagpieEndpoint = "http://127.0.0.1:8182/v1"

// Options controls one eval run.
type Options struct {
	RepoRoot           string
	VaultSrc           string
	CasesPath          string
	ReferenceDatePath  string
	RvnPath            string
	OutPath            string
	Modes              []string
	ExternalCmd        string
	EmbeddingsEndpoint string
	Model              string
	GitSHA             string
	Resume             bool
	Progress           io.Writer
}

// Check validates the fixture and cases without calling a model.
func Check(opts Options) error {
	n, err := CountNotes(opts.VaultSrc)
	if err != nil {
		return err
	}
	if n < MinNotes || n > MaxNotes {
		return fmt.Errorf("vault has %d notes, want %d-%d", n, MinNotes, MaxNotes)
	}
	cases, err := LoadCases(opts.CasesPath)
	if err != nil {
		return err
	}
	if _, err := LoadReferenceDate(opts.ReferenceDatePath); err != nil {
		return err
	}
	for _, c := range cases {
		for _, src := range c.ExpectedSources {
			if _, err := os.Stat(filepath.Join(opts.VaultSrc, src)); err != nil {
				return fmt.Errorf("case %s: missing source %s", c.ID, src)
			}
		}
	}
	if strings.TrimSpace(opts.RvnPath) != "" {
		if err := CheckReferenceQueries(opts, cases); err != nil {
			return err
		}
	}
	return nil
}

// Run executes the selected modes and writes a JSONL report.
func Run(opts Options) ([]Record, error) {
	if strings.TrimSpace(opts.ExternalCmd) == "" {
		return nil, fmt.Errorf("EVAL_AGENT_CMD is required")
	}
	if err := Check(opts); err != nil {
		return nil, err
	}
	cases, err := LoadCases(opts.CasesPath)
	if err != nil {
		return nil, err
	}
	refDate, err := LoadReferenceDate(opts.ReferenceDatePath)
	if err != nil {
		return nil, err
	}
	if opts.GitSHA == "" {
		opts.GitSHA = gitSHA(opts.RepoRoot)
	}
	if opts.Model == "" {
		opts.Model = "external"
	}
	if strings.TrimSpace(opts.EmbeddingsEndpoint) == "" {
		opts.EmbeddingsEndpoint = defaultMagpieEndpoint
	}
	modes := opts.Modes
	if len(modes) == 0 {
		modes = []string{ModeFiles, ModeKeyword, ModeSemantic}
	}

	progress := opts.Progress
	if progress == nil {
		progress = os.Stderr
	}

	pinDir, err := os.MkdirTemp("", "raven-eval-pin-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(pinDir)
	pinBin := ""
	if strings.TrimSpace(opts.RvnPath) != "" {
		pinBin, err = buildRvnPin(pinDir)
		if err != nil {
			return nil, err
		}
	}

	var report *os.File
	var records []Record
	done := map[string]bool{}
	if opts.OutPath != "" {
		f, existing, err := openReport(opts.OutPath, opts.Resume)
		if err != nil {
			return nil, err
		}
		report = f
		defer report.Close()
		records = existing
		done = completedKeys(existing)
	}

	for _, mode := range modes {
		modeRecords, err := runMode(opts, cases, refDate, mode, done, report, progress, pinBin)
		records = append(records, modeRecords...)
		if err != nil {
			return records, err
		}
	}
	if report != nil {
		if err := report.Sync(); err != nil {
			return records, err
		}
	}
	return records, nil
}

func runMode(opts Options, cases []Case, refDate, mode string, done map[string]bool, report *os.File, progress io.Writer, pinBin string) ([]Record, error) {
	work, err := os.MkdirTemp("", "raven-eval-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	vault := filepath.Join(work, "vault")
	if err := CopyVault(opts.VaultSrc, vault); err != nil {
		return nil, err
	}
	if mode != ModeFiles {
		if err := runRvn(opts.RvnPath, "reindex", "--vault-path", vault, "--json"); err != nil {
			return nil, fmt.Errorf("%s reindex: %w", mode, err)
		}
	}
	if mode == ModeSemantic {
		if err := WriteEmbeddingsConfig(vault, opts.EmbeddingsEndpoint); err != nil {
			return nil, err
		}
		if err := runRvn(opts.RvnPath, "reindex", "--vault-path", vault, "--json"); err != nil {
			return nil, fmt.Errorf("semantic reindex: %w", err)
		}
		if err := runRvn(opts.RvnPath, "embed", "--vault-path", vault, "--json"); err != nil {
			return nil, fmt.Errorf("semantic embed: %w", err)
		}
	}

	rvnPath := opts.RvnPath
	var agentEnv []string
	if mode != ModeFiles {
		if pinBin == "" {
			return nil, fmt.Errorf("rvn pin wrapper is required in %s mode", mode)
		}
		pin, err := setupVaultPin(work, opts.RvnPath, vault, pinBin)
		if err != nil {
			return nil, err
		}
		rvnPath = pin.wrapper
		agentEnv = pin.env
	}

	runner := &Runner{
		ExternalCmd:  opts.ExternalCmd,
		ReferenceDay: refDate,
		Env:          agentEnv,
		Tools: Toolset{
			Mode:      mode,
			VaultPath: vault,
			RvnPath:   rvnPath,
			Env:       agentEnv,
		},
	}

	var records []Record
	total := len(cases)
	for i, c := range cases {
		index := i + 1
		if done[recordKey(mode, c.ID)] {
			fmt.Fprintln(progress, FormatProgress(mode, c.ID, index, total, "skip", 0))
			continue
		}
		start := time.Now()
		rec := Record{
			GitSHA:   opts.GitSHA,
			Model:    opts.Model,
			Mode:     mode,
			CaseID:   c.ID,
			Category: c.Category,
			HasRQL:   len(c.RQL) > 0,
		}
		result, err := runner.Answer(c)
		elapsed := time.Since(start)
		rec.WallMS = elapsed.Milliseconds()
		rec.ToolCalls = result.ToolCalls
		rec.UsedRQL = result.UsedRQL
		rec.InputTokens = result.InputTokens
		rec.OutputTokens = result.OutputTokens
		rec.Answer = result.Answer.Answer
		rec.Sources = result.Answer.Sources
		rec.Abstain = result.Answer.Abstain
		if err != nil {
			rec.Error = err.Error()
		} else {
			grade := Grade(c, result.Answer)
			rec.Pass = grade.Pass
			rec.Reasons = grade.Reasons
		}
		if report != nil {
			if err := appendJSONL(report, rec); err != nil {
				return records, err
			}
		}
		fmt.Fprintln(progress, FormatProgress(mode, c.ID, index, total, caseStatus(rec), elapsed))
		records = append(records, rec)
	}
	return records, nil
}

func runRvn(rvn string, args ...string) error {
	cmd := exec.Command(rvn, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func gitSHA(repo string) string {
	cmd := exec.Command("git", "-C", repo, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
