package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aidanlsb/raven/internal/app"
	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/querysvc"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

var queryCmd = &cobra.Command{
	Use:   "query <query-string>",
	Short: "Run a query using the Raven query language",
	Long: `Query items, sections, traits, reference edges, or outgoing link edges using the Raven query language.

Query roots:
  type:<type> [predicates]    Query items of a type
  section [predicates]        Query heading-derived sections
  trait:<name> [predicates]   Query traits by name
  ref [predicates]            Query indexed Raven reference mentions
  link [predicates]           Query indexed outgoing Markdown link edges

Predicates for type queries:
  .field==value      Field equals value
  exists(.field)     Field exists (has a value)
  !.field==value     Field does not equal value
  oneof(.field, [...]) Field matches any listed scalar value
  includes(.field, "text") Substring match
  has(trait:...)      Has a directly scoped trait
  has(section...)     Has a directly scoped section
  has(ref ...)        Has a directly sourced reference mention
  has(link ...)       Has a directly sourced file or URL link
  contains(trait:...) Recursively contains a matching trait
  contains(section...) Recursively contains a matching section
  contains(ref to(...)) File contains a matching reference mention
  contains(link ...)    File contains a matching outgoing file or URL link
  referenced(ref ...)   Referenced by a matching ref edge
  content("term")       Full-text search on item content

Predicates for trait queries:
  .value==val      Trait value equals val
  oneof(.value, [...]) Value matches any listed scalar value
  in(type:...)       Direct scope matches nested type query
  in(section...)     Direct scope matches nested section query
  within(type:...)   Any scope matches nested type query
  within(section...) Any scope matches nested section query
  at(trait:...)        Co-located with trait matching nested trait query
  at(ref to(...))      Line contains a matching reference mention
  at(link ...)         Line contains a matching file or URL link
  content("term")      Line content contains term

Predicates for section queries:
  .title==Tasks        Section field equals value
  within(type:...)     Any containing scope matches nested query
  contains(trait:...)  Recursively contains a matching trait
  has(ref ...)         Section directly contains a matching reference
  contains(ref to(...)) Subtree contains a matching reference mention
  contains(link ...)   Subtree contains a matching file or URL link
  referenced(ref ...)  Section is referenced by a matching ref edge

Predicates for ref queries:
  to([[target]])         Target matches a wikilink, type/section query, or binding
  from([[source]])       Source matches a wikilink, type/section query, or binding
  in(type:...)           Direct source scope matches nested query
  within(type:...)       Recursive source scope matches nested query
  .field==owner          Frontmatter field name equals value
  .raw_target=="..."     Authored target equality

Predicates for link queries:
  .ext==pdf              Link target extension equals value
  .is_image==true        Link is an image
  .scheme==url           Link target scheme is file, url, or other
  .normalized_key=="..." Case-sensitive canonical target equality
  .raw_target=="..."     Case-sensitive authored target equality
  includes(.raw_target, "text") String match on the authored target
  includes(.display, "text") String match on the display or alt text
  in(type:...)           Direct source scope matches a type query
  within(type:...)       Source file matches a type query
  within(section ...)    Link occurs in a matching section subtree

contains(ref)/contains(link) on type roots inspect the whole file (including
section-fragment source IDs such as objectId#slug). Section roots inspect
the complete subtree. Trait roots use at(ref)/at(link) for the source line.
All link fields are present, so exists()/!exists() are invalid; use an empty
comparison such as .ext=="" when appropriate. The link root keeps URLs and
files only; Raven references use the ref root.

Boolean operators:
  !pred            NOT
  pred1 pred2      AND (space-separated)
  pred1 | pred2    OR

Result sorting (top-level only; repeatable):
  sort(.field)           Ascending (default)
  sort(.field, desc)     Descending
  sort(.priority, desc) sort(.title)  Multi-field priority
  Missing values sort last. Page with --limit/--offset.

Saved query inputs must be declared with args: in raven.yaml when using {{args.<name>}}.
You can then pass inputs either by position (following args order) or as key=value pairs.
Saved queries store only their RQL definition, declared args, and description.
Pass execution flags such as --no-refresh, --limit, --apply, and --confirm each time
you invoke the saved query. Queries refresh stale files automatically unless
--no-refresh is set or auto_reindex is false.

Use --browse to open an interactive Raven picker with filtering, preview, and
editor handoff for the selected result.
Use --no-links to disable clickable terminal hyperlinks in human-readable
results.


Examples:
  rvn query "type:project .status==active"
  rvn query "type:meeting has(trait:due)"
  rvn query "section .title==Tasks"
  rvn query "trait:due .value<today"
  rvn query "link .ext==pdf within(type:project)"
  rvn query "trait:todo content(\"my task\")"
  rvn query "trait:highlight in(type:book .status==reading)"
  rvn query tasks                    # Run saved query
  rvn query project-todos raven      # Positional input (args: [project])
  rvn query project-todos project=projects/raven
  rvn query saved list               # Manage saved queries`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		noLinks, _ := cmd.Flags().GetBool("no-links")
		setHyperlinksDisabled(noLinks)

		if len(args) == 0 {
			return handleErrorMsg(ErrMissingArgument, "specify a query string", "Run 'rvn query saved list' to see saved queries")
		}

		rawQuery := joinQueryArgs(args)

		inputs, err := parseInputsFlag(cmd)
		if err != nil {
			return err
		}
		projections, err := parseProjectFlag(cmd)
		if err != nil {
			return err
		}

		// Saved-query resolution lives in querysvc so the CLI never reimplements
		// it. Runtime behavior comes only from flags on this invocation.
		rt, err := vaultruntime.New(getVaultPath(), vaultruntime.Options{SkipSchema: true})
		if err != nil {
			return handleCanonicalFailure(commandexec.Failure(
				"CONFIG_INVALID",
				"failed to load vault config",
				nil,
				"Fix raven.yaml and try again",
			))
		}
		defer rt.Close()
		runOpts, err := querysvc.ResolveRunOptions(rt, rawQuery, savedQueryOptionsFromFlags(cmd))
		if err != nil {
			// If resolution fails (e.g., saved query with required inputs but only
			// --inputs flag provided, no positional), defer to canonical handler.
			if inputs != nil {
				runOpts = &querysvc.RunOptions{
					ResolvedQuery: rawQuery,
					IsSaved:       false,
				}
				overrides := savedQueryOptionsFromFlags(cmd)
				if overrides != nil {
					runOpts.Refresh = overrides.Refresh != nil && *overrides.Refresh
					runOpts.RefreshExplicit = overrides.Refresh != nil
					runOpts.NoRefresh = overrides.NoRefresh != nil && *overrides.NoRefresh
					runOpts.IDs = overrides.IDs != nil && *overrides.IDs
					runOpts.Limit = derefInt(overrides.Limit)
					runOpts.Offset = derefInt(overrides.Offset)
					runOpts.CountOnly = overrides.CountOnly != nil && *overrides.CountOnly
					runOpts.Apply = overrides.Apply
					runOpts.Confirm = overrides.Confirm != nil && *overrides.Confirm
					runOpts.Browse = overrides.Browse != nil && *overrides.Browse
					runOpts.Pipe = overrides.Pipe
				}
			} else {
				return handleCanonicalFailure(commandexec.FromServiceError(err))
			}
		}

		browse := runOpts.Browse
		SetPipeFormat(runOpts.Pipe)
		if browse {
			if handled, err := validateInteractiveBrowse(true); handled || err != nil {
				return err
			}
			if runOpts.IDs || runOpts.CountOnly || len(runOpts.Apply) > 0 {
				return handleErrorMsg(ErrInvalidInput, "--browse cannot be used with --ids, --count-only, or --apply", "Run the query without browse for machine-readable or bulk modes")
			}
			if runOpts.Pipe != nil && *runOpts.Pipe {
				return handleErrorMsg(ErrInvalidInput, "--browse cannot be used with --pipe", "Use --no-pipe or remove --browse")
			}
			if projections != nil {
				return handleErrorMsg(ErrInvalidInput, "--browse cannot be used with --project", "Run the query without --browse to see projected values")
			}
		}

		// Use rawQuery for display (runOpts.ResolvedQuery would fail if inputs
		// are only in --inputs flag). The canonical handler does the real resolution.
		displayQuery := rawQuery
		if runOpts.IsSaved {
			displayQuery = runOpts.SavedName
		}

		// --apply routes through the canonical bulk apply flow (preview + confirm).
		if len(runOpts.Apply) > 0 {
			return runCanonicalQuery(displayQuery, withQueryRefreshArgs(runOpts, map[string]interface{}{
				"query_string": rawQuery,
				"apply":        runOpts.Apply,
				"confirm":      runOpts.Confirm,
				"inputs":       inputs,
				"project":      projections,
			}))
		}

		return runCanonicalQuery(displayQuery, withQueryRefreshArgs(runOpts, map[string]interface{}{
			"query_string": rawQuery,
			"ids":          runOpts.IDs,
			"limit":        runOpts.Limit,
			"offset":       runOpts.Offset,
			"count-only":   runOpts.CountOnly,
			"browse":       browse,
			"inputs":       inputs,
			"project":      projections,
		}))
	},
}

// runCanonicalQuery executes the query through the canonical command path and
// renders the result. All query semantics (parsing, saved-query resolution,
// execution, apply) live in commandimpl; this wrapper only decides between JSON,
// bulk-apply, and human rendering. queryStr is the resolved query string, used
// only for human-readable labels and empty-result messages.
func runCanonicalQuery(queryStr string, args map[string]interface{}) error {
	return renderCanonicalQueryResult(queryStr, args, executeCanonicalQuery(args))
}

func renderCanonicalQueryResult(queryStr string, args map[string]interface{}, result commandexec.Result) error {
	if hasQueryApply(args) {
		return renderCanonicalQueryApplyResult(args, result)
	}
	if !result.OK {
		if result.Error == nil {
			if isJSONOutput() {
				return outputCanonicalResultJSON(result)
			}
			return handleErrorMsg(ErrInternal, "command execution failed", "")
		}
		return handleCanonicalFailure(result)
	}

	if isJSONOutput() {
		return outputCanonicalResultJSON(result)
	}

	return renderCanonicalQueryHuman(queryStr, result.Data, boolValue(args["browse"]))
}

func executeCanonicalQuery(args map[string]interface{}) commandexec.Result {
	return app.CommandInvoker().Execute(context.Background(), commandexec.Request{
		CommandID: "query",
		VaultPath: getVaultPath(),
		Caller:    commandexec.CallerCLI,
		Args:      args,
	})
}

func renderCanonicalQueryApplyResult(args map[string]interface{}, result commandexec.Result) error {
	if !result.OK {
		if isJSONOutput() {
			return outputJSON(result)
		}
		if result.Error != nil {
			return handleErrorWithDetails(result.Error.Code, result.Error.Message, result.Error.Suggestion, result.Error.Details)
		}
		return handleErrorMsg(ErrInternal, "command execution failed", "")
	}

	if err := renderCanonicalBulkResult(result); err != nil {
		return err
	}

	if !isJSONOutput() && !boolValue(args["confirm"]) && promptForConfirm("Apply changes?") {
		confirmedArgs := copyArgsMap(args)
		confirmedArgs["confirm"] = true
		applyResult := executeCanonicalQuery(confirmedArgs)
		if !applyResult.OK {
			if applyResult.Error != nil {
				return handleErrorWithDetails(applyResult.Error.Code, applyResult.Error.Message, applyResult.Error.Suggestion, applyResult.Error.Details)
			}
			return handleErrorMsg(ErrInternal, "command execution failed", "")
		}
		return renderCanonicalBulkResult(applyResult)
	}

	return nil
}

func hasQueryApply(args map[string]interface{}) bool {
	return len(stringSliceFromAny(args["apply"])) > 0
}

func withQueryRefreshArgs(opts *querysvc.RunOptions, args map[string]interface{}) map[string]interface{} {
	if opts == nil {
		return args
	}
	if opts.NoRefresh {
		args["no-refresh"] = true
		return args
	}
	if opts.RefreshExplicit {
		args["refresh"] = opts.Refresh
	}
	return args
}

func copyArgsMap(args map[string]interface{}) map[string]interface{} {
	if args == nil {
		return nil
	}
	out := make(map[string]interface{}, len(args))
	for key, value := range args {
		out[key] = value
	}
	return out
}

// joinQueryArgs joins command-line arguments into a single query string.
func joinQueryArgs(args []string) string {
	if len(args) == 1 {
		return args[0]
	}

	return strings.Join(args, " ")
}

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// parseInputsFlag parses the --inputs JSON flag into a map suitable for
// passing to the canonical query handler.
func parseInputsFlag(cmd *cobra.Command) (map[string]interface{}, error) {
	raw, _ := cmd.Flags().GetString("inputs")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, handleErrorMsg(ErrInvalidInput,
			fmt.Sprintf("invalid --inputs JSON: %s", err.Error()),
			"Ensure the JSON is a valid object")
	}
	return decoded, nil
}

// parseProjectFlag parses the --project JSON flag into the object the canonical
// query handler expects. It returns nil when the flag is unset.
func parseProjectFlag(cmd *cobra.Command) (map[string]interface{}, error) {
	raw, _ := cmd.Flags().GetString("project")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, handleErrorMsg(ErrInvalidInput,
			fmt.Sprintf("invalid --project JSON: %s", err.Error()),
			`Pass an object such as {"due": {"query": "trait:due at($t)", "select": "value"}}`)
	}
	return decoded, nil
}

// savedQueryOptionsFromFlags builds invocation-scoped query options from only
// the flags the user explicitly set on cmd.
func savedQueryOptionsFromFlags(cmd *cobra.Command) *querysvc.RunOptionOverrides {
	options := &querysvc.RunOptionOverrides{}
	if cmd.Flags().Changed("refresh") {
		value, _ := cmd.Flags().GetBool("refresh")
		options.Refresh = &value
	}
	if cmd.Flags().Changed("no-refresh") {
		value, _ := cmd.Flags().GetBool("no-refresh")
		options.NoRefresh = &value
	}
	if cmd.Flags().Changed("ids") {
		value, _ := cmd.Flags().GetBool("ids")
		options.IDs = &value
	}
	if cmd.Flags().Changed("limit") {
		value, _ := cmd.Flags().GetInt("limit")
		options.Limit = &value
	}
	if cmd.Flags().Changed("offset") {
		value, _ := cmd.Flags().GetInt("offset")
		options.Offset = &value
	}
	if cmd.Flags().Changed("count-only") {
		value, _ := cmd.Flags().GetBool("count-only")
		options.CountOnly = &value
	}
	if cmd.Flags().Changed("apply") {
		value, _ := cmd.Flags().GetStringArray("apply")
		options.Apply = append([]string(nil), value...)
	}
	if cmd.Flags().Changed("confirm") {
		value, _ := cmd.Flags().GetBool("confirm")
		options.Confirm = &value
	}
	if cmd.Flags().Changed("pipe") {
		value, _ := cmd.Flags().GetBool("pipe")
		options.Pipe = &value
	} else if cmd.Flags().Changed("no-pipe") {
		noPipe, _ := cmd.Flags().GetBool("no-pipe")
		if noPipe {
			value := false
			options.Pipe = &value
		}
	}
	if cmd.Flags().Changed("browse") {
		value, _ := cmd.Flags().GetBool("browse")
		options.Browse = &value
	}
	if options.IsEmpty() {
		return nil
	}
	return options
}

func init() {
	queryCmd.Flags().Bool("refresh", false, "Force a refresh before querying, even when auto_reindex is false")
	queryCmd.Flags().Bool("no-refresh", false, "Skip incrementally reindexing changed, new, and deleted files before this query")
	queryCmd.MarkFlagsMutuallyExclusive("refresh", "no-refresh")
	queryCmd.Flags().Bool("ids", false, "Output only result IDs; link queries output source IDs, one per edge")
	queryCmd.Flags().Int("limit", 0, "Maximum number of query results to return (0 means no limit)")
	queryCmd.Flags().Int("offset", 0, "Zero-based offset for query results")
	queryCmd.Flags().Bool("count-only", false, "Return only the total count of matches (no items or IDs)")
	queryCmd.Flags().StringArray("apply", nil, "Apply a bulk operation to query results (format: command args...)")
	queryCmd.Flags().Bool("confirm", false, "Apply changes (without this flag, shows preview only)")
	queryCmd.Flags().Bool("pipe", false, "Force pipe-friendly output for shell pipelines (jq, head, sort)")
	queryCmd.Flags().Bool("no-pipe", false, "Force human-readable output format")
	queryCmd.Flags().Bool("browse", false, "Interactively browse query results in Raven's picker and open the selected result")
	queryCmd.Flags().Bool("no-links", false, "Disable clickable hyperlinks in terminal output")
	queryCmd.Flags().String("inputs", "", "Saved query inputs as JSON object")
	queryCmd.Flags().String("project", "", "Per-row projections as a JSON object mapping each name to {query, select}")

	querySavedCmd.AddCommand(querySavedListCmd)
	querySavedCmd.AddCommand(querySavedGetCmd)
	querySavedCmd.AddCommand(querySavedSetCmd)
	querySavedCmd.AddCommand(querySavedRemoveCmd)
	queryCmd.AddCommand(querySavedCmd)
	rootCmd.AddCommand(queryCmd)
}
