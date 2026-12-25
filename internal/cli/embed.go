package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/ui"
)

var embedCmd = newExceptionLeafCommand("embed", exceptionLeafOptions{
	Prepare:     prepareEmbedArgs,
	Invoke:      invokeEmbed,
	RenderHuman: handleEmbedResult,
})

func prepareEmbedArgs(cmd *cobra.Command, _ []string) ([]string, bool, error) {
	full, _ := cmd.Flags().GetBool("full")
	if !jsonOutput {
		if full {
			fmt.Printf("Rebuilding embeddings for vault: %s\n", ui.FilePath(getVaultPath()))
		} else {
			fmt.Printf("Embedding vault: %s\n", ui.FilePath(getVaultPath()))
		}
	}
	return nil, false, nil
}

func invokeEmbed(_ *cobra.Command, commandID, vaultPath string, args map[string]interface{}) commandexec.Result {
	req := commandexec.Request{
		CommandID: commandID,
		VaultPath: vaultPath,
		Args:      args,
	}
	if !jsonOutput {
		req.Progress = func(done, total int) {
			fmt.Fprintf(os.Stderr, "Embedding text: %d/%d\n", done, total)
		}
	}
	return executeCanonicalRequest(req)
}

func handleEmbedResult(_ *cobra.Command, result commandexec.Result) error {
	data := canonicalDataMap(result)
	for _, warning := range result.Warnings {
		fmt.Fprintf(os.Stderr, "%s\n", ui.Warning(warning.Message))
	}
	fmt.Println()
	fmt.Printf("  %s embeddings %s\n",
		ui.Bold.Render(fmt.Sprintf("%d", intFromMap(data, "cached")+intFromMap(data, "embedded"))),
		ui.Hint(fmt.Sprintf("(%d new, %d cached, %d missing)",
			intFromMap(data, "embedded"), intFromMap(data, "cached"), intFromMap(data, "missing"))))
	return nil
}

func init() {
	rootCmd.AddCommand(embedCmd)
}
