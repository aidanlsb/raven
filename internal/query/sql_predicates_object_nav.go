package query

import (
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/indexschema"
)

const recursivePredicateMaxDepth = 100

// buildHasPredicateSQL builds SQL for has(section...) or has(trait:...) predicates.
func (e *Executor) buildHasPredicateSQL(p *HasPredicate, alias string) (string, []interface{}, error) {
	scopeID := fmt.Sprintf("%s.id", alias)
	switch p.SubQuery.Type {
	case QueryTypeTrait:
		trait := e.nextAlias("t")
		cond, args, err := e.traitSubqueryCondition(p.SubQuery, trait)
		if err != nil {
			return "", nil, err
		}
		sql := fmt.Sprintf(`EXISTS (
			SELECT 1 FROM traits %s
			WHERE %s.parent_object_id = %s AND %s
		)`, trait, trait, scopeID, cond)
		if p.Negated() {
			sql = "NOT " + sql
		}
		return sql, args, nil
	case QueryTypeSection:
		child := e.nextAlias("child_s")
		cond, args, err := e.sectionSubqueryCondition(p.SubQuery, child)
		if err != nil {
			return "", nil, err
		}
		sql := fmt.Sprintf(`EXISTS (
			SELECT 1 FROM sections %s
			WHERE %s AND %s
		)`, child, directSectionParentCondition(child, scopeID), cond)
		if p.Negated() {
			sql = "NOT " + sql
		}
		return sql, args, nil
	default:
		return "", nil, fmt.Errorf("has() expects a section or trait query")
	}
}

// buildContainsPredicateSQL builds SQL for recursive contains(section...) or contains(trait:...) predicates.
func (e *Executor) buildContainsPredicateSQL(p *ContainsPredicate, alias string) (string, []interface{}, error) {
	scopeID := fmt.Sprintf("%s.id", alias)
	switch p.SubQuery.Type {
	case QueryTypeTrait:
		trait := e.nextAlias("t")
		cond, args, err := e.traitSubqueryCondition(p.SubQuery, trait)
		if err != nil {
			return "", nil, err
		}
		sql := fmt.Sprintf(`EXISTS (
			WITH RECURSIVE subtree AS (
				SELECT %s AS id, 0 AS depth
				UNION ALL
				SELECT s.id, subtree.depth + 1
				FROM sections s
				JOIN subtree ON %s
				WHERE subtree.depth < ?
			)
			SELECT 1 FROM traits %s
			WHERE %s.parent_object_id IN (SELECT id FROM subtree) AND %s
		)`, scopeID, directSectionParentCondition("s", "subtree.id"), trait, trait, cond)
		args = append([]interface{}{recursivePredicateMaxDepth}, args...)
		if p.Negated() {
			sql = "NOT " + sql
		}
		return sql, args, nil
	case QueryTypeSection:
		desc := e.nextAlias("desc_s")
		cond, args, err := e.sectionSubqueryCondition(p.SubQuery, desc)
		if err != nil {
			return "", nil, err
		}
		sql := fmt.Sprintf(`EXISTS (
			WITH RECURSIVE descendants AS (
				SELECT child_s.id, 1 AS depth
				FROM sections child_s
				WHERE %s
				UNION ALL
				SELECT nested_s.id, descendants.depth + 1
				FROM sections nested_s
				JOIN descendants ON nested_s.parent_section_id = descendants.id
				WHERE descendants.depth < ?
			)
			SELECT 1 FROM sections %s
			WHERE %s.id IN (SELECT id FROM descendants) AND %s
		)`, directSectionParentCondition("child_s", scopeID), desc, desc, cond)
		args = append([]interface{}{recursivePredicateMaxDepth}, args...)
		if p.Negated() {
			sql = "NOT " + sql
		}
		return sql, args, nil
	default:
		return "", nil, fmt.Errorf("contains() expects a section or trait query")
	}
}

func (e *Executor) buildInPredicateSQL(p *InPredicate, alias string, root QueryType) (string, []interface{}, error) {
	parentExpr := scopeParentExpr(alias, root)
	if parentExpr == "" {
		return "", nil, fmt.Errorf("in() is not valid for this query")
	}
	return e.buildScopeMatchPredicate(p.Target, p.SubQuery, parentExpr, p.Negated())
}

func (e *Executor) buildWithinPredicateSQL(p *WithinPredicate, alias string, root QueryType) (string, []interface{}, error) {
	if e.withinTargetIsFileObject(p) {
		return e.buildWithinFileObjectSQL(p, alias, root)
	}

	scopeID := currentScopeExpr(alias, root)
	if scopeID == "" {
		return "", nil, fmt.Errorf("within() is not valid for this query")
	}

	targetCond, targetArgs, err := e.scopeMatcherCondition(p.Target, p.SubQuery, "anc")
	if err != nil {
		return "", nil, err
	}
	depthCondition := "anc.depth > 0"
	if root == QueryTypeTrait {
		// A trait's seed is its attachment scope, not the trait itself, so it
		// participates in within(). Section seeds remain self-excluding.
		depthCondition = "anc.depth >= 0"
	}
	sql := fmt.Sprintf(`EXISTS (
		WITH RECURSIVE subtree AS (
			SELECT %s AS id, 0 AS depth
			UNION ALL
			SELECT COALESCE(sec.parent_section_id, sec.file_object_id) AS id, subtree.depth + 1
			FROM subtree
			JOIN sections sec ON sec.id = subtree.id
			WHERE subtree.depth < ? AND COALESCE(sec.parent_section_id, sec.file_object_id) IS NOT NULL
		)
		SELECT 1 FROM subtree anc WHERE %s AND %s
	)`, scopeID, depthCondition, targetCond)
	args := append([]interface{}{recursivePredicateMaxDepth}, targetArgs...)
	if p.Negated() {
		sql = "NOT " + sql
	}
	return sql, args, nil
}

// withinTargetIsFileObject reports whether within() can join the containing
// file object directly. Objects are file-backed and every section/trait/link
// row already stores that file identity, so within(type:...) does not need a
// recursive ancestor walk. within(section ...) still uses the recursive CTE.
func (e *Executor) withinTargetIsFileObject(p *WithinPredicate) bool {
	if p.SubQuery != nil {
		return p.SubQuery.Type == QueryTypeObject
	}
	if p.Target == "" {
		return false
	}
	resolved, err := e.resolveTarget(p.Target)
	if err != nil || resolved == "" {
		return false
	}
	return e.objectIDExists(resolved)
}

func (e *Executor) objectIDExists(id string) bool {
	var found int
	err := e.db.QueryRow(`SELECT 1 FROM objects WHERE id = ?`, id).Scan(&found)
	return err == nil
}

func (e *Executor) buildWithinFileObjectSQL(p *WithinPredicate, alias string, root QueryType) (string, []interface{}, error) {
	fileObjectExpr := fileObjectExpr(alias, root)
	if fileObjectExpr == "" {
		return "", nil, fmt.Errorf("within() is not valid for this query")
	}
	targetCond, args, err := e.scopeMatcherCondition(p.Target, p.SubQuery, "anc")
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf(`EXISTS (
		WITH anc AS (SELECT %s AS id)
		SELECT 1 FROM anc
		WHERE %s
	)`, fileObjectExpr, targetCond)
	if p.Negated() {
		cond = "NOT " + cond
	}
	return cond, args, nil
}

func fileObjectExpr(alias string, root QueryType) string {
	switch root {
	case QueryTypeSection:
		return alias + ".file_object_id"
	case QueryTypeTrait:
		return fmt.Sprintf("COALESCE((SELECT sec.file_object_id FROM sections sec WHERE sec.id = %[1]s.parent_object_id), %[1]s.parent_object_id)", alias)
	default:
		return ""
	}
}

func (e *Executor) buildScopeMatchPredicate(target string, subQuery *Query, candidateExpr string, negated bool) (string, []interface{}, error) {
	targetCond, args, err := e.scopeMatcherCondition(target, subQuery, "candidate")
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf(`EXISTS (
		WITH candidate AS (SELECT %s AS id)
		SELECT 1 FROM candidate
		WHERE %s
	)`, candidateExpr, targetCond)
	if negated {
		cond = "NOT " + cond
	}
	return cond, args, nil
}

func (e *Executor) scopeMatcherCondition(target string, subQuery *Query, alias string) (string, []interface{}, error) {
	if target != "" {
		resolvedTarget, err := e.resolveTarget(target)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%s.id = ?", alias), []interface{}{resolvedTarget}, nil
	}
	if subQuery == nil {
		return "", nil, fmt.Errorf("scope predicate requires a target or subquery")
	}
	switch subQuery.Type {
	case QueryTypeObject:
		objAlias := e.nextAlias("scope_obj")
		cond, args, err := e.buildObjectWhereForAlias(subQuery, objAlias)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf(`EXISTS (
			SELECT 1 FROM objects %s
			WHERE %s.id = %s.id AND %s
		)`, objAlias, objAlias, alias, cond), args, nil
	case QueryTypeSection:
		sec := e.nextAlias("scope_sec")
		cond, args, err := e.sectionSubqueryCondition(subQuery, sec)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf(`EXISTS (
			SELECT 1 FROM sections %s
			WHERE %s.id = %s.id AND %s
		)`, sec, sec, alias, cond), args, nil
	default:
		return "", nil, fmt.Errorf("scope predicate expects a type or section query")
	}
}

func (e *Executor) buildObjectWhereForAlias(q *Query, alias string) (string, []interface{}, error) {
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeObject, typeName: q.TypeName})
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
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeSection})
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
	restore := e.pushQuerySubject(subjectFrame{alias: alias, root: QueryTypeTrait, typeName: q.TypeName})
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

func directSectionParentCondition(sectionAlias, parentExpr string) string {
	return fmt.Sprintf("COALESCE(%s.parent_section_id, %s.file_object_id) = %s", sectionAlias, sectionAlias, parentExpr)
}

func currentScopeExpr(alias string, root QueryType) string {
	switch root {
	case QueryTypeTrait:
		return fmt.Sprintf("%s.parent_object_id", alias)
	case QueryTypeSection, QueryTypeObject:
		return fmt.Sprintf("%s.id", alias)
	default:
		return ""
	}
}

func scopeParentExpr(alias string, root QueryType) string {
	switch root {
	case QueryTypeTrait:
		return fmt.Sprintf("%s.parent_object_id", alias)
	case QueryTypeSection:
		return fmt.Sprintf("COALESCE(%s.parent_section_id, %s.file_object_id)", alias, alias)
	default:
		return ""
	}
}

// buildRefsPredicateSQL builds SQL for refs([[target]]) or refs(type:...)
// predicates. Object roots include references from the whole file, trait roots
// include references from the trait's source line, and section roots include
// references from the section's complete subtree.
func (e *Executor) buildRefsPredicateSQL(p *RefsPredicate, alias string, root QueryType) (string, []interface{}, error) {
	rAlias := e.nextAlias("r")
	sourceCond, err := edgeSourceCondition(rAlias, alias, root, "refs")
	if err != nil {
		return "", nil, err
	}

	var cond string
	var args []interface{}

	if p.Target != "" {
		resolvedTarget, err := e.resolveTarget(p.Target)
		if err != nil {
			return "", nil, err
		}
		targetCond, targetArgs := refResolvedIDPreferredMatch(rAlias, resolvedTarget, p.Target)
		cond = fmt.Sprintf(`EXISTS (
			SELECT 1 FROM refs %s
			WHERE %s AND %s
		)`, rAlias, sourceCond, targetCond)
		args = append(args, targetArgs...)
	} else if p.SubQuery != nil {
		var targetTable string
		var targetAlias string
		var targetCondition string
		switch p.SubQuery.Type {
		case QueryTypeObject:
			targetTable = "objects"
			targetAlias = e.nextAlias("tobj")
			targetCondition, args, err = e.buildObjectWhereForAlias(p.SubQuery, targetAlias)
		case QueryTypeSection:
			targetTable = "sections"
			targetAlias = e.nextAlias("tsec")
			targetCondition, args, err = e.sectionSubqueryCondition(p.SubQuery, targetAlias)
		default:
			return "", nil, fmt.Errorf("refs() subquery must be a type or section query")
		}
		if err != nil {
			return "", nil, err
		}
		cond = fmt.Sprintf(`EXISTS (
			SELECT 1 FROM refs %s
			JOIN %s %s ON %s
			WHERE %s AND %s
		)`, rAlias, targetTable, targetAlias, refResolvedIDPreferredMatchSQL(rAlias, targetAlias+".id"), sourceCond, targetCondition)
	} else {
		return "", nil, fmt.Errorf("refs predicate must have target or subquery")
	}

	if p.Negated() {
		cond = "NOT " + cond
	}
	return cond, args, nil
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
