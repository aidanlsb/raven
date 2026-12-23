package query

import (
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/paths"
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

// Use a literal prefix test. Object IDs can contain SQL wildcard characters.
func fileSourceCondition(edgeAlias, idExpr string) string {
	return fmt.Sprintf("(%[1]s.source_id = %[2]s OR instr(%[1]s.source_id, %[2]s || '#') = 1)", edgeAlias, idExpr)
}

func sectionSourceCondition(edgeAlias, rootAlias string) string {
	return fmt.Sprintf(
		"%[1]s.file_path = %[2]s.file_path AND %[1]s.line_number >= %[2]s.line_start AND (%[2]s.subtree_line_end IS NULL OR %[1]s.line_number <= %[2]s.subtree_line_end)",
		edgeAlias, rootAlias,
	)
}

// edgeSourceCondition scopes refs/links edge rows to a query root.
// Object roots include the file object and any section-fragment source IDs
// under it. Trait roots use the
// source line; section roots use the complete subtree line range.
func edgeSourceCondition(edgeAlias, rootAlias string, root QueryType, predName string) (string, error) {
	switch root {
	case QueryTypeObject:
		return fileSourceCondition(edgeAlias, rootAlias+".id"), nil
	case QueryTypeTrait:
		return fmt.Sprintf("%[1]s.file_path = %[2]s.file_path AND %[1]s.line_number = %[2]s.line_number", edgeAlias, rootAlias), nil
	case QueryTypeSection:
		return sectionSourceCondition(edgeAlias, rootAlias), nil
	default:
		return "", fmt.Errorf("%s() predicate is not supported for %s queries", predName, queryTypeName(root))
	}
}

// A named hop follows one frontmatter field on the source object.
// Bare ref-valued traits can also have a field_name and use the file ID
// before the first heading. Exclude those lines even when the names collide.
func fieldRefCondition(edge, source string) string {
	return fmt.Sprintf(`%[1]s.source_id = %[2]s.id AND %[1]s.field_name = ?
		AND NOT EXISTS (SELECT 1 FROM traits t_field
			WHERE t_field.file_path = %[1]s.file_path AND t_field.line_number = %[1]s.line_number
			AND t_field.trait_type = %[1]s.field_name)`, edge, source)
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

// refd always requires an incoming edge, even when the source filter
// compares fields to a binding. The source scope mirrors forward refs().
func (e *Executor) buildRefdPredicateSQL(p *RefdPredicate, alias string) (string, []interface{}, error) {
	if p.TargetVar != "" {
		return e.buildRefdBindingSQL(p, alias)
	}
	if p.Target == "" {
		return e.buildRefdSubquerySQL(p, alias)
	}
	sourceID, err := e.resolvePredicateTarget("refd", p.Target, false)
	if err != nil {
		return "", nil, err
	}
	r := e.nextAlias("r")
	source := fileSourceCondition(r, "?")
	args := []interface{}{sourceID, sourceID}
	if _, _, section := paths.ParseSectionID(sourceID); section {
		sec := e.nextAlias("sec")
		source = fmt.Sprintf("EXISTS (SELECT 1 FROM sections %s WHERE %s.id = ? AND %s)", sec, sec, sectionSourceCondition(r, sec))
		args = args[:1]
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM refs %s WHERE %s AND %s)", r, source, refResolvedIDPreferredMatchSQL(r, alias+".id"))
	return wrapNot(cond, p.Negated()), args, nil
}

// buildRefdBindingSQL compiles refd($binding): the bound object (whole file)
// or section (complete subtree) references the result.
func (e *Executor) buildRefdBindingSQL(p *RefdPredicate, alias string) (string, []interface{}, error) {
	bound, err := e.bindingSubject(p.TargetVar)
	if err != nil {
		return "", nil, err
	}
	r := e.nextAlias("r")
	var source string
	switch bound.root {
	case QueryTypeObject:
		source = fileSourceCondition(r, bound.alias+".id")
	case QueryTypeSection:
		source = sectionSourceCondition(r, bound.alias)
	default:
		return "", nil, fmt.Errorf("refd($%s) requires an object or section binding", p.TargetVar)
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM refs %s WHERE %s AND %s)", r, source, refResolvedIDPreferredMatchSQL(r, alias+".id"))
	return wrapNot(cond, p.Negated()), nil, nil
}

func (e *Executor) buildRefdSubquerySQL(p *RefdPredicate, targetAlias string) (string, []interface{}, error) {
	sub := p.SubQuery
	if sub == nil {
		return "", nil, fmt.Errorf("missing source subquery")
	}
	src := e.nextAlias("src")
	var table, where string
	var args []interface{}
	var err error
	switch sub.Type {
	case QueryTypeObject:
		table = "objects"
		where, args, err = e.buildObjectWhereForAlias(sub, src)
	case QueryTypeSection:
		table = "sections"
		where, args, err = e.sectionSubqueryCondition(sub, src)
	case QueryTypeTrait:
		table = "traits"
		where, args, err = e.traitSubqueryCondition(sub, src)
	default:
		return "", nil, fmt.Errorf("expected a type, section or trait source")
	}
	if err != nil {
		return "", nil, err
	}
	r := e.nextAlias("r")
	source, err := edgeSourceCondition(r, src, sub.Type, "refd")
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf(`EXISTS (
		SELECT 1 FROM refs %s JOIN %s %s ON %s
		WHERE %s AND %s
	)`, r, table, src, source, refResolvedIDPreferredMatchSQL(r, targetAlias+".id"), where)
	return wrapNot(cond, p.Negated()), args, nil
}
