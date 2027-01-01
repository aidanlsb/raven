package query

// This file is the single source of truth for which predicate kinds are legal
// at which query root (object/trait/section/link/ref). Both the validator
// (validator.go) and the SQL executor (sql_predicate_dispatch.go) consult this
// table so the legality rules cannot drift apart.
//
// Only the coarse "is predicate kind K legal at root R" decision lives here.
// Finer, value-level rules (e.g. traits only allow .value, object fields must
// exist in the schema, section fields must be known columns) stay in the
// validator and the entity-specific SQL builders, since they depend on schema
// or on per-field semantics rather than on the predicate kind alone.

// predKind identifies a predicate node kind for capability lookups. It is the
// "PredicateKind" half of the (QueryType, PredicateKind) capability key.
type predKind int

const (
	// predKindComposite covers boolean composition (OR/NOT/GROUP) and any node
	// that is not subject to a per-root capability rule (e.g. array element
	// predicates, which are only reachable inside array quantifiers). These are
	// never rejected by the capability table itself.
	predKindComposite predKind = iota
	predKindField
	predKindStringFunc
	predKindArray
	predKindHas
	predKindContains
	predKindIn
	predKindWithin
	predKindRefs
	predKindLinks
	predKindRefd
	predKindContent
	predKindAt
	predKindMembership
	predKindTo
	predKindFrom
	predKindReferenced
)

// predicateKindOf classifies a predicate node for capability lookups.
func predicateKindOf(pred Predicate) predKind {
	switch pred.(type) {
	case *FieldPredicate:
		return predKindField
	case *StringFuncPredicate:
		return predKindStringFunc
	case *ArrayQuantifierPredicate:
		return predKindArray
	case *HasPredicate:
		return predKindHas
	case *ContainsPredicate:
		return predKindContains
	case *InPredicate:
		return predKindIn
	case *WithinPredicate:
		return predKindWithin
	case *RefsPredicate:
		return predKindRefs
	case *LinksPredicate:
		return predKindLinks
	case *RefdPredicate:
		return predKindRefd
	case *ContentPredicate:
		return predKindContent
	case *AtPredicate:
		return predKindAt
	case *MembershipPredicate:
		return predKindMembership
	case *ToPredicate:
		return predKindTo
	case *FromPredicate:
		return predKindFrom
	case *ReferencedPredicate:
		return predKindReferenced
	default:
		return predKindComposite
	}
}

// predicateCapability describes why a predicate kind is not allowed at a root.
// The message/suggestion pair is surfaced to users verbatim (as a
// ValidationError), so these strings are part of the stable error vocabulary.
type predicateCapability struct {
	message    string
	suggestion string
}

const (
	retiredRefsMessage     = "refs() is no longer supported"
	retiredRefsSuggestion  = "Use contains(ref to(...)) on type and section queries, or at(ref to(...)) on trait queries"
	retiredRefdMessage     = "refd() is no longer supported"
	retiredRefdSuggestion  = "Use referenced(ref from(...)) on type and section queries"
	retiredLinksMessage    = "links() is no longer supported"
	retiredLinksSuggestion = "Use contains(link ...) on type and section queries, or at(link ...) on trait queries"
)

func retiredPredicateCapability(kind predKind) (predicateCapability, bool) {
	switch kind {
	case predKindRefs:
		return predicateCapability{message: retiredRefsMessage, suggestion: retiredRefsSuggestion}, true
	case predKindRefd:
		return predicateCapability{message: retiredRefdMessage, suggestion: retiredRefdSuggestion}, true
	case predKindLinks:
		return predicateCapability{message: retiredLinksMessage, suggestion: retiredLinksSuggestion}, true
	default:
		return predicateCapability{}, false
	}
}

// disallowedPredicates lists, per query root, the predicate kinds that are not
// legal there together with the user-facing explanation. A (root, kind) pair
// that is absent from this table is legal (subject to the finer value-level
// checks performed elsewhere). Retired refs/refd/links predicates are rejected
// for every root by retiredPredicateCapability.
var disallowedPredicates = map[QueryType]map[predKind]predicateCapability{
	QueryTypeObject: {
		predKindIn: {
			message:    "in() predicate is only valid for trait, section, link, and ref queries",
			suggestion: "Use in(type:...) or in(section ...) on traits, sections, links, or refs",
		},
		predKindWithin: {
			message:    "within() predicate is only valid for trait, section, link, and ref queries",
			suggestion: "Use within(type:...) or within(section ...) on traits, sections, links, or refs",
		},
		predKindAt: {
			message:    "at() predicate is only valid for trait queries",
			suggestion: "Use at(trait:...), at(ref ...), or at(link ...) to find traits co-located with other rows",
		},
		predKindTo: {
			message:    "to() predicate is only valid for ref queries",
			suggestion: "Use contains(ref to(...)) to filter objects by outgoing references",
		},
		predKindFrom: {
			message:    "from() predicate is only valid for ref queries",
			suggestion: "Use referenced(ref from(...)) to filter objects by incoming references",
		},
	},
	QueryTypeTrait: {
		predKindHas: {
			message:    "has() predicate is only valid for type and section queries",
			suggestion: "Use has(trait:...), has(section ...), has(ref ...), or has(link ...) in type and section queries",
		},
		predKindContains: {
			message:    "contains() predicate is only valid for type and section queries",
			suggestion: "Use contains(trait:...), contains(section ...), contains(ref ...), or contains(link ...) in type and section queries",
		},
		predKindReferenced: {
			message:    "referenced() predicate is only valid for type and section queries",
			suggestion: "Use referenced(ref ...) on objects or sections that a matching ref points at",
		},
		predKindTo: {
			message:    "to() predicate is only valid for ref queries",
			suggestion: "Use at(ref to(...)) to filter traits by outgoing references on the same line",
		},
		predKindFrom: {
			message:    "from() predicate is only valid for ref queries",
			suggestion: "Use at(ref from(...)) to filter traits by reference sources on the same line",
		},
	},
	QueryTypeSection: {
		predKindArray: {
			message:    "array predicates are not valid for section queries",
			suggestion: "Sections only expose scalar built-in fields",
		},
		predKindMembership: {
			message:    "oneof() with a query is not valid for section queries",
			suggestion: "Sections have no reference fields; use contains(ref to(...)) or referenced(ref ...) for section references",
		},
		predKindAt: {
			message:    "at() predicate is only valid for trait queries",
			suggestion: "Use at(trait:...), at(ref ...), or at(link ...) to find traits co-located with other rows",
		},
		predKindTo: {
			message:    "to() predicate is only valid for ref queries",
			suggestion: "Use contains(ref to(...)) to filter sections by outgoing references",
		},
		predKindFrom: {
			message:    "from() predicate is only valid for ref queries",
			suggestion: "Use referenced(ref from(...)) to filter sections by incoming references",
		},
	},
	QueryTypeLink: {
		predKindArray: {
			message:    "array predicates are not valid for link queries",
			suggestion: "Link fields are scalar edge metadata fields",
		},
		predKindHas: {
			message:    "has() predicate is not valid for link queries",
			suggestion: "Links do not contain Raven sections or traits; use in(...) or within(...) to filter their source scope",
		},
		predKindContains: {
			message:    "contains() predicate is not valid for link queries",
			suggestion: "Links do not contain Raven sections or traits; use in(...) or within(...) to filter their source scope",
		},
		predKindContent: {
			message:    "content() predicate is not valid for link queries",
			suggestion: `Use string functions on link fields, such as includes(.display, "text")`,
		},
		predKindAt: {
			message:    "at() predicate is not valid for link queries",
			suggestion: "Use in(...) or within(...) to filter link source scope",
		},
		predKindMembership: {
			message:    "oneof() with a query is not valid for link queries",
			suggestion: "Use a literal list such as oneof(.ext, [pdf, png]), or within(...) to filter link source scope",
		},
		predKindReferenced: {
			message:    "referenced() predicate is not valid for link queries",
			suggestion: "Links are outgoing-only edge rows and are not Raven reference targets",
		},
		predKindTo: {
			message:    "to() predicate is only valid for ref queries",
			suggestion: "Link rows are external files and URLs; filter .raw_target or .normalized_key, or use ref to(...)",
		},
		predKindFrom: {
			message:    "from() predicate is only valid for ref queries",
			suggestion: "Use in(...) or within(...) to filter where a link occurs",
		},
	},
	QueryTypeRef: {
		predKindArray: {
			message:    "array predicates are not valid for ref queries",
			suggestion: "Ref fields are scalar edge metadata fields",
		},
		predKindHas: {
			message:    "has() predicate is not valid for ref queries",
			suggestion: "Refs do not contain Raven sections or traits; use in(...) or within(...) to filter their source scope",
		},
		predKindContains: {
			message:    "contains() predicate is not valid for ref queries",
			suggestion: "Refs do not contain Raven sections or traits; use in(...) or within(...) to filter their source scope",
		},
		predKindContent: {
			message:    "content() predicate is not valid for ref queries",
			suggestion: `Use string functions on ref fields, such as includes(.display, "text")`,
		},
		predKindAt: {
			message:    "at() predicate is not valid for ref queries",
			suggestion: "Use in(...) or within(...) to filter ref source scope",
		},
		predKindMembership: {
			message:    "oneof() with a query is not valid for ref queries",
			suggestion: "Use to(type:...) to filter the resolved target, or a literal list such as oneof(.field, [owner, project])",
		},
		predKindReferenced: {
			message:    "referenced() predicate is not valid for ref queries",
			suggestion: "Ref rows are edges; filter the target with to(...) and the source with from(...)",
		},
	},
}

// predicateAllowedAtRoot reports whether the given predicate kind is legal at
// the query root. It returns a *ValidationError describing the illegal
// combination when it is not, and nil when it is (or when the predicate is a
// composite/element node with no per-root restriction).
//
// This is the shared legality gate: the validator calls it to reject illegal
// queries with stable messages, and the executor calls it defensively so its
// SQL dispatch cannot silently diverge from the validator.
func predicateAllowedAtRoot(root QueryType, pred Predicate) *ValidationError {
	kind := predicateKindOf(pred)
	if kind == predKindComposite {
		return nil
	}
	if retired, ok := retiredPredicateCapability(kind); ok {
		return &ValidationError{Message: retired.message, Suggestion: retired.suggestion}
	}
	if rules, ok := disallowedPredicates[root]; ok {
		if entry, ok := rules[kind]; ok {
			return &ValidationError{Message: entry.message, Suggestion: entry.suggestion}
		}
	}
	return nil
}
