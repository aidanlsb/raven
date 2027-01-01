package query

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/aidanlsb/raven/internal/schema"
)

// buildLinkPredicateSQL builds the shared field predicate grammar over a link
// row. The link query root and link subqueries in has/contains/at consume this implementation.
func (e *Executor) buildLinkPredicateSQL(pred Predicate, alias string) (string, []interface{}, error) {
	if err := validateLinkPredicate(pred); err != nil {
		return "", nil, err
	}
	return e.buildValidLinkPredicateSQL(pred, alias)
}

func (e *Executor) buildValidLinkPredicateSQL(pred Predicate, alias string) (string, []interface{}, error) {
	recurse := func(child Predicate, childAlias string) (string, []interface{}, error) {
		return e.buildValidLinkPredicateSQL(child, childAlias)
	}

	switch p := pred.(type) {
	case *OrPredicate:
		return e.buildOrPredicateSQL(p, alias, recurse)
	case *NotPredicate:
		return e.buildNotPredicateSQL(p, alias, recurse)
	case *GroupPredicate:
		return e.buildGroupPredicateSQL(p, alias, recurse)
	case *FieldPredicate:
		return buildLinkFieldPredicateSQL(p, alias)
	case *StringFuncPredicate:
		return buildLinkStringFuncPredicateSQL(p, alias)
	default:
		return "", nil, fmt.Errorf("unsupported link predicate type: %T", pred)
	}
}

func buildLinkFieldPredicateSQL(p *FieldPredicate, alias string) (string, []interface{}, error) {
	column, ok := linkColumnExpr(alias, p.Field)
	if !ok {
		return "", nil, unknownLinkFieldError(p.Field)
	}

	if p.IsExists {
		return wrapNot(column+" IS NOT NULL", p.Negated()), nil, nil
	}

	fieldType := linkFieldTypes[p.Field]
	op := compareOpToSQL(p.CompareOp)
	var cond string
	var args []interface{}
	switch fieldType {
	case schema.FieldTypeNumber:
		n, err := strconv.ParseFloat(strings.TrimSpace(p.Value), 64)
		if err != nil {
			return "", nil, fmt.Errorf("link field '.%s' requires a numeric value", p.Field)
		}
		cond = fmt.Sprintf("%s %s ?", column, op)
		args = []interface{}{n}
	case schema.FieldTypeBool:
		cond = fmt.Sprintf("%s %s ?", column, op)
		args = []interface{}{strings.EqualFold(p.Value, "true")}
	default:
		if p.CompareOp == CompareEq || p.CompareOp == CompareNeq {
			if isCaseSensitiveLinkEqualityField(p.Field) {
				cond = fmt.Sprintf("%s %s ?", column, op)
			} else {
				cond = fmt.Sprintf("LOWER(%s) %s LOWER(?)", column, op)
			}
		} else {
			cond = fmt.Sprintf("%s %s ?", column, op)
		}
		args = []interface{}{p.Value}
	}

	if p.Negated() {
		cond = "NOT (" + cond + ")"
	}
	return cond, args, nil
}

func isCaseSensitiveLinkEqualityField(field string) bool {
	return field == "raw_target" || field == "normalized_key"
}

func buildLinkStringFuncPredicateSQL(p *StringFuncPredicate, alias string) (string, []interface{}, error) {
	column, ok := linkColumnExpr(alias, p.Field)
	if !ok {
		return "", nil, unknownLinkFieldError(p.Field)
	}
	cond, args, err := buildStringFuncCondition(p.FuncType, column, p.Value, p.CaseSensitive)
	if err != nil {
		return "", nil, err
	}
	if p.Negated() {
		cond = "NOT (" + cond + ")"
	}
	return cond, args, nil
}

// buildLinkInPredicateSQL matches a link whose direct containing scope is the
// target. Object scope means the link line is outside every section. Section
// scope means the line sits in that section's direct line range.
func (e *Executor) buildLinkInPredicateSQL(p *InPredicate, alias string) (string, []interface{}, error) {
	st := scopeTarget{pred: "in", target: p.Target, targetVar: p.TargetVar, subQuery: p.SubQuery}
	if e.scopeTargetIsObject(st) {
		if st.targetVar != "" {
			bound, err := e.bindingSubject(st.targetVar)
			if err != nil {
				return "", nil, err
			}
			return wrapNot(linkDirectCondition(alias, bound.alias, QueryTypeObject), p.Negated()), nil, nil
		}
		obj := e.nextAlias("in_obj")
		var where string
		var args []interface{}
		var err error
		if st.target != "" {
			resolved, resolveErr := e.resolvePredicateTarget("in", st.target, false)
			if resolveErr != nil {
				return "", nil, resolveErr
			}
			where, args = obj+".id = ?", []interface{}{resolved}
		} else {
			where, args, err = e.buildObjectWhereForAlias(st.subQuery, obj)
			if err != nil {
				return "", nil, err
			}
		}
		cond := fmt.Sprintf("EXISTS (SELECT 1 FROM objects %s WHERE %s AND %s)", obj, linkDirectCondition(alias, obj, QueryTypeObject), where)
		return wrapNot(cond, p.Negated()), args, nil
	}
	sec := e.nextAlias("in_sec")
	var where string
	var args []interface{}
	var err error
	if st.target != "" {
		resolved, resolveErr := e.resolvePredicateTarget("in", st.target, false)
		if resolveErr != nil {
			return "", nil, resolveErr
		}
		where, args = sec+".id = ?", []interface{}{resolved}
	} else if st.targetVar != "" {
		bound, bindErr := e.bindingSubject(st.targetVar)
		if bindErr != nil {
			return "", nil, bindErr
		}
		return wrapNot(linkDirectCondition(alias, bound.alias, QueryTypeSection), p.Negated()), nil, nil
	} else {
		where, args, err = e.sectionSubqueryCondition(st.subQuery, sec)
		if err != nil {
			return "", nil, err
		}
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM sections %s WHERE %s AND %s)", sec, linkDirectCondition(alias, sec, QueryTypeSection), where)
	return wrapNot(cond, p.Negated()), args, nil
}

// buildLinkWithinPredicateSQL treats the source object and every section whose
// subtree contains the indexed link line as ancestor scopes. This uses the
// edge index directly; it does not re-parse Markdown or infer a target.
func (e *Executor) buildLinkWithinPredicateSQL(p *WithinPredicate, alias string) (string, []interface{}, error) {
	st := withinScopeTarget(p)
	if e.scopeTargetIsObject(st) {
		return e.buildWithinFileSQL(st, alias, p.Negated())
	}
	targetCond, args, err := e.scopeMatchSQL(st, "anc.id")
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf(`EXISTS (
		WITH link_scopes(id) AS (
			SELECT %[1]s.source_id
			UNION ALL
			SELECT scope_sec.id
			FROM sections scope_sec
			WHERE scope_sec.file_object_id = %[1]s.source_id
			  AND %[1]s.line_number >= scope_sec.line_start
			  AND (scope_sec.subtree_line_end IS NULL OR %[1]s.line_number <= scope_sec.subtree_line_end)
		)
		SELECT 1 FROM link_scopes anc WHERE %[2]s
	)`, alias, targetCond)
	if p.Negated() {
		cond = "NOT " + cond
	}
	return cond, args, nil
}
