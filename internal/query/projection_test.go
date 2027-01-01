package query

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
)

func mustProjection(t *testing.T, name, queryStr, sel string) Projection {
	t.Helper()
	q, err := Parse(queryStr)
	if err != nil {
		t.Fatalf("Parse(%q): %v", queryStr, err)
	}
	return Projection{Name: name, Query: q, Select: sel}
}

// projectedByRow runs a validated primary query with projections and returns
// each returned row's projected values keyed by row ID.
func projectedByRow(t *testing.T, e *Executor, primary string, req RunRequest, projections ...Projection) map[string]ProjectedValues {
	t.Helper()
	q, err := Parse(primary)
	if err != nil {
		t.Fatalf("Parse(%q): %v", primary, err)
	}
	if err := NewValidator(e.schema).ValidateWithProjections(q, projections); err != nil {
		t.Fatalf("ValidateWithProjections: %v", err)
	}
	req.Projections = projections
	run, err := e.Run(q, req)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(run.Projected) != run.Returned {
		t.Fatalf("len(Projected) = %d, want %d returned rows", len(run.Projected), run.Returned)
	}
	ids := make([]string, 0, run.Returned)
	for _, r := range run.Objects {
		ids = append(ids, r.ID)
	}
	for _, r := range run.Traits {
		ids = append(ids, r.ID)
	}
	for _, r := range run.Sections {
		ids = append(ids, r.ID)
	}
	for _, r := range run.Links {
		ids = append(ids, r.FilePath+":"+r.RawTarget)
	}
	out := make(map[string]ProjectedValues, len(ids))
	for i, id := range ids {
		out[id] = run.Projected[i]
	}
	return out
}

func TestProjectionTraitsAtBoundTrait(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	// trait12 shares trait5's line number in another file; trait13 sits on the
	// line next to trait7; trait14 is a second priority on trait5's line.
	_, err := db.Exec(`
		INSERT INTO traits (id, file_path, parent_object_id, trait_type, value, content, line_number) VALUES
			('trait12', 'projects/mobile.md', 'projects/mobile#tasks', 'priority', 'other-file', 'x', 25),
			('trait13', 'projects/mobile.md', 'projects/mobile#tasks', 'priority', 'adjacent', 'x', 21),
			('trait14', 'projects/website.md', 'projects/website#tasks', 'priority', 'low', 'Build landing page', 25);
	`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)

	got := projectedByRow(t, e, "trait:todo as $t", RunRequest{},
		mustProjection(t, "priority", "trait:priority at($t)", "value"),
		mustProjection(t, "due", "trait:due at($t)", "value"),
	)
	want := map[string]ProjectedValues{
		"trait5": {"priority": {"high", "low"}, "due": {}},
		"trait7": {"priority": {}, "due": {}},
		"trait8": {"priority": {}, "due": {}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("projected = %#v\nwant %#v", got, want)
	}
}

func TestProjectionAcrossRoots(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	e := NewExecutor(db)

	tests := []struct {
		name    string
		primary string
		proj    Projection
		want    map[string]ProjectedValues
	}{
		{
			name:    "object primary, trait projection within the object",
			primary: "type:project as $p",
			proj:    mustProjection(t, "todos", "trait:todo within($p)", "value"),
			want: map[string]ProjectedValues{
				"projects/website": {"todos": {"todo"}},
				"projects/mobile":  {"todos": {"done", "todo"}},
			},
		},
		{
			name:    "object primary, section projection selecting a field",
			primary: "type:project as $p .status==active",
			proj:    mustProjection(t, "sections", "section within($p) .level==2", "title"),
			want: map[string]ProjectedValues{
				"projects/website": {"sections": {"Tasks", "Design"}},
			},
		},
		{
			name:    "section primary, object projection",
			primary: "section as $s .file_path==\"projects/mobile.md\"",
			proj:    mustProjection(t, "status", "type:project contains($s)", "status"),
			want: map[string]ProjectedValues{
				"projects/mobile#tasks": {"status": {"paused"}},
			},
		},
		{
			name:    "object primary, objects that reference it",
			primary: "type:person as $p",
			proj:    mustProjection(t, "projects", "type:project contains(ref to($p))", "priority"),
			want: map[string]ProjectedValues{
				"people/freya": {"projects": {"high"}},
				"people/loki":  {"projects": {}},
			},
		},
		{
			name:    "link primary, field path correlation",
			primary: "link as $l .ext==pdf .file_path==\"projects/mobile.md\"",
			proj:    mustProjection(t, "sections", "section .file_path==$l.file_path", "slug"),
			want: map[string]ProjectedValues{
				"projects/mobile.md:../assets/spec.pdf": {"sections": {"tasks"}},
				"projects/mobile.md:../manual.pdf":      {"sections": {"tasks"}},
			},
		},
		{
			name:    "link projection selecting a boolean",
			primary: "type:project as $p .status==paused",
			proj:    mustProjection(t, "images", "link within($p)", "is_image"),
			want: map[string]ProjectedValues{
				"projects/mobile": {"images": {false, false}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := projectedByRow(t, e, tt.primary, RunRequest{}, tt.proj)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("projected = %#v\nwant %#v", got, tt.want)
			}
		})
	}
}

func TestProjectionFollowsPagination(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	e := NewExecutor(db)

	q, err := Parse("type:project as $p sort(.status)")
	if err != nil {
		t.Fatal(err)
	}
	proj := mustProjection(t, "todos", "trait:todo within($p)", "value")
	run, err := e.Run(q, RunRequest{Limit: 1, Offset: 1, Projections: []Projection{proj}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Total != 2 || run.Returned != 1 || run.Objects[0].ID != "projects/mobile" {
		t.Fatalf("page = total %d returned %d rows %v", run.Total, run.Returned, run.Objects)
	}
	if got := run.Projected[0]["todos"]; !reflect.DeepEqual(got, []any{"done", "todo"}) {
		t.Fatalf("todos = %#v", got)
	}

	if _, err := e.Run(q, RunRequest{CountOnly: true, Projections: []Projection{proj}}); err == nil {
		t.Fatal("expected count-only with projections to fail")
	}
}

func TestProjectionSelectsTypedObjectValues(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	_, err := db.Exec(`
		INSERT INTO objects (id, file_path, type, fields, line_start) VALUES
			('tasks/a', 'tasks/a.md', 'task', '{"project":"projects/website","points":3,"tags":["x","y"],"done":true}', 1),
			('tasks/b', 'tasks/b.md', 'task', '{"project":"projects/website"}', 1);
	`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)

	got := projectedByRow(t, e, "type:project as $p .status==active", RunRequest{},
		mustProjection(t, "points", "type:task .project==$p", "points"),
		mustProjection(t, "tags", "type:task .project==$p", "tags"),
		mustProjection(t, "done", "type:task .project==$p", "done"),
	)
	want := ProjectedValues{
		"points": {float64(3)},
		"tags":   {[]any{"x", "y"}},
		"done":   {true},
	}
	if !reflect.DeepEqual(got["projects/website"], want) {
		t.Fatalf("projected = %#v\nwant %#v", got["projects/website"], want)
	}
}

func TestProjectionValidation(t *testing.T) {
	t.Parallel()
	v := NewValidator(nil)

	tests := []struct {
		name    string
		primary string
		proj    Projection
		wantErr string
	}{
		{"primary must bind", "trait:todo", mustProjection(t, "due", "trait:due at($t)", "value"), "projection 'due': the primary query must declare a binding"},
		{"uncorrelated", "trait:todo as $t", mustProjection(t, "due", "trait:due", "value"), "projection 'due': query must use $t"},
		{"unbound name", "trait:todo as $t", mustProjection(t, "due", "trait:due at($x)", "value"), "projection 'due': $x is not bound"},
		{"wrong binding kind", "type:project as $p", mustProjection(t, "due", "trait:due at($p)", "value"), "projection 'due': at($p) requires a trait, ref or link binding"},
		{"rebinding", "trait:todo as $t", mustProjection(t, "due", "trait:due as $t", "value"), "projection 'due': $t is already bound"},
		{"select required", "trait:todo as $t", mustProjection(t, "due", "trait:due at($t)", ""), "projection 'due': select is required"},
		{"select path", "type:task as $t", mustProjection(t, "st", "type:project referenced(ref from($t))", "company.tier"), "select must be a bare field name"},
		{"trait selects value only", "trait:todo as $t", mustProjection(t, "due", "trait:due at($t)", "content"), "trait projections can only select value"},
		{"unknown section field", "type:project as $p", mustProjection(t, "s", "section within($p)", "nope"), "section has no field 'nope'"},
		{"unknown link field", "type:project as $p", mustProjection(t, "l", "link within($p)", "nope"), "projection 'l'"},
		{"sort rejected", "trait:todo as $t", mustProjection(t, "due", "trait:due at($t) sort(.value)", "value"), "sort() is not supported in projection queries"},
		{"invalid name", "trait:todo as $t", mustProjection(t, "bad name", "trait:due at($t)", "value"), "invalid projection name 'bad name'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := Parse(tt.primary)
			if err != nil {
				t.Fatal(err)
			}
			err = v.ValidateWithProjections(q, []Projection{tt.proj})
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v, want ValidationError containing %q", err, tt.wantErr)
			}
			if !strings.Contains(ve.Message, tt.wantErr) {
				t.Fatalf("message = %q, want substring %q", ve.Message, tt.wantErr)
			}
		})
	}
}

func TestProjectionBindingUseSuppressesUnusedWarning(t *testing.T) {
	t.Parallel()
	v := NewValidator(nil)
	q, err := Parse("trait:todo as $t")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.ValidateWithProjections(q, []Projection{mustProjection(t, "due", "trait:due at($t)", "value")}); err != nil {
		t.Fatal(err)
	}
	if w := v.Warnings(); len(w) != 0 {
		t.Fatalf("warnings = %v, want none", w)
	}

	if err := v.ValidateWithProjections(q, []Projection{mustProjection(t, "due", "trait:due as $d at($t)", "value")}); err != nil {
		t.Fatal(err)
	}
	if w := v.Warnings(); len(w) != 1 || w[0].Code != codes.WarnQueryBindingUnused || w[0].Ref != "$d" {
		t.Fatalf("warnings = %v, want unused $d", w)
	}
}

// Text comparisons between a candidate and the primary row go through a value
// lookup when no other predicate relates the two.
func TestProjectionTextComparison(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO objects (id, file_path, type, fields, line_start) VALUES
			('task/a', 'task/a.md', 'task', '{"area":"Active","size":3}', 1),
			('task/b', 'task/b.md', 'task', '{"area":"ACTIVE","size":"3"}', 1),
			('task/c', 'task/c.md', 'task', '{"area":"paused"}', 1),
			('task/d', 'task/d.md', 'task', '{}', 1);
		INSERT INTO refs (source_id, target_id, target_raw, file_path, line_number) VALUES
			('daily/2025-02-01', 'task/a', 'task/a', 'daily/2025-02-01.md', 2),
			('daily/2025-02-01', 'task/b', 'task/b', 'daily/2025-02-01.md', 2),
			('daily/2025-02-01', 'task/c', 'task/c', 'daily/2025-02-01.md', 2);
	`); err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)

	tests := []struct {
		name       string
		query      string
		wantLookup bool
		website    []any // status active
		mobile     []any // status paused
	}{
		{"ignores case", "type:task .area==$p.status", true, []any{"Active", "ACTIVE"}, []any{"paused"}},
		{"either side", "type:task $p.status==.area", true, []any{"Active", "ACTIVE"}, []any{"paused"}},
		{"through a candidate binding", "type:task as $q $q.area==$p.status", true, []any{"Active", "ACTIVE"}, []any{"paused"}},
		{"with a literal filter", "type:task .area==$p.status .size==3", true, []any{"Active", "ACTIVE"}, []any{}},
		{"not equal", "type:task .area!=$p.status", false, []any{"paused"}, []any{"Active", "ACTIVE"}},
		{"under or", "type:task (.area==$p.status | .area==paused)", false, []any{"Active", "ACTIVE", "paused"}, []any{"paused"}},
		{"under not", "type:task !(.area==$p.status)", false, []any{"paused"}, []any{"Active", "ACTIVE"}},
		{"nested in a negated relation", "type:task as $q !referenced(ref from(type:date $q.area==$p.status))", false, []any{"paused"}, []any{"Active", "ACTIVE"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := projectedByRow(t, e, "type:project as $p", RunRequest{}, mustProjection(t, "areas", tt.query, "area"))
			want := map[string]ProjectedValues{"projects/website": {"areas": tt.website}, "projects/mobile": {"areas": tt.mobile}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("projected = %#v\nwant %#v", got, want)
			}
			if got := usesValueLookup(t, e, "type:project as $p", tt.query); got != tt.wantLookup {
				t.Errorf("uses value lookup = %v, want %v", got, tt.wantLookup)
			}
		})
	}

	// A relation that is already an indexed lookup makes this one unnecessary.
	if usesValueLookup(t, e, "type:project as $p", "section within($p) .slug==$p.status") {
		t.Error("value lookup used although within($p) already finds the candidates")
	}
}

func usesValueLookup(t *testing.T, e *Executor, primary, query string) bool {
	t.Helper()
	p, err := Parse(primary)
	if err != nil {
		t.Fatal(err)
	}
	scoped := e.withExecutionNow()
	sqlStr, _, _, err := scoped.buildProjectionSQL(p, mustProjection(t, "x", query, "slug"), []any{"projects/website"})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(sqlStr, "candidate_values")
}
