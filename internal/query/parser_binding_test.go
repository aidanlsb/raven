package query

import (
	"strings"
	"testing"
)

func TestParseBindingDeclarations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		input       string
		wantBinding string
		wantType    QueryType
	}{
		{name: "type root", input: "type:project as $p", wantBinding: "p", wantType: QueryTypeObject},
		{name: "trait root", input: "trait:todo as $todo .value==todo", wantBinding: "todo", wantType: QueryTypeTrait},
		{name: "section root", input: "section as $s .level==2", wantBinding: "s", wantType: QueryTypeSection},
		{name: "link root", input: "link as $l .ext==pdf", wantBinding: "l", wantType: QueryTypeLink},
		{name: "underscore and digits", input: "type:project as $_p2", wantBinding: "_p2", wantType: QueryTypeObject},
		{name: "keyword is case-insensitive", input: "type:project AS $p", wantBinding: "p", wantType: QueryTypeObject},
		{name: "type named as", input: "type:as as $a", wantBinding: "a", wantType: QueryTypeObject},
		{name: "unbound root", input: "type:project .status==active", wantBinding: "", wantType: QueryTypeObject},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			q, err := Parse(tt.input)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tt.input, err)
			}
			if q.Binding != tt.wantBinding {
				t.Errorf("Binding = %q, want %q", q.Binding, tt.wantBinding)
			}
			if q.Type != tt.wantType {
				t.Errorf("Type = %v, want %v", q.Type, tt.wantType)
			}
		})
	}
}

func TestParseNestedBindingDeclaration(t *testing.T) {
	t.Parallel()

	q, err := Parse("type:project as $p contains(trait:todo as $t at(ref to($p)))")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	contains, ok := q.Predicate.(*ContainsPredicate)
	if !ok {
		t.Fatalf("got %T, want ContainsPredicate", q.Predicate)
	}
	if contains.SubQuery == nil || contains.SubQuery.Binding != "t" {
		t.Fatalf("nested binding = %#v, want $t", contains.SubQuery)
	}
	at, ok := contains.SubQuery.Predicate.(*AtPredicate)
	if !ok || at.SubQuery == nil || at.SubQuery.Type != QueryTypeRef {
		t.Fatalf("nested predicate = %#v, want at(ref to($p))", contains.SubQuery.Predicate)
	}
	to, ok := at.SubQuery.Predicate.(*ToPredicate)
	if !ok || to.TargetVar != "p" {
		t.Fatalf("nested to() = %#v, want to($p)", at.SubQuery.Predicate)
	}
}

func TestParseBindingTargets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		check func(Predicate) string
	}{
		{"in", "trait:todo as $t in($t)", func(p Predicate) string { return p.(*InPredicate).TargetVar }},
		{"within", "trait:todo as $t within($t)", func(p Predicate) string { return p.(*WithinPredicate).TargetVar }},
		{"has", "section as $s has($s)", func(p Predicate) string { return p.(*HasPredicate).TargetVar }},
		{"contains", "section as $s contains($s)", func(p Predicate) string { return p.(*ContainsPredicate).TargetVar }},
		{"to", "type:project as $p contains(ref to($p))", func(p Predicate) string {
			return p.(*ContainsPredicate).SubQuery.Predicate.(*ToPredicate).TargetVar
		}},
		{"from", "type:project as $p referenced(ref from($p))", func(p Predicate) string {
			return p.(*ReferencedPredicate).SubQuery.Predicate.(*FromPredicate).TargetVar
		}},
		{"at", "trait:due as $d at($d)", func(p Predicate) string { return p.(*AtPredicate).TargetVar }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			q, err := Parse(tt.input)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tt.input, err)
			}
			if got := tt.check(q.Predicate); got == "" {
				t.Fatalf("TargetVar is empty for %q", tt.input)
			}
		})
	}
}

func TestParseBindingErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "binding after predicate", input: "type:project .status==active as $p", wantErr: "must come immediately after the query root"},
		{name: "as without binding", input: "type:project as p", wantErr: "expected a binding name such as $p after 'as'"},
		{name: "as at end", input: "type:project as", wantErr: "expected a binding name such as $p after 'as'"},
		{name: "as binds a path", input: "type:project as $p.status", wantErr: "'as' binds a name"},
		{name: "uppercase name", input: "type:project as $P", wantErr: "invalid binding name '$P'"},
		{name: "hyphenated name", input: "type:project as $p-1", wantErr: "invalid binding name '$p-1'"},
		{name: "leading digit", input: "type:project as $1p", wantErr: "invalid binding name '$1p'"},
		{name: "bare dollar", input: "type:project contains(ref to($))", wantErr: "$ must be followed by a binding name"},
		{name: "field path as target", input: "type:project as $p contains(ref to($p.company))", wantErr: "must be a bare binding"},
		{name: "field path as within target", input: "trait:todo as $t within($t.value)", wantErr: "must be a bare binding"},
		{name: "exists on bare binding", input: "type:project as $p exists($p)", wantErr: "not a bare binding"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse(tt.input)
			if err == nil {
				t.Fatalf("Parse(%q) succeeded, want error containing %q", tt.input, tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Parse(%q) error = %v, want %q", tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestParseThisIsAnOrdinaryWord(t *testing.T) {
	t.Parallel()

	// After the move to named bindings, `this` has no special meaning: in a
	// target position it is a literal target, and as a comparison value it
	// is a literal string.
	q, err := Parse("trait:todo within(this)")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	within := q.Predicate.(*WithinPredicate)
	if within.Target != "this" || within.TargetVar != "" {
		t.Fatalf("within = %#v, want literal target this", within)
	}

	if _, err := Parse("type:task this.owner==ada"); err == nil {
		t.Fatal("expected this.owner to be rejected as an unexpected identifier")
	}
}
