package query

import (
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/indexschema"
)

// containedTarget returns the kind of a has()/contains() argument and a
// builder for its match condition on an inner row alias. The argument is
// either a section/trait subquery or a binding of a section or trait.
func (e *Executor) containedTarget(predName, targetVar string, sub *Query) (QueryType, func(string) (string, []interface{}, error), error) {
	if targetVar != "" {
		bound, err := e.bindingSubject(targetVar)
		if err != nil {
			return 0, nil, err
		}
		if bound.root != QueryTypeTrait && bound.root != QueryTypeSection {
			return 0, nil, fmt.Errorf("%s($%s) requires a section or trait binding", predName, targetVar)
		}
		return bound.root, func(inner string) (string, []interface{}, error) {
			return fmt.Sprintf("%s.id = %s.id", inner, bound.alias), nil, nil
		}, nil
	}
	if sub == nil {
		return 0, nil, fmt.Errorf("%s() expects a section or trait query", predName)
	}
	switch sub.Type {
	case QueryTypeTrait:
		return QueryTypeTrait, func(inner string) (string, []interface{}, error) {
			return e.traitSubqueryCondition(sub, inner)
		}, nil
	case QueryTypeSection:
		return QueryTypeSection, func(inner string) (string, []interface{}, error) {
			return e.sectionSubqueryCondition(sub, inner)
		}, nil
	default:
		return 0, nil, fmt.Errorf("%s() expects a section or trait query", predName)
	}
}

// buildHasPredicateSQL builds SQL for has(section...), has(trait:...), and
// has($binding) predicates.
func (e *Executor) buildHasPredicateSQL(p *HasPredicate, alias string, root QueryType) (string, []interface{}, error) {
	kind, condFor, err := e.containedTarget("has", p.TargetVar, p.SubQuery)
	if err != nil {
		return "", nil, err
	}
	table, prefix := "traits", "t"
	if kind == QueryTypeSection {
		table, prefix = "sections", "child_s"
	}
	child := e.nextAlias(prefix)
	cond, args, err := condFor(child)
	if err != nil {
		return "", nil, err
	}

	if p.TargetVar != "" && e.drivesCandidate(alias, p.Negated()) {
		parent := child + ".parent_object_id"
		if kind == QueryTypeSection {
			parent = fmt.Sprintf("COALESCE(%[1]s.parent_section_id, %[1]s.file_object_id)", child)
		}
		return fmt.Sprintf("%s.id IN (SELECT %s FROM %s %s WHERE %s)", alias, parent, table, child, cond), args, nil
	}

	parentCond := fmt.Sprintf("%s.parent_object_id = %s.id", child, alias)
	if kind == QueryTypeSection {
		parentCond = directSectionParentCondition(child, alias+".id", root)
	}
	sql := fmt.Sprintf("EXISTS (SELECT 1 FROM %s %s WHERE %s AND %s)", table, child, parentCond, cond)
	return wrapNot(sql, p.Negated()), args, nil
}

// buildContainsPredicateSQL builds SQL for recursive contains(section...),
// contains(trait:...), and contains($binding) predicates.
//
// An object contains everything in its file, so object roots match on the
// file and never walk the section tree. Section roots depend on the argument:
//   - $binding: walk up from the bound row, at most one step per heading level.
//   - a closed subquery: walk up from all its matches once, giving the set of
//     sections that contain one.
//   - a subquery that uses an enclosing row: walk this section's own subtree.
func (e *Executor) buildContainsPredicateSQL(p *ContainsPredicate, alias string, root QueryType) (string, []interface{}, error) {
	kind, condFor, err := e.containedTarget("contains", p.TargetVar, p.SubQuery)
	if err != nil {
		return "", nil, err
	}
	table, prefix := "traits", "t"
	if kind == QueryTypeSection {
		table, prefix = "sections", "desc_s"
	}
	inner := e.nextAlias(prefix)
	cond, args, closed, err := e.compileSubquery(func() (string, []interface{}, error) { return condFor(inner) })
	if err != nil {
		return "", nil, err
	}

	var sql string
	switch {
	case root == QueryTypeObject && p.TargetVar != "" && e.drivesCandidate(alias, p.Negated()):
		sql = fmt.Sprintf("%s.file_path IN (SELECT %s.file_path FROM %s %s WHERE %s)", alias, inner, table, inner, cond)
	case root == QueryTypeObject:
		sql = fmt.Sprintf("EXISTS (SELECT 1 FROM %[1]s %[2]s WHERE %[2]s.file_path = %[3]s.file_path AND %[4]s)", table, inner, alias, cond)
	case closed || p.TargetVar != "":
		// Traits start at their attachment scope. Sections start at their
		// parent, so a section never contains itself.
		seed := inner + ".parent_object_id"
		if kind == QueryTypeSection {
			seed = inner + ".parent_section_id"
			cond = seed + " IS NOT NULL AND " + cond
		}
		sql = fmt.Sprintf("%s.id IN (%s)", alias, sectionAncestorsSQL(
			fmt.Sprintf("SELECT %s FROM %s %s WHERE %s", seed, table, inner, cond)))
	case kind == QueryTypeTrait:
		sql = fmt.Sprintf("EXISTS (SELECT 1 FROM traits %[1]s WHERE %[1]s.parent_object_id IN (%[2]s) AND %[3]s)",
			inner, sectionDescendantsSQL("SELECT "+alias+".id"), cond)
	default:
		sql = fmt.Sprintf("EXISTS (SELECT 1 FROM sections %[1]s WHERE %[1]s.id IN (%[2]s) AND %[3]s)",
			inner, sectionDescendantsSQL(childSectionsSQL(alias+".id")), cond)
	}
	return wrapNot(sql, p.Negated()), args, nil
}

// sectionAncestorsSQL selects the IDs produced by seed and every section above
// them. UNION visits each section once however many seeds share it, and makes
// the walk finite on its own.
func sectionAncestorsSQL(seed string) string {
	return fmt.Sprintf(`
		WITH RECURSIVE up(id) AS (
			%s
			UNION
			SELECT up_s.parent_section_id FROM up JOIN sections up_s ON up_s.id = up.id
			WHERE up_s.parent_section_id IS NOT NULL
		)
		SELECT id FROM up`, seed)
}

// sectionDescendantsSQL selects the IDs produced by seed and every section
// below them.
func sectionDescendantsSQL(seed string) string {
	return fmt.Sprintf(`
		WITH RECURSIVE down(id) AS (
			%s
			UNION
			SELECT down_s.id FROM down JOIN sections down_s ON down_s.parent_section_id = down.id
		)
		SELECT id FROM down`, seed)
}

func childSectionsSQL(parentExpr string) string {
	return "SELECT child_s.id FROM sections child_s WHERE child_s.parent_section_id = " + parentExpr
}

func (e *Executor) buildInPredicateSQL(p *InPredicate, alias string, root QueryType) (string, []interface{}, error) {
	st := scopeTarget{pred: "in", target: p.Target, targetVar: p.TargetVar, subQuery: p.SubQuery}
	if st.targetVar != "" {
		e.drivesCandidate(alias, p.Negated()) // already an indexed lookup
	}
	switch root {
	case QueryTypeTrait:
		cond, args, err := e.scopeMatchSQL(st, alias+".parent_object_id")
		return wrapNot(cond, p.Negated()), args, err
	case QueryTypeSection:
		// A section's parent is another section, or the file object at the top
		// level. The NULL tests pick the column and keep negation two-valued.
		parent, guard := alias+".parent_section_id", "IS NOT NULL"
		if e.scopeTargetIsObject(st) {
			parent, guard = alias+".file_object_id", "IS NULL"
		}
		cond, args, err := e.scopeMatchSQL(st, parent)
		return wrapNot(fmt.Sprintf("(%s.parent_section_id %s AND %s)", alias, guard, cond), p.Negated()), args, err
	default:
		return "", nil, fmt.Errorf("in() is not valid for this query")
	}
}

func (e *Executor) buildWithinPredicateSQL(p *WithinPredicate, alias string, root QueryType) (string, []interface{}, error) {
	st := withinScopeTarget(p)
	if e.scopeTargetIsObject(st) {
		return e.buildWithinFileSQL(st, alias, p.Negated())
	}

	// A trait's own attachment scope counts as an ancestor. A section is not
	// within itself, so its walk starts at the parent.
	var seed string
	switch root {
	case QueryTypeTrait:
		seed = fmt.Sprintf("SELECT %s.parent_object_id", alias)
	case QueryTypeSection:
		seed = fmt.Sprintf("SELECT %[1]s.parent_section_id WHERE %[1]s.parent_section_id IS NOT NULL", alias)
	default:
		return "", nil, fmt.Errorf("within() is not valid for this query")
	}

	// One known target: enumerate its subtree so indexes find the matches.
	if st.subQuery == nil && (st.target != "" || e.drivesCandidate(alias, p.Negated())) {
		target, args, err := e.scopeTargetExpr(st)
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf("%s.parent_object_id IN (%s)", alias, sectionDescendantsSQL("SELECT "+target))
		if root == QueryTypeSection {
			cond = fmt.Sprintf("%s.id IN (%s)", alias, sectionDescendantsSQL(childSectionsSQL(target)))
		}
		return wrapNot(cond, p.Negated()), args, nil
	}

	targetCond, args, err := e.scopeMatchSQL(st, "anc.id")
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) anc WHERE %s)", sectionAncestorsSQL(seed), targetCond)
	return wrapNot(cond, p.Negated()), args, nil
}

// buildWithinFileSQL matches a trait, section, or link to its containing file
// object. Objects are 1:1 with files and every row stores its file path, so no
// ancestor walk is needed.
func (e *Executor) buildWithinFileSQL(st scopeTarget, alias string, negated bool) (string, []interface{}, error) {
	if st.targetVar != "" {
		bound, err := e.bindingSubject(st.targetVar)
		if err != nil {
			return "", nil, err
		}
		e.drivesCandidate(alias, negated) // already an indexed lookup
		return wrapNot(fmt.Sprintf("%s.file_path = %s.file_path", alias, bound.alias), negated), nil, nil
	}
	obj := e.nextAlias("scope_obj")
	if st.target != "" {
		target, args, err := e.scopeTargetExpr(st)
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf("%[1]s.file_path IN (SELECT %[2]s.file_path FROM objects %[2]s WHERE %[2]s.id = %[3]s)", alias, obj, target)
		return wrapNot(cond, negated), args, nil
	}
	where, args, err := e.buildObjectWhereForAlias(st.subQuery, obj)
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM objects %[1]s WHERE %[1]s.file_path = %[2]s.file_path AND %[3]s)", obj, alias, where)
	return wrapNot(cond, negated), args, nil
}

func (e *Executor) objectIDExists(id string) bool {
	var found int
	err := e.db.QueryRow(`SELECT 1 FROM objects WHERE id = ?`, id).Scan(&found)
	return err == nil
}

// scopeTarget is the argument of an in()/within() predicate: exactly one of
// a literal target, a binding, or a scope subquery.
type scopeTarget struct {
	pred      string
	target    string
	targetVar string
	subQuery  *Query
}

func withinScopeTarget(p *WithinPredicate) scopeTarget {
	return scopeTarget{pred: "within", target: p.Target, targetVar: p.TargetVar, subQuery: p.SubQuery}
}

// scopeTargetIsObject reports whether the scope is a file object rather than a
// section.
func (e *Executor) scopeTargetIsObject(st scopeTarget) bool {
	if st.subQuery != nil {
		return st.subQuery.Type == QueryTypeObject
	}
	if st.targetVar != "" {
		bound, err := e.bindingSubject(st.targetVar)
		return err == nil && bound.root == QueryTypeObject
	}
	if st.target == "" {
		return false
	}
	resolved, err := e.resolveTarget(st.target)
	if err != nil || resolved == "" {
		return false
	}
	return e.objectIDExists(resolved)
}

// scopeTargetExpr returns the SQL identity of a literal or bound scope.
func (e *Executor) scopeTargetExpr(st scopeTarget) (string, []interface{}, error) {
	if st.target != "" {
		resolvedTarget, err := e.resolvePredicateTarget(st.pred, st.target, false)
		if err != nil {
			return "", nil, err
		}
		return "?", []interface{}{resolvedTarget}, nil
	}
	bound, err := e.bindingSubject(st.targetVar)
	if err != nil {
		return "", nil, err
	}
	if bound.root != QueryTypeObject && bound.root != QueryTypeSection {
		return "", nil, fmt.Errorf("%s($%s) requires an object or section binding", st.pred, st.targetVar)
	}
	return bound.alias + ".id", nil, nil
}

// scopeMatchSQL matches the scope identified by idExpr, a non-NULL ID
// expression, against st.
func (e *Executor) scopeMatchSQL(st scopeTarget, idExpr string) (string, []interface{}, error) {
	if st.target != "" || st.targetVar != "" {
		target, args, err := e.scopeTargetExpr(st)
		if err != nil {
			return "", nil, err
		}
		return idExpr + " = " + target, args, nil
	}
	subQuery := st.subQuery
	if subQuery == nil {
		return "", nil, fmt.Errorf("scope predicate requires a target or subquery")
	}
	var table, scope, cond string
	var args []interface{}
	var err error
	switch subQuery.Type {
	case QueryTypeObject:
		table, scope = "objects", e.nextAlias("scope_obj")
		cond, args, err = e.buildObjectWhereForAlias(subQuery, scope)
	case QueryTypeSection:
		table, scope = "sections", e.nextAlias("scope_sec")
		cond, args, err = e.sectionSubqueryCondition(subQuery, scope)
	default:
		return "", nil, fmt.Errorf("scope predicate expects a type or section query")
	}
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("EXISTS (SELECT 1 FROM %[1]s %[2]s WHERE %[2]s.id = %[3]s AND %[4]s)", table, scope, idExpr, cond), args, nil
}

func (e *Executor) buildObjectWhereForAlias(q *Query, alias string) (string, []interface{}, error) {
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeObject, typeName: q.TypeName, binding: q.Binding})
	defer restore()
	conditions := []string{fmt.Sprintf("%s.type = ?", alias)}
	args := []interface{}{q.TypeName}
	if q.Predicate != nil {
		cond, predArgs, err := e.buildObjectPredicateSQL(q.Predicate, alias, q.TypeName)
		if err != nil {
			return "", nil, err
		}
		conditions = append(conditions, cond)
		args = append(args, predArgs...)
	}
	return strings.Join(conditions, " AND "), args, nil
}

func (e *Executor) sectionSubqueryCondition(q *Query, alias string) (string, []interface{}, error) {
	if q.Type != QueryTypeSection {
		return "", nil, fmt.Errorf("expected section subquery")
	}
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeSection, binding: q.Binding})
	defer restore()
	if q.Predicate == nil {
		return "1=1", nil, nil
	}
	return e.buildSectionPredicateSQL(q.Predicate, alias)
}

func (e *Executor) traitSubqueryCondition(q *Query, alias string) (string, []interface{}, error) {
	if q.Type != QueryTypeTrait {
		return "", nil, fmt.Errorf("expected trait subquery")
	}
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeTrait, typeName: q.TypeName, binding: q.Binding})
	defer restore()
	conditions := []string{fmt.Sprintf("%s.trait_type = ?", alias)}
	args := []interface{}{q.TypeName}
	if q.Predicate != nil {
		cond, predArgs, err := e.buildTraitPredicateSQL(q.Predicate, alias)
		if err != nil {
			return "", nil, err
		}
		conditions = append(conditions, cond)
		args = append(args, predArgs...)
	}
	return strings.Join(conditions, " AND "), args, nil
}

// directSectionParentCondition matches the direct child sections of a scope.
// Top-level sections have no parent section and belong to the file object.
func directSectionParentCondition(sectionAlias, parentExpr string, parentRoot QueryType) string {
	if parentRoot == QueryTypeObject {
		return fmt.Sprintf("%[1]s.file_object_id = %[2]s AND %[1]s.parent_section_id IS NULL", sectionAlias, parentExpr)
	}
	return fmt.Sprintf("%s.parent_section_id = %s", sectionAlias, parentExpr)
}

// buildRefsPredicateSQL builds SQL for refs([[target]]), refs($binding), or refs(type:...)
// predicates. Object roots include references from the whole file, trait roots
// include references from the trait's source line, and section roots include
// references from the section's complete subtree.
func (e *Executor) buildRefsPredicateSQL(p *RefsPredicate, alias string, root QueryType) (string, []interface{}, error) {
	r := e.nextAlias("r")
	from := "refs " + r

	if p.Target != "" {
		resolvedTarget, err := e.resolvePredicateTarget("refs", p.Target, true)
		if err != nil {
			return "", nil, err
		}
		cond, args := refResolvedIDPreferredMatch(r, resolvedTarget, p.Target)
		return edgeMatchSQL(edgeMatch{edge: r, from: from, cond: cond, args: args, closed: true, flat: true}, alias, root, "refs", p.Negated())
	}

	if p.TargetVar != "" {
		bound, err := e.bindingSubject(p.TargetVar)
		if err != nil {
			return "", nil, err
		}
		if bound.root != QueryTypeObject && bound.root != QueryTypeSection {
			return "", nil, fmt.Errorf("refs($%s) requires an object or section binding", p.TargetVar)
		}
		drive := e.drivesCandidate(alias, p.Negated())
		cond := refResolvedIDPreferredMatchSQL(r, bound.alias+".id")
		return edgeMatchSQL(edgeMatch{edge: r, from: from, cond: cond, drive: drive, flat: true}, alias, root, "refs", p.Negated())
	}

	if p.SubQuery == nil {
		return "", nil, fmt.Errorf("refs predicate must have target or subquery")
	}
	var table, target, cond string
	var args []interface{}
	var err error
	switch p.SubQuery.Type {
	case QueryTypeObject:
		table, target = "objects", e.nextAlias("tobj")
		cond, args, err = e.buildObjectWhereForAlias(p.SubQuery, target)
	case QueryTypeSection:
		table, target = "sections", e.nextAlias("tsec")
		cond, args, err = e.sectionSubqueryCondition(p.SubQuery, target)
	default:
		return "", nil, fmt.Errorf("refs() subquery must be a type or section query")
	}
	if err != nil {
		return "", nil, err
	}
	// Even when the subquery is closed, probe from the source row: it has few
	// references, while the set of all references to a type can be most of the
	// table.
	from = fmt.Sprintf("refs %s JOIN %s %s ON %s", r, table, target, refTargetJoinSQL(r, target))
	return edgeMatchSQL(edgeMatch{edge: r, from: from, cond: cond, args: args}, alias, root, "refs", p.Negated())
}

// buildContentPredicateSQL builds SQL for content("search terms") predicates.
// Uses FTS5 full-text search to filter objects and sections by their content.
//
// The match is written as `id IN (SELECT object_id FROM fts_content WHERE MATCH)`
// rather than a correlated `EXISTS (... object_id = outer.id AND MATCH)`. FTS5
// virtual tables have no B-tree index on `object_id`, so the correlated form
// re-scans matching FTS rows once per outer row.
func (e *Executor) buildContentPredicateSQL(p *ContentPredicate, alias string) (string, []interface{}, error) {
	cond := fmt.Sprintf(`%s.id IN (
		SELECT object_id FROM fts_content
		WHERE fts_content MATCH ?
	)`, alias)

	if p.Negated() {
		cond = "NOT (" + cond + ")"
	}

	return cond, []interface{}{indexschema.BuildFTSContentQuery(p.SearchTerm)}, nil
}
