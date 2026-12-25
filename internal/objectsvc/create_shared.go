package objectsvc

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/aidanlsb/raven/internal/atomicfile"
	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/config"
	"github.com/aidanlsb/raven/internal/fieldmutation"
	"github.com/aidanlsb/raven/internal/fieldvalue"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/pages"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/refresolve"
	"github.com/aidanlsb/raven/internal/schema"
	"github.com/aidanlsb/raven/internal/slugs"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

// deriveCreateTargetPath computes the path seed used to build a new object's
// filename/slug and (path-derived) object ID.
//
// An explicit target path (from --path) is honored verbatim so its "/" segments
// map to directories. When no explicit path is given, the title is treated purely
// as a display name and slugified into a single filename component. This lets
// titles contain "/" (and other unsafe path characters) without being interpreted
// as directory separators, while the display title is still persisted unchanged in
// frontmatter via name_field.
func deriveCreateTargetPath(targetPath, title string) string {
	if strings.TrimSpace(targetPath) != "" {
		return targetPath
	}
	return slugs.ComponentSlug(title)
}

type requiredFieldGap struct {
	Name   string
	Type   schema.FieldType
	Values []string
}

type createPageRequest struct {
	TypeName         string
	Title            string
	TargetPath       string
	Fields           map[string]fieldvalue.FieldValue
	TemplateOverride string
	ReplaceBody      bool
	Body             string
}

func lookupTypeDefinitionForCreate(sch *schema.Schema, typeName string) (*schema.TypeDefinition, error) {
	typeDef, typeExists := sch.Types[typeName]
	if typeExists || schema.IsBuiltinType(typeName) {
		return typeDef, nil
	}
	return nil, typeNotFoundError(sch, typeName)
}

func typeNotFoundError(sch *schema.Schema, typeName string) error {
	typeNames := make([]string, 0, len(sch.Types))
	for name := range sch.Types {
		typeNames = append(typeNames, name)
	}
	sort.Strings(typeNames)
	return svcerr.New(codes.ErrTypeNotFound, fmt.Sprintf("type '%s' not found", typeName)).
		WithSuggestion(fmt.Sprintf("Available types: %s", strings.Join(typeNames, ", "))).
		WithDetails(map[string]interface{}{"available_types": typeNames})
}

func normalizedCreateFieldValues(values map[string]fieldvalue.FieldValue, typeDef *schema.TypeDefinition, title string) map[string]fieldvalue.FieldValue {
	fieldValues := cloneFieldValues(values)
	ensureNameFieldValue(fieldValues, typeDef, title)
	return fieldValues
}

// fillRequiredFieldDefaults copies fields, fills schema defaults for missing
// required fields, and returns the remaining required-field gaps. The input
// map is not modified.
func fillRequiredFieldDefaults(typeDef *schema.TypeDefinition, fields map[string]fieldvalue.FieldValue) (map[string]fieldvalue.FieldValue, []requiredFieldGap) {
	filled := cloneFieldValues(fields)
	if typeDef == nil {
		return filled, nil
	}

	fieldNames := make([]string, 0, len(typeDef.Fields))
	for fieldName := range typeDef.Fields {
		fieldNames = append(fieldNames, fieldName)
	}
	sort.Strings(fieldNames)

	missing := make([]requiredFieldGap, 0)
	for _, fieldName := range fieldNames {
		fieldDef := typeDef.Fields[fieldName]
		if fieldDef == nil || !fieldDef.Required {
			continue
		}
		if _, ok := filled[fieldName]; ok {
			continue
		}
		if fieldDef.Default != nil {
			filled[fieldName] = parser.FieldValueFromYAML(fieldDef.Default)
			continue
		}

		gap := requiredFieldGap{
			Name: fieldName,
			Type: fieldDef.Type,
		}
		if len(fieldDef.Values) > 0 {
			gap.Values = append([]string(nil), fieldDef.Values...)
		}
		missing = append(missing, gap)
	}

	return filled, missing
}

func requiredFieldGapNames(gaps []requiredFieldGap) []string {
	names := make([]string, 0, len(gaps))
	for _, gap := range gaps {
		names = append(names, gap.Name)
	}
	return names
}

func requiredFieldGapDetails(gaps []requiredFieldGap) []map[string]interface{} {
	details := make([]map[string]interface{}, 0, len(gaps))
	for _, gap := range gaps {
		detail := map[string]interface{}{
			"name":     gap.Name,
			"type":     string(gap.Type),
			"required": true,
		}
		if len(gap.Values) > 0 {
			detail["values"] = gap.Values
		}
		details = append(details, detail)
	}
	return details
}

func createRefValidationContext(rt *vaultruntime.Runtime) *fieldmutation.RefValidationContext {
	if rt == nil {
		return nil
	}
	parseOptions := rt.ParseOptions
	if parseOptions == nil {
		parseOptions = vaultruntime.ParseOptionsFromVaultConfig(rt.VaultCfg)
	}

	return &fieldmutation.RefValidationContext{
		Prepare: func() error {
			if err := rt.OpenDB(); errors.Is(err, index.ErrIndexRebuildRequired) {
				return fieldmutation.ErrRefValidationIndexRebuildRequired
			}
			return nil
		},
		ResolveTargetType: func(rawReference string) (string, error) {
			return resolveReferenceType(rt, parseOptions, rawReference)
		},
	}
}

func resolveReferenceType(rt *vaultruntime.Runtime, parseOptions *parser.ParseOptions, rawReference string) (string, error) {
	resolved, err := refresolve.Resolve(rawReference, rt, false)
	if err != nil {
		return "", err
	}

	content, err := atomicfile.ReadFile(resolved.FilePath)
	if err != nil {
		return "", err
	}

	doc, err := parser.ParseDocumentWithOptions(string(content), resolved.FilePath, rt.VaultPath, parseOptions)
	if err != nil {
		return "", err
	}

	for _, obj := range doc.Objects {
		if obj.ID == resolved.ObjectID {
			return obj.Type, nil
		}
	}

	return "", fmt.Errorf("resolved object %q not found in parsed document", resolved.ObjectID)
}

func createObjectPage(rt *vaultruntime.Runtime, req createPageRequest) (*pages.CreateResult, error) {
	result, err := pages.Create(pages.CreateOptions{
		VaultPath:         rt.VaultPath,
		TypeName:          req.TypeName,
		Title:             req.Title,
		TargetPath:        req.TargetPath,
		Fields:            req.Fields,
		Schema:            rt.Schema,
		TemplateOverride:  req.TemplateOverride,
		TemplateDir:       templateDir(rt),
		ProtectedPrefixes: protectedPrefixes(rt.VaultCfg),
		ObjectsRoot:       objectsRoot(rt),
		PagesRoot:         pagesRoot(rt),
		ReplaceBody:       req.ReplaceBody,
		Body:              req.Body,
	})
	if err != nil {
		return nil, svcerr.Wrap(codes.ErrFileWrite, "failed to create object", err)
	}
	return result, nil
}

func protectedPrefixes(vaultCfg *config.VaultConfig) []string {
	if vaultCfg == nil {
		return nil
	}
	return vaultCfg.ProtectedPrefixes
}
