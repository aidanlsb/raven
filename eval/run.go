package eval

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Options controls one eval run.
type Options struct {
	RepoRoot            string
	VaultSrc            string
	CasesPath           string
	ReferenceDatePath   string
	RvnPath             string
	OutPath             string
	Modes               []string
	LLM                 *LLM
	Judge               bool
	ExternalCmd         string
	EmbeddingsEndpoint  string
	EmbeddingsAPIKeyEnv string
	Model               string
	GitSHA              string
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
		if opts.LLM != nil {
			opts.Model = opts.LLM.Model
		} else if opts.ExternalCmd != "" {
			opts.Model = "external"
		}
	}
	modes := opts.Modes
	if len(modes) == 0 {
		modes = []string{ModeFiles, ModeKeyword, ModeSemantic}
	}

	var records []Record
	for _, mode := range modes {
		if mode == ModeSemantic && strings.TrimSpace(opts.EmbeddingsEndpoint) == "" {
			records = append(records, Record{
				GitSHA:     opts.GitSHA,
				Model:      opts.Model,
				Mode:       mode,
				Skipped:    true,
				SkipReason: "no embeddings endpoint configured",
			})
			continue
		}
		modeRecords, err := runMode(opts, cases, refDate, mode)
		if err != nil {
			return records, err
		}
		records = append(records, modeRecords...)
	}
	if opts.OutPath != "" {
		if err := os.MkdirAll(filepath.Dir(opts.OutPath), 0o755); err != nil {
			return records, err
		}
		if err := WriteJSONL(opts.OutPath, records); err != nil {
			return records, err
		}
	}
	return records, nil
}

func runMode(opts Options, cases []Case, refDate, mode string) ([]Record, error) {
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
		if err := WriteEmbeddingsConfig(vault, opts.EmbeddingsEndpoint, opts.EmbeddingsAPIKeyEnv); err != nil {
			return nil, err
		}
		if err := runRvn(opts.RvnPath, "reindex", "--vault-path", vault, "--json"); err != nil {
			return nil, fmt.Errorf("semantic reindex: %w", err)
		}
		if err := runRvn(opts.RvnPath, "embed", "--vault-path", vault, "--json"); err != nil {
			return nil, fmt.Errorf("semantic embed: %w", err)
		}
	}

	runner := &Runner{
		LLM:          opts.LLM,
		ExternalCmd:  opts.ExternalCmd,
		ReferenceDay: refDate,
		Model:        opts.Model,
		Tools: Toolset{
			Mode:      mode,
			VaultPath: vault,
			RvnPath:   opts.RvnPath,
		},
	}

	var records []Record
	for _, c := range cases {
		start := time.Now()
		rec := Record{
			GitSHA:   opts.GitSHA,
			Model:    opts.Model,
			Mode:     mode,
			CaseID:   c.ID,
			Category: c.Category,
		}
		result, err := runner.Answer(c)
		rec.WallMS = time.Since(start).Milliseconds()
		rec.ToolCalls = result.ToolCalls
		rec.HasRQL = len(c.RQL) > 0
		rec.UsedRQL = result.QueryCalls > 0
		rec.InputTokens = result.InputTokens
		rec.OutputTokens = result.OutputTokens
		rec.Answer = result.Answer.Answer
		rec.Sources = result.Answer.Sources
		rec.Abstain = result.Answer.Abstain
		if err != nil {
			rec.Error = err.Error()
			records = append(records, rec)
			continue
		}
		grade := Grade(c, result.Answer)
		rec.Pass = grade.Pass
		rec.Reasons = grade.Reasons
		if opts.Judge && c.Judge && opts.LLM != nil {
			pass, usage, judgeErr := Judge(opts.LLM, c, result.Answer)
			rec.InputTokens += usage.InputTokens
			rec.OutputTokens += usage.OutputTokens
			if judgeErr != nil {
				rec.Error = judgeErr.Error()
			} else {
				rec.JudgePass = &pass
				if grade.Pass && !pass {
					rec.Pass = false
					rec.Reasons = append(rec.Reasons, "judge failed")
				}
			}
		}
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
