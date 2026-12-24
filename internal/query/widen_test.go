package query

import (
	"reflect"
	"testing"
)

func TestWidenDirectScope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		query  string
		want   []string // scope predicates in the widened query, in walk order
		wantW  Widening
		parsed []string // scope predicates in the original query, to check it is unchanged
	}{
		{
			name:   "has becomes contains",
			query:  "type:project has(trait:todo)",
			want:   []string{"contains"},
			wantW:  Widening{Has: true},
			parsed: []string{"has"},
		},
		{
			name:   "in becomes within",
			query:  "trait:todo in(type:project)",
			want:   []string{"within"},
			wantW:  Widening{In: true},
			parsed: []string{"in"},
		},
		{
			name:   "in with a literal target keeps the target",
			query:  "trait:todo in([[project/web]])",
			want:   []string{"within"},
			wantW:  Widening{In: true},
			parsed: []string{"in"},
		},
		{
			name:   "recursive forms are unchanged",
			query:  "type:project contains(trait:todo)",
			want:   []string{"contains"},
			parsed: []string{"contains"},
		},
		{
			name:   "no scope predicates",
			query:  "type:project .status==active",
			want:   nil,
			parsed: nil,
		},
		{
			name:   "negated has is left alone",
			query:  "type:project !has(trait:todo)",
			want:   []string{"has"},
			parsed: []string{"has"},
		},
		{
			name:   "has under a negated group is left alone",
			query:  "type:project !(has(trait:todo) | .status==done)",
			want:   []string{"has"},
			parsed: []string{"has"},
		},
		{
			name:   "double negation is positive",
			query:  "type:project !(!has(trait:todo))",
			want:   []string{"contains"},
			wantW:  Widening{Has: true},
			parsed: []string{"has"},
		},
		{
			name:   "has inside or is widened",
			query:  "type:project (has(trait:todo) | .status==done)",
			want:   []string{"contains"},
			wantW:  Widening{Has: true},
			parsed: []string{"has"},
		},
		{
			name:   "nested in a positive subquery",
			query:  "type:person refd(type:project has(trait:todo))",
			want:   []string{"contains"},
			wantW:  Widening{Has: true},
			parsed: []string{"has"},
		},
		{
			name:   "nested in a negated subquery",
			query:  "type:person !refd(type:project has(trait:todo))",
			want:   []string{"has"},
			parsed: []string{"has"},
		},
		{
			name:   "negated has with a has inside widens only the inner one",
			query:  "type:project !has(section !has(trait:todo))",
			want:   []string{"has", "contains"},
			wantW:  Widening{Has: true},
			parsed: []string{"has", "has"},
		},
		{
			name:   "both kinds",
			query:  "section in(type:project) has(trait:todo)",
			want:   []string{"within", "contains"},
			wantW:  Widening{Has: true, In: true},
			parsed: []string{"in", "has"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			q, err := Parse(tt.query)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tt.query, err)
			}
			widened, w := WidenDirectScope(q)
			if w != tt.wantW {
				t.Errorf("Widening = %+v, want %+v", w, tt.wantW)
			}
			if got := scopePredicates(widened); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("widened scope predicates = %v, want %v", got, tt.want)
			}
			if got := scopePredicates(q); !reflect.DeepEqual(got, tt.parsed) {
				t.Errorf("original modified: scope predicates = %v, want %v", got, tt.parsed)
			}
			if w.Changed() {
				if err := NewValidator(nil).Validate(widened); err != nil {
					t.Errorf("widened query is invalid: %v", err)
				}
			}
		})
	}
}

func TestWidenDirectScopeKeepsArguments(t *testing.T) {
	t.Parallel()
	q, err := Parse("trait:todo as $t in([[project/web]]) in($t)")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	widened, _ := WidenDirectScope(q)
	group, ok := widened.Predicate.(*GroupPredicate)
	if !ok || len(group.Predicates) != 2 {
		t.Fatalf("widened predicate = %#v, want a group of two", widened.Predicate)
	}
	literal, ok := group.Predicates[0].(*WithinPredicate)
	if !ok || literal.Target != "project/web" {
		t.Fatalf("first predicate = %#v, want within(project/web)", group.Predicates[0])
	}
	bound, ok := group.Predicates[1].(*WithinPredicate)
	if !ok || bound.TargetVar != "t" {
		t.Fatalf("second predicate = %#v, want within($t)", group.Predicates[1])
	}
}

// scopePredicates lists has/contains/in/within predicates in walk order.
func scopePredicates(q *Query) []string {
	var out []string
	var walkQuery func(*Query)
	var walk func(Predicate)
	walkQuery = func(q *Query) {
		if q != nil && q.Predicate != nil {
			walk(q.Predicate)
		}
	}
	walk = func(pred Predicate) {
		switch p := pred.(type) {
		case *HasPredicate:
			out = append(out, "has")
			walkQuery(p.SubQuery)
		case *ContainsPredicate:
			out = append(out, "contains")
			walkQuery(p.SubQuery)
		case *InPredicate:
			out = append(out, "in")
			walkQuery(p.SubQuery)
		case *WithinPredicate:
			out = append(out, "within")
			walkQuery(p.SubQuery)
		case *RefsPredicate:
			walkQuery(p.SubQuery)
		case *RefdPredicate:
			walkQuery(p.SubQuery)
		case *AtPredicate:
			walkQuery(p.SubQuery)
		case *MembershipPredicate:
			walkQuery(p.SubQuery)
		case *NotPredicate:
			walk(p.Inner)
		case *OrPredicate:
			for _, child := range p.Predicates {
				walk(child)
			}
		case *GroupPredicate:
			for _, child := range p.Predicates {
				walk(child)
			}
		case *ArrayQuantifierPredicate:
			walk(p.ElementPred)
		}
	}
	walkQuery(q)
	return out
}
