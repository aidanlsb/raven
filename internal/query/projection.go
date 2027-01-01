package query

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/aidanlsb/raven/internal/schema"
)

// Projection asks for values from rows related to each primary result row.
// Query is an ordinary RQL query evaluated as if nested under the primary
// root, so it relates candidates to the primary row through the primary
// query's binding. Select names one field of the projection root.
type Projection struct {
	Name   string
	Query  *Query
	Select string
}

// ProjectedValues holds one primary row's projected values, keyed by
// projection name. Each list is in the projection root's file/line order;
// candidates with no value for the selected field contribute nothing.
type ProjectedValues map[string][]any

var projectionNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// projectionBatchSize bounds the primary keys bound into one projection
// statement, well under SQLite's host-parameter limit.
const projectionBatchSize = 500

// ValidateWithProjections validates a primary query together with its
// projections. Each projection query is validated as a subquery of the
// primary root, must use the primary query's binding, and must select a
// field of its own root. Errors name the projection.
func (v *Validator) ValidateWithProjections(q *Query, projections []Projection) error {
	v.declared = nil
	v.warnings = nil
	ctx, err := v.validateQueryScope(q, nil)
	if err != nil {
		return err
	}
	for _, p := range projections {
		if err := v.validateProjection(q, ctx, p); err != nil {
			return err
		}
	}
	for _, binding := range v.declared {
		if !binding.used {
			v.warnings = append(v.warnings, unusedBindingWarning(binding.name))
		}
	}
	return nil
}

func (v *Validator) validateProjection(primary *Query, primaryCtx *validateCtx, p Projection) error {
	if !projectionNamePattern.MatchString(p.Name) {
		return &ValidationError{
			Message:    fmt.Sprintf("invalid projection name '%s'", p.Name),
			Suggestion: "Projection names start with a letter or underscore and contain only letters, digits, '_', or '-'",
		}
	}
	fail := func(err error) error { return projectionError(p.Name, err) }
	if p.Query == nil {
		return fail(&ValidationError{Message: "query is required"})
	}
	if primary.Binding == "" {
		return fail(&ValidationError{
			Message:    "the primary query must declare a binding for projections to use",
			Suggestion: "Bind the primary root, for example: trait:todo as $t, then project with trait:due at($t)",
		})
	}
	if len(p.Query.OrderBy) > 0 {
		return fail(&ValidationError{
			Message:    "sort() is not supported in projection queries",
			Suggestion: "Projected values are returned in file and line order",
		})
	}

	scope := primaryCtx.scope
	wasUsed := scope.used
	scope.used = false
	ctx, err := v.validateQueryScope(p.Query, primaryCtx)
	usedHere := scope.used
	scope.used = wasUsed || usedHere
	if err != nil {
		return fail(err)
	}
	if !usedHere {
		return fail(&ValidationError{
			Message:    fmt.Sprintf("query must use $%s; otherwise every row gets the same values", primary.Binding),
			Suggestion: fmt.Sprintf("Relate the projection to the primary row, for example: at($%s), within($%s), or .field==$%s", primary.Binding, primary.Binding, primary.Binding),
		})
	}
	if err := v.validateProjectionSelect(p.Query, ctx.typeDef, p.Select); err != nil {
		return fail(err)
	}
	return nil
}

func (v *Validator) validateProjectionSelect(q *Query, typeDef *schema.TypeDefinition, field string) error {
	if field == "" {
		return &ValidationError{
			Message:    "select is required",
			Suggestion: "Name one field of the projection root, for example: value, status, or title",
		}
	}
	if strings.ContainsAny(field, ". \t") {
		return &ValidationError{
			Message:    fmt.Sprintf("select must be a bare field name, got '%s'", field),
			Suggestion: "Select a field of the projection root and express traversal in the projection query",
		}
	}
	switch q.Type {
	case QueryTypeObject:
		if isDateVirtualField(q.TypeName, field) || !v.hasSchema() {
			return nil
		}
		_, err := v.fieldDefinitionForType(q.TypeName, typeDef, field)
		return err
	case QueryTypeTrait:
		if field != "value" {
			return &ValidationError{
				Message:    fmt.Sprintf("trait projections can only select value, got '%s'", field),
				Suggestion: "Use select: value",
			}
		}
	case QueryTypeSection:
		if _, ok := sectionFieldColumn("s", field); !ok {
			return &ValidationError{
				Message:    fmt.Sprintf("section has no field '%s'", field),
				Suggestion: fmt.Sprintf("Available section fields: %s", strings.Join(availableSectionFields(), ", ")),
			}
		}
	case QueryTypeLink:
		if _, ok := linkColumnExpr("l", field); !ok {
			return unknownLinkFieldError(field)
		}
	case QueryTypeRef:
		if _, ok := refColumnExpr("r", field); !ok {
			return unknownRefFieldError(field)
		}
	}
	return nil
}

func projectionError(name string, err error) error {
	var ve *ValidationError
	if errors.As(err, &ve) {
		return &ValidationError{Message: fmt.Sprintf("projection '%s': %s", name, ve.Message), Suggestion: ve.Suggestion}
	}
	var ee *ExecutionError
	if errors.As(err, &ee) {
		return &ExecutionError{Message: fmt.Sprintf("projection '%s': %s", name, ee.Message), Suggestion: ee.Suggestion, Err: ee.Err}
	}
	return fmt.Errorf("projection '%s': %w", name, err)
}

// runProjections fills result.Projected for the returned page. Each projection
// runs as one join per batch of primary keys: primary rows are matched by
// identity, and the projection query's predicates see the primary row through
// its binding.
func (e *Executor) runProjections(q *Query, result *RunResult, projections []Projection) error {
	keys := primaryRowKeys(q.Type, result)
	result.Projected = make([]ProjectedValues, len(keys))
	rowsByKey := make(map[any][]int, len(keys))
	for i, key := range keys {
		result.Projected[i] = make(ProjectedValues, len(projections))
		rowsByKey[key] = append(rowsByKey[key], i)
	}
	for _, p := range projections {
		for i := range result.Projected {
			result.Projected[i][p.Name] = []any{}
		}
		for start := 0; start < len(keys); start += projectionBatchSize {
			end := min(start+projectionBatchSize, len(keys))
			if err := e.runProjectionBatch(q, p, keys[start:end], rowsByKey, result.Projected); err != nil {
				return projectionError(p.Name, err)
			}
		}
	}
	return nil
}

// buildProjectionSQL compiles one projection for a batch of primary keys. The
// decoder turns a scanned value into its JSON-ready form.
func (e *Executor) buildProjectionSQL(q *Query, p Projection, keys []any) (string, []any, func(any) (any, error), error) {
	primarySpec, err := specForQueryType(q.Type)
	if err != nil {
		return "", nil, nil, err
	}
	candidateSpec, err := specForQueryType(p.Query.Type)
	if err != nil {
		return "", nil, nil, err
	}
	primary := e.nextAlias("prj_p")
	candidate := e.nextAlias("prj_c")

	restore := e.pushQuerySubject(subjectFrame{alias: primary, root: q.Type, typeName: q.TypeName, binding: q.Binding})
	e.driveAlias, e.driven, e.valueLookup = candidate, false, nil
	where, args, err := e.buildEntityWhereClauseAs(p.Query, candidateSpec, candidate)
	lookup := e.valueLookup
	if e.driven {
		lookup = nil
	}
	e.driveAlias, e.driven, e.valueLookup = "", false, nil
	restore()
	if err != nil {
		return "", nil, nil, err
	}
	selectExpr, selectArgs, decode := e.projectionSelect(p.Query, candidate, p.Select)

	// CROSS JOIN pins the loop order: the primary keys are the small side, and
	// the predicates are written to find candidates from a primary row.
	var with, join string
	var withArgs, joinArgs []any
	if lookup != nil {
		with, withArgs = candidateValuesSQL(p.Query, candidateSpec, candidate, lookup)
		join = fmt.Sprintf("\nCROSS JOIN candidate_values cv ON cv.value = %s", lookup.primary)
		joinArgs = lookup.primaryArgs
		where = fmt.Sprintf("%s.rowid = cv.id AND %s", candidate, where)
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")
	// The candidate root's file/line order, then index insertion order, which
	// follows document order, so candidates on the same line keep a stable order.
	sqlStr := fmt.Sprintf("%sSELECT %s.id, %s\nFROM %s%s\nCROSS JOIN %s ON %s\nWHERE %s.id IN (%s)\nORDER BY %s, %s.rowid",
		with, primary, selectExpr,
		entityFromSQL(primarySpec, primary), join,
		entityFromSQL(candidateSpec, candidate), where,
		primary, placeholders,
		realias(candidateSpec.orderBy, candidateSpec.alias, candidate), candidate)
	allArgs := slices.Concat(withArgs, selectArgs, joinArgs, args, keys)
	return sqlStr, allArgs, decode, nil
}

func (e *Executor) runProjectionBatch(q *Query, p Projection, keys []any, rowsByKey map[any][]int, out []ProjectedValues) error {
	sqlStr, args, decode, err := e.buildProjectionSQL(q, p, keys)
	if err != nil {
		return err
	}
	rows, err := e.db.Query(sqlStr, args...)
	if err != nil {
		return wrapQueryExecError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw any
		if err := rows.Scan(&key, &raw); err != nil {
			return err
		}
		value, err := decode(raw)
		if err != nil {
			return err
		}
		if value == nil {
			continue
		}
		for _, i := range rowsByKey[normalizeProjectionKey(key)] {
			out[i][p.Name] = append(out[i][p.Name], value)
		}
	}
	return rows.Err()
}

// candidateValuesSQL computes a lookup's candidate value once per candidate
// row. SQLite builds a temporary index on the materialized values, so each
// primary row finds its matches without a scan. The WHERE clause still applies
// the original comparison; this only narrows the candidates.
func candidateValuesSQL(q *Query, spec entitySQLSpec, alias string, lookup *candidateLookup) (string, []any) {
	sqlStr := fmt.Sprintf("WITH candidate_values(id, value) AS MATERIALIZED (\n\tSELECT %s.rowid, %s FROM %s",
		alias, lookup.candidate, entityFromSQL(spec, alias))
	args := slices.Clone(lookup.candidateArgs)
	if spec.typeColumn != "" {
		sqlStr += " WHERE " + realias(spec.typeColumn, spec.alias, alias) + " = ?"
		args = append(args, q.TypeName)
	}
	return sqlStr + "\n)\n", args
}

// primaryRowKeys returns the identity of each returned row, aligned with the
// page order: text IDs for objects, traits, and sections, and the link row ID
// for links.
func primaryRowKeys(t QueryType, result *RunResult) []any {
	var keys []any
	switch t {
	case QueryTypeObject:
		for _, row := range result.Objects {
			keys = append(keys, row.ID)
		}
	case QueryTypeTrait:
		for _, row := range result.Traits {
			keys = append(keys, row.ID)
		}
	case QueryTypeSection:
		for _, row := range result.Sections {
			keys = append(keys, row.ID)
		}
	case QueryTypeLink:
		for _, row := range result.Links {
			keys = append(keys, row.RowID)
		}
	case QueryTypeRef:
		for _, row := range result.Refs {
			keys = append(keys, row.RowID)
		}
	}
	return keys
}

func normalizeProjectionKey(key any) any {
	if b, ok := key.([]byte); ok {
		return string(b)
	}
	return key
}

// projectionSelect returns the SQL expression for a projection's selected
// field on alias, its arguments, and a decoder that turns the scanned value
// into its JSON-ready form (nil for no value).
func (e *Executor) projectionSelect(q *Query, alias, field string) (string, []any, func(any) (any, error)) {
	switch q.Type {
	case QueryTypeObject:
		if isDateVirtualField(q.TypeName, field) {
			return dateVirtualFieldExpr(alias), nil, decodeText
		}
		// json_quote keeps arrays and objects as JSON and quotes scalars, so
		// every present value decodes from JSON with its type intact.
		// json_extract turns JSON booleans into 1/0, so they come from
		// json_type instead.
		path := jsonFieldPath(field)
		expr := fmt.Sprintf("CASE WHEN json_type(%[1]s.fields, ?) IN ('true', 'false') THEN json_type(%[1]s.fields, ?) ELSE json_quote(json_extract(%[1]s.fields, ?)) END", alias)
		return expr, []any{path, path, path}, decodeJSON
	case QueryTypeTrait:
		if e.schema != nil {
			if def := e.schema.Traits[q.TypeName]; def != nil && def.Type.IsArray() {
				return alias + ".value", nil, decodeJSONText
			}
		}
		return alias + ".value", nil, decodeText
	case QueryTypeSection:
		column, _ := sectionFieldColumn(alias, field)
		return column, nil, decodeText
	case QueryTypeLink:
		column, _ := linkColumnExpr(alias, field)
		if linkFieldTypes[field] == schema.FieldTypeBool {
			return column, nil, decodeBool
		}
		return column, nil, decodeText
	case QueryTypeRef:
		column, _ := refColumnExpr(alias, field)
		return column, nil, decodeText
	default:
		return "NULL", nil, decodeText
	}
}

func decodeText(raw any) (any, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case []byte:
		if len(v) == 0 {
			return nil, nil
		}
		return string(v), nil
	case string:
		if v == "" {
			return nil, nil
		}
		return v, nil
	default:
		return v, nil
	}
}

func decodeBool(raw any) (any, error) {
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case int64:
		return v != 0, nil
	case bool:
		return v, nil
	default:
		return decodeText(raw)
	}
}

// decodeJSON decodes a JSON document produced by json_quote. JSON null
// (a missing field) is no value.
func decodeJSON(raw any) (any, error) {
	text, err := decodeText(raw)
	if err != nil || text == nil {
		return nil, err
	}
	s, ok := text.(string)
	if !ok {
		return text, nil
	}
	var value any
	if err := json.Unmarshal([]byte(s), &value); err != nil {
		return nil, fmt.Errorf("decode projected value: %w", err)
	}
	return value, nil
}

// decodeJSONText decodes array-valued trait values, which the index stores as
// JSON array text. Text that is not JSON is returned as a string.
func decodeJSONText(raw any) (any, error) {
	text, err := decodeText(raw)
	if err != nil || text == nil {
		return nil, err
	}
	s, ok := text.(string)
	if !ok || !json.Valid([]byte(s)) {
		return text, nil
	}
	var value any
	if err := json.Unmarshal([]byte(s), &value); err != nil {
		return nil, fmt.Errorf("decode projected value: %w", err)
	}
	return value, nil
}

var aliasRefPattern = regexp.MustCompile(`\b([a-z_]+)\.`)

// realias rewrites column references on from to the alias to, for reusing a
// spec's fixed ORDER BY on another alias.
func realias(expr, from, to string) string {
	return aliasRefPattern.ReplaceAllStringFunc(expr, func(ref string) string {
		if ref == from+"." {
			return to + "."
		}
		return ref
	})
}
