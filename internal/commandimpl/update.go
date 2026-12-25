package commandimpl

import (
	"context"
	"errors"
	"strings"

	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/mutation"
	"github.com/aidanlsb/raven/internal/traitsvc"
	"github.com/aidanlsb/raven/internal/vaultruntime"
	"github.com/aidanlsb/raven/internal/vaultsession"
)

const updateUsage = "Usage: rvn update <ref> <trait> [value]"

func updateMissingBulkRefs(caller commandexec.Caller) (string, string) {
	if caller.IsMachine() {
		return "no trait_ids provided for bulk update", "Provide trait_ids for the bulk update and retry"
	}
	return "no refs provided via stdin", "Pipe object, section, or trait IDs to stdin, one per line"
}

// HandleUpdate executes the canonical `update` command.
func HandleUpdate(_ context.Context, req commandexec.Request) commandexec.Result {
	vaultPath := strings.TrimSpace(req.VaultPath)

	refs := commandIDsArg(req.Args, "trait_ids")
	stdinMode := boolArg(req.Args, "stdin") || len(refs) > 0
	traitName := strings.TrimSpace(stringArg(req.Args, "trait"))
	value := strings.TrimSpace(stringArg(req.Args, "value"))

	if traitName == "" {
		failure := commandexec.Failure("MISSING_ARGUMENT", "no trait specified", nil, updateUsage)
		if stdinMode {
			return failure.WithAttemptedIDs("trait_ids", refs)
		}
		return failure
	}

	confirm := req.Confirm
	if !stdinMode {
		singleRef := strings.TrimSpace(stringArg(req.Args, "ref"))
		if singleRef == "" {
			return commandexec.Failure("MISSING_ARGUMENT", "requires ref and trait arguments", nil, updateUsage)
		}
		refs = []string{singleRef}
		confirm = !req.Preview
	}
	if stdinMode {
		if failure := rejectBulkIfMatch(req.Args, true); failure.Error != nil {
			return failure.WithAttemptedIDs("trait_ids", refs)
		}
	}
	if len(refs) == 0 {
		message, suggestion := updateMissingBulkRefs(req.Caller)
		return commandexec.Failure("MISSING_ARGUMENT", message, nil, suggestion)
	}

	sess, failure := openSession(vaultPath, vaultsession.RequiredDB())
	if failure.Error != nil {
		if stdinMode {
			return failure.WithAttemptedIDs("trait_ids", refs)
		}
		return failure
	}
	defer sess.Close()

	updateReq := traitsvc.UpdateRequest{
		Refs:      refs,
		TraitName: traitName,
		Value:     value,
		Confirm:   confirm,
		Bulk:      stdinMode,
		IfMatch:   ifMatchArg(req.Args),
	}

	if !confirm {
		result, err := traitsvc.Update(sess.Runtime(), updateReq)
		if err != nil {
			failure := mapTraitMutationError(err)
			if stdinMode {
				return failure.WithAttemptedIDs("trait_ids", refs)
			}
			return failure
		}
		return commandexec.Success(result.Preview.Payload(), &commandexec.Meta{Count: len(result.Preview.Items)})
	}

	result, proj, failure := mutateMapped(sess, func(rt *vaultruntime.Runtime) (*traitsvc.UpdateResult, mutation.ChangeSet, error) {
		result, err := traitsvc.Update(rt, updateReq)
		if err != nil {
			return nil, mutation.ChangeSet{}, err
		}
		return result, result.Summary.ChangeSet, nil
	}, mapTraitMutationError)
	if failure.Error != nil {
		if stdinMode {
			return failure.WithAttemptedIDs("trait_ids", refs)
		}
		return failure
	}

	summary := result.Summary
	return commandexec.SuccessWithWarnings(summary.Payload(missingRefsOf(proj)), proj.Warnings, &commandexec.Meta{Count: summary.Modified})
}

func mapTraitMutationError(err error) commandexec.Result {
	var validationErr *traitsvc.ValueValidationError
	if errors.As(err, &validationErr) {
		return commandexec.Failure("VALIDATION_FAILED", validationErr.Error(), nil, validationErr.Suggestion())
	}
	return commandexec.FromServiceError(err)
}
