package query

import (
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/schema"
)

// validateCtx is the subject of the query currently being validated, the
// bindings in scope, and optional array-element context.
type validateCtx struct {
	root       QueryType
	typeName   string
	typeDef    *schema.TypeDefinition
	scope      *bindingScope
	inArray    bool
	elemType   schema.FieldType
	elemTarget string
	// subject is the query being validated when this context describes an
	// array element.
	subject *validateCtx
}

// bindingScope is one `as $name` binding and the bindings that enclose it.
// Scopes are lexical: a binding is visible in every query nested under its
// root and nowhere else.
type bindingScope struct {
	name   string
	ctx    *validateCtx
	parent *bindingScope
	used   bool
}

func (s *bindingScope) lookup(name string) *bindingScope {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.name == name {
			return cur
		}
	}
	return nil
}

func (c *validateCtx) clone() *validateCtx {
	if c == nil {
		return nil
	}
	copied := *c
	return &copied
}

func (v *Validator) contextForQuery(q *Query, outer *validateCtx) (*validateCtx, error) {
	ctx := &validateCtx{root: q.Type, typeName: q.TypeName}
	if outer != nil {
		ctx.scope = outer.scope
	}
	if q.Binding != "" {
		if ctx.scope.lookup(q.Binding) != nil {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("$%s is already bound by an enclosing query", q.Binding),
				Suggestion: "Use a different name for the inner binding",
			}
		}
		ctx.scope = &bindingScope{name: q.Binding, ctx: ctx, parent: ctx.scope}
		v.declared = append(v.declared, ctx.scope)
	}
	if q.Type == QueryTypeObject && strings.EqualFold(q.TypeName, "section") {
		return nil, &ValidationError{
			Message:    "type:section is not a valid query root",
			Suggestion: "Use the bare section root, for example: section .title==Tasks",
		}
	}
	if !v.hasSchema() {
		return ctx, nil
	}
	switch q.Type {
	case QueryTypeObject:
		td, exists := v.schema.Types[q.TypeName]
		if !exists {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("unknown type '%s'", q.TypeName),
				Suggestion: fmt.Sprintf("Available types: %s", strings.Join(v.availableTypes(), ", ")),
			}
		}
		ctx.typeDef = td
	case QueryTypeTrait:
		if _, exists := v.schema.Traits[q.TypeName]; !exists {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("unknown trait '%s'", q.TypeName),
				Suggestion: fmt.Sprintf("Available traits: %s", strings.Join(v.availableTraits(), ", ")),
			}
		}
	}
	return ctx, nil
}

func (v *Validator) validateQueryCtx(q *Query, outer *validateCtx) error {
	_, err := v.validateQueryScope(q, outer)
	return err
}

// validateQueryScope validates q nested under outer and returns q's own
// context, whose scope includes q's binding.
func (v *Validator) validateQueryScope(q *Query, outer *validateCtx) (*validateCtx, error) {
	if q == nil {
		return nil, nil
	}
	ctx, err := v.contextForQuery(q, outer)
	if err != nil {
		return nil, err
	}
	if err := v.validatePredicateCtx(ctx, q.Predicate); err != nil {
		return nil, err
	}
	return ctx, v.validateOrderBy(q, ctx.typeDef)
}

func (v *Validator) validatePredicateCtx(ctx *validateCtx, pred Predicate) error {
	if pred == nil {
		return nil
	}

	switch p := pred.(type) {
	case *OrPredicate:
		for _, subPred := range p.Predicates {
			if err := v.validatePredicateCtx(ctx, subPred); err != nil {
				return err
			}
		}
		return nil
	case *NotPredicate:
		return v.validatePredicateCtx(ctx, p.Inner)
	case *GroupPredicate:
		for _, subPred := range p.Predicates {
			if err := v.validatePredicateCtx(ctx, subPred); err != nil {
				return err
			}
		}
		return nil
	}

	if verr := predicateAllowedAtRoot(ctx.root, pred); verr != nil {
		return verr
	}

	switch ctx.root {
	case QueryTypeObject:
		return v.validateLegalObjectPredicateCtx(ctx, pred)
	case QueryTypeTrait:
		return v.validateLegalTraitPredicateCtx(ctx, pred)
	case QueryTypeSection:
		return v.validateLegalSectionPredicateCtx(ctx, pred)
	case QueryTypeLink:
		return v.validateLegalLinkPredicateCtx(ctx, pred)
	case QueryTypeRef:
		return v.validateLegalRefPredicateCtx(ctx, pred)
	default:
		return nil
	}
}

func (v *Validator) validateLegalObjectPredicateCtx(ctx *validateCtx, pred Predicate) error {
	switch p := pred.(type) {
	case *FieldPredicate:
		return v.validateFieldPredicateCtx(ctx, p)
	case *StringFuncPredicate:
		return v.validateObjectStringFuncPredicateCtx(ctx, p)
	case *ArrayQuantifierPredicate:
		return v.validateArrayQuantifierPredicateCtx(ctx, p)
	case *HasPredicate:
		return v.validateContainedArg(ctx, "has", p.TargetVar, p.SubQuery)
	case *ContainsPredicate:
		return v.validateContainedArg(ctx, "contains", p.TargetVar, p.SubQuery)
	case *ReferencedPredicate:
		return v.validateReferencedArg(p.SubQuery, ctx)
	case *ContentPredicate:
		return validateContentTerm(p)
	case *MembershipPredicate:
		return v.validateMembershipPredicateCtx(ctx, p)
	}
	return nil
}

func (v *Validator) validateLegalTraitPredicateCtx(ctx *validateCtx, pred Predicate) error {
	switch p := pred.(type) {
	case *FieldPredicate:
		return v.validateTraitFieldPredicateCtx(ctx, p)
	case *StringFuncPredicate:
		if err := v.validatePathBinding(ctx, p.path()); err != nil {
			return err
		}
		if p.IsElementRef || p.Field != "value" || p.path().hasHops() || p.path().IsBound() {
			fieldLabel := "." + p.Field
			if p.IsElementRef {
				fieldLabel = "_"
			} else if p.path().IsBound() || p.path().hasHops() {
				fieldLabel = p.path().String()
			}
			return &ValidationError{
				Message:    fmt.Sprintf("string functions on trait queries only support .value, got %s", fieldLabel),
				Suggestion: `Use includes(.value, "..."), startswith(.value, "..."), endswith(.value, "..."), or matches(.value, "..."). Use content("...") to search trait line content.`,
			}
		}
		return validateRegexPattern(p)
	case *ArrayQuantifierPredicate:
		return v.validateTraitArrayQuantifierPredicateCtx(ctx, p)
	case *MembershipPredicate:
		return v.validateMembershipPredicateCtx(ctx, p)
	case *InPredicate:
		return v.validateScopeArg(ctx, QueryTypeTrait, "in", p.TargetVar, p.SubQuery)
	case *WithinPredicate:
		return v.validateScopeArg(ctx, QueryTypeTrait, "within", p.TargetVar, p.SubQuery)
	case *ContentPredicate:
		return validateContentTerm(p)
	case *AtPredicate:
		return v.validateAtArg(ctx, p)
	}
	return nil
}

func (v *Validator) validateLegalSectionPredicateCtx(ctx *validateCtx, pred Predicate) error {
	switch p := pred.(type) {
	case *FieldPredicate:
		if err := v.validateSimpleRootFieldPath(ctx, p.path(), "section"); err != nil {
			return err
		}
		if err := v.validateNonObjectPathRHS(ctx, p.rhs(), "section"); err != nil {
			return err
		}
		if _, ok := sectionFieldColumn("s", p.Field); !ok {
			return &ValidationError{
				Message:    fmt.Sprintf("section has no field '%s'", p.Field),
				Suggestion: fmt.Sprintf("Available section fields: %s", strings.Join(availableSectionFields(), ", ")),
			}
		}
		if isNumericSectionField(p.Field) && p.rhs().Path == nil {
			return validateNumericFieldPredicate("section", p)
		}
	case *StringFuncPredicate:
		if err := v.validatePathBinding(ctx, p.path()); err != nil {
			return err
		}
		if p.IsElementRef {
			return &ValidationError{
				Message:    "string function placeholder '_' is not valid for section queries",
				Suggestion: `Use includes(.title, "..."), startswith(.slug, "..."), or matches(.file_path, "...")`,
			}
		}
		if p.path().hasHops() || p.path().IsBound() {
			return &ValidationError{
				Message:    fmt.Sprintf("section queries do not support field paths (%s)", p.path().String()),
				Suggestion: "Use a built-in section field such as .title or .slug",
			}
		}
		if _, ok := sectionFieldColumn("s", p.Field); !ok {
			return &ValidationError{
				Message:    fmt.Sprintf("section has no field '%s'", p.Field),
				Suggestion: fmt.Sprintf("Available section fields: %s", strings.Join(availableSectionFields(), ", ")),
			}
		}
		if isNumericSectionField(p.Field) {
			return &ValidationError{
				Message:    fmt.Sprintf("string function predicates are not valid for numeric section field '.%s'", p.Field),
				Suggestion: "Use comparison predicates for numeric section fields",
			}
		}
		return validateRegexPattern(p)
	case *InPredicate:
		return v.validateScopeArg(ctx, QueryTypeSection, "in", p.TargetVar, p.SubQuery)
	case *WithinPredicate:
		return v.validateScopeArg(ctx, QueryTypeSection, "within", p.TargetVar, p.SubQuery)
	case *HasPredicate:
		return v.validateContainedArg(ctx, "has", p.TargetVar, p.SubQuery)
	case *ContainsPredicate:
		return v.validateContainedArg(ctx, "contains", p.TargetVar, p.SubQuery)
	case *ReferencedPredicate:
		return v.validateReferencedArg(p.SubQuery, ctx)
	case *ContentPredicate:
		return validateContentTerm(p)
	}
	return nil
}

func (v *Validator) validateLegalLinkPredicateCtx(ctx *validateCtx, pred Predicate) error {
	switch p := pred.(type) {
	case *FieldPredicate:
		if err := v.validateSimpleRootFieldPath(ctx, p.path(), "link"); err != nil {
			return err
		}
		if err := v.validateNonObjectPathRHS(ctx, p.rhs(), "link"); err != nil {
			return err
		}
		return validateLinkPredicate(p)
	case *StringFuncPredicate:
		if err := v.validatePathBinding(ctx, p.path()); err != nil {
			return err
		}
		if p.path().hasHops() || p.path().IsBound() {
			return &ValidationError{
				Message:    fmt.Sprintf("link queries do not support field paths (%s)", p.path().String()),
				Suggestion: "Use a built-in link field such as .ext or .raw_target",
			}
		}
		return validateLinkPredicate(p)
	case *InPredicate:
		return v.validateScopeArg(ctx, QueryTypeLink, "in", p.TargetVar, p.SubQuery)
	case *WithinPredicate:
		return v.validateScopeArg(ctx, QueryTypeLink, "within", p.TargetVar, p.SubQuery)
	}
	return nil
}

func (v *Validator) validateLegalRefPredicateCtx(ctx *validateCtx, pred Predicate) error {
	switch p := pred.(type) {
	case *FieldPredicate:
		if err := v.validateSimpleRootFieldPath(ctx, p.path(), "ref"); err != nil {
			return err
		}
		if err := v.validateNonObjectPathRHS(ctx, p.rhs(), "ref"); err != nil {
			return err
		}
		return validateRefPredicate(p)
	case *StringFuncPredicate:
		if err := v.validatePathBinding(ctx, p.path()); err != nil {
			return err
		}
		if p.path().hasHops() || p.path().IsBound() {
			return &ValidationError{
				Message:    fmt.Sprintf("ref queries do not support field paths (%s)", p.path().String()),
				Suggestion: "Use a built-in ref field such as .raw_target or .field",
			}
		}
		return validateRefPredicate(p)
	case *ToPredicate:
		return v.validateRefEndpointArg(ctx, "to", p.TargetVar, p.SubQuery)
	case *FromPredicate:
		return v.validateRefEndpointArg(ctx, "from", p.TargetVar, p.SubQuery)
	case *InPredicate:
		return v.validateScopeArg(ctx, QueryTypeRef, "in", p.TargetVar, p.SubQuery)
	case *WithinPredicate:
		return v.validateScopeArg(ctx, QueryTypeRef, "within", p.TargetVar, p.SubQuery)
	}
	return nil
}

func (v *Validator) validateNonObjectPathRHS(ctx *validateCtx, rhs CompareRHS, rootName string) error {
	if rhs.Path == nil {
		return nil
	}
	if rhs.Path.IsBound() {
		return v.validateCompareRHSCtx(ctx, rhs, CompareEq, false)
	}
	return &ValidationError{
		Message:    fmt.Sprintf("unquoted %s on the right-hand side is a path, not a literal", rhs.Path.String()),
		Suggestion: fmt.Sprintf(`Quote dotted literals, for example .ext==".pdf". Field-to-field comparison is supported on type queries, not %s queries`, rootName),
	}
}

func (v *Validator) validateSimpleRootFieldPath(ctx *validateCtx, path FieldPath, rootName string) error {
	if err := v.validatePathBinding(ctx, path); err != nil {
		return err
	}
	if path.IsBound() || path.hasHops() {
		return &ValidationError{
			Message:    fmt.Sprintf("%s queries do not support field paths (%s)", rootName, path.String()),
			Suggestion: fmt.Sprintf("Use a built-in %s field", rootName),
		}
	}
	return nil
}

func (v *Validator) validateTraitFieldPredicateCtx(ctx *validateCtx, p *FieldPredicate) error {
	path := p.path()
	if path.IsBound() {
		return v.validateFieldPredicateCtx(ctx, p)
	}
	if path.hasHops() || path.first() != "value" {
		return &ValidationError{
			Message:    "field predicates other than .value are only valid for type queries",
			Suggestion: "Use .value==X for trait values, or .field==X in type queries",
		}
	}
	return v.validateCompareRHSCtx(ctx, p.rhs(), p.CompareOp, p.IsExists)
}

func (v *Validator) validateFieldPredicateCtx(ctx *validateCtx, p *FieldPredicate) error {
	if _, err := v.resolvePath(ctx, p.path()); err != nil {
		return err
	}
	if p.path().IsBindingIdentity() {
		if err := v.validateBindingIdentity(ctx, p.path().Var); err != nil {
			return err
		}
		if p.CompareOp != CompareEq && p.CompareOp != CompareNeq {
			return &ValidationError{Message: "binding identity supports only == and !="}
		}
	}
	return v.validateCompareRHSCtx(ctx, p.rhs(), p.CompareOp, p.IsExists)
}

func (v *Validator) validateObjectStringFuncPredicateCtx(ctx *validateCtx, p *StringFuncPredicate) error {
	if p.IsElementRef {
		return &ValidationError{
			Message:    "string function placeholder '_' is only valid inside any()/all()/none()",
			Suggestion: `Use includes(.field, "..."), startswith(.field, "..."), endswith(.field, "..."), or matches(.field, "...") for type fields.`,
		}
	}
	resolved, err := v.resolvePath(ctx, p.path())
	if err != nil {
		return err
	}
	if resolved != nil && resolved.identity {
		return &ValidationError{Message: "string functions require a field path, such as $p.name"}
	}
	if resolved != nil && resolved.leafDef != nil {
		if resolved.leafDef.Type.IsArray() {
			return &ValidationError{
				Message:    fmt.Sprintf("string function predicates require a scalar field, but '%s' is %s", p.path().String(), resolved.leafDef.Type),
				Suggestion: fmt.Sprintf(`Use any(%s, includes(_, "...")) for array fields`, p.path().String()),
			}
		}
		if !resolved.leafDef.Type.IsStringLike() {
			return &ValidationError{
				Message:    fmt.Sprintf("string function predicates are not valid for field '%s' of type %s", p.path().String(), resolved.leafDef.Type),
				Suggestion: "Use comparison predicates (.field==value, .field!=value, .field<value, etc.) for non-string fields",
			}
		}
	}
	return validateRegexPattern(p)
}

func (v *Validator) validateArrayQuantifierPredicateCtx(ctx *validateCtx, p *ArrayQuantifierPredicate) error {
	resolved, err := v.resolvePath(ctx, p.path())
	if err != nil {
		return err
	}
	if resolved == nil || resolved.leafDef == nil {
		if !v.hasSchema() {
			return v.validateArrayElementPredicateCtx(arrayElementCtx(ctx, schema.FieldTypeString, ""), p.ElementPred)
		}
		return &ValidationError{Message: fmt.Sprintf("cannot apply any()/all()/none() to %s", p.path().String())}
	}
	elemType, ok := resolved.leafDef.Type.ElementType()
	if !ok {
		return &ValidationError{
			Message:    fmt.Sprintf("array predicates any()/all()/none() require an array field, but '%s' is %s", p.path().String(), resolved.leafDef.Type),
			Suggestion: "Use any()/all()/none() only with [] fields, or use scalar field predicates on non-array fields",
		}
	}
	elemTarget := ""
	if elemType.IsRef() {
		elemTarget = resolved.leafDef.Target
	}
	return v.validateArrayElementPredicateCtx(arrayElementCtx(ctx, elemType, elemTarget), p.ElementPred)
}

func (v *Validator) validateTraitArrayQuantifierPredicateCtx(ctx *validateCtx, p *ArrayQuantifierPredicate) error {
	if p.path().hasHops() || p.path().IsBound() || p.Field != "value" {
		return &ValidationError{
			Message:    fmt.Sprintf("array predicates on trait queries only support .value, got %s", p.path().String()),
			Suggestion: "Use any(.value, ...), all(.value, ...), or none(.value, ...) for array-valued traits",
		}
	}
	if !v.hasSchema() {
		return v.validateArrayElementPredicateCtx(arrayElementCtx(ctx, schema.FieldTypeString, ""), p.ElementPred)
	}
	traitDef := v.schema.Traits[ctx.typeName]
	if traitDef == nil {
		return &ValidationError{
			Message:    fmt.Sprintf("unknown trait '%s'", ctx.typeName),
			Suggestion: fmt.Sprintf("Available traits: %s", strings.Join(v.availableTraits(), ", ")),
		}
	}
	elemType, ok := traitDef.Type.ElementType()
	if !ok {
		return &ValidationError{
			Message:    fmt.Sprintf("array predicates any()/all()/none() require an array-valued trait, but trait '%s' is %s", ctx.typeName, traitDef.Type),
			Suggestion: "Use any()/all()/none() only with [] trait types, or use .value predicates on scalar traits",
		}
	}
	return v.validateArrayElementPredicateCtx(arrayElementCtx(ctx, elemType, ""), p.ElementPred)
}

func arrayElementCtx(parent *validateCtx, elemType schema.FieldType, elemTarget string) *validateCtx {
	child := parent.clone()
	child.inArray = true
	child.subject = parent
	child.elemType = elemType
	child.elemTarget = elemTarget
	return child
}

func (v *Validator) validateArrayElementPredicateCtx(ctx *validateCtx, pred Predicate) error {
	if pred == nil {
		return nil
	}
	switch p := pred.(type) {
	case *ElementEqualityPredicate:
		if p.rhs().Path != nil && (ctx.root != QueryTypeObject || !ctx.elemType.IsRef()) {
			return &ValidationError{Message: "array element path comparisons require an object ref[] field"}
		}
		if ctx.elemType.IsRef() && p.CompareOp != CompareEq && p.CompareOp != CompareNeq {
			return &ValidationError{Message: "reference array elements support only == and !="}
		}
		if err := v.validateCompareRHSCtx(ctx, p.rhs(), p.CompareOp, false); err != nil {
			return err
		}
		if p.IsRefValue && !ctx.elemType.IsRef() {
			return &ValidationError{
				Message:    fmt.Sprintf("reference element comparison is only valid for ref[] fields, not %s[]", ctx.elemType),
				Suggestion: "Use [[target]] comparisons only for ref[] fields",
			}
		}
		return nil
	case *FieldPredicate:
		if !ctx.elemType.IsRef() {
			return &ValidationError{
				Message:    fmt.Sprintf("field paths on array elements require ref[] elements, not %s[]", ctx.elemType),
				Suggestion: `Use _==value for scalar array elements, or any(.field, .hop==value) on ref[] fields`,
			}
		}
		return v.validateFieldPredicateCtx(ctx, p)
	case *StringFuncPredicate:
		if p.IsElementRef {
			if !ctx.elemType.IsStringLike() {
				return &ValidationError{
					Message:    fmt.Sprintf("string functions are not valid for array elements of type %s", ctx.elemType),
					Suggestion: "Use element comparisons (_==value, _!=value, _<value, etc.) for non-string array element types",
				}
			}
			return validateRegexPattern(p)
		}
		if !ctx.elemType.IsRef() {
			return &ValidationError{
				Message:    "array element string functions must use '_' as the first argument",
				Suggestion: `Use includes(_, "..."), startswith(_, "..."), endswith(_, "..."), or matches(_, "...")`,
			}
		}
		return v.validateObjectStringFuncPredicateCtx(ctx, p)
	case *MembershipPredicate:
		return v.validateMembershipPredicateCtx(ctx, p)
	case *OrPredicate:
		for _, subPred := range p.Predicates {
			if err := v.validateArrayElementPredicateCtx(ctx, subPred); err != nil {
				return err
			}
		}
		return nil
	case *NotPredicate:
		return v.validateArrayElementPredicateCtx(ctx, p.Inner)
	case *GroupPredicate:
		for _, subPred := range p.Predicates {
			if err := v.validateArrayElementPredicateCtx(ctx, subPred); err != nil {
				return err
			}
		}
		return nil
	default:
		return &ValidationError{
			Message:    fmt.Sprintf("unsupported array element predicate type %T", pred),
			Suggestion: `Use _==value, _==$p, .field==value, oneof(_, type:...), or string functions like includes(_, "...")`,
		}
	}
}

func (v *Validator) validateCompareRHSCtx(ctx *validateCtx, rhs CompareRHS, op CompareOp, exists bool) error {
	if exists || rhs.Path == nil {
		return nil
	}
	if _, err := v.resolvePath(ctx, *rhs.Path); err != nil {
		return err
	}
	if rhs.Path.IsBindingIdentity() {
		if err := v.validateBindingIdentity(ctx, rhs.Path.Var); err != nil {
			return err
		}
		if op != CompareEq && op != CompareNeq {
			return &ValidationError{Message: "binding identity supports only == and !="}
		}
	}
	return nil
}

// referenceableKinds are the binding kinds that can be referenced, and so
// compared by identity or used as to()/from() targets.
var referenceableKinds = []QueryType{QueryTypeObject, QueryTypeSection}

// lookupBinding returns the query context bound to name and marks the
// binding used.
func (v *Validator) lookupBinding(ctx *validateCtx, name string) (*validateCtx, error) {
	var scope *bindingScope
	if ctx != nil {
		scope = ctx.scope.lookup(name)
	}
	if scope == nil {
		return nil, &ValidationError{
			Message:    fmt.Sprintf("$%s is not bound by an enclosing query", name),
			Suggestion: fmt.Sprintf("Bind it with 'as $%s' directly after an enclosing query root, for example type:person as $%s referenced(ref from(type:task) .field==owner)", name, name),
		}
	}
	scope.used = true
	return scope.ctx, nil
}

// validatePathBinding checks that a binding-rooted path names a binding in
// scope. Paths on the current subject need no check.
func (v *Validator) validatePathBinding(ctx *validateCtx, path FieldPath) error {
	if !path.IsBound() {
		return nil
	}
	_, err := v.lookupBinding(ctx, path.Var)
	return err
}

// validateBindingIdentity checks that a bare binding compared by identity is
// a referenceable kind.
func (v *Validator) validateBindingIdentity(ctx *validateCtx, name string) error {
	bound, err := v.lookupBinding(ctx, name)
	if err != nil {
		return err
	}
	if !kindIn(bound.root, referenceableKinds) {
		return &ValidationError{
			Message:    fmt.Sprintf("$%s is a %s binding and cannot be compared by identity", name, bindingKindName(bound.root)),
			Suggestion: fmt.Sprintf("Compare one of its fields instead, for example $%s.value", name),
		}
	}
	return nil
}

// validateBindingTarget checks a bare binding used as a predicate target.
func (v *Validator) validateBindingTarget(ctx *validateCtx, predName, name string, allowed []QueryType) error {
	bound, err := v.lookupBinding(ctx, name)
	if err != nil {
		return err
	}
	if kindIn(bound.root, allowed) {
		return nil
	}
	names := make([]string, len(allowed))
	for i, k := range allowed {
		names[i] = bindingKindName(k)
	}
	return &ValidationError{
		Message:    fmt.Sprintf("%s($%s) requires %s binding, but $%s is a %s", predName, name, joinKindNames(names), name, bindingKindName(bound.root)),
		Suggestion: bindingTargetSuggestion(predName),
	}
}

// validateScopeArg checks an in()/within() argument: a binding or subquery.
// Literal targets need no validation.
func (v *Validator) validateScopeArg(ctx *validateCtx, root QueryType, kind, targetVar string, sub *Query) error {
	if targetVar != "" {
		return v.validateBindingTarget(ctx, kind, targetVar, referenceableKinds)
	}
	return v.validateScopeSubquery(root, kind, sub, ctx)
}

// validateContainedArg checks a has()/contains() argument.
func (v *Validator) validateContainedArg(ctx *validateCtx, kind, targetVar string, sub *Query) error {
	if targetVar != "" {
		return v.validateBindingTarget(ctx, kind, targetVar, []QueryType{QueryTypeSection, QueryTypeTrait, QueryTypeRef, QueryTypeLink})
	}
	if sub != nil && sub.Type != QueryTypeSection && sub.Type != QueryTypeTrait && sub.Type != QueryTypeRef && sub.Type != QueryTypeLink {
		return &ValidationError{
			Message:    fmt.Sprintf("%s() expects a section, trait, ref, or link query", kind),
			Suggestion: "Use has/contains with section, trait:..., ref, or link",
		}
	}
	return v.validateQueryCtx(sub, ctx)
}

func (v *Validator) validateAtArg(ctx *validateCtx, p *AtPredicate) error {
	if p.TargetVar != "" {
		return v.validateBindingTarget(ctx, "at", p.TargetVar, []QueryType{QueryTypeTrait, QueryTypeRef, QueryTypeLink})
	}
	if p.SubQuery != nil {
		if p.SubQuery.Type != QueryTypeTrait && p.SubQuery.Type != QueryTypeRef && p.SubQuery.Type != QueryTypeLink {
			return &ValidationError{
				Message:    "at() expects a trait, ref, or link query",
				Suggestion: "Use at(trait:...), at(ref ...), or at(link ...)",
			}
		}
		return v.validateQueryCtx(p.SubQuery, ctx)
	}
	return nil
}

func (v *Validator) validateReferencedArg(sub *Query, outer *validateCtx) error {
	if sub == nil || sub.Type != QueryTypeRef {
		return &ValidationError{
			Message:    "referenced() expects a ref query",
			Suggestion: "Use referenced(ref ...) or referenced(ref to(...) from(...))",
		}
	}
	return v.validateQueryCtx(sub, outer)
}

func (v *Validator) validateRefEndpointArg(ctx *validateCtx, kind, targetVar string, sub *Query) error {
	if targetVar != "" {
		return v.validateBindingTarget(ctx, kind, targetVar, referenceableKinds)
	}
	if sub == nil {
		return nil
	}
	if sub.Type != QueryTypeObject && sub.Type != QueryTypeSection {
		return &ValidationError{
			Message:    fmt.Sprintf("%s() expects a type or section query", kind),
			Suggestion: fmt.Sprintf("Use %s(type:...), %s(section ...), %s([[target]]), or %s($binding)", kind, kind, kind, kind),
		}
	}
	return v.validateQueryCtx(sub, ctx)
}

func kindIn(kind QueryType, kinds []QueryType) bool {
	for _, k := range kinds {
		if k == kind {
			return true
		}
	}
	return false
}

func bindingKindName(kind QueryType) string {
	switch kind {
	case QueryTypeObject:
		return "object"
	case QueryTypeTrait:
		return "trait"
	case QueryTypeSection:
		return "section"
	case QueryTypeLink:
		return "link"
	case QueryTypeRef:
		return "ref"
	default:
		return "unknown"
	}
}

func joinKindNames(names []string) string {
	article := "a"
	if len(names) > 0 && strings.HasPrefix(names[0], "o") {
		article = "an"
	}
	if len(names) == 1 {
		return article + " " + names[0]
	}
	return article + " " + strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

func bindingTargetSuggestion(predName string) string {
	switch predName {
	case "in", "within":
		return "Only objects and sections contain other rows"
	case "has", "contains":
		return "Sections, traits, refs, and links can be contained in other rows"
	case "at":
		return "at() relates traits to other traits, refs, or links on the same line"
	case "to", "from":
		return "Only objects and sections can be reference sources or targets"
	default:
		return "Only objects and sections can be referenced"
	}
}

type resolvedPath struct {
	leafTypeName string
	leafDef      *schema.FieldDefinition
	leafField    string
	identity     bool
}

func (v *Validator) resolvePath(ctx *validateCtx, path FieldPath) (*resolvedPath, error) {
	start := ctx
	if path.IsBound() {
		bound, err := v.lookupBinding(ctx, path.Var)
		if err != nil {
			return nil, err
		}
		start = bound
	}

	if path.IsIdentity() {
		return &resolvedPath{identity: true, leafTypeName: start.typeName}, nil
	}

	if ctx.inArray && !path.IsBound() {
		return v.resolvePathOnType(ctx.elemTarget, path.Fields, path)
	}

	switch start.root {
	case QueryTypeObject:
		if isDateVirtualField(start.typeName, path.Fields[0]) && !path.hasHops() {
			return &resolvedPath{leafTypeName: start.typeName, leafField: path.Fields[0]}, nil
		}
		return v.resolvePathOnTypeDef(start.typeName, start.typeDef, path.Fields, path)
	case QueryTypeTrait:
		if len(path.Fields) == 1 && path.Fields[0] == "value" {
			return &resolvedPath{leafTypeName: start.typeName, leafField: "value"}, nil
		}
		return nil, &ValidationError{
			Message:    fmt.Sprintf("trait queries do not support field path %s", path.String()),
			Suggestion: "Use .value for the trait value, or $name.field to read a bound subject",
		}
	case QueryTypeSection, QueryTypeLink, QueryTypeRef:
		if path.hasHops() {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("%s queries do not support field paths (%s)", queryTypeName(start.root), path.String()),
				Suggestion: "Use a built-in field of that root",
			}
		}
		if start.root == QueryTypeSection {
			if _, ok := lookupSectionField(path.first()); !ok {
				return nil, &ValidationError{Message: fmt.Sprintf("section has no field '%s'", path.first())}
			}
		} else if start.root == QueryTypeLink {
			if _, ok := linkFieldTypes[path.first()]; !ok {
				return nil, unknownLinkFieldError(path.first())
			}
		} else if _, ok := refFieldTypes[path.first()]; !ok {
			return nil, unknownRefFieldError(path.first())
		}
		return &resolvedPath{leafTypeName: start.typeName, leafField: path.first()}, nil
	default:
		return v.resolvePathOnTypeDef(start.typeName, start.typeDef, path.Fields, path)
	}
}

func (v *Validator) resolvePathOnType(typeName string, fields []string, display FieldPath) (*resolvedPath, error) {
	if !v.hasSchema() {
		return &resolvedPath{leafTypeName: typeName, leafField: fields[len(fields)-1]}, nil
	}
	if typeName == "" {
		return nil, &ValidationError{
			Message:    fmt.Sprintf("cannot follow %s because the ref has no target type", display.String()),
			Suggestion: "Declare target: on the ref field in schema.yaml",
		}
	}
	typeDef, ok := v.schema.Types[typeName]
	if !ok {
		return nil, &ValidationError{
			Message:    fmt.Sprintf("unknown type '%s' while following %s", typeName, display.String()),
			Suggestion: fmt.Sprintf("Available types: %s", strings.Join(v.availableTypes(), ", ")),
		}
	}
	return v.resolvePathOnTypeDef(typeName, typeDef, fields, display)
}

func (v *Validator) resolvePathOnTypeDef(typeName string, typeDef *schema.TypeDefinition, fields []string, display FieldPath) (*resolvedPath, error) {
	if !v.hasSchema() {
		return &resolvedPath{leafTypeName: typeName, leafField: fields[len(fields)-1]}, nil
	}
	currentType := typeName
	currentDef := typeDef
	for i, field := range fields {
		fieldDef, err := v.fieldDefinitionForType(currentType, currentDef, field)
		if err != nil {
			if i == 0 && !display.IsBound() {
				return nil, err
			}
			return nil, &ValidationError{
				Message:    fmt.Sprintf("type '%s' has no field '%s' (in %s)", currentType, field, display.String()),
				Suggestion: fmt.Sprintf("Available fields: %s", strings.Join(v.availableFields(currentDef), ", ")),
			}
		}
		isLast := i == len(fields)-1
		if isLast {
			return &resolvedPath{leafTypeName: currentType, leafDef: fieldDef, leafField: field}, nil
		}
		if !fieldDef.Type.IsRef() {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("cannot follow '%s' on field '%s' of type %s (in %s)", fields[i+1], field, fieldDef.Type, display.String()),
				Suggestion: "Named paths may only hop through scalar ref fields; use any()/all()/none() for ref[] elements",
			}
		}
		if fieldDef.Type.IsArray() {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("cannot follow '%s' through array field '%s' (in %s)", fields[i+1], field, display.String()),
				Suggestion: fmt.Sprintf("Use any(.%s, .%s==...) to quantify over ref[] elements", strings.Join(fields[:i+1], "."), fields[i+1]),
			}
		}
		if fieldDef.Target == "" {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("cannot follow '%s' on '%s' because field '%s' has no target type (in %s)", fields[i+1], field, field, display.String()),
				Suggestion: fmt.Sprintf("Declare target: on '%s.%s' in schema.yaml", currentType, field),
			}
		}
		next, ok := v.schema.Types[fieldDef.Target]
		if !ok {
			return nil, &ValidationError{
				Message:    fmt.Sprintf("unknown target type '%s' for field '%s' (in %s)", fieldDef.Target, field, display.String()),
				Suggestion: fmt.Sprintf("Available types: %s", strings.Join(v.availableTypes(), ", ")),
			}
		}
		currentType = fieldDef.Target
		currentDef = next
	}
	return &resolvedPath{leafTypeName: currentType}, nil
}

// validateMembershipPredicateCtx checks oneof(<reference>, type:...). The
// left operand must name one reference. The query supplies the matching
// objects; enclosing bindings stay in scope inside it.
func (v *Validator) validateMembershipPredicateCtx(ctx *validateCtx, p *MembershipPredicate) error {
	sub := p.SubQuery
	if sub == nil || sub.Type != QueryTypeObject {
		return &ValidationError{
			Message:    "oneof() membership requires a type: query as its second argument",
			Suggestion: "Use a type query, for example oneof(.project, type:project .status==active)",
		}
	}
	target, err := v.membershipOperandTarget(ctx, p)
	if err != nil {
		return err
	}
	query := ctx
	if ctx.inArray && ctx.subject != nil {
		query = ctx.subject
	}
	if err := v.validateQueryCtx(sub, query); err != nil {
		return err
	}
	if v.hasSchema() && target != "" && target != sub.TypeName {
		return &ValidationError{
			Message:    fmt.Sprintf("oneof(%s, ...) compares references to type:%s, got type:%s", membershipOperandLabel(p), target, sub.TypeName),
			Suggestion: fmt.Sprintf("Use a type:%s query, or compare a reference field that targets %s", target, sub.TypeName),
		}
	}
	return nil
}

func membershipOperandLabel(p *MembershipPredicate) string {
	if p.IsElementRef {
		return "_"
	}
	return p.Path.String()
}

// membershipOperandTarget returns the declared target type of the left
// operand, or "" when the schema declares none.
func (v *Validator) membershipOperandTarget(ctx *validateCtx, p *MembershipPredicate) (string, error) {
	label := membershipOperandLabel(p)
	if p.IsElementRef {
		if !ctx.inArray {
			return "", &ValidationError{Message: "oneof(_, ...) is only valid inside any(), all() or none()"}
		}
		if !ctx.elemType.IsRef() {
			return "", &ValidationError{
				Message:    fmt.Sprintf("oneof(_, type:...) requires reference elements, not %s[]", ctx.elemType),
				Suggestion: "Use a literal list, for example oneof(_, [a, b]), for non-reference arrays",
			}
		}
		return ctx.elemTarget, nil
	}

	path := p.Path
	if path.IsIdentity() {
		return "", &ValidationError{
			Message:    fmt.Sprintf("oneof(%s, type:...) needs a reference to test, not the subject itself", label),
			Suggestion: "Name a reference field, for example oneof(.project, type:project .status==active)",
		}
	}
	resolved, err := v.resolvePath(ctx, path)
	if err != nil {
		return "", err
	}
	if !v.hasSchema() {
		return "", nil
	}

	start := ctx
	if path.IsBound() {
		bound, err := v.lookupBinding(ctx, path.Var)
		if err != nil {
			return "", err
		}
		start = bound
	}
	onElement := ctx.inArray && !path.IsBound()
	if !onElement && start.root == QueryTypeTrait {
		traitDef := v.schema.Traits[start.typeName]
		switch {
		case traitDef == nil || !traitDef.Type.IsRef():
			return "", &ValidationError{
				Message:    fmt.Sprintf("oneof(%s, type:...) requires a reference-valued trait", label),
				Suggestion: "Use a literal list, for example oneof(.value, [a, b]), for other trait values",
			}
		case traitDef.Type.IsArray():
			return "", &ValidationError{
				Message:    fmt.Sprintf("oneof(%s, type:...) compares one reference, but trait '%s' is %s", label, start.typeName, traitDef.Type),
				Suggestion: "Use a quantifier, for example any(.value, oneof(_, type:...))",
			}
		}
		return "", nil
	}

	if resolved == nil || resolved.leafDef == nil || !resolved.leafDef.Type.IsRef() {
		kind := "not a reference"
		if resolved != nil && resolved.leafDef != nil {
			kind = fmt.Sprintf("%s, not a reference", resolved.leafDef.Type)
		}
		return "", &ValidationError{
			Message:    fmt.Sprintf("oneof(%s, type:...) requires a reference field, but %s is %s", label, path.String(), kind),
			Suggestion: "Use a literal list, for example oneof(.status, [open, blocked]), for other fields",
		}
	}
	if resolved.leafDef.Type.IsArray() {
		return "", &ValidationError{
			Message:    fmt.Sprintf("oneof(%s, type:...) compares one reference, but %s is %s", label, path.String(), resolved.leafDef.Type),
			Suggestion: fmt.Sprintf("Use a quantifier, for example any(%s, oneof(_, type:...))", path.String()),
		}
	}
	return resolved.leafDef.Target, nil
}
