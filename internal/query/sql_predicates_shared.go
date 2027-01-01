package query

import (
	"fmt"
	"math"
	"strings"
)

// buildOrPredicateSQL builds SQL for OR predicates.
func (e *Executor) buildOrPredicateSQL(p *OrPredicate, alias string,
	buildFn func(Predicate, string) (string, []interface{}, error)) (string, []interface{}, error) {
	var conditions []string
	var args []interface{}

	for _, pred := range p.Predicates {
		cond, predArgs, err := buildFn(pred, alias)
		if err != nil {
			return "", nil, err
		}
		conditions = append(conditions, cond)
		args = append(args, predArgs...)
	}

	return "(" + strings.Join(conditions, " OR ") + ")", args, nil
}

// buildNotPredicateSQL builds SQL for NOT predicates.
func (e *Executor) buildNotPredicateSQL(p *NotPredicate, alias string,
	buildFn func(Predicate, string) (string, []interface{}, error)) (string, []interface{}, error) {
	cond, args, err := buildFn(p.Inner, alias)
	if err != nil {
		return "", nil, err
	}
	return wrapBooleanComplement(cond), args, nil
}

// buildGroupPredicateSQL builds SQL for grouped predicates.
func (e *Executor) buildGroupPredicateSQL(p *GroupPredicate, alias string,
	buildFn func(Predicate, string) (string, []interface{}, error)) (string, []interface{}, error) {
	var conditions []string
	var args []interface{}

	for _, pred := range p.Predicates {
		cond, predArgs, err := buildFn(pred, alias)
		if err != nil {
			return "", nil, err
		}
		conditions = append(conditions, cond)
		args = append(args, predArgs...)
	}

	return "(" + strings.Join(conditions, " AND ") + ")", args, nil
}

// A section with no subtree end runs to the end of the file. Writing that as a
// maximum line keeps both bounds usable by the (file_path, line_number) index.
func sectionSourceCondition(edgeAlias, rootAlias string) string {
	return fmt.Sprintf(
		"%[1]s.file_path = %[2]s.file_path AND %[1]s.line_number BETWEEN %[2]s.line_start AND COALESCE(%[2]s.subtree_line_end, %[3]d)",
		edgeAlias, rootAlias, math.MaxInt64,
	)
}

// A named hop follows one frontmatter field on the source object.
// Bare ref-valued traits can also have a field_name and use the file ID
// before the first heading. Exclude those lines even when the names collide.
func fieldRefCondition(edge, source string) string {
	return fmt.Sprintf("%s.source_id = %s.id AND %s", edge, source, fieldEdgeCondition(edge))
}

// fieldEdgeCondition is fieldRefCondition for any source object.
func fieldEdgeCondition(edge string) string {
	return fmt.Sprintf(`%[1]s.field_name = ?
		AND NOT EXISTS (SELECT 1 FROM traits t_field
			WHERE t_field.file_path = %[1]s.file_path AND t_field.line_number = %[1]s.line_number
			AND t_field.trait_type = %[1]s.field_name)`, edge)
}

// buildStringFuncCondition builds SQL for string function predicates against a field expression.
func buildStringFuncCondition(funcType StringFuncType, fieldExpr string, value string, caseSensitive bool) (string, []interface{}, error) {
	wrapLower := !caseSensitive

	switch funcType {
	case StringFuncIncludes:
		return likeCond(fieldExpr, wrapLower), []interface{}{"%" + escapeLikePattern(value) + "%"}, nil

	case StringFuncStartsWith:
		return likeCond(fieldExpr, wrapLower), []interface{}{escapeLikePattern(value) + "%"}, nil

	case StringFuncEndsWith:
		return likeCond(fieldExpr, wrapLower), []interface{}{"%" + escapeLikePattern(value)}, nil

	case StringFuncMatches:
		cond := fmt.Sprintf("%s REGEXP ?", fieldExpr)
		if wrapLower {
			return cond, []interface{}{"(?i)" + value}, nil
		}
		return cond, []interface{}{value}, nil
	default:
		return "", nil, fmt.Errorf("unsupported string function: %v", funcType)
	}
}

// refResolvedIDPreferredMatchSQL matches a refs-table row against a target
// identity. Prefer canonical target_id when the row resolved; only compare
// target_raw when target_id is NULL.
//
// identExpr is "?" for bound arguments in order (resolvedID, rawQuery), or a
// SQL expression such as "o.id" when joining against another row's identity.
// identExpr is inlined twice; when it contains placeholders, bind its args
// twice via refResolvedIDPreferredMatchExpr.
func refResolvedIDPreferredMatchSQL(refAlias, identExpr string) string {
	return fmt.Sprintf(
		"(%s.target_id = %s OR (%s.target_id IS NULL AND %s.target_raw = %s))",
		refAlias, identExpr, refAlias, refAlias, identExpr,
	)
}

// refResolvedIDPreferredMatchExpr is the expression form of
// refResolvedIDPreferredMatchSQL. identArgs belong to identExpr and are
// duplicated because that expression is inlined twice.
func refResolvedIDPreferredMatchExpr(refAlias, identExpr string, identArgs []interface{}) (string, []interface{}) {
	return refResolvedIDPreferredMatchSQL(refAlias, identExpr), repeatIdentExprArgs(identExpr, 2, identArgs)
}

func repeatIdentExprArgs(identExpr string, times int, args []interface{}) []interface{} {
	if times <= 1 || len(args) == 0 || !strings.Contains(identExpr, "?") {
		return args
	}
	out := make([]interface{}, 0, len(args)*times)
	for i := 0; i < times; i++ {
		out = append(out, args...)
	}
	return out
}

// refResolvedIDPreferredMatch is the bound-argument form of
// refResolvedIDPreferredMatchSQL. Args are (resolvedID, rawQuery).
func refResolvedIDPreferredMatch(refAlias, resolvedID, rawQuery string) (string, []interface{}) {
	return refResolvedIDPreferredMatchSQL(refAlias, "?"), []interface{}{resolvedID, rawQuery}
}

// buildRefStringFuncMatchSQL matches a string function against a refs-table
// row's resolved target_id or stored target_raw.
func buildRefStringFuncMatchSQL(p *StringFuncPredicate, refAlias string) (string, []interface{}, error) {
	idCond, idArgs, err := buildStringFuncCondition(p.FuncType, refAlias+".target_id", p.Value, p.CaseSensitive)
	if err != nil {
		return "", nil, err
	}
	rawCond, rawArgs, err := buildStringFuncCondition(p.FuncType, refAlias+".target_raw", p.Value, p.CaseSensitive)
	if err != nil {
		return "", nil, err
	}
	return "(" + idCond + " OR " + rawCond + ")", append(idArgs, rawArgs...), nil
}

// refTargetIDExpr is the identity a refs row points at, consistent with
// refResolvedIDPreferredMatchSQL. It is never NULL.
func refTargetIDExpr(refAlias string) string {
	return fmt.Sprintf("COALESCE(%[1]s.target_id, %[1]s.target_raw)", refAlias)
}

// refTargetJoinSQL joins a refs row that is already known to its target. It is
// refResolvedIDPreferredMatchSQL as a single primary-key lookup. Use the OR
// form instead when the target is known and the refs rows are not.
func refTargetJoinSQL(refAlias, targetAlias string) string {
	return targetAlias + ".id = " + refTargetIDExpr(refAlias)
}
