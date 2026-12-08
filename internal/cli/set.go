package cli

import (
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/fieldmutation"
	"github.com/aidanlsb/raven/internal/objectsvc"
	"github.com/aidanlsb/raven/internal/ui"
)

var setCmd = newCanonicalLeafCommand("set", canonicalLeafOptions{
	RenderHuman: func(_ *cobra.Command, result commandexec.Result) error {
		switch result.Data.(type) {
		case objectsvc.SetBulkPreviewResult, objectsvc.SetBulkResult:
			return renderCanonicalBulkResult(result)
		}
		return renderCanonicalSetSingleResult(result)
	},
})

func renderCanonicalSetSingleResult(result commandexec.Result) error {
	data, ok := result.Data.(objectsvc.SetByReferenceResult)
	if !ok {
		return handleErrorMsg(ErrInternal, "command execution failed", "")
	}

	if data.Preview {
		fmt.Println(ui.Star(fmt.Sprintf("Would update %s", ui.FilePath(data.File))))
	} else {
		renderObjectUpdated(data.File)
	}

	fieldNames := make([]string, 0, len(data.UpdatedFields))
	for name := range data.UpdatedFields {
		fieldNames = append(fieldNames, name)
	}
	sort.Strings(fieldNames)
	for _, name := range fieldNames {
		oldValue := ""
		if value, ok := data.PreviousFields[name]; ok {
			oldValue = fieldmutation.SerializeFieldValueLiteral(value)
		}
		newValue := data.UpdatedFields[name]
		if oldValue != "" && oldValue != newValue {
			fmt.Printf("  %s\n", ui.FieldChange(name, oldValue, newValue))
		} else if oldValue == "" {
			fmt.Printf("  %s\n", ui.FieldAdd(name, newValue))
		} else {
			fmt.Printf("  %s\n", ui.FieldSet(name, newValue))
		}
	}
	for _, warning := range result.Warnings {
		fmt.Printf("  %s\n", ui.Warning(warning.Message))
	}
	if data.Preview {
		fmt.Println(ui.Hint("Dry run: re-run without --dry-run to apply"))
		return nil
	}
	promptCreateMissingRefsFromResult(getVaultPath(), result)
	return nil
}

func stringMapFromAny(raw interface{}) map[string]string {
	switch values := raw.(type) {
	case map[string]string:
		return values
	case map[string]interface{}:
		out := make(map[string]string, len(values))
		for key, value := range values {
			out[key] = fmt.Sprintf("%v", value)
		}
		return out
	default:
		return map[string]string{}
	}
}

var updateCmd = newCanonicalLeafCommand("update", canonicalLeafOptions{
	RenderHuman: func(_ *cobra.Command, result commandexec.Result) error {
		return renderCanonicalBulkResult(result)
	},
})

func init() {
	setCmd.ValidArgsFunction = completeReferenceArgAt(0, referenceCompletionOptions{
		IncludeDynamicDates: false,
		DisableWhenStdin:    true,
		NonTargetDirective:  cobra.ShellCompDirectiveNoFileComp,
	})
	updateCmd.ValidArgsFunction = completeReferenceArgAt(0, referenceCompletionOptions{
		IncludeDynamicDates: false,
		DisableWhenStdin:    true,
		NonTargetDirective:  cobra.ShellCompDirectiveNoFileComp,
	})
	rootCmd.AddCommand(setCmd)
	rootCmd.AddCommand(updateCmd)
}
