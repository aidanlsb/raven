package commands

import "strings"

const semanticSearchRemoved = "semantic search was removed"

// RemovedCommandMessage returns a specific unknown-command message for a
// retired command name. An empty string means the generic unknown-command text.
func RemovedCommandMessage(commandRef string) string {
	switch strings.TrimSpace(commandRef) {
	case "embed", "rvn embed":
		return "unknown command: embed; " + semanticSearchRemoved
	default:
		return ""
	}
}

// RemovedCLICommandError rewrites Cobra's unknown-command error for a retired
// command so the message says why the command is gone.
func RemovedCLICommandError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, `unknown command "embed"`) {
		return errString("unknown command \"embed\": " + semanticSearchRemoved)
	}
	return err
}

type errString string

func (e errString) Error() string { return string(e) }
