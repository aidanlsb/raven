package query

import (
	"fmt"
	"strconv"
	"strings"
)

// buildTraitContentPredicateSQL builds SQL for content("search terms") predicates on traits.
// Uses LIKE matching on the trait's content column (the line text where the trait appears).
// This is simpler than FTS5 since trait content is a single line.
func (e *Executor) buildTraitContentPredicateSQL(p *ContentPredicate, alias string) (string, []interface{}, error) {
	// Use case-insensitive LIKE to search the trait's line content
	// The content column stores the full line where the trait annotation appears
	cond := fmt.Sprintf("%s.content LIKE ? ESCAPE '\\'", alias)

	// Escape special LIKE characters and wrap with wildcards for substring match
	searchPattern := "%" + escapeLikePattern(p.SearchTerm) + "%"

	if p.Negated() {
		cond = "NOT " + cond
	}

	return cond, []interface{}{searchPattern}, nil
}

// buildTraitStringFuncPredicateSQL builds SQL for string function predicates on trait values.
// For traits, the field is implicitly the trait's value column.
func (e *Executor) buildTraitStringFuncPredicateSQL(p *StringFuncPredicate, alias string) (string, []interface{}, error) {
	if p.IsElementRef || p.Field != "value" {
		fieldLabel := "." + p.Field
		if p.IsElementRef {
			fieldLabel = "_"
		}
		return "", nil, fmt.Errorf("unsupported trait string function field: %s (only .value is allowed for traits)", fieldLabel)
	}

	fieldExpr := fmt.Sprintf("%s.value", alias)

	cond, args, err := buildStringFuncCondition(p.FuncType, fieldExpr, p.Value, p.CaseSensitive)
	if err != nil {
		return "", nil, err
	}

	if p.Negated() {
		cond = "NOT (" + cond + ")"
	}

	return cond, args, nil
}

// buildTraitArrayQuantifierPredicateSQL builds SQL for array quantifier predicates on trait values.
// Array-valued traits are indexed as JSON arrays in traits.value.
func (e *Executor) buildTraitArrayQuantifierPredicateSQL(p *ArrayQuantifierPredicate, alias string) (string, []interface{}, error) {
	elemCond, elemArgs, err := compileBooleanPredicate(p.ElementPred, func(leaf Predicate) (string, []interface{}, error) {
		if m, ok := leaf.(*MembershipPredicate); ok && m.IsElementRef {
			cond, args, err := e.traitReferenceMembershipSQL(m.SubQuery, e.nextAlias("mr"), alias, "json_each.value")
			return wrapNot(cond, m.Negated()), args, err
		}
		return e.buildElementPredicateSQL(leaf)
	})
	if err != nil {
		return "", nil, err
	}

	validJSON := fmt.Sprintf("json_valid(%[1]s.value)", alias)
	safeJSON := fmt.Sprintf("CASE WHEN %[1]s THEN %[2]s.value ELSE 'null' END", validJSON, alias)
	arrayGuard := fmt.Sprintf("%s AND json_type(%s) = 'array'", validJSON, safeJSON)
	arrayExpr := fmt.Sprintf("CASE WHEN %s THEN %s.value ELSE '[]' END", arrayGuard, alias)
	var cond string
	switch p.Quantifier {
	case ArrayQuantifierAny:
		cond = fmt.Sprintf(`%s AND EXISTS (
			SELECT 1 FROM json_each(%s)
			WHERE %s
		)`, arrayGuard, arrayExpr, elemCond)
	case ArrayQuantifierAll:
		cond = fmt.Sprintf(`%s AND NOT EXISTS (
			SELECT 1 FROM json_each(%s)
			WHERE NOT (%s)
		)`, arrayGuard, arrayExpr, elemCond)
	case ArrayQuantifierNone:
		cond = fmt.Sprintf(`%s AND NOT EXISTS (
			SELECT 1 FROM json_each(%s)
			WHERE %s
		)`, arrayGuard, arrayExpr, elemCond)
	default:
		return "", nil, fmt.Errorf("unknown array quantifier: %v", p.Quantifier)
	}

	if p.Negated() {
		cond = "NOT (" + cond + ")"
	}
	return cond, elemArgs, nil
}

func (e *Executor) buildCompareCondition(value string, compareOp CompareOp, negated bool, column string) (string, []interface{}, error) {
	// Date filters (today/tomorrow/yesterday, YYYY-MM-DD, etc.)
	cond, args, ok, err := tryTemporalCompareSQL(strings.TrimSpace(value), compareOp, column, e.queryNow())
	if err != nil {
		return "", nil, err
	}
	if ok {
		return wrapNot(cond, negated), args, nil
	}

	// Pick operator for the predicate.
	op := compareOpToSQL(compareOp)

	// Prefer numeric comparisons when RHS parses as a number.
	if n, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
		cond := fmt.Sprintf("CAST(%s AS REAL) %s ?", column, op)
		return wrapNot(cond, negated), []interface{}{n}, nil
	}

	// String comparisons:
	// - equality/inequality are case-insensitive (existing behavior)
	// - ordering comparisons are case-sensitive (existing behavior)
	if op == "=" || op == "!=" {
		cond = fmt.Sprintf("LOWER(%s) %s LOWER(?)", column, op)
	} else {
		cond = fmt.Sprintf("%s %s ?", column, op)
	}

	return wrapNot(cond, negated), []interface{}{value}, nil
}

// buildTraitValueFieldPredicateSQL builds SQL for .value==val predicates on traits.
func (e *Executor) buildTraitValueFieldPredicateSQL(p *FieldPredicate, alias string) (string, []interface{}, error) {
	return e.buildCompareCondition(p.Value, p.CompareOp, p.Negated(), fmt.Sprintf("%s.value", alias))
}

// buildAtPredicateSQL builds SQL for at(trait:...) and at($binding)
// predicates. Matches traits at the same file:line location as the matching
// or bound trait. A trait is never co-located with itself.
func (e *Executor) buildAtPredicateSQL(p *AtPredicate, alias string) (string, []interface{}, error) {
	if p.TargetVar != "" {
		bound, err := e.bindingSubject(p.TargetVar)
		if err != nil {
			return "", nil, err
		}
		if bound.root != QueryTypeTrait && bound.root != QueryTypeRef && bound.root != QueryTypeLink {
			return "", nil, fmt.Errorf("at($%s) requires a trait, ref, or link binding", p.TargetVar)
		}
		e.drivesCandidate(alias, p.Negated()) // already an indexed lookup
		if bound.root == QueryTypeTrait {
			cond := fmt.Sprintf(`(%[1]s.file_path = %[2]s.file_path
		  AND %[1]s.line_number = %[2]s.line_number
		  AND %[1]s.id != %[2]s.id)`, alias, bound.alias)
			return wrapNot(cond, p.Negated()), nil, nil
		}
		cond := fmt.Sprintf(`(%[1]s.file_path = %[2]s.file_path
		  AND %[2]s.line_number IS NOT NULL
		  AND %[1]s.line_number = %[2]s.line_number)`, alias, bound.alias)
		return wrapNot(cond, p.Negated()), nil, nil
	}

	if p.SubQuery != nil && (p.SubQuery.Type == QueryTypeRef || p.SubQuery.Type == QueryTypeLink) {
		edge := e.nextAlias("co_edge")
		table := "refs"
		var where string
		var args []interface{}
		var err error
		if p.SubQuery.Type == QueryTypeLink {
			table = "links"
			where, args, err = e.linkSubqueryCondition(p.SubQuery, edge)
		} else {
			where, args, err = e.refSubqueryCondition(p.SubQuery, edge)
		}
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf(`EXISTS (
			SELECT 1 FROM %s %s
			WHERE %s.file_path = %s.file_path
			  AND %s.line_number IS NOT NULL
			  AND %s.line_number = %s.line_number
			  AND %s
		)`, table, edge, edge, alias, edge, edge, alias, where)
		return wrapNot(cond, p.Negated()), args, nil
	}

	co := e.nextAlias("co")
	where, args, err := e.traitSubqueryCondition(p.SubQuery, co)
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf(`EXISTS (
		SELECT 1 FROM traits %[1]s
		WHERE %[1]s.file_path = %[2]s.file_path
		  AND %[1]s.line_number = %[2]s.line_number
		  AND %[1]s.id != %[2]s.id
		  AND %[3]s
	)`, co, alias, where)
	return wrapNot(cond, p.Negated()), args, nil
}
