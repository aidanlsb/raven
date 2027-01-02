// Package cli implements the command-line interface.
package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/commands"
	"github.com/aidanlsb/raven/internal/config"
	"github.com/aidanlsb/raven/internal/ui"
)

var (
	// Global flags
	vaultName     string // Named vault from config
	vaultPathFlag string // Explicit path (rare)
	configPath    string
	statePathFlag string // Internal/test-only state path override; not exposed as a flag.

	// Resolved values
	resolvedVaultPath  string
	resolvedConfigPath string
	resolvedStatePath  string
	cfg                *config.Config
)

// rootCmd represents the base command
var rootCmd = &cobra.Command{
	Use:   "rvn",
	Short: "Raven - A personal knowledge system",
	Long: `Raven is a personal knowledge system with typed blocks, traits, and powerful querying.
Built for speed, with plain-text markdown files as the source of truth.

Named for Odin's ravens Huginn (thought) and Muninn (memory), 
who gathered knowledge from across the world.`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		var err error

		// Load global config and apply UI settings for every command, including
		// non-vault commands like `config show` and `version`.
		cfg, resolvedConfigPath, err = loadGlobalConfigWithPath()
		if err != nil {
			return handleStartupError(ErrConfigInvalid, fmt.Sprintf("failed to load config: %v", err), "")
		}
		if cfg == nil {
			cfg = &config.Config{}
		}
		resolvedStatePath = config.ResolveStatePath(statePathFlag, resolvedConfigPath)
		ui.ConfigureStyles()
		ui.ConfigureMarkdownStyle(cfg.UI.MarkdownStyle)

		if !shouldResolveVaultForCommand(cmd) {
			return nil
		}

		// Resolve vault path: explicit path > named vault > active state > default
		if vaultPathFlag != "" {
			// Explicit path takes priority
			resolvedVaultPath = vaultPathFlag
		} else if vaultName != "" {
			// Named vault from --vault flag
			resolvedVaultPath, err = cfg.GetVaultPath(vaultName)
			if err != nil {
				return handleStartupError(
					ErrVaultNotFound,
					fmt.Sprintf("vault '%s' not found", vaultName),
					"Run 'rvn vault list' to see configured vaults",
				)
			}
		} else {
			state, stateErr := config.LoadState(resolvedStatePath)
			if stateErr != nil {
				return handleStartupError(ErrConfigInvalid, fmt.Sprintf("failed to load state: %v", stateErr), "")
			}

			activeVaultName := strings.TrimSpace(state.ActiveVault)
			if activeVaultName != "" {
				resolvedVaultPath, err = cfg.GetVaultPath(activeVaultName)
				if err != nil {
					return handleStartupError(
						ErrVaultNotFound,
						fmt.Sprintf("active vault '%s' not found in config", activeVaultName),
						"Run 'rvn vault list' to see configured vaults, then 'rvn vault use <name>' to replace active_vault or 'rvn vault clear' to use default_vault; pass --vault or --vault-path to override routing for this command",
					)
				}
			} else {
				// Default vault
				resolvedVaultPath, err = cfg.GetDefaultVaultPath()
				if err != nil {
					return handleStartupError(
						ErrVaultNotSpecified,
						"no vault specified",
						`Either:
  1. Use --vault <name> (from config)
  2. Use --vault-path /path/to/vault
  3. Run 'rvn vault use <name>' to set active_vault in state.toml
  4. Run 'rvn vault pin <name>' to set default_vault
  5. Run 'rvn init /path/to/new/vault' to create one`,
					)
				}
			}
		}

		// Verify vault exists
		if _, err := os.Stat(resolvedVaultPath); err != nil {
			if os.IsNotExist(err) {
				return handleStartupError(
					ErrVaultNotFound,
					fmt.Sprintf("vault not found: %s", resolvedVaultPath),
					fmt.Sprintf("Run 'rvn init %s' to create it", resolvedVaultPath),
				)
			}
			return handleStartupError(ErrInternal, fmt.Sprintf("failed to access vault: %v", err), "")
		}

		return nil
	},
}

// Execute runs the CLI.
func Execute() error {
	syncRegistryMetadata(rootCmd)
	jsonRequested := argsRequestJSON(os.Args[1:])
	restoreSilence := applyCommandSilence(rootCmd, jsonRequested)
	defer restoreSilence()

	return emitJSONErrorEnvelope(jsonRequested, commands.RemovedCLICommandError(rootCmd.Execute()))
}

func applyCommandSilence(cmd *cobra.Command, jsonRequested bool) func() {
	type silenceState struct {
		cmd           *cobra.Command
		silenceErrors bool
		silenceUsage  bool
	}
	var previous []silenceState
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c == nil {
			return
		}
		previous = append(previous, silenceState{
			cmd:           c,
			silenceErrors: c.SilenceErrors,
			silenceUsage:  c.SilenceUsage,
		})
		c.SilenceUsage = true
		if jsonRequested {
			c.SilenceErrors = true
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(cmd)
	return func() {
		for i := len(previous) - 1; i >= 0; i-- {
			state := previous[i]
			state.cmd.SilenceErrors = state.silenceErrors
			state.cmd.SilenceUsage = state.silenceUsage
		}
	}
}

// ExitCode maps an error returned by Execute to the process exit code.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, ErrPickCancelled) {
		return 130
	}
	return 1
}

func init() {
	rootCmd.SilenceUsage = true
	rootCmd.SetFlagErrorFunc(flagUsageError)
	rootCmd.PersistentFlags().StringVarP(&vaultName, "vault", "v", "", "Named vault from config")
	rootCmd.PersistentFlags().StringVar(&vaultPathFlag, "vault-path", "", "Explicit path to vault directory")
	rootCmd.PersistentFlags().StringVar(&configPath, "config", "", "Path to config file")
	rootCmd.PersistentFlags().BoolVar(&jsonOutput, "json", false, "Output in JSON format (for agent/script use)")
}

// getVaultPath returns the resolved vault path.
func getVaultPath() string {
	return resolvedVaultPath
}

func getConfigPath() string {
	if strings.TrimSpace(resolvedConfigPath) != "" {
		return resolvedConfigPath
	}
	return config.ResolveConfigPath(configPath)
}

// getConfig returns the loaded config.
func getConfig() *config.Config {
	return cfg
}

func isRootChildCommand(cmd *cobra.Command) bool {
	return cmd != nil && cmd.Parent() != nil && cmd.Parent().Name() == "rvn"
}

func shouldResolveVaultForCommand(cmd *cobra.Command) bool {
	if isExplicitNoVaultRuntimeCommand(cmd) {
		return false
	}
	commandID, ok := registryCommandIDForCommand(cmd)
	if !ok {
		return true
	}
	args := map[string]interface{}{}
	if cmd.Flags().Lookup("path-only") != nil {
		pathOnly, _ := cmd.Flags().GetBool("path-only")
		args["path-only"] = pathOnly
	}
	return commands.RequiresVaultForInvocation(commandID, args)
}

func isExplicitNoVaultRuntimeCommand(cmd *cobra.Command) bool {
	if cmd == nil {
		return false
	}
	name := cmd.Name()
	if hasCommandAncestorNamed(cmd, "help") || hasCommandAncestorNamed(cmd, "completion") {
		return true
	}
	if strings.HasPrefix(name, "__complete") {
		return true
	}
	return isRootChildCommand(cmd) && (name == "mcp" || name == "skill")
}

func hasCommandAncestorNamed(cmd *cobra.Command, want string) bool {
	for cur := cmd; cur != nil; cur = cur.Parent() {
		if cur.Name() == want {
			return true
		}
	}
	return false
}

func loadGlobalConfigWithPath() (*config.Config, string, error) {
	resolvedPath := config.ResolveConfigPath(configPath)

	var loadedCfg *config.Config
	var err error
	if strings.TrimSpace(configPath) != "" {
		if _, statErr := os.Stat(configPath); os.IsNotExist(statErr) {
			return &config.Config{}, resolvedPath, nil
		}
		loadedCfg, err = config.LoadFrom(configPath)
	} else {
		loadedCfg, err = config.Load()
	}
	if err != nil {
		return nil, "", err
	}
	if loadedCfg == nil {
		loadedCfg = &config.Config{}
	}

	return loadedCfg, resolvedPath, nil
}

func handleStartupError(code codes.ErrorCode, message, suggestion string) error {
	if jsonOutput {
		return outputError(code, message, nil, suggestion)
	}
	if suggestion != "" {
		return fmt.Errorf("%s\n\n%s", message, suggestion)
	}
	return fmt.Errorf("%s", message)
}

func argsRequestJSON(args []string) bool {
	for _, arg := range args {
		trimmed := strings.TrimSpace(arg)
		if trimmed == "--json" {
			return true
		}
		if strings.HasPrefix(trimmed, "--json=") {
			return trimmed != "--json=false"
		}
	}
	return false
}
