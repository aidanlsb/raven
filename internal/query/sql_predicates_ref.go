package query

import (
	"fmt"

	"github.com/aidanlsb/raven/internal/paths"
	"github.com/aidanlsb/raven/internal/schema"
)

func (e *Executor) buildRefPredicateSQL(pred Predicate, alias string) (string, []interface{}, error) {
	if err := validateRefRootPredicate(pred); err != nil {
		return "", nil, err
	}
	return e.buildValidRefPredicateSQL(pred, alias)
}

func validateRefRootPredicate(pred Predicate) error {
	switch p := pred.(type) {
	case *OrPredicate:
		for _, child := range p.Predicates {
			if err := validateRefRootPredicate(child); err != nil {
				return err
			}
		}
		return nil
	case *GroupPredicate:
		for _, child := range p.Predicates {
			if err := validateRefRootPredicate(child); err != nil {
				return err
			}
		}
		return nil
	case *NotPredicate:
		return validateRefRootPredicate(p.Inner)
	case *ToPredicate, *FromPredicate, *InPredicate, *WithinPredicate:
		return nil
	default:
		return validateRefPredicate(pred)
	}
}

func (e *Executor) buildValidRefPredicateSQL(pred Predicate, alias string) (string, []interface{}, error) {
	recurse := func(child Predicate, childAlias string) (string, []interface{}, error) {
		return e.buildValidRefPredicateSQL(child, childAlias)
	}

	switch p := pred.(type) {
	case *OrPredicate:
		return e.buildOrPredicateSQL(p, alias, recurse)
	case *NotPredicate:
		return e.buildNotPredicateSQL(p, alias, recurse)
	case *GroupPredicate:
		return e.buildGroupPredicateSQL(p, alias, recurse)
	case *FieldPredicate:
		return buildRefFieldPredicateSQL(p, alias)
	case *StringFuncPredicate:
		return buildRefStringFuncPredicateSQL(p, alias)
	case *ToPredicate:
		return e.buildToPredicateSQL(p, alias)
	case *FromPredicate:
		return e.buildFromPredicateSQL(p, alias)
	case *InPredicate:
		return e.buildRefInPredicateSQL(p, alias)
	case *WithinPredicate:
		return e.buildRefWithinPredicateSQL(p, alias)
	default:
		return "", nil, fmt.Errorf("unsupported ref predicate type: %T", pred)
	}
}

func buildRefFieldPredicateSQL(p *FieldPredicate, alias string) (string, []interface{}, error) {
	column, ok := refColumnExpr(alias, p.Field)
	if !ok {
		return "", nil, unknownRefFieldError(p.Field)
	}

	if p.IsExists {
		return wrapNot(column+" IS NOT NULL", p.Negated()), nil, nil
	}

	fieldType := refFieldTypes[p.Field]
	op := compareOpToSQL(p.CompareOp)
	var cond string
	var args []interface{}
	switch fieldType {
	case schema.FieldTypeNumber:
		n, err := parseRefNumeric(p.Field, p.Value)
		if err != nil {
			return "", nil, err
		}
		cond = fmt.Sprintf("%s %s ?", column, op)
		args = []interface{}{n}
	default:
		if p.CompareOp == CompareEq || p.CompareOp == CompareNeq {
			if p.Field == "raw_target" || p.Field == "target_id" || p.Field == "source_id" {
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

func buildRefStringFuncPredicateSQL(p *StringFuncPredicate, alias string) (string, []interface{}, error) {
	column, ok := refColumnExpr(alias, p.Field)
	if !ok {
		return "", nil, unknownRefFieldError(p.Field)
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

func (e *Executor) buildToPredicateSQL(p *ToPredicate, alias string) (string, []interface{}, error) {
	if p.Target != "" {
		resolved, err := e.resolvePredicateTarget("to", p.Target, true)
		if err != nil {
			return "", nil, err
		}
		cond, args := refResolvedIDPreferredMatch(alias, resolved, p.Target)
		return wrapNot(cond, p.Negated()), args, nil
	}
	if p.TargetVar != "" {
		bound, err := e.bindingSubject(p.TargetVar)
		if err != nil {
			return "", nil, err
		}
		if bound.root != QueryTypeObject && bound.root != QueryTypeSection {
			return "", nil, fmt.Errorf("to($%s) requires an object or section binding", p.TargetVar)
		}
		return wrapNot(refResolvedIDPreferredMatchSQL(alias, bound.alias+".id"), p.Negated()), nil, nil
	}
	if p.SubQuery == nil {
		return "", nil, fmt.Errorf("to() requires a target, binding, or subquery")
	}
	cond, args, err := e.refTargetSubquerySQL(p.SubQuery, alias)
	if err != nil {
		return "", nil, err
	}
	return wrapNot(cond, p.Negated()), args, nil
}

func (e *Executor) refTargetSubquerySQL(sub *Query, refAlias string) (string, []interface{}, error) {
	target := e.nextAlias("to_tgt")
	switch sub.Type {
	case QueryTypeObject:
		where, args, err := e.buildObjectWhereForAlias(sub, target)
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf("EXISTS (SELECT 1 FROM objects %s WHERE %s AND %s)", target, refTargetJoinSQL(refAlias, target), where)
		return cond, args, nil
	case QueryTypeSection:
		where, args, err := e.sectionSubqueryCondition(sub, target)
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf("EXISTS (SELECT 1 FROM sections %s WHERE %s.id = %s AND %s)", target, target, refTargetIDExpr(refAlias), where)
		return cond, args, nil
	default:
		return "", nil, fmt.Errorf("to() expects a type or section query")
	}
}

func (e *Executor) buildFromPredicateSQL(p *FromPredicate, alias string) (string, []interface{}, error) {
	if p.Target != "" {
		resolved, err := e.resolvePredicateTarget("from", p.Target, false)
		if err != nil {
			return "", nil, err
		}
		cond, args := e.refSourceMatchSQL(alias, resolved)
		return wrapNot(cond, p.Negated()), args, nil
	}
	if p.TargetVar != "" {
		bound, err := e.bindingSubject(p.TargetVar)
		if err != nil {
			return "", nil, err
		}
		if bound.root != QueryTypeObject && bound.root != QueryTypeSection {
			return "", nil, fmt.Errorf("from($%s) requires an object or section binding", p.TargetVar)
		}
		if bound.root == QueryTypeObject {
			return wrapNot(fmt.Sprintf("%s.file_path = %s.file_path", alias, bound.alias), p.Negated()), nil, nil
		}
		return wrapNot(sectionSourceCondition(alias, bound.alias), p.Negated()), nil, nil
	}
	if p.SubQuery == nil {
		return "", nil, fmt.Errorf("from() requires a source, binding, or subquery")
	}
	src := e.nextAlias("from_src")
	switch p.SubQuery.Type {
	case QueryTypeObject:
		where, args, err := e.buildObjectWhereForAlias(p.SubQuery, src)
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf("EXISTS (SELECT 1 FROM objects %s WHERE %s.file_path = %s.file_path AND %s)", src, alias, src, where)
		return wrapNot(cond, p.Negated()), args, nil
	case QueryTypeSection:
		where, args, err := e.sectionSubqueryCondition(p.SubQuery, src)
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf("EXISTS (SELECT 1 FROM sections %s WHERE %s AND %s)", src, sectionSourceCondition(alias, src), where)
		return wrapNot(cond, p.Negated()), args, nil
	default:
		return "", nil, fmt.Errorf("from() expects a type or section query")
	}
}

// refSourceMatchSQL matches a ref whose source is the given object or section.
// Object sources include section-fragment source IDs in the same file.
// Section sources include the section subtree, matching old refd([[section]]).
func (e *Executor) refSourceMatchSQL(alias, resolved string) (string, []interface{}) {
	if _, _, section := paths.ParseSectionID(resolved); section {
		sec := e.nextAlias("from_sec")
		cond := fmt.Sprintf(`EXISTS (
			SELECT 1 FROM sections %s
			WHERE %s.id = ?
			  AND (%s.source_id = %s.id OR (%s))
		)`, sec, sec, alias, sec, sectionSourceCondition(alias, sec))
		return cond, []interface{}{resolved}
	}
	return fmt.Sprintf("(%s.source_id = ? OR %s.source_id LIKE ? ESCAPE '\\')", alias, alias), []interface{}{resolved, escapeLikePattern(resolved) + "#%"}
}

func (e *Executor) buildRefInPredicateSQL(p *InPredicate, alias string) (string, []interface{}, error) {
	st := scopeTarget{pred: "in", target: p.Target, targetVar: p.TargetVar, subQuery: p.SubQuery}
	if e.scopeTargetIsObject(st) {
		cond, args, err := e.refDirectObjectScopeSQL(st, alias)
		return wrapNot(cond, p.Negated()), args, err
	}
	targetCond, args, err := e.scopeMatchSQL(st, alias+".source_id")
	if err != nil {
		return "", nil, err
	}
	return wrapNot(targetCond, p.Negated()), args, nil
}

func (e *Executor) refDirectObjectScopeSQL(st scopeTarget, alias string) (string, []interface{}, error) {
	if st.targetVar != "" {
		bound, err := e.bindingSubject(st.targetVar)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%s.source_id = %s.id", alias, bound.alias), nil, nil
	}
	if st.target != "" {
		resolved, err := e.resolvePredicateTarget("in", st.target, false)
		if err != nil {
			return "", nil, err
		}
		return alias + ".source_id = ?", []interface{}{resolved}, nil
	}
	obj := e.nextAlias("in_obj")
	where, args, err := e.buildObjectWhereForAlias(st.subQuery, obj)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("EXISTS (SELECT 1 FROM objects %s WHERE %s.id = %s.source_id AND %s)", obj, obj, alias, where), args, nil
}

func (e *Executor) buildRefWithinPredicateSQL(p *WithinPredicate, alias string) (string, []interface{}, error) {
	st := withinScopeTarget(p)
	if e.scopeTargetIsObject(st) {
		return e.buildWithinFileSQL(st, alias, p.Negated())
	}
	targetCond, args, err := e.scopeMatchSQL(st, "anc.id")
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf(`EXISTS (
		WITH ref_scopes(id) AS (
			SELECT %[1]s.source_id
			UNION ALL
			SELECT scope_sec.id
			FROM sections scope_sec
			WHERE scope_sec.file_path = %[1]s.file_path
			  AND %[1]s.line_number IS NOT NULL
			  AND %[1]s.line_number >= scope_sec.line_start
			  AND (scope_sec.subtree_line_end IS NULL OR %[1]s.line_number <= scope_sec.subtree_line_end)
		)
		SELECT 1 FROM ref_scopes anc WHERE %[2]s
	)`, alias, targetCond)
	if p.Negated() {
		cond = "NOT " + cond
	}
	return cond, args, nil
}

func (e *Executor) buildReferencedPredicateSQL(p *ReferencedPredicate, alias string) (string, []interface{}, error) {
	if p.SubQuery == nil || p.SubQuery.Type != QueryTypeRef {
		return "", nil, fmt.Errorf("referenced() expects a ref query")
	}
	ref := e.nextAlias("refd")
	where, args, err := e.refSubqueryCondition(p.SubQuery, ref)
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM refs %s WHERE %s AND %s)", ref, refResolvedIDPreferredMatchSQL(ref, alias+".id"), where)
	return wrapNot(cond, p.Negated()), args, nil
}

func (e *Executor) refSubqueryCondition(q *Query, alias string) (string, []interface{}, error) {
	if q.Type != QueryTypeRef {
		return "", nil, fmt.Errorf("expected ref subquery")
	}
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeRef, binding: q.Binding})
	defer restore()
	if q.Predicate == nil {
		return "1=1", nil, nil
	}
	return e.buildPredicateSQL(QueryTypeRef, q.Predicate, alias, "")
}

func (e *Executor) linkSubqueryCondition(q *Query, alias string) (string, []interface{}, error) {
	if q.Type != QueryTypeLink {
		return "", nil, fmt.Errorf("expected link subquery")
	}
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeLink, binding: q.Binding})
	defer restore()
	if q.Predicate == nil {
		return "1=1", nil, nil
	}
	return e.buildPredicateSQL(QueryTypeLink, q.Predicate, alias, "")
}

// edgeDirectCondition matches edges whose source is the container itself.
func edgeDirectCondition(edgeAlias, containerAlias string, root QueryType) string {
	if root == QueryTypeSection {
		return fmt.Sprintf("%s.source_id = %s.id", edgeAlias, containerAlias)
	}
	return fmt.Sprintf("%s.source_id = %s.id", edgeAlias, containerAlias)
}

func linkDirectCondition(linkAlias, containerAlias string, root QueryType) string {
	if root == QueryTypeObject {
		return fmt.Sprintf(`%[1]s.file_path = %[2]s.file_path AND NOT EXISTS (
			SELECT 1 FROM sections direct_sec
			WHERE direct_sec.file_object_id = %[2]s.id
			  AND %[1]s.line_number >= direct_sec.line_start
			  AND (direct_sec.line_end IS NULL OR %[1]s.line_number <= direct_sec.line_end)
		)`, linkAlias, containerAlias)
	}
	return fmt.Sprintf(`%[1]s.file_path = %[2]s.file_path
		AND %[1]s.line_number >= %[2]s.line_start
		AND (%[2]s.line_end IS NULL OR %[1]s.line_number <= %[2]s.line_end)`, linkAlias, containerAlias)
}

func (e *Executor) buildHasEdgeSQL(predName, targetVar string, sub *Query, alias string, root QueryType, negated bool) (string, []interface{}, error) {
	kind, condFor, table, err := e.edgeTarget(predName, targetVar, sub)
	if err != nil {
		return "", nil, err
	}
	edge := e.nextAlias("edge")
	cond, args, err := condFor(edge)
	if err != nil {
		return "", nil, err
	}
	var scope string
	if kind == QueryTypeLink {
		scope = linkDirectCondition(edge, alias, root)
	} else {
		scope = edgeDirectCondition(edge, alias, root)
	}
	sql := fmt.Sprintf("EXISTS (SELECT 1 FROM %s %s WHERE %s AND %s)", table, edge, scope, cond)
	return wrapNot(sql, negated), args, nil
}

func (e *Executor) buildContainsEdgeSQL(predName, targetVar string, sub *Query, alias string, root QueryType, negated bool) (string, []interface{}, error) {
	kind, condFor, table, err := e.edgeTarget(predName, targetVar, sub)
	if err != nil {
		return "", nil, err
	}
	edge := e.nextAlias("edge")
	cond, args, err := condFor(edge)
	if err != nil {
		return "", nil, err
	}
	var scope string
	switch {
	case root == QueryTypeObject:
		scope = fmt.Sprintf("%s.file_path = %s.file_path", edge, alias)
	case kind == QueryTypeLink:
		scope = sectionSourceCondition(edge, alias)
	default:
		scope = fmt.Sprintf("(%s.source_id = %s.id OR (%s))", edge, alias, sectionSourceCondition(edge, alias))
	}
	sql := fmt.Sprintf("EXISTS (SELECT 1 FROM %s %s WHERE %s AND %s)", table, edge, scope, cond)
	return wrapNot(sql, negated), args, nil
}

func (e *Executor) edgeTarget(predName, targetVar string, sub *Query) (QueryType, func(string) (string, []interface{}, error), string, error) {
	if targetVar != "" {
		bound, err := e.bindingSubject(targetVar)
		if err != nil {
			return 0, nil, "", err
		}
		if bound.root != QueryTypeRef && bound.root != QueryTypeLink {
			return 0, nil, "", fmt.Errorf("%s($%s) requires a ref or link binding", predName, targetVar)
		}
		table := "refs"
		if bound.root == QueryTypeLink {
			table = "links"
		}
		return bound.root, func(inner string) (string, []interface{}, error) {
			return fmt.Sprintf("%s.id = %s.id", inner, bound.alias), nil, nil
		}, table, nil
	}
	if sub == nil {
		return 0, nil, "", fmt.Errorf("%s() expects a ref or link query", predName)
	}
	switch sub.Type {
	case QueryTypeRef:
		return QueryTypeRef, func(inner string) (string, []interface{}, error) {
			return e.refSubqueryCondition(sub, inner)
		}, "refs", nil
	case QueryTypeLink:
		return QueryTypeLink, func(inner string) (string, []interface{}, error) {
			return e.linkSubqueryCondition(sub, inner)
		}, "links", nil
	default:
		return 0, nil, "", fmt.Errorf("%s() expects a ref or link query", predName)
	}
}
