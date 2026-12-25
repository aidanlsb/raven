package commandimpl

import (
	"strings"

	"github.com/aidanlsb/raven/internal/commandexec"
)

func ifMatchArg(args map[string]any) string {
	return strings.TrimSpace(stringArg(args, "if-match"))
}

func rejectBulkIfMatch(args map[string]any, stdinMode bool) commandexec.Result {
	if !stdinMode || ifMatchArg(args) == "" {
		return commandexec.Result{}
	}
	return commandexec.Failure(
		"INVALID_INPUT",
		"--if-match is only supported for single-target mutations",
		nil,
		"Re-read each file and apply single-target writes with --if-match",
	)
}
