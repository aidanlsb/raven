// Package query implements the Raven query language parser and executor.
package query

// QueryType represents the parsed query root.
type QueryType int

const (
	QueryTypeObject QueryType = iota
	QueryTypeTrait
	QueryTypeSection
	QueryTypeLink
)

// SortDirection is the direction of a sort() clause.
type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

// SortField is one sort(.field) / sort(.field, asc|desc) clause.
// First cut: sort is a single field of the query root, not a multi-hop path.
type SortField struct {
	Field     string
	Direction SortDirection
}

// Query represents a parsed query.
type Query struct {
	Type      QueryType
	TypeName  string      // Type name or trait name; empty for bare roots
	Binding   string      // Name bound by `as $name` (without the $); empty when unbound
	Predicate Predicate   // Filter to apply (may be nil)
	OrderBy   []SortField // Top-level sort() clauses in priority order
}

// Predicate represents a filter condition in a query.
type Predicate interface {
	predicateNode()
	Negated() bool
}

// basePredicate provides common functionality for predicates.
type basePredicate struct {
	negated bool
}

func (b basePredicate) Negated() bool { return b.negated }

// CompareOp represents a comparison operator.
type CompareOp int

const (
	CompareEq  CompareOp = iota // == (equals)
	CompareNeq                  // != (not equals)
	CompareLt                   // <
	CompareGt                   // >
	CompareLte                  // <=
	CompareGte                  // >=
)

func (op CompareOp) String() string {
	switch op {
	case CompareNeq:
		return "!="
	case CompareLt:
		return "<"
	case CompareGt:
		return ">"
	case CompareLte:
		return "<="
	case CompareGte:
		return ">="
	default:
		return "=="
	}
}

// FieldPath is a dotted property path rooted at the current subject (`.field`)
// or at a named binding (`$name.field`).
type FieldPath struct {
	Var    string   // binding name (without the $) when rooted at `$name`; empty for the current subject
	Fields []string // empty means the root itself (a bare `$name`)
}

// CompareRHS is a comparison right-hand side: a literal, a current-subject
// path, or a binding path.
type CompareRHS struct {
	Literal    string     // set for literals and [[ref]] tokens
	IsRefValue bool       // true if Literal came from a [[ref]] token
	Path       *FieldPath // non-nil means a path, not a literal
}

// FieldPredicate filters by type field value.
// Syntax: .field==value, .field>value, exists(.field), .project.status==active
// For string matching, use StringFuncPredicate (includes, startswith, endswith, matches).
type FieldPredicate struct {
	basePredicate
	Field      string    // first hop; kept populated for single-field predicates
	Path       FieldPath // authoritative path; empty Path falls back to Field
	Value      string    // "*" means "exists"; literal RHS (empty if RHS is a path)
	RHS        CompareRHS
	IsExists   bool      // true if Value is "*"
	CompareOp  CompareOp // comparison operator (==, !=, <, >, <=, >=)
	IsRefValue bool      // true if the value came from a [[ref]] token
}

func (FieldPredicate) predicateNode() {}

// HasPredicate filters scopes by whether they directly contain matching sections or traits.
// Syntax: has(section ...), has(trait:name ...), has($binding)
type HasPredicate struct {
	basePredicate
	TargetVar string // Bound section or trait (mutually exclusive with SubQuery)
	SubQuery  *Query // A section or trait query
}

func (HasPredicate) predicateNode() {}

// InPredicate filters scoped results by their direct containing scope.
// Syntax: in(type:<name> ...), in(section ...), in([[target]]), in($binding)
type InPredicate struct {
	basePredicate
	Target    string // Specific target ID (mutually exclusive with TargetVar and SubQuery)
	TargetVar string // Bound object or section
	SubQuery  *Query // A scope query
}

func (InPredicate) predicateNode() {}

// ContainsPredicate filters scopes by whether they recursively contain matching sections or traits.
// Syntax: contains(section ...), contains(trait:name ...), contains($binding)
type ContainsPredicate struct {
	basePredicate
	TargetVar string // Bound section or trait (mutually exclusive with SubQuery)
	SubQuery  *Query
}

func (ContainsPredicate) predicateNode() {}

// RefsPredicate filters type-query results by what they reference.
// Syntax: refs([[target]]), refs(target), refs(type:<name> ...), refs($binding)
type RefsPredicate struct {
	basePredicate
	Target    string // Specific target like "projects/website" (mutually exclusive with TargetVar and SubQuery)
	TargetVar string // Bound object or section
	SubQuery  *Query // Subquery to match targets
}

func (RefsPredicate) predicateNode() {}

// LinksPredicate filters scoped query results by their outgoing non-Raven links.
// Syntax: links(.ext==pdf), links(.is_image==true)
type LinksPredicate struct {
	basePredicate
	LinkPredicate Predicate
}

func (LinksPredicate) predicateNode() {}

// ContentPredicate filters type-query results by full-text search on their content.
// Syntax: content("search terms"), content("exact phrase")
type ContentPredicate struct {
	basePredicate
	SearchTerm string // The search term or phrase
}

func (ContentPredicate) predicateNode() {}

// WithinPredicate filters scoped results by any containing scope.
// Syntax: within(type:<name> ...), within(section ...), within([[target]]), within($binding)
type WithinPredicate struct {
	basePredicate
	Target    string // Specific target ID (mutually exclusive with TargetVar and SubQuery)
	TargetVar string // Bound object or section
	SubQuery  *Query // A scope query
}

func (WithinPredicate) predicateNode() {}

// OrPredicate represents an OR combination of two or more predicates.
// Syntax: (pred1 | pred2 | pred3)
type OrPredicate struct {
	basePredicate
	Predicates []Predicate
}

func (OrPredicate) predicateNode() {}

// NotPredicate represents the negation of a predicate.
// Syntax: !(pred), !pred
type NotPredicate struct {
	Inner Predicate
}

func (NotPredicate) predicateNode() {}
func (NotPredicate) Negated() bool  { return true }

// StringFuncType represents the type of string function.
type StringFuncType int

const (
	StringFuncIncludes   StringFuncType = iota // includes(.field, "str") - substring match
	StringFuncStartsWith                       // startswith(.field, "str")
	StringFuncEndsWith                         // endswith(.field, "str")
	StringFuncMatches                          // matches(.field, "pattern") - regex match
)

func (sf StringFuncType) String() string {
	switch sf {
	case StringFuncIncludes:
		return "includes"
	case StringFuncStartsWith:
		return "startswith"
	case StringFuncEndsWith:
		return "endswith"
	case StringFuncMatches:
		return "matches"
	default:
		return "unknown"
	}
}

// StringFuncPredicate represents a string function predicate.
// Syntax: includes(.field, "value"), startswith(.field, "value"), etc.
// Can also be used with _ as the field for array element context.
type StringFuncPredicate struct {
	basePredicate
	FuncType      StringFuncType
	Field         string    // Field name (without .) or "_" for array element
	Path          FieldPath // authoritative path; empty Path falls back to Field
	Value         string    // The string to match against
	CaseSensitive bool      // If true, match is case-sensitive (default: false)
	IsElementRef  bool      // True if Field is "_" (array element reference)
}

func (StringFuncPredicate) predicateNode() {}

// ArrayQuantifierType represents the type of array quantifier.
type ArrayQuantifierType int

const (
	ArrayQuantifierAny  ArrayQuantifierType = iota // any(.field, predicate) - any element matches
	ArrayQuantifierAll                             // all(.field, predicate) - all elements match
	ArrayQuantifierNone                            // none(.field, predicate) - no element matches
)

func (aq ArrayQuantifierType) String() string {
	switch aq {
	case ArrayQuantifierAny:
		return "any"
	case ArrayQuantifierAll:
		return "all"
	case ArrayQuantifierNone:
		return "none"
	default:
		return "unknown"
	}
}

// ArrayQuantifierPredicate represents an array quantifier predicate.
// Syntax: any(.tags, _ == "urgent"), all(.tags, startswith(_, "feature-"))
type ArrayQuantifierPredicate struct {
	basePredicate
	Quantifier  ArrayQuantifierType
	Field       string    // The array field to iterate (first hop)
	Path        FieldPath // authoritative path; empty Path falls back to Field
	ElementPred Predicate // Predicate to test against each element (uses _ as element reference)
}

func (ArrayQuantifierPredicate) predicateNode() {}

// ElementEqualityPredicate represents _ == value or _ != value within array context.
// Syntax: _ == "urgent", _ != "deprecated", _ == $p
type ElementEqualityPredicate struct {
	basePredicate
	Value      string
	RHS        CompareRHS
	CompareOp  CompareOp // == or !=
	IsRefValue bool      // true if the value came from a [[ref]] token
}

func (ElementEqualityPredicate) predicateNode() {}

// GroupPredicate represents a parenthesized group of predicates.
// Used for explicit precedence control.
type GroupPredicate struct {
	basePredicate
	Predicates []Predicate
}

func (GroupPredicate) predicateNode() {}

// AtPredicate filters traits by co-location (same file:line). A trait is
// never co-located with itself.
// Syntax: at(trait:name ...), at($binding)
type AtPredicate struct {
	basePredicate
	TargetVar string // Bound trait (mutually exclusive with SubQuery)
	SubQuery  *Query // A trait query to match against
}

func (AtPredicate) predicateNode() {}

// RefdPredicate filters objects and sections by what references them (inverse of refs()).
// Syntax: refd(type:type ...), refd(trait:name ...), refd([[target]]), refd(target), refd($binding)
type RefdPredicate struct {
	basePredicate
	Target    string // Specific source ID
	TargetVar string // Bound object or section source
	SubQuery  *Query // Query matching the sources that reference the result
}

func (RefdPredicate) predicateNode() {}

// MembershipPredicate tests whether a reference resolves to an object that
// matches a type query. The literal-list form of oneof() expands to field
// equality predicates instead.
// Syntax: oneof(.field, type:<name> ...), oneof(.value, type:...), oneof(_, type:...)
type MembershipPredicate struct {
	basePredicate
	Path         FieldPath // Reference on the current subject; empty when IsElementRef
	IsElementRef bool      // True for the current reference element (_)
	SubQuery     *Query    // Query whose matching objects form the set
}

func (MembershipPredicate) predicateNode() {}
