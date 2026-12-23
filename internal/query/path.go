package query

import (
	"fmt"
	"strings"
)

// String renders a field path in RQL syntax: `.a.b`, `$p`, or `$p.a.b`.
func (p FieldPath) String() string {
	switch {
	case p.Var != "" && len(p.Fields) == 0:
		return "$" + p.Var
	case p.Var != "":
		return "$" + p.Var + "." + strings.Join(p.Fields, ".")
	case len(p.Fields) == 0:
		return "."
	default:
		return "." + strings.Join(p.Fields, ".")
	}
}

// IsBound reports whether the path is rooted at a named binding.
func (p FieldPath) IsBound() bool {
	return p.Var != ""
}

// IsBindingIdentity reports whether the path is a bare binding (`$p`).
func (p FieldPath) IsBindingIdentity() bool {
	return p.Var != "" && len(p.Fields) == 0
}

// IsIdentity reports whether the path names its root itself (a bare `$p`).
func (p FieldPath) IsIdentity() bool {
	return len(p.Fields) == 0
}

func (p FieldPath) clone() FieldPath {
	if len(p.Fields) == 0 {
		return FieldPath{Var: p.Var}
	}
	fields := make([]string, len(p.Fields))
	copy(fields, p.Fields)
	return FieldPath{Var: p.Var, Fields: fields}
}

func (p FieldPath) first() string {
	if len(p.Fields) == 0 {
		return ""
	}
	return p.Fields[0]
}

func (p FieldPath) hasHops() bool {
	return len(p.Fields) > 1
}

func fieldPathFromName(name string) FieldPath {
	if name == "" {
		return FieldPath{}
	}
	return FieldPath{Fields: []string{name}}
}

func (p *FieldPredicate) path() FieldPath {
	if p == nil {
		return FieldPath{}
	}
	if p.Path.Var != "" || len(p.Path.Fields) > 0 {
		return p.Path
	}
	return fieldPathFromName(p.Field)
}

func (p *FieldPredicate) rhs() CompareRHS {
	if p == nil {
		return CompareRHS{}
	}
	if p.RHS.Path != nil || p.RHS.Literal != "" || p.RHS.IsRefValue {
		return p.RHS
	}
	return CompareRHS{Literal: p.Value, IsRefValue: p.IsRefValue}
}

func (p *FieldPredicate) isSimpleField() bool {
	if p == nil {
		return false
	}
	path := p.path()
	if path.Var != "" || len(path.Fields) != 1 {
		return false
	}
	return p.rhs().Path == nil
}

func (p *StringFuncPredicate) path() FieldPath {
	if p == nil {
		return FieldPath{}
	}
	if p.IsElementRef {
		return FieldPath{}
	}
	if p.Path.Var != "" || len(p.Path.Fields) > 0 {
		return p.Path
	}
	return fieldPathFromName(p.Field)
}

func (p *StringFuncPredicate) isSimpleField() bool {
	if p == nil || p.IsElementRef {
		return false
	}
	path := p.path()
	return path.Var == "" && len(path.Fields) == 1
}

func (p *ArrayQuantifierPredicate) path() FieldPath {
	if p == nil {
		return FieldPath{}
	}
	if p.Path.Var != "" || len(p.Path.Fields) > 0 {
		return p.Path
	}
	return fieldPathFromName(p.Field)
}

func (p *ArrayQuantifierPredicate) isSimpleField() bool {
	if p == nil {
		return false
	}
	path := p.path()
	return path.Var == "" && len(path.Fields) == 1
}

func (p *ElementEqualityPredicate) rhs() CompareRHS {
	if p == nil {
		return CompareRHS{}
	}
	if p.RHS.Path != nil || p.RHS.Literal != "" || p.RHS.IsRefValue {
		return p.RHS
	}
	return CompareRHS{Literal: p.Value, IsRefValue: p.IsRefValue}
}

func literalRHS(value string, isRef bool) CompareRHS {
	return CompareRHS{Literal: value, IsRefValue: isRef}
}

func pathRHS(path FieldPath) CompareRHS {
	cloned := path.clone()
	return CompareRHS{Path: &cloned}
}

func splitDottedIdent(value string) ([]string, error) {
	parts := strings.Split(value, ".")
	if len(parts) == 0 {
		return nil, fmt.Errorf("expected field name after '.'")
	}
	for _, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("expected field name after '.'")
		}
	}
	return parts, nil
}
