package query

import "fmt"

// oneof(<reference>, type:...) compiles to one correlated EXISTS. The left
// operand selects refs rows in the caller's scope. Each row joins the object
// its resolved target_id names, and the inner query filters that object.
// Unresolved, ambiguous and missing references have no target_id, so they
// never match. Negation wraps the whole test.

// buildMembershipPredicateSQL compiles oneof(.path, type:...) on an object or
// trait subject.
func (e *Executor) buildMembershipPredicateSQL(p *MembershipPredicate, alias, typeName string) (string, []interface{}, error) {
	if p.IsElementRef {
		return "", nil, fmt.Errorf("oneof(_, ...) is only valid inside any(), all() or none()")
	}
	start, err := e.pathStartFrame(p.Path, alias, typeName)
	if err != nil {
		return "", nil, err
	}
	if p.Path.IsIdentity() {
		return "", nil, fmt.Errorf("oneof() needs a reference to test, such as .project")
	}
	cond, args, err := e.applyOnPath(start, p.Path, func(land subjectFrame, leaf string) (string, []interface{}, error) {
		return e.membershipLeafSQL(p.SubQuery, land, leaf)
	})
	if err != nil {
		return "", nil, err
	}
	return wrapNot(cond, p.Negated()), args, nil
}

func (e *Executor) membershipLeafSQL(sub *Query, land subjectFrame, leaf string) (string, []interface{}, error) {
	ref := e.nextAlias("mr")
	switch land.root {
	case QueryTypeTrait:
		if leaf != "value" {
			return "", nil, fmt.Errorf("oneof() on a trait only supports .value")
		}
		return e.traitReferenceMembershipSQL(sub, ref, land.alias, land.alias+".value")
	case QueryTypeObject:
		join, where, args, err := e.membershipJoin(sub, ref+".target_id")
		if err != nil {
			return "", nil, err
		}
		cond := fmt.Sprintf("EXISTS (SELECT 1 FROM refs %s %s WHERE %s AND %s)", ref, join, fieldRefCondition(ref, land.alias), where)
		return cond, append([]interface{}{leaf}, args...), nil
	default:
		return "", nil, fmt.Errorf("oneof() with a query is not supported for %s queries", queryTypeName(land.root))
	}
}

// traitReferenceMembershipSQL matches one reference of a trait occurrence.
// rawExpr is the raw value: the whole scalar value, or one array element.
// A line can mention other targets, so the refs row must carry that value.
func (e *Executor) traitReferenceMembershipSQL(sub *Query, ref, traitAlias, rawExpr string) (string, []interface{}, error) {
	join, where, args, err := e.membershipJoin(sub, ref+".target_id")
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf(`EXISTS (
		SELECT 1 FROM refs %[1]s %[2]s
		WHERE %[1]s.file_path = %[3]s.file_path AND %[1]s.line_number = %[3]s.line_number
		  AND %[1]s.target_raw = %[4]s AND %[5]s
	)`, ref, join, traitAlias, rawExpr, where)
	return cond, args, nil
}

// buildRefArrayElementMembershipSQL compiles oneof(_, type:...) for an
// object's ref[] element, whose refs row is already in scope.
func (e *Executor) buildRefArrayElementMembershipSQL(p *MembershipPredicate, refAlias string) (string, []interface{}, error) {
	member := e.nextAlias("member")
	where, args, err := e.membershipWhere(p.SubQuery, member)
	if err != nil {
		return "", nil, err
	}
	cond := fmt.Sprintf("EXISTS (SELECT 1 FROM objects %[1]s WHERE %[1]s.id = %[2]s.target_id AND %[3]s)", member, refAlias, where)
	return wrapNot(cond, p.Negated()), args, nil
}

// membershipJoin joins the object named by idExpr and filters it with sub.
func (e *Executor) membershipJoin(sub *Query, idExpr string) (join, where string, args []interface{}, err error) {
	member := e.nextAlias("member")
	where, args, err = e.membershipWhere(sub, member)
	if err != nil {
		return "", "", nil, err
	}
	return fmt.Sprintf("JOIN objects %s ON %s.id = %s", member, member, idExpr), where, args, nil
}

// membershipWhere compiles the inner query. Its this is the enclosing query
// subject, never an array element pushed for a top-level quantifier.
func (e *Executor) membershipWhere(sub *Query, member string) (string, []interface{}, error) {
	if sub == nil || sub.Type != QueryTypeObject {
		return "", nil, fmt.Errorf("oneof() membership requires a type: query")
	}
	if n := len(e.queryStack); n >= 2 && e.queryStack[n-1].element {
		restore := e.pushQuerySubject(e.queryStack[n-2])
		defer restore()
	}
	return e.buildObjectWhereForAlias(sub, member)
}
