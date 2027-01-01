package query

import (
	"fmt"
	"strings"
)

// Parser parses query strings into Query ASTs.
type Parser struct {
	lexer     *Lexer
	curr      Token
	peek      Token
	allowSort bool
	orderBy   []SortField
}

var commonShellPipeCommands = map[string]struct{}{
	"awk":   {},
	"cat":   {},
	"cut":   {},
	"grep":  {},
	"head":  {},
	"jq":    {},
	"less":  {},
	"sed":   {},
	"sort":  {},
	"tail":  {},
	"tee":   {},
	"uniq":  {},
	"wc":    {},
	"xargs": {},
}

func shellPipeQueryError(pos int) error {
	return fmt.Errorf(
		"at col %d: '|' (pipe) is not a shell pipe inside Raven queries. Use '|' only as OR between predicates, or run the query as one shell argument and pipe the command output instead, e.g. rvn query 'type:experiment_review' --json | jq 'sort_by(.created_at) | .[0]'",
		pos+1,
	)
}

func unsupportedSelfReferenceError() error {
	return fmt.Errorf("self-reference '_' is no longer supported; write an explicit target or subquery instead")
}

func looksLikeShellPipeCommand(tok, next Token) bool {
	if tok.Type != TokenIdent {
		return false
	}
	name := strings.ToLower(tok.Value)
	// sort(...) is RQL; bare `| sort` without '(' is still a shell-pipe mistake.
	if name == "sort" && next.Type == TokenLParen {
		return false
	}
	_, ok := commonShellPipeCommands[name]
	return ok
}

func (p *Parser) isSortCall() bool {
	return p.curr.Type == TokenIdent && strings.EqualFold(p.curr.Value, "sort") && p.peek.Type == TokenLParen
}

func (p *Parser) disableSort() func() {
	saved := p.allowSort
	p.allowSort = false
	return func() { p.allowSort = saved }
}

func sortTopLevelError() error {
	return fmt.Errorf("sort() is only allowed at the top level of a query, not inside OR branches, groups, or subqueries")
}

func startsQueryRoot(curr, peek Token) bool {
	if curr.Type != TokenIdent {
		return false
	}
	switch strings.ToLower(curr.Value) {
	case "section", "link", "ref":
		return true
	case "type", "trait", "object":
		// `object:` is recognized so nested calls such as within(object:project)
		// reach parseQuery and emit the legacy-root migration error instead of
		// a generic "expected ')'" parse failure.
		return peek.Type == TokenColon
	default:
		return false
	}
}

// Parse parses a query string and returns a Query AST.
func Parse(input string) (*Query, error) {
	p := &Parser{lexer: NewLexer(input), allowSort: true}
	p.advance()
	p.advance()
	if p.curr.Type == TokenError {
		return nil, fmt.Errorf("%s at pos %d", p.curr.Value, p.curr.Pos)
	}
	q, err := p.parseQuery()
	if err != nil {
		if p.curr.Type == TokenError {
			return nil, fmt.Errorf("%s at pos %d", p.curr.Value, p.curr.Pos)
		}
		return nil, err
	}
	if p.curr.Type == TokenError {
		return nil, fmt.Errorf("%s at pos %d", p.curr.Value, p.curr.Pos)
	}
	if p.curr.Type != TokenEOF {
		if p.curr.Type == TokenPipe {
			return nil, shellPipeQueryError(p.curr.Pos)
		}
		return nil, fmt.Errorf("unexpected token %v at pos %d", p.curr.Type, p.curr.Pos)
	}
	q.OrderBy = p.orderBy
	return q, nil
}

func (p *Parser) advance() {
	p.curr = p.peek
	p.peek = p.lexer.NextToken()
}

func (p *Parser) expect(t TokenType) error {
	if p.curr.Type != t {
		return fmt.Errorf("expected %v, got %v at pos %d", t, p.curr.Type, p.curr.Pos)
	}
	p.advance()
	return nil
}

// parseQuery parses a top-level query (type:<name>, trait:<name>, section, link, or ref).
func (p *Parser) parseQuery() (*Query, error) {
	if p.curr.Type != TokenIdent {
		return nil, fmt.Errorf("expected 'type', 'trait', 'section', 'link', or 'ref', got %v", p.curr.Value)
	}

	queryKind := strings.ToLower(p.curr.Value)
	if queryKind == "object" {
		return nil, fmt.Errorf("legacy 'object:' queries are no longer supported; use 'type:'")
	}
	p.advance()

	if queryKind == "section" || queryKind == "link" || queryKind == "ref" {
		if p.curr.Type == TokenColon {
			return nil, fmt.Errorf("%s query root is bare '%s'; use %s, not %s:<kind>", queryKind, queryKind, queryKind, queryKind)
		}
		queryType := QueryTypeSection
		switch queryKind {
		case "link":
			queryType = QueryTypeLink
		case "ref":
			queryType = QueryTypeRef
		}
		query := Query{Type: queryType}
		binding, err := p.parseBindingDecl()
		if err != nil {
			return nil, err
		}
		query.Binding = binding
		pred, err := p.parsePredicate()
		if err != nil {
			return nil, err
		}
		query.Predicate = pred
		if p.curr.Type == TokenPipeline {
			return nil, fmt.Errorf("pipeline operator '|>' is no longer supported")
		}
		return &query, nil
	}

	if err := p.expect(TokenColon); err != nil {
		return nil, err
	}

	if p.curr.Type != TokenIdent {
		return nil, fmt.Errorf("expected type/trait name, got %v", p.curr.Value)
	}

	typeName := p.curr.Value
	p.advance()

	var query Query
	switch queryKind {
	case "type":
		query.Type = QueryTypeObject
	case "trait":
		query.Type = QueryTypeTrait
	default:
		return nil, fmt.Errorf("invalid query type: %s (expected 'type', 'trait', 'section', 'link', or 'ref')", queryKind)
	}
	query.TypeName = typeName

	binding, err := p.parseBindingDecl()
	if err != nil {
		return nil, err
	}
	query.Binding = binding

	// Parse predicates
	pred, err := p.parsePredicate()
	if err != nil {
		return nil, err
	}
	query.Predicate = pred

	// Pipeline (|>) was removed from the query language.
	if p.curr.Type == TokenPipeline {
		return nil, fmt.Errorf("pipeline operator '|>' is no longer supported")
	}

	return &query, nil
}

// parsePredicate parses a boolean expression of predicates.
func (p *Parser) parsePredicate() (Predicate, error) {
	return p.parseOrPredicate()
}

// parseOrPredicate parses OR expressions (lowest precedence).
func (p *Parser) parseOrPredicate() (Predicate, error) {
	first, err := p.parseAndPredicate()
	if err != nil {
		return nil, err
	}
	if first == nil {
		if p.curr.Type == TokenPipe && len(p.orderBy) > 0 {
			return nil, sortTopLevelError()
		}
		return nil, nil
	}

	if p.curr.Type != TokenPipe {
		return first, nil
	}

	if len(p.orderBy) > 0 {
		return nil, sortTopLevelError()
	}
	restore := p.disableSort()
	defer restore()

	preds := []Predicate{first}
	for p.curr.Type == TokenPipe {
		pipePos := p.curr.Pos
		p.advance()
		if looksLikeShellPipeCommand(p.curr, p.peek) {
			return nil, shellPipeQueryError(pipePos)
		}
		next, err := p.parseAndPredicate()
		if err != nil {
			return nil, err
		}
		if next == nil {
			return nil, shellPipeQueryError(pipePos)
		}
		preds = append(preds, next)
	}

	return &OrPredicate{Predicates: preds}, nil
}

// parseAndPredicate parses implicit AND expressions (middle precedence).
func (p *Parser) parseAndPredicate() (Predicate, error) {
	var preds []Predicate

	for {
		// Stop at EOF, closing parens, or OR operator
		if p.curr.Type == TokenEOF || p.curr.Type == TokenRParen || p.curr.Type == TokenPipe {
			break
		}

		if p.isSortCall() {
			if !p.allowSort {
				return nil, sortTopLevelError()
			}
			sf, err := p.parseSortClause()
			if err != nil {
				return nil, err
			}
			p.orderBy = append(p.orderBy, sf)
			continue
		}

		pred, err := p.parseUnaryPredicate()
		if err != nil {
			return nil, err
		}
		if pred == nil {
			if p.curr.Type == TokenEOF || p.curr.Type == TokenRParen || p.curr.Type == TokenPipe {
				break
			}
			return nil, fmt.Errorf("unexpected token %v at pos %d", p.curr.Type, p.curr.Pos)
		}
		preds = append(preds, pred)
	}

	if len(preds) == 0 {
		return nil, nil
	}
	if len(preds) == 1 {
		return preds[0], nil
	}
	return &GroupPredicate{Predicates: preds}, nil
}

// parseUnaryPredicate parses NOT and grouped predicates (highest precedence).
func (p *Parser) parseUnaryPredicate() (Predicate, error) {
	negated := false
	if p.curr.Type == TokenBang {
		negated = true
		p.advance()
	}

	if p.curr.Type == TokenLParen {
		p.advance()
		restore := p.disableSort()
		pred, err := p.parseOrPredicate()
		restore()
		if err != nil {
			return nil, err
		}
		if pred == nil {
			return nil, fmt.Errorf("expected predicate inside parentheses")
		}
		if err := p.expect(TokenRParen); err != nil {
			return nil, fmt.Errorf("unclosed parenthesis: %w", err)
		}
		if !negated {
			return pred, nil
		}
		return &NotPredicate{Inner: pred}, nil
	}

	if p.isSortCall() {
		if negated {
			return nil, fmt.Errorf("sort() cannot be negated")
		}
		return nil, sortTopLevelError()
	}

	return p.parseAtomicPredicate(negated)
}

// predicateFuncParser is the signature for predicate function parsers.
type predicateFuncParser func(*Parser, bool) (Predicate, error)

// predicateFuncRegistry maps keyword names to their parser functions.
var predicateFuncRegistry map[string]predicateFuncParser

func init() {
	predicateFuncRegistry = map[string]predicateFuncParser{
		"includes": func(p *Parser, neg bool) (Predicate, error) {
			return p.parseStringFuncPredicate(neg, StringFuncIncludes)
		},
		"startswith": func(p *Parser, neg bool) (Predicate, error) {
			return p.parseStringFuncPredicate(neg, StringFuncStartsWith)
		},
		"endswith": func(p *Parser, neg bool) (Predicate, error) {
			return p.parseStringFuncPredicate(neg, StringFuncEndsWith)
		},
		"matches": func(p *Parser, neg bool) (Predicate, error) {
			return p.parseStringFuncPredicate(neg, StringFuncMatches)
		},
		"exists":  (*Parser).parseExistsPredicate,
		"content": (*Parser).parseContentFuncPredicate,
		"oneof":   (*Parser).parseInPredicate,
		"any": func(p *Parser, neg bool) (Predicate, error) {
			return p.parseArrayQuantifierPredicate(neg, ArrayQuantifierAny)
		},
		"all": func(p *Parser, neg bool) (Predicate, error) {
			return p.parseArrayQuantifierPredicate(neg, ArrayQuantifierAll)
		},
		"none": func(p *Parser, neg bool) (Predicate, error) {
			return p.parseArrayQuantifierPredicate(neg, ArrayQuantifierNone)
		},
		"in":         func(p *Parser, neg bool) (Predicate, error) { return p.parseScopeNavFuncPredicate(neg, "in") },
		"within":     func(p *Parser, neg bool) (Predicate, error) { return p.parseScopeNavFuncPredicate(neg, "within") },
		"contains":   (*Parser).parseContainsFuncPredicate,
		"has":        (*Parser).parseHasFuncPredicate,
		"refs":       (*Parser).parseRefsFuncPredicate,
		"links":      (*Parser).parseLinksFuncPredicate,
		"refd":       (*Parser).parseRefdFuncPredicate,
		"to":         (*Parser).parseToFuncPredicate,
		"from":       (*Parser).parseFromFuncPredicate,
		"referenced": (*Parser).parseReferencedFuncPredicate,
		"at":         (*Parser).parseAtFuncPredicate,
	}
}

// parseAtomicPredicate parses a single predicate without boolean composition.
func (p *Parser) parseAtomicPredicate(negated bool) (Predicate, error) {
	if p.curr.Type == TokenLBrace {
		return nil, fmt.Errorf("brace subqueries are no longer supported; write nested queries directly (e.g., has(trait:due .value<today))")
	}

	if p.curr.Type == TokenDot {
		p.advance()
		return p.parseFieldPredicate(negated)
	}

	if p.curr.Type == TokenVar {
		return p.parseVarPredicate(negated)
	}

	if p.curr.Type == TokenIdent {
		keyword := strings.ToLower(p.curr.Value)

		if keyword == "as" && p.peek.Type == TokenVar {
			return nil, fmt.Errorf("'as $name' must come immediately after the query root, for example type:project as $p .status==active")
		}

		if p.peek.Type == TokenLParen {
			if keyword == "notnull" {
				return nil, fmt.Errorf("notnull() is no longer supported; use exists(.field)")
			}
			if keyword == "isnull" {
				return nil, fmt.Errorf("isnull() is no longer supported; use !exists(.field)")
			}
			if parseFn, ok := predicateFuncRegistry[keyword]; ok {
				p.advance()
				return parseFn(p, negated)
			}
		}

		if p.peek.Type == TokenColon {
			return nil, fmt.Errorf("keyword-style predicates are invalid; use function-call predicates (e.g., has(...), contains(...), content(...))")
		}

		if keyword == "sort" {
			return nil, fmt.Errorf("use sort(.field) or sort(.field, desc)")
		}
		if keyword == "order" {
			return nil, fmt.Errorf("RQL has no order clause; use sort(.field) or sort(.field, desc)")
		}
		if keyword == "limit" {
			return nil, fmt.Errorf("RQL has no limit clause; page with --limit/--offset")
		}

		return nil, fmt.Errorf("unexpected identifier '%s': expected a function call like has(...), contains(...), content(...), or a field predicate like .field==value", keyword)
	}

	return nil, nil
}

func (p *Parser) parseExistsPredicate(negated bool) (Predicate, error) {
	// exists(.field), exists(.field.hop), exists($p.field)
	if err := p.expect(TokenLParen); err != nil {
		return nil, err
	}
	path, err := p.parseFieldOrVarPath()
	if err != nil {
		return nil, fmt.Errorf("expected .field as argument to exists()")
	}
	if path.IsIdentity() {
		return nil, fmt.Errorf("exists() requires a field path, not a bare binding")
	}
	if err := p.expect(TokenRParen); err != nil {
		return nil, err
	}
	return &FieldPredicate{
		basePredicate: basePredicate{negated: negated},
		Field:         path.first(),
		Path:          path,
		Value:         "*",
		IsExists:      true,
		CompareOp:     CompareEq,
	}, nil
}

func (p *Parser) parseContentFuncPredicate(negated bool) (Predicate, error) {
	// content("search terms")
	if err := p.expect(TokenLParen); err != nil {
		return nil, err
	}
	if p.curr.Type != TokenString {
		return nil, fmt.Errorf(`content() requires a quoted string, e.g. content("search term")`)
	}
	term := p.curr.Value
	p.advance()
	if err := p.expect(TokenRParen); err != nil {
		return nil, err
	}
	return &ContentPredicate{
		basePredicate: basePredicate{negated: negated},
		SearchTerm:    term,
	}, nil
}

func (p *Parser) parseHasFuncPredicate(negated bool) (Predicate, error) {
	// has(section ...), has(trait:...), has(ref ...), has(link ...), or has($binding)
	subq, targetVar, err := p.parseQueryOrBindingArg("has", "section, trait, ref, or link")
	if err != nil {
		return nil, err
	}
	if subq != nil && subq.Type != QueryTypeSection && subq.Type != QueryTypeTrait && subq.Type != QueryTypeRef && subq.Type != QueryTypeLink {
		return nil, fmt.Errorf("has() expects a section, trait, ref, or link query")
	}
	return &HasPredicate{
		basePredicate: basePredicate{negated: negated},
		TargetVar:     targetVar,
		SubQuery:      subq,
	}, nil
}

func (p *Parser) parseContainsFuncPredicate(negated bool) (Predicate, error) {
	// contains(section ...), contains(trait:...), contains(ref ...), contains(link ...), or contains($binding)
	subq, targetVar, err := p.parseQueryOrBindingArg("contains", "section, trait, ref, or link")
	if err != nil {
		return nil, err
	}
	if subq != nil && subq.Type != QueryTypeSection && subq.Type != QueryTypeTrait && subq.Type != QueryTypeRef && subq.Type != QueryTypeLink {
		return nil, fmt.Errorf("contains() expects a section, trait, ref, or link query")
	}
	return &ContainsPredicate{
		basePredicate: basePredicate{negated: negated},
		TargetVar:     targetVar,
		SubQuery:      subq,
	}, nil
}

type navFuncArgument struct {
	target    string
	targetVar string
	subQuery  *Query
}

func (p *Parser) parseNavFuncArgument(kind string) (navFuncArgument, error) {
	if err := p.expect(TokenLParen); err != nil {
		return navFuncArgument{}, err
	}
	if p.curr.Type == TokenLBrace {
		return navFuncArgument{}, fmt.Errorf("brace subqueries are no longer supported; use %s(type:...) or %s([[target]])", kind, kind)
	}

	if p.curr.Type == TokenRef {
		target := p.curr.Value
		p.advance()
		if err := p.expect(TokenRParen); err != nil {
			return navFuncArgument{}, err
		}
		return navFuncArgument{target: target}, nil
	}

	if p.curr.Type == TokenVar {
		name, err := p.parseBindingTarget(kind)
		if err != nil {
			return navFuncArgument{}, err
		}
		if err := p.expect(TokenRParen); err != nil {
			return navFuncArgument{}, err
		}
		return navFuncArgument{targetVar: name}, nil
	}

	if p.curr.Type == TokenIdent {
		if !startsQueryRoot(p.curr, p.peek) {
			target := p.curr.Value
			p.advance()
			if err := p.expect(TokenRParen); err != nil {
				return navFuncArgument{}, err
			}
			return navFuncArgument{target: target}, nil
		}
	}

	if p.curr.Type == TokenUnderscore {
		return navFuncArgument{}, unsupportedSelfReferenceError()
	}

	if p.curr.Type != TokenIdent {
		return navFuncArgument{}, fmt.Errorf("expected scope query or target in %s()", kind)
	}
	subq, err := p.parseNestedQuery()
	if err != nil {
		return navFuncArgument{}, err
	}
	if err := p.expect(TokenRParen); err != nil {
		return navFuncArgument{}, err
	}
	return navFuncArgument{subQuery: subq}, nil
}

func buildScopeNavPredicate(negated bool, kind string, arg navFuncArgument) (Predicate, error) {
	base := basePredicate{negated: negated}
	switch kind {
	case "in":
		return &InPredicate{basePredicate: base, Target: arg.target, TargetVar: arg.targetVar, SubQuery: arg.subQuery}, nil
	case "within":
		return &WithinPredicate{basePredicate: base, Target: arg.target, TargetVar: arg.targetVar, SubQuery: arg.subQuery}, nil
	default:
		return nil, fmt.Errorf("unknown scope navigation predicate: %s()", kind)
	}
}

func (p *Parser) parseNavFuncPredicate(negated bool, kind string, buildFn func(bool, string, navFuncArgument) (Predicate, error)) (Predicate, error) {
	arg, err := p.parseNavFuncArgument(kind)
	if err != nil {
		return nil, err
	}
	return buildFn(negated, kind, arg)
}

func (p *Parser) parseScopeNavFuncPredicate(negated bool, kind string) (Predicate, error) {
	// in(type:...), within(section ...), or ...([[target]])
	return p.parseNavFuncPredicate(negated, kind, buildScopeNavPredicate)
}

func (p *Parser) parseRefsFuncPredicate(negated bool) (Predicate, error) {
	// refs([[target]]) or refs(type:...)
	if err := p.expect(TokenLParen); err != nil {
		return nil, err
	}
	if p.curr.Type == TokenLBrace {
		return nil, fmt.Errorf("brace subqueries are no longer supported; use refs(type:...)")
	}
	if p.curr.Type == TokenRef {
		target := p.curr.Value
		p.advance()
		if err := p.expect(TokenRParen); err != nil {
			return nil, err
		}
		return &RefsPredicate{basePredicate: basePredicate{negated: negated}, Target: target}, nil
	}
	if p.curr.Type == TokenVar {
		name, err := p.parseBindingTarget("refs")
		if err != nil {
			return nil, err
		}
		if err := p.expect(TokenRParen); err != nil {
			return nil, err
		}
		return &RefsPredicate{basePredicate: basePredicate{negated: negated}, TargetVar: name}, nil
	}
	if p.curr.Type == TokenUnderscore {
		return nil, unsupportedSelfReferenceError()
	}
	if p.curr.Type != TokenIdent {
		return nil, fmt.Errorf("expected target or type subquery in refs()")
	}
	if !startsQueryRoot(p.curr, p.peek) {
		target := p.curr.Value
		p.advance()
		if err := p.expect(TokenRParen); err != nil {
			return nil, err
		}
		return &RefsPredicate{basePredicate: basePredicate{negated: negated}, Target: target}, nil
	}
	subq, err := p.parseNestedQuery()
	if err != nil {
		return nil, err
	}
	if err := p.expect(TokenRParen); err != nil {
		return nil, err
	}
	return &RefsPredicate{basePredicate: basePredicate{negated: negated}, SubQuery: subq}, nil
}

// parseLinkPredicateExpression is the shared parser entry point for predicates
// over link rows. The link query root and link subqueries use the same
// expression grammar rather than maintaining a second field parser.
func (p *Parser) parseLinkPredicateExpression() (Predicate, error) {
	return p.parseOrPredicate()
}

func (p *Parser) parseLinksFuncPredicate(negated bool) (Predicate, error) {
	if err := p.expect(TokenLParen); err != nil {
		return nil, err
	}
	if p.curr.Type == TokenRParen {
		return nil, fmt.Errorf("links() requires a link field predicate")
	}
	restore := p.disableSort()
	linkPred, err := p.parseLinkPredicateExpression()
	restore()
	if err != nil {
		return nil, err
	}
	if linkPred == nil {
		return nil, fmt.Errorf("links() requires a link field predicate")
	}
	if err := p.expect(TokenRParen); err != nil {
		return nil, err
	}
	return &LinksPredicate{
		basePredicate: basePredicate{negated: negated},
		LinkPredicate: linkPred,
	}, nil
}

func (p *Parser) parseRefdFuncPredicate(negated bool) (Predicate, error) {
	// refd([[source]]) or refd(type:...) or refd(trait:...)
	if err := p.expect(TokenLParen); err != nil {
		return nil, err
	}
	if p.curr.Type == TokenLBrace {
		return nil, fmt.Errorf("brace subqueries are no longer supported; use refd(type:...) or refd(trait:...)")
	}
	if p.curr.Type == TokenRef {
		target := p.curr.Value
		p.advance()
		if err := p.expect(TokenRParen); err != nil {
			return nil, err
		}
		return &RefdPredicate{basePredicate: basePredicate{negated: negated}, Target: target}, nil
	}
	if p.curr.Type == TokenVar {
		name, err := p.parseBindingTarget("refd")
		if err != nil {
			return nil, err
		}
		if err := p.expect(TokenRParen); err != nil {
			return nil, err
		}
		return &RefdPredicate{basePredicate: basePredicate{negated: negated}, TargetVar: name}, nil
	}
	if p.curr.Type == TokenUnderscore {
		return nil, unsupportedSelfReferenceError()
	}
	if p.curr.Type != TokenIdent {
		return nil, fmt.Errorf("expected source or subquery in refd()")
	}
	if !startsQueryRoot(p.curr, p.peek) {
		target := p.curr.Value
		p.advance()
		if err := p.expect(TokenRParen); err != nil {
			return nil, err
		}
		return &RefdPredicate{basePredicate: basePredicate{negated: negated}, Target: target}, nil
	}
	subq, err := p.parseNestedQuery()
	if err != nil {
		return nil, err
	}
	// Unlike most predicates, refd accepts both type and trait subqueries.
	if err := p.expect(TokenRParen); err != nil {
		return nil, err
	}
	return &RefdPredicate{basePredicate: basePredicate{negated: negated}, SubQuery: subq}, nil
}

func (p *Parser) parseToFuncPredicate(negated bool) (Predicate, error) {
	return p.parseRefEndpointPredicate(negated, "to", func(arg navFuncArgument) Predicate {
		return &ToPredicate{basePredicate: basePredicate{negated: negated}, Target: arg.target, TargetVar: arg.targetVar, SubQuery: arg.subQuery}
	})
}

func (p *Parser) parseFromFuncPredicate(negated bool) (Predicate, error) {
	return p.parseRefEndpointPredicate(negated, "from", func(arg navFuncArgument) Predicate {
		return &FromPredicate{basePredicate: basePredicate{negated: negated}, Target: arg.target, TargetVar: arg.targetVar, SubQuery: arg.subQuery}
	})
}

func (p *Parser) parseRefEndpointPredicate(negated bool, kind string, build func(navFuncArgument) Predicate) (Predicate, error) {
	arg, err := p.parseNavFuncArgument(kind)
	if err != nil {
		return nil, err
	}
	if arg.subQuery != nil && arg.subQuery.Type != QueryTypeObject && arg.subQuery.Type != QueryTypeSection {
		return nil, fmt.Errorf("%s() expects a type or section query, a wikilink, or a named binding", kind)
	}
	return build(arg), nil
}

func (p *Parser) parseReferencedFuncPredicate(negated bool) (Predicate, error) {
	if err := p.expect(TokenLParen); err != nil {
		return nil, err
	}
	if p.curr.Type != TokenIdent || strings.ToLower(p.curr.Value) != "ref" || p.peek.Type == TokenColon {
		return nil, fmt.Errorf("referenced() expects a ref query")
	}
	subq, err := p.parseNestedQuery()
	if err != nil {
		return nil, err
	}
	if err := p.expect(TokenRParen); err != nil {
		return nil, err
	}
	if subq.Type != QueryTypeRef {
		return nil, fmt.Errorf("referenced() expects a ref query")
	}
	return &ReferencedPredicate{basePredicate: basePredicate{negated: negated}, SubQuery: subq}, nil
}

func (p *Parser) parseAtFuncPredicate(negated bool) (Predicate, error) {
	// at(trait:...), at(ref ...), at(link ...), or at($binding)
	subq, targetVar, err := p.parseQueryOrBindingArg("at", "trait, ref, or link")
	if err != nil {
		return nil, err
	}
	if subq != nil && subq.Type != QueryTypeTrait && subq.Type != QueryTypeRef && subq.Type != QueryTypeLink {
		return nil, fmt.Errorf("at() expects a trait, ref, or link query")
	}
	return &AtPredicate{basePredicate: basePredicate{negated: negated}, TargetVar: targetVar, SubQuery: subq}, nil
}

// parseQueryOrBindingArg parses a parenthesized nested query or bare binding
// argument. Exactly one of the returned query and binding name is set.
func (p *Parser) parseQueryOrBindingArg(kind, expectedKind string) (*Query, string, error) {
	if err := p.expect(TokenLParen); err != nil {
		return nil, "", err
	}
	if p.curr.Type == TokenLBrace {
		return nil, "", fmt.Errorf("brace subqueries are no longer supported; drop braces and write %s directly", expectedKind)
	}
	if p.curr.Type == TokenUnderscore {
		return nil, "", unsupportedSelfReferenceError()
	}
	if p.curr.Type == TokenVar {
		name, err := p.parseBindingTarget(kind)
		if err != nil {
			return nil, "", err
		}
		if err := p.expect(TokenRParen); err != nil {
			return nil, "", err
		}
		return nil, name, nil
	}
	if p.curr.Type != TokenIdent {
		return nil, "", fmt.Errorf("expected %s query or binding in argument", expectedKind)
	}
	subq, err := p.parseNestedQuery()
	if err != nil {
		return nil, "", err
	}
	if err := p.expect(TokenRParen); err != nil {
		return nil, "", err
	}
	return subq, "", nil
}

func (p *Parser) parseNestedQuery() (*Query, error) {
	restore := p.disableSort()
	defer restore()
	return p.parseQuery()
}

func (p *Parser) parseSortClause() (SortField, error) {
	// curr is the "sort" identifier.
	p.advance()
	if err := p.expect(TokenLParen); err != nil {
		return SortField{}, err
	}
	if p.curr.Type != TokenDot {
		return SortField{}, fmt.Errorf("expected .field as first argument to sort()")
	}
	p.advance()
	path, err := p.parseFieldPathFromIdent()
	if err != nil {
		return SortField{}, fmt.Errorf("expected .field as first argument to sort()")
	}
	if path.hasHops() {
		return SortField{}, fmt.Errorf("sort() only supports a field of the query root, not a path (%s)", path.String())
	}
	field := path.first()

	dir := SortAsc
	if p.curr.Type == TokenComma {
		p.advance()
		if p.curr.Type != TokenIdent {
			return SortField{}, fmt.Errorf("expected 'asc' or 'desc' as second argument to sort(), got %s", sortArgDisplay(p.curr))
		}
		switch strings.ToLower(p.curr.Value) {
		case "asc":
			dir = SortAsc
		case "desc":
			dir = SortDesc
		default:
			return SortField{}, fmt.Errorf("expected 'asc' or 'desc' as second argument to sort(), got %s", p.curr.Value)
		}
		p.advance()
		if p.curr.Type == TokenComma {
			p.advance()
			return SortField{}, fmt.Errorf("expected 'asc' or 'desc' as second argument to sort(), got %s", sortArgDisplay(p.curr))
		}
	}
	if err := p.expect(TokenRParen); err != nil {
		return SortField{}, err
	}
	return SortField{Field: field, Direction: dir}, nil
}

func sortArgDisplay(tok Token) string {
	if tok.Value != "" {
		return tok.Value
	}
	return tok.Type.String()
}
