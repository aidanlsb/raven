package query

import (
	"fmt"
	"math"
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

// A section with no subtree end runs to the end of the file. Writing that as a
// maximum line keeps both bounds usable by the (file_path, line_number) index.
func sectionSourceCondition(edgeAlias, rootAlias string) string {
	return fmt.Sprintf(
		"%[1]s.file_path = %[2]s.file_path AND %[1]s.line_number BETWEEN %[2]s.line_start AND COALESCE(%[2]s.subtree_line_end, %[3]d)",
		edgeAlias, rootAlias, math.MaxInt64,
	)
}

// edgeSourceCondition scopes refs/links edge rows to a query root.
// Object roots own every edge in their file, whether its source ID is the
// object or one of its sections. Trait roots use the source line; section
// roots use the complete subtree line range.
func edgeSourceCondition(edgeAlias, rootAlias string, root QueryType, predName string) (string, error) {
	switch root {
	case QueryTypeObject:
		return fmt.Sprintf("%s.file_path = %s.file_path", edgeAlias, rootAlias), nil
	case QueryTypeTrait:
		return fmt.Sprintf("%[1]s.file_path = %[2]s.file_path AND %[1]s.line_number = %[2]s.line_number", edgeAlias, rootAlias), nil
	case QueryTypeSection:
		return sectionSourceCondition(edgeAlias, rootAlias), nil
	default:
		return "", fmt.Errorf("%s() predicate is not supported for %s queries", predName, queryTypeName(root))
	}
}

// edgeMatch is a filtered set of refs/links rows to test against a source root.
type edgeMatch struct {
	edge string // edge row alias
	from string // FROM clause that introduces edge
	cond string // filter on the edge rows
	args []interface{}
	// closed means cond does not depend on an enclosing row, so the matching
	// edges can be collected once instead of probed per root row.
	closed bool
	// drive means the matching edges should select the root rows.
	drive bool
	// flat means cond contains no RQL subquery and is cheap to repeat.
	flat bool
}

// edgeMatchSQL tests whether the root row is the source of a matching edge.
func edgeMatchSQL(m edgeMatch, alias string, root QueryType, predName string, negated bool) (string, []interface{}, error) {
	source, err := edgeSourceCondition(m.edge, alias, root, predName)
	if err != nil {
		return "", nil, err
	}
	fileSet := fmt.Sprintf("%s.file_path IN (SELECT %s.file_path FROM %s WHERE %s)", alias, m.edge, m.from, m.cond)
	switch {
	case root == QueryTypeObject && (m.closed || m.drive):
		return wrapNot(fileSet, negated), m.args, nil
	case root == QueryTypeTrait && m.closed:
		return wrapNot(fmt.Sprintf("(%[1]s.file_path, %[1]s.line_number) IN (SELECT %[2]s.file_path, %[2]s.line_number FROM %[3]s WHERE %[2]s.line_number IS NOT NULL AND %[4]s)",
			alias, m.edge, m.from, m.cond), negated), m.args, nil
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM %s WHERE %s AND %s)", m.from, source, m.cond)
	args := m.args
	// Start from the files that have a matching edge, then test the lines.
	// This repeats cond, so it is limited to conditions without subqueries.
	if m.drive || (m.closed && root == QueryTypeSection && m.flat) {
		cond = fmt.Sprintf("(%s AND %s)", fileSet, cond)
		args = append(append([]interface{}{}, args...), args...)
	}
	return wrapNot(cond, negated), args, nil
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

// refd always requires an incoming edge, even when the source filter
// compares fields to a binding. The source scope mirrors forward refs().
//
// When the source does not depend on an enclosing row, the referenced IDs are
// collected once and the result is tested for membership.
func (e *Executor) buildRefdPredicateSQL(p *RefdPredicate, alias string) (string, []interface{}, error) {
	r := e.nextAlias("r")
	src := e.nextAlias("src")
	var root QueryType
	var where string
	var args []interface{}
	asSet := true

	switch {
	case p.TargetVar != "":
		bound, err := e.bindingSubject(p.TargetVar)
		if err != nil {
			return "", nil, err
		}
		if bound.root != QueryTypeObject && bound.root != QueryTypeSection {
			return "", nil, fmt.Errorf("refd($%s) requires an object or section binding", p.TargetVar)
		}
		source, err := edgeSourceCondition(r, bound.alias, bound.root, "refd")
		if err != nil {
			return "", nil, err
		}
		return refdMatchSQL(alias, r, "refs "+r, source, e.drivesCandidate(alias, p.Negated()), p.Negated()), nil, nil
	case p.Target != "":
		sourceID, err := e.resolvePredicateTarget("refd", p.Target, false)
		if err != nil {
			return "", nil, err
		}
		root = QueryTypeObject
		if _, _, section := paths.ParseSectionID(sourceID); section {
			root = QueryTypeSection
		}
		where, args = src+".id = ?", []interface{}{sourceID}
	case p.SubQuery == nil:
		return "", nil, fmt.Errorf("missing source subquery")
	default:
		sub := p.SubQuery
		root = sub.Type
		var err error
		where, args, asSet, err = e.compileSubquery(func() (string, []interface{}, error) {
			switch sub.Type {
			case QueryTypeObject:
				return e.buildObjectWhereForAlias(sub, src)
			case QueryTypeSection:
				return e.sectionSubqueryCondition(sub, src)
			case QueryTypeTrait:
				return e.traitSubqueryCondition(sub, src)
			default:
				return "", nil, fmt.Errorf("expected a type, section or trait source")
			}
		})
		if err != nil {
			return "", nil, err
		}
	}

	spec, err := specForQueryType(root)
	if err != nil {
		return "", nil, err
	}
	source, err := edgeSourceCondition(r, src, root, "refd")
	if err != nil {
		return "", nil, err
	}
	from := fmt.Sprintf("refs %s JOIN %s %s ON %s", r, spec.table, src, source)
	return refdMatchSQL(alias, r, from, where, asSet, p.Negated()), args, nil
}

func refdMatchSQL(alias, ref, from, where string, asSet, negated bool) string {
	if asSet {
		return wrapNot(fmt.Sprintf("%s.id IN (SELECT %s FROM %s WHERE %s)", alias, refTargetIDExpr(ref), from, where), negated)
	}
	return wrapNot(fmt.Sprintf("EXISTS (SELECT 1 FROM %s WHERE %s AND %s)", from, refResolvedIDPreferredMatchSQL(ref, alias+".id"), where), negated)
}
