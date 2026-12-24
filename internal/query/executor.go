package query

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/aidanlsb/raven/internal/resolver"
	"github.com/aidanlsb/raven/internal/schema"
)

type subjectFrame struct {
	alias    string
	root     QueryType
	typeName string
	// binding is the name given to this subject with `as $name`, or "".
	binding string
}

type Executor struct {
	db                         *sql.DB
	resolver                   *resolver.Resolver // Cached resolver for target resolution
	dailyDirectory             string             // Used for date shorthand refs (e.g. [[2026-01-01]])
	schema                     *schema.Schema
	now                        time.Time
	nowFn                      func() time.Time
	fieldRefAmbiguityCache     map[fieldRefAmbiguityKey]fieldRefAmbiguityResult
	ambiguousFieldRefQueryHook func()
	resolvedTargets            map[string]resolvedTarget // per execution
	aliasSeq                   int
	queryStack                 []subjectFrame
	// outermostBinding is the lowest queryStack index a binding lookup has
	// reached since the innermost compileSubquery call began.
	outermostBinding int
	// driveAlias is the projection candidate whose relation to the primary
	// row should select candidate rows. See drivesCandidate.
	driveAlias string
	// driven records that some predicate already lets an index find candidate
	// rows from the primary row, so valueLookup is not needed.
	driven bool
	// valueLookup is an equality between a candidate value and a primary-row
	// value that can find candidates when nothing else does.
	valueLookup *candidateLookup
	warnings    *warningCollector
}

// NewExecutor creates a new query executor.
func NewExecutor(db *sql.DB) *Executor {
	return &Executor{db: db, dailyDirectory: "daily", nowFn: time.Now}
}

// SetSchema injects a schema for type-aware query semantics.
func (e *Executor) SetSchema(sch *schema.Schema) {
	e.schema = sch
}

func (e *Executor) currentTime() time.Time {
	if e.nowFn != nil {
		return e.nowFn()
	}
	return time.Now()
}

func (e *Executor) queryNow() time.Time {
	if !e.now.IsZero() {
		return e.now
	}
	return e.currentTime()
}

func (e *Executor) withExecutionNow() *Executor {
	scoped := *e
	scoped.now = e.currentTime()
	scoped.fieldRefAmbiguityCache = make(map[fieldRefAmbiguityKey]fieldRefAmbiguityResult)
	scoped.resolvedTargets = make(map[string]resolvedTarget)
	scoped.aliasSeq = 0
	scoped.queryStack = nil
	scoped.outermostBinding = 0
	scoped.driveAlias = ""
	scoped.driven = false
	scoped.valueLookup = nil
	scoped.warnings = &warningCollector{}
	return &scoped
}

func (e *Executor) nextAlias(prefix string) string {
	e.aliasSeq++
	return fmt.Sprintf("%s%d", prefix, e.aliasSeq)
}

func (e *Executor) pushQuerySubject(frame subjectFrame) func() {
	e.queryStack = append(e.queryStack, frame)
	return func() {
		if len(e.queryStack) == 0 {
			return
		}
		e.queryStack = e.queryStack[:len(e.queryStack)-1]
	}
}

func (e *Executor) currentSubject() (subjectFrame, bool) {
	if len(e.queryStack) == 0 {
		return subjectFrame{}, false
	}
	return e.queryStack[len(e.queryStack)-1], true
}

// bindingSubject returns the innermost enclosing query subject bound to name.
// The validator rejects unbound names; this check keeps the executor safe when
// it runs on an unvalidated query.
func (e *Executor) bindingSubject(name string) (subjectFrame, error) {
	for i := len(e.queryStack) - 1; i >= 0; i-- {
		if e.queryStack[i].binding == name {
			e.outermostBinding = min(e.outermostBinding, i)
			return e.queryStack[i], nil
		}
	}
	return subjectFrame{}, newExecutionError(
		fmt.Sprintf("$%s is not bound by an enclosing query", name),
		fmt.Sprintf("Bind it with 'as $%s' directly after an enclosing query root", name),
		nil,
	)
}

// compileSubquery runs build and reports whether the SQL it produced is
// closed: free of references to any enclosing row. SQLite evaluates a closed
// subquery once per statement, so closed subqueries can be compiled as
// membership in a precomputed set instead of a probe per outer row.
func (e *Executor) compileSubquery(build func() (string, []interface{}, error)) (cond string, args []interface{}, closed bool, err error) {
	depth := len(e.queryStack)
	enclosing := e.outermostBinding
	e.outermostBinding = depth
	cond, args, err = build()
	closed = e.outermostBinding >= depth
	e.outermostBinding = min(enclosing, e.outermostBinding)
	return cond, args, closed, err
}

// drivesCandidate reports whether a predicate relating alias to a binding
// should be written so that SQLite can enumerate alias rows from the bound
// row. That is the right shape for a projection's candidate table. Elsewhere
// both rows are already fixed and a direct probe is cheaper.
func (e *Executor) drivesCandidate(alias string, negated bool) bool {
	if negated || e.driveAlias == "" || e.driveAlias != alias {
		return false
	}
	e.driven = true
	return true
}

// withoutDriving compiles a predicate under OR or NOT, where a relation no
// longer restricts the candidate rows on its own.
func (e *Executor) withoutDriving() func() {
	drive := e.driveAlias
	e.driveAlias = ""
	return func() { e.driveAlias = drive }
}
