package query

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
)

// bindingRowIDs runs a validated query and returns the sorted IDs of every
// object, trait, and section row.
func bindingRowIDs(t *testing.T, e *Executor, qstr string) []string {
	t.Helper()
	q, err := Parse(qstr)
	if err != nil {
		t.Fatalf("Parse(%q): %v", qstr, err)
	}
	if err := NewValidator(e.schema).Validate(q); err != nil {
		t.Fatalf("Validate(%q): %v", qstr, err)
	}
	run, err := e.Run(q, RunRequest{})
	if err != nil {
		t.Fatalf("Run(%q): %v", qstr, err)
	}
	var ids []string
	for _, obj := range run.Objects {
		ids = append(ids, obj.ID)
	}
	for _, tr := range run.Traits {
		ids = append(ids, tr.ID)
	}
	for _, sec := range run.Sections {
		ids = append(ids, sec.ID)
	}
	sort.Strings(ids)
	return ids
}

func TestBindingTargets(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	e := NewExecutor(db)

	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{
			name:  "in section binding",
			query: "section as $s has(trait:due in($s))",
			want:  []string{"daily/2025-02-01#standup"},
		},
		{
			name:  "within section binding",
			query: "section as $s contains(trait:todo within($s))",
			want:  []string{"projects/mobile#tasks", "projects/website#tasks"},
		},
		{
			name:  "within object binding",
			query: "type:project as $p contains(trait:todo within($p))",
			want:  []string{"projects/mobile", "projects/website"},
		},
		{
			name:  "has trait binding",
			query: "trait:due as $d in(section has($d))",
			want:  []string{"trait2"},
		},
		{
			name:  "has section binding",
			query: "section as $c in(section has($c))",
			want:  []string{"projects/website#implementation", "projects/website#verification"},
		},
		{
			name:  "contains trait binding",
			query: "trait:todo as $t within(type:project contains($t))",
			want:  []string{"trait5", "trait7", "trait8"},
		},
		{
			name:  "contains section binding",
			query: "section as $c within(section .title==Tasks contains($c))",
			want:  []string{"projects/website#implementation", "projects/website#verification"},
		},
		{
			name:  "at trait binding",
			query: "trait:todo as $t in(section has(trait:priority at($t)))",
			want:  []string{"trait5"},
		},
		{
			name:  "at binding never matches the bound trait itself",
			query: "trait:todo as $t at(trait:todo at($t))",
			want:  nil,
		},
		{
			name:  "refs object binding",
			query: "type:project as $p referenced(ref from(section contains(ref to($p))))",
			want:  []string{"projects/mobile", "projects/website"},
		},
		{
			name:  "refd object binding",
			query: "type:project as $p contains(ref to(type:person referenced(ref from($p))))",
			want:  []string{"projects/website"},
		},
		{
			name:  "refd section binding",
			query: "section as $s contains(ref to(type:person referenced(ref from($s))))",
			want:  []string{"daily/2025-02-01#planning", "daily/2025-02-01#standup"},
		},
		{
			name:  "negated binding target",
			query: "section as $s contains(ref to(type:project !referenced(ref from($s))))",
			want:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bindingRowIDs(t, e, tt.query); !slices.Equal(got, tt.want) {
				t.Errorf("%s\n got %v\nwant %v", tt.query, got, tt.want)
			}
		})
	}
}

// A binding reaches any enclosing query, not only the immediate one. The
// fixture adds a second section with a todo and a priority on different
// lines, so the uncorrelated form over-matches.
func TestBindingCorrelatesAcrossLevels(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	_, err := db.Exec(`
		INSERT INTO traits (id, file_path, parent_object_id, trait_type, value, content, line_number) VALUES
			('trait12', 'projects/mobile.md', 'projects/mobile#tasks', 'priority', 'low', 'Ship beta', 40),
			('trait13', 'projects/mobile.md', 'projects/mobile#tasks', 'todo', 'todo', 'Ship beta', 40);
	`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)

	correlated := bindingRowIDs(t, e, "trait:todo as $t within(section contains(trait:priority at($t)))")
	if want := []string{"trait13", "trait5"}; !slices.Equal(correlated, want) {
		t.Fatalf("correlated: got %v, want %v", correlated, want)
	}
	uncorrelated := bindingRowIDs(t, e, "trait:todo within(section contains(trait:priority at(trait:todo)))")
	if want := []string{"trait13", "trait5", "trait7", "trait8"}; !slices.Equal(uncorrelated, want) {
		t.Fatalf("uncorrelated: got %v, want %v", uncorrelated, want)
	}
}

func TestLinkBindingFieldPath(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	e := NewExecutor(db)

	count := func(qstr string) int {
		t.Helper()
		q, err := Parse(qstr)
		if err != nil {
			t.Fatalf("Parse(%q): %v", qstr, err)
		}
		if err := NewValidator(nil).Validate(q); err != nil {
			t.Fatalf("Validate(%q): %v", qstr, err)
		}
		run, err := e.Run(q, RunRequest{CountOnly: true})
		if err != nil {
			t.Fatalf("Run(%q): %v", qstr, err)
		}
		return run.Total
	}

	if got := count("link as $l within(type:project referenced(ref from(section .file_path!=$l.file_path)))"); got != 8 {
		t.Errorf("links in projects referenced from another file: got %d, want 8", got)
	}
	if got := count("link as $l within(type:project referenced(ref from(section .file_path==$l.file_path)))"); got != 0 {
		t.Errorf("links in projects referenced from the same file: got %d, want 0", got)
	}
}

func TestBindingValidationErrors(t *testing.T) {
	t.Parallel()
	v := NewValidator(nil)

	tests := []struct {
		query   string
		wantErr string
	}{
		{"type:project contains(ref to($p))", "$p is not bound by an enclosing query"},
		{"type:project .status==$p.status", "$p is not bound by an enclosing query"},
		{"type:project as $p contains(section as $p)", "$p is already bound by an enclosing query"},
		{"type:project contains(trait:todo as $t) referenced(ref from(type:task .owner==$t))", "$t is not bound by an enclosing query"},
		{"trait:todo as $t within($t)", "within($t) requires an object or section binding, but $t is a trait"},
		{"trait:todo as $t in($t)", "in($t) requires an object or section binding, but $t is a trait"},
		{"type:project as $p contains($p)", "contains($p) requires a section, trait, ref or link binding, but $p is a object"},
		{"type:project as $p has(section has($p))", "has($p) requires a section, trait, ref or link binding"},
		{"section as $s contains(trait:todo at($s))", "at($s) requires a trait, ref or link binding, but $s is a section"},
		{"trait:todo as $t at(ref to(type:project referenced(ref from($t))))", "from($t) requires an object or section binding, but $t is a trait"},
		{"type:project as $p contains(trait:todo at(ref to($p) as $d))", "must come immediately after the query root"},
		{"link as $l within($l)", "within($l) requires an object or section binding, but $l is a link"},
		{"trait:todo as $t at(ref to(type:project referenced(ref from(type:project .owner==$t))))", "$t is a trait binding and cannot be compared by identity"},
		{"type:project as $p referenced(ref from(type:task .owner>$p))", "binding identity supports only == and !="},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			q, err := Parse(tt.query)
			if err != nil {
				if strings.Contains(err.Error(), tt.wantErr) {
					return
				}
				t.Fatalf("Parse(%q): %v", tt.query, err)
			}
			err = v.Validate(q)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("Validate(%q) = %v, want ValidationError containing %q", tt.query, err, tt.wantErr)
			}
			if !strings.Contains(ve.Error(), tt.wantErr) {
				t.Fatalf("Validate(%q) = %q, want substring %q", tt.query, ve.Error(), tt.wantErr)
			}
		})
	}
}

func TestUnusedBindingWarnings(t *testing.T) {
	t.Parallel()
	v := NewValidator(nil)

	tests := []struct {
		query string
		want  []string
	}{
		{"type:project as $p", []string{"$p"}},
		{"type:project as $p contains(trait:todo as $t within($p))", []string{"$t"}},
		{"type:project as $p contains(trait:todo within($p))", nil},
		{"type:project .status==active", nil},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			q, err := Parse(tt.query)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if err := v.Validate(q); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			var got []string
			for _, w := range v.Warnings() {
				if w.Code != codes.WarnQueryBindingUnused {
					t.Fatalf("unexpected warning code %q", w.Code)
				}
				got = append(got, w.Ref)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("unused bindings = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUnresolvedTargetWarnings(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	e := NewExecutor(db)

	tests := []struct {
		name        string
		query       string
		req         RunRequest
		wantRefs    []string
		wantMessage string
	}{
		{name: "within unresolved", query: "trait:todo within([[nope/missing]])", wantRefs: []string{"nope/missing"}, wantMessage: "it matches nothing"},
		{name: "in unresolved", query: "trait:todo in(nope/missing)", wantRefs: []string{"nope/missing"}, wantMessage: "it matches nothing"},
		{name: "this is a literal target", query: "trait:todo within(this)", wantRefs: []string{"this"}, wantMessage: "within() target 'this'"},
		{name: "refs unresolved", query: "type:project contains(ref to([[nope/missing]]))", wantRefs: []string{"nope/missing"}, wantMessage: "matching by raw reference text only"},
		{name: "refd unresolved", query: "type:person referenced(ref from([[nope/missing]]))", wantRefs: []string{"nope/missing"}, wantMessage: "it matches nothing"},
		{name: "resolved object target", query: "trait:todo within([[projects/website]])", wantRefs: nil},
		{name: "resolved section target", query: "trait:todo within([[projects/website#tasks]])", wantRefs: nil},
		{name: "deduplicated across page and count", query: "trait:due within([[nope/missing]])", req: RunRequest{Limit: 1}, wantRefs: []string{"nope/missing"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := Parse(tt.query)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			run, err := e.Run(q, tt.req)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			var refs []string
			for _, w := range run.Warnings {
				if w.Code != codes.WarnQueryTargetUnresolved {
					t.Fatalf("unexpected warning code %q", w.Code)
				}
				if tt.wantMessage != "" && !strings.Contains(w.Message, tt.wantMessage) {
					t.Fatalf("message = %q, want substring %q", w.Message, tt.wantMessage)
				}
				refs = append(refs, w.Ref)
			}
			if !slices.Equal(refs, tt.wantRefs) {
				t.Fatalf("warning refs = %v, want %v", refs, tt.wantRefs)
			}
		})
	}
}
