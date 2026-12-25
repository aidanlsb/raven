package objectsvc

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aidanlsb/raven/internal/atomicfile"
	"github.com/aidanlsb/raven/internal/check"
	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/fieldmutation"
	"github.com/aidanlsb/raven/internal/fieldvalue"
	"github.com/aidanlsb/raven/internal/frontmatter"
	"github.com/aidanlsb/raven/internal/mutation"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/paths"
	"github.com/aidanlsb/raven/internal/schema"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

type reclassifyRequest struct {
	ObjectRef string
	ObjectID  string
	FilePath  string

	NewTypeName string
	FieldValues map[string]fieldvalue.FieldValue

	NoMove     bool
	UpdateRefs bool
	Force      bool
	Preview    bool
	IfMatch    string
	PriorMoves []mutation.Move

	// allowPage lets callers convert to the built-in page type. Schema remove
	// type uses it while the old type is still in the schema. Reclassify uses
	// it only when the object's current type is unknown.
	allowPage bool
}

type ReclassifyByReferenceRequest struct {
	Reference string

	NewTypeName string
	FieldValues map[string]fieldvalue.FieldValue

	NoMove     bool
	UpdateRefs bool
	Force      bool
	Preview    bool
	IfMatch    string
}

type ReclassifyResult struct {
	ObjectID      string   `json:"object_id"`
	OldType       string   `json:"old_type"`
	NewType       string   `json:"new_type"`
	File          string   `json:"file"`
	Moved         bool     `json:"moved"`
	OldPath       string   `json:"old_path"`
	NewPath       string   `json:"new_path"`
	UpdatedRefs   []string `json:"updated_refs"`
	AddedFields   []string `json:"added_fields"`
	DroppedFields []string `json:"dropped_fields"`
	NeedsConfirm  bool     `json:"needs_confirm"`
	Reason        string   `json:"reason"`
	check.MissingReferences

	ChangeSet       mutation.ChangeSet `json:"-"`
	WarningMessages []string           `json:"-"`
}

func reclassify(rt *vaultruntime.Runtime, req reclassifyRequest) (*ReclassifyResult, error) {
	if err := requireVaultConfig(rt); err != nil {
		return nil, err
	}
	if err := requireSchema(rt); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.FilePath) == "" {
		return nil, svcerr.New(codes.ErrInvalidInput, "file path is required")
	}
	if strings.TrimSpace(req.ObjectID) == "" {
		return nil, svcerr.New(codes.ErrInvalidInput, "object ID is required")
	}
	if strings.TrimSpace(req.NewTypeName) == "" {
		return nil, svcerr.New(codes.ErrInvalidInput, "new type is required").WithSuggestion("Usage: rvn reclassify <reference> <new-type>")
	}

	release, err := beginContentMutation(rt, req.FilePath, req.IfMatch, req.Preview)
	if err != nil {
		return nil, err
	}
	defer release()

	contentBytes, err := atomicfile.ReadFile(req.FilePath)
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrFileRead, "failed to read file", err)
	}
	content := string(contentBytes)

	fm, err := parser.ParseFrontmatter(content)
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrInvalidInput, "failed to parse frontmatter", err).WithSuggestion("The file must have YAML frontmatter (---) to reclassify")
	}
	if fm == nil {
		return nil, svcerr.New(codes.ErrInvalidInput, "file has no frontmatter").WithSuggestion("The file must have YAML frontmatter (---) to reclassify")
	}

	oldType := objectTypeOrPage(fm)

	if req.NewTypeName == oldType {
		return nil, svcerr.New(codes.ErrInvalidInput, fmt.Sprintf("object is already type '%s'", oldType)).WithSuggestion("Specify a different target type")
	}

	if schema.IsBuiltinType(req.NewTypeName) {
		allowPage := req.NewTypeName == "page" && (req.allowPage || isUnknownObjectType(rt.Schema, oldType))
		if !allowPage {
			return nil, svcerr.New(codes.ErrInvalidInput, fmt.Sprintf("cannot reclassify to built-in type '%s'", req.NewTypeName)).WithSuggestion("Built-in types (page, section, date) cannot be used as reclassify targets. Reclassify to page is allowed only when the object's current type is not in the schema.")
		}
	}

	newTypeDef, typeExists := rt.Schema.Types[req.NewTypeName]
	if !typeExists {
		return nil, typeNotFoundError(rt.Schema, req.NewTypeName)
	}

	fieldValues := cloneFieldValues(req.FieldValues)

	addedFields, missingFieldNames, missingFieldDetails := resolveRequiredFieldsForReclassify(fm, newTypeDef, fieldValues)
	if len(missingFieldNames) > 0 {
		objectRef := req.ObjectRef
		if strings.TrimSpace(objectRef) == "" {
			objectRef = req.ObjectID
		}

		details := map[string]interface{}{
			"missing_fields": missingFieldDetails,
			"object_id":      req.ObjectID,
			"old_type":       oldType,
			"new_type":       req.NewTypeName,
			"retry_with": map[string]interface{}{
				"object":   objectRef,
				"new_type": req.NewTypeName,
				"field":    buildFieldTemplate(missingFieldNames),
			},
		}

		return nil, svcerr.New(codes.ErrRequiredFieldMissing, fmt.Sprintf("Missing required fields for type '%s': %s", req.NewTypeName, strings.Join(missingFieldNames, ", "))).WithSuggestion(requiredFieldCLISuggestion(missingFieldNames)).WithDetails(details)
	}

	droppedFields := collectDroppedFieldsForReclassify(fm, newTypeDef)

	relPath, err := filepath.Rel(rt.VaultPath, req.FilePath)
	if err != nil {
		relPath = req.FilePath
	}
	relPath = filepath.ToSlash(relPath)

	result := &ReclassifyResult{
		ObjectID:      req.ObjectID,
		OldType:       oldType,
		NewType:       req.NewTypeName,
		File:          relPath,
		AddedFields:   addedFields,
		DroppedFields: droppedFields,
	}

	if len(droppedFields) > 0 && !req.Force {
		result.NeedsConfirm = true
		result.Reason = fmt.Sprintf("Fields not defined on type '%s' will be dropped: %s", req.NewTypeName, strings.Join(droppedFields, ", "))
		if !req.Preview {
			return result, nil
		}
	}

	nextFieldValues := mergeReclassifyFieldValues(fm, fieldValues, droppedFields)
	refCtx := createRefValidationContext(rt)
	validatedFieldValues, warningMessages, err := fieldmutation.PrepareValidatedFieldMutationValues(
		req.NewTypeName,
		nil,
		nextFieldValues,
		rt.Schema,
		map[string]bool{"type": true, "alias": true},
		refCtx,
	)
	if err != nil {
		return nil, err
	}
	result.WarningMessages = append(result.WarningMessages, warningMessages...)

	newContent, err := updateFrontmatterForReclassify(content, req.NewTypeName, validatedFieldValues)
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrFileWrite, "failed to update frontmatter", err)
	}

	moveDestRelPath := ""
	moveDestAbsPath := ""
	if !req.NoMove {
		destRelPath := ""
		if req.NewTypeName == "page" {
			_, destRelPath = PageDestination(rt, req.ObjectID, oldType)
		} else if newTypeDef != nil && strings.TrimSpace(newTypeDef.DefaultPath) != "" {
			// default_path is an object-ID-space directory (relative to the objects
			// root). Normalize it once through the canonical dir-root helper instead
			// of ad-hoc TrimSuffix.
			defaultDir := strings.TrimSuffix(paths.NormalizeDirRoot(newTypeDef.DefaultPath), "/")

			// The directory the object currently lives in, in object-ID space.
			currentDir := path.Dir(req.ObjectID)
			if currentDir == "." {
				currentDir = ""
			}

			if currentDir != defaultDir {
				// Build the destination object ID, then let the canonical helper
				// apply the correct root/type rules for the new type.
				newID := path.Join(defaultDir, paths.ShortNameFromID(req.ObjectID))
				destRelPath = rt.VaultCfg.ObjectIDToFilePath(newID, req.NewTypeName)
			}
		}
		if destRelPath != "" {
			moveDestRelPath = paths.EnsureMDExtension(destRelPath)
			currentRel := filepath.ToSlash(relPath)
			if moveDestRelPath == currentRel {
				moveDestRelPath = ""
			} else {
				moveDestAbsPath = filepath.Join(rt.VaultPath, filepath.FromSlash(moveDestRelPath))
				if _, err := os.Stat(moveDestAbsPath); err == nil {
					if req.NewTypeName == "page" {
						return nil, svcerr.New(codes.ErrObjectExists, fmt.Sprintf("destination already exists: %s", moveDestRelPath)).WithSuggestion("Move or rename the existing page, then retry")
					}
					moveDestRelPath = ""
					moveDestAbsPath = ""
				}
			}
		}
	}

	if moveDestAbsPath == "" {
		if req.Preview {
			return result, nil
		}
		if err := atomicfile.WriteFile(req.FilePath, []byte(newContent), 0o644); err != nil {
			return nil, svcerr.Wrap(codes.ErrFileWrite, "failed to write file", err)
		}
		result.ChangeSet.AddChanged(relPath)
		return result, nil
	}

	destinationObjectID := rt.VaultCfg.FilePathToObjectID(moveDestRelPath)
	moveResult, err := MoveFile(rt, MoveFileRequest{
		SourceFile:         req.FilePath,
		DestinationFile:    moveDestAbsPath,
		SourceObjectID:     req.ObjectID,
		DestinationObject:  destinationObjectID,
		ReplacementContent: []byte(newContent),
		UpdateRefs:         req.UpdateRefs,
		Preview:            req.Preview,
		PriorMoves:         req.PriorMoves,
	})
	if err != nil {
		return nil, err
	}

	result.Moved = true
	result.OldPath = relPath
	result.NewPath = moveDestRelPath
	result.File = moveDestRelPath
	result.ObjectID = destinationObjectID
	result.UpdatedRefs = moveResult.UpdatedRefs
	result.WarningMessages = append(result.WarningMessages, moveResult.WarningMessages...)
	result.ChangeSet = moveResult.ChangeSet

	return result, nil
}

func ReclassifyByReference(rt *vaultruntime.Runtime, req ReclassifyByReferenceRequest) (*ReclassifyResult, error) {
	if err := requireVaultConfig(rt); err != nil {
		return nil, err
	}
	if err := requireSchema(rt); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Reference) == "" {
		return nil, svcerr.New(codes.ErrInvalidInput, "reference is required").WithSuggestion("Usage: rvn reclassify <reference> <new-type>")
	}
	resolved, err := resolveReferenceForMutation(rt, req.Reference)
	if err != nil {
		return nil, err
	}
	if resolved.IsSection {
		return nil, svcerr.New(codes.ErrInvalidInput, "reclassify only supports file-level objects").WithSuggestion("Use a file-level object ID without a section fragment")
	}

	return reclassify(rt, reclassifyRequest{
		ObjectRef:   req.Reference,
		ObjectID:    resolved.ObjectID,
		FilePath:    resolved.FilePath,
		NewTypeName: req.NewTypeName,
		FieldValues: req.FieldValues,
		NoMove:      req.NoMove,
		UpdateRefs:  req.UpdateRefs,
		Force:       req.Force,
		Preview:     req.Preview,
		IfMatch:     req.IfMatch,
	})
}

func resolveRequiredFieldsForReclassify(
	fm *parser.Frontmatter,
	newTypeDef *schema.TypeDefinition,
	fieldValues map[string]fieldvalue.FieldValue,
) ([]string, []string, []map[string]interface{}) {
	if newTypeDef == nil {
		return nil, nil, nil
	}

	var fieldNames []string
	for name := range newTypeDef.Fields {
		fieldNames = append(fieldNames, name)
	}
	sort.Strings(fieldNames)

	var addedFields []string
	var missingFieldNames []string
	var missingFieldDetails []map[string]interface{}

	for _, fieldName := range fieldNames {
		fieldDef := newTypeDef.Fields[fieldName]
		if fieldDef == nil || !fieldDef.Required {
			continue
		}

		if fm.Fields != nil {
			if _, ok := fm.Fields[fieldName]; ok {
				continue
			}
		}

		if _, ok := fieldValues[fieldName]; ok {
			addedFields = append(addedFields, fieldName)
			continue
		}

		if fieldDef.Default != nil {
			fieldValues[fieldName] = parser.FieldValueFromYAML(fieldDef.Default)
			addedFields = append(addedFields, fieldName)
			continue
		}

		missingFieldNames = append(missingFieldNames, fieldName)
		detail := map[string]interface{}{
			"name":     fieldName,
			"type":     string(fieldDef.Type),
			"required": true,
		}
		if len(fieldDef.Values) > 0 {
			detail["values"] = fieldDef.Values
		}
		missingFieldDetails = append(missingFieldDetails, detail)
	}

	return addedFields, missingFieldNames, missingFieldDetails
}

func collectDroppedFieldsForReclassify(fm *parser.Frontmatter, newTypeDef *schema.TypeDefinition) []string {
	if fm == nil || fm.Fields == nil || newTypeDef == nil {
		return nil
	}

	var dropped []string
	for fieldName := range fm.Fields {
		if schema.IsReservedFrontmatterKey(fieldName) {
			continue
		}
		if _, ok := newTypeDef.Fields[fieldName]; !ok {
			dropped = append(dropped, fieldName)
		}
	}
	sort.Strings(dropped)
	return dropped
}

func mergeReclassifyFieldValues(
	fm *parser.Frontmatter,
	overrides map[string]fieldvalue.FieldValue,
	droppedFields []string,
) map[string]fieldvalue.FieldValue {
	merged := make(map[string]fieldvalue.FieldValue)
	droppedSet := make(map[string]bool, len(droppedFields))
	for _, field := range droppedFields {
		droppedSet[field] = true
	}

	if fm != nil {
		for key, value := range fm.Fields {
			if droppedSet[key] {
				continue
			}
			merged[key] = value
		}
	}

	for key, value := range overrides {
		merged[key] = value
	}

	return merged
}

func updateFrontmatterForReclassify(content, newType string, fieldValues map[string]fieldvalue.FieldValue) (string, error) {
	lines := strings.Split(content, "\n")

	_, endLine, ok := parser.FrontmatterBounds(lines)
	if !ok {
		return "", fmt.Errorf("no frontmatter found")
	}
	if endLine == -1 {
		return "", fmt.Errorf("unclosed frontmatter")
	}

	newFrontmatter, err := frontmatter.Render(newType, fieldValues, nil)
	if err != nil {
		return "", err
	}

	if endLine+1 >= len(lines) {
		return newFrontmatter, nil
	}

	return newFrontmatter + strings.Join(lines[endLine+1:], "\n"), nil
}

func isUnknownObjectType(sch *schema.Schema, typeName string) bool {
	if schema.IsBuiltinType(typeName) {
		return false
	}
	if sch == nil {
		return true
	}
	_, ok := sch.Types[typeName]
	return !ok
}
