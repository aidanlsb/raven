package query

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/aidanlsb/raven/internal/schema"
)

// refFieldTypes is the field vocabulary for predicates over ref rows.
var refFieldTypes = map[string]schema.FieldType{
	"source_id":      schema.FieldTypeString,
	"source_type":    schema.FieldTypeString,
	"file_path":      schema.FieldTypeString,
	"line":           schema.FieldTypeNumber,
	"position_start": schema.FieldTypeNumber,
	"position_end":   schema.FieldTypeNumber,
	"field":          schema.FieldTypeString,
	"raw_target":     schema.FieldTypeString,
	"display":        schema.FieldTypeString,
	"target_id":      schema.FieldTypeString,
	"target_type":    schema.FieldTypeString,
	"resolution":     schema.FieldTypeString,
}

func availableRefFields() []string {
	fields := make([]string, 0, len(refFieldTypes))
	for field := range refFieldTypes {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	return fields
}

func refSourceTypeExpr(alias string) string {
	return fmt.Sprintf("COALESCE((SELECT o.type FROM objects o WHERE o.id = %[1]s.source_id), CASE WHEN EXISTS (SELECT 1 FROM sections s WHERE s.id = %[1]s.source_id) THEN 'section' END)", alias)
}

func refTargetTypeExpr(alias string) string {
	return fmt.Sprintf("COALESCE((SELECT o.type FROM objects o WHERE o.id = %[1]s.target_id), CASE WHEN EXISTS (SELECT 1 FROM sections s WHERE s.id = %[1]s.target_id) THEN 'section' END)", alias)
}

func refColumnExpr(alias, field string) (string, bool) {
	switch field {
	case "source_id":
		return alias + ".source_id", true
	case "source_type":
		return refSourceTypeExpr(alias), true
	case "file_path":
		return alias + ".file_path", true
	case "line":
		return alias + ".line_number", true
	case "position_start":
		return alias + ".position_start", true
	case "position_end":
		return alias + ".position_end", true
	case "field":
		return alias + ".field_name", true
	case "raw_target":
		return alias + ".target_raw", true
	case "display":
		return alias + ".display_text", true
	case "target_id":
		return alias + ".target_id", true
	case "target_type":
		return refTargetTypeExpr(alias), true
	case "resolution":
		return alias + ".resolution_status", true
	default:
		return "", false
	}
}

func refFieldNullable(field string) bool {
	switch field {
	case "line", "position_start", "position_end", "field", "display", "target_id", "target_type", "source_type":
		return true
	default:
		return false
	}
}

func validateRefPredicate(pred Predicate) error {
	switch p := pred.(type) {
	case *OrPredicate:
		for _, child := range p.Predicates {
			if err := validateRefPredicate(child); err != nil {
				return err
			}
		}
		return nil
	case *GroupPredicate:
		for _, child := range p.Predicates {
			if err := validateRefPredicate(child); err != nil {
				return err
			}
		}
		return nil
	case *NotPredicate:
		return validateRefPredicate(p.Inner)
	case *FieldPredicate:
		if p.rhs().Path != nil {
			return &ValidationError{
				Message:    fmt.Sprintf("unquoted %s on the right-hand side is a path, not a literal", p.rhs().Path.String()),
				Suggestion: `Quote dotted literals, for example .field=="owner"`,
			}
		}
		fieldType, ok := refFieldTypes[p.Field]
		if !ok {
			return unknownRefFieldError(p.Field)
		}
		if p.IsRefValue {
			return &ValidationError{
				Message:    fmt.Sprintf("ref field '.%s' does not support Raven reference values", p.Field),
				Suggestion: "Use to([[target]]) to filter the resolved target, or compare a string field",
			}
		}
		if p.IsExists {
			if refFieldNullable(p.Field) {
				return nil
			}
			predicateName := "exists()"
			if p.Negated() {
				predicateName = "!exists()"
			}
			return &ValidationError{
				Message:    fmt.Sprintf("%s is not valid for ref field '.%s' because that field is always present", predicateName, p.Field),
				Suggestion: fmt.Sprintf("Compare .%s to a concrete value instead", p.Field),
			}
		}
		if fieldType == schema.FieldTypeNumber {
			return validateNumericFieldPredicate("ref", p)
		}
		return nil
	case *StringFuncPredicate:
		if p.IsElementRef {
			return &ValidationError{
				Message:    "string function placeholder '_' is not valid for ref predicates",
				Suggestion: `Use a ref field such as includes(.display, "...")`,
			}
		}
		fieldType, ok := refFieldTypes[p.Field]
		if !ok {
			return unknownRefFieldError(p.Field)
		}
		if fieldType != schema.FieldTypeString {
			return &ValidationError{
				Message:    fmt.Sprintf("string function predicates are not valid for ref field '.%s'", p.Field),
				Suggestion: "Use comparison predicates for non-string ref fields",
			}
		}
		return validateRegexPattern(p)
	case *ToPredicate, *FromPredicate, *InPredicate, *WithinPredicate:
		return nil
	default:
		return &ValidationError{
			Message:    fmt.Sprintf("unsupported ref predicate %T", pred),
			Suggestion: fmt.Sprintf("Filter refs with to(), from(), in(), within(), or one of: %s", strings.Join(availableRefFields(), ", ")),
		}
	}
}

func unknownRefFieldError(field string) error {
	return &ValidationError{
		Message:    fmt.Sprintf("ref has no field '%s'", field),
		Suggestion: fmt.Sprintf("Available ref fields: %s", strings.Join(availableRefFields(), ", ")),
	}
}

func parseRefNumeric(field, value string) (float64, error) {
	n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return 0, fmt.Errorf("ref field '.%s' requires a numeric value", field)
	}
	return n, nil
}
