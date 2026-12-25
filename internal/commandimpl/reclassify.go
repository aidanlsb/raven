package commandimpl

import (
	"context"
	"strings"
	"time"

	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/fieldvalue"
	"github.com/aidanlsb/raven/internal/mutation"
	"github.com/aidanlsb/raven/internal/objectsvc"
	"github.com/aidanlsb/raven/internal/vaultruntime"
	"github.com/aidanlsb/raven/internal/vaultsession"
)

// HandleReclassify executes the canonical `reclassify` command.
func HandleReclassify(_ context.Context, req commandexec.Request) commandexec.Result {
	start := time.Now()
	vaultPath := strings.TrimSpace(req.VaultPath)

	references := commandIDsArg(req.Args, "references")
	stdinMode := boolArg(req.Args, "stdin") || len(references) > 0

	sess, failure := openSession(vaultPath, vaultsession.Config())
	if failure.Error != nil {
		if stdinMode {
			return failure.WithAttemptedIDs("references", references)
		}
		return failure
	}
	defer sess.Close()
	rt := sess.Runtime()
	if rt.SchemaLoadErr != nil {
		failure := commandexec.Failure("SCHEMA_NOT_FOUND", "failed to load schema", nil, "Run 'rvn init' to create a schema")
		if stdinMode {
			return failure.WithAttemptedIDs("references", references)
		}
		return failure
	}

	fieldValues, err := parseKeyValueArgs(req.Args["field"])
	if err != nil {
		failure := commandexec.Failure("INVALID_INPUT", err.Error(), nil, "Use --field key=value")
		if stdinMode {
			return failure.WithAttemptedIDs("references", references)
		}
		return failure
	}
	typedFieldValues, err := parseTypedFieldValues(req.Args["fields-json"])
	if err != nil {
		failure := commandexec.Failure("INVALID_INPUT", "invalid --fields-json payload", nil, "Provide a JSON object, e.g. --fields-json '{\"status\":\"active\"}'")
		if stdinMode {
			return failure.WithAttemptedIDs("references", references)
		}
		return failure
	}
	allFieldValues := mergeFieldInputs(fieldValues, typedFieldValues)
	newTypeName := strings.TrimSpace(stringArg(req.Args, "new-type"))

	if stdinMode {
		if failure := rejectBulkIfMatch(req.Args, true); failure.Error != nil {
			return failure.WithAttemptedIDs("references", references)
		}
		if len(references) == 0 {
			return commandexec.Failure("MISSING_ARGUMENT", "no references provided via stdin", nil, "Pipe references to stdin, one per line")
		}
		if newTypeName == "" {
			return commandexec.Failure("MISSING_ARGUMENT", "no target type provided", nil, "Usage: rvn reclassify <new-type> --stdin").
				WithAttemptedIDs("references", references)
		}
		return runReclassifyBulk(sess, references, newTypeName, allFieldValues, req)
	}

	result, proj, failure := mutateResult(sess, func(rt *vaultruntime.Runtime) (*objectsvc.ReclassifyResult, mutation.ChangeSet, error) {
		result, err := objectsvc.ReclassifyByReference(rt, objectsvc.ReclassifyByReferenceRequest{
			Reference:   strings.TrimSpace(stringArg(req.Args, "reference")),
			NewTypeName: newTypeName,
			FieldValues: allFieldValues,
			NoMove:      boolArg(req.Args, "no-move"),
			UpdateRefs:  boolArgDefault(req.Args, "update-refs", true),
			Force:       boolArg(req.Args, "force"),
			IfMatch:     ifMatchArg(req.Args),
		})
		if err != nil {
			return nil, mutation.ChangeSet{}, err
		}
		return result, result.ChangeSet, nil
	})
	if failure.Error != nil {
		return failure
	}

	warnings := warningMessagesToCommandWarnings(result.WarningMessages, indexUpdateFailedWarningCode)
	warnings = appendCommandWarnings(warnings, proj.Warnings)
	result.MissingReferences = missingRefsOf(proj)

	res := commandexec.SuccessWithWarnings(*result, warnings, &commandexec.Meta{QueryTimeMs: time.Since(start).Milliseconds()})
	if result.NeedsConfirm {
		// Field-dropping reclassify is blocked pending --force; nothing was
		// written, so report a preview phase.
		res = res.WithMutationPhase(commandexec.MutationPhasePreview)
	}
	return res
}

func runReclassifyBulk(
	sess *vaultsession.Session,
	ids []string,
	newTypeName string,
	fieldValues map[string]fieldvalue.FieldValue,
	req commandexec.Request,
) commandexec.Result {
	request := objectsvc.ReclassifyBulkRequest{
		ObjectIDs:   ids,
		NewTypeName: newTypeName,
		FieldValues: fieldValues,
		NoMove:      boolArg(req.Args, "no-move"),
		UpdateRefs:  boolArgDefault(req.Args, "update-refs", true),
		Force:       boolArg(req.Args, "force"),
		Preview:     !req.Confirm,
	}

	if request.Preview {
		preview, _, err := objectsvc.ReclassifyBulk(sess.Runtime(), request)
		if err != nil {
			return mapContentMutationError(err).WithAttemptedIDs("references", ids)
		}
		warnings := warningMessagesToCommandWarnings(preview.WarningMessages, indexUpdateFailedWarningCode)
		return commandexec.SuccessWithWarnings(preview.Payload(), warnings, &commandexec.Meta{Count: len(preview.Items)})
	}

	summary, proj, failure := mutateResult(sess, func(rt *vaultruntime.Runtime) (*objectsvc.ReclassifyBulkSummary, mutation.ChangeSet, error) {
		_, summary, err := objectsvc.ReclassifyBulk(rt, request)
		if err != nil {
			return nil, mutation.ChangeSet{}, err
		}
		return summary, summary.ChangeSet, nil
	})
	if failure.Error != nil {
		return failure.WithAttemptedIDs("references", ids)
	}

	warnings := warningMessagesToCommandWarnings(summary.WarningMessages, indexUpdateFailedWarningCode)
	warnings = appendCommandWarnings(warnings, proj.Warnings)

	result := commandexec.SuccessWithWarnings(summary.Payload(missingRefsOf(proj)), warnings, &commandexec.Meta{Count: summary.Reclassified})
	if summary.Reclassified == 0 {
		return result.WithMutationPhase(commandexec.MutationPhasePreview)
	}
	return result
}
