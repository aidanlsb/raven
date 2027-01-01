package query

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/indexschema"
	"github.com/aidanlsb/raven/internal/schema"
)

func membershipSchema() *schema.Schema {
	sch := schema.New()
	sch.Types["person"] = &schema.TypeDefinition{Fields: map[string]*schema.FieldDefinition{
		"team":   {Type: schema.FieldTypeString},
		"status": {Type: schema.FieldTypeString},
	}}
	sch.Types["project"] = &schema.TypeDefinition{Fields: map[string]*schema.FieldDefinition{
		"id":     {Type: schema.FieldTypeString},
		"status": {Type: schema.FieldTypeString},
		"owner":  {Type: schema.FieldTypeRef, Target: "person"},
	}}
	sch.Types["issue"] = &schema.TypeDefinition{Fields: map[string]*schema.FieldDefinition{
		"status":  {Type: schema.FieldTypeString},
		"project": {Type: schema.FieldTypeRef, Target: "project"},
	}}
	sch.Types["doc"] = &schema.TypeDefinition{Fields: map[string]*schema.FieldDefinition{
		"title":     {Type: schema.FieldTypeString},
		"project":   {Type: schema.FieldTypeRef, Target: "project"},
		"reviewers": {Type: schema.FieldTypeRefArray, Target: "person"},
		"anything":  {Type: schema.FieldTypeRef},
	}}
	sch.Types["meeting"] = &schema.TypeDefinition{Fields: map[string]*schema.FieldDefinition{
		"team": {Type: schema.FieldTypeString},
		"with": {Type: schema.FieldTypeRefArray, Target: "person"},
		"tags": {Type: schema.FieldTypeStringArray},
	}}
	sch.Traits["project"] = &schema.TraitDefinition{Type: schema.FieldTypeRef}
	sch.Traits["reviewers"] = &schema.TraitDefinition{Type: schema.FieldTypeRefArray}
	sch.Traits["label"] = &schema.TraitDefinition{Type: schema.FieldTypeString}
	return sch
}

// Two projects: A is active with two open issues, one of which mentions B.
// B is paused with one closed issue. Documents are assigned to A, to B
// (while mentioning A), to nothing, to a missing target and to an
// ambiguous one. Trait lines mention a second project next to their value.
func setupMembershipDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(indexschema.SchemaSQL); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		INSERT INTO objects (id, file_path, type, fields, line_start) VALUES
			('person/ada', 'person/ada.md', 'person', '{"team":"eng","status":"active"}', 1),
			('person/bob', 'person/bob.md', 'person', '{"team":"ops","status":"inactive"}', 1),
			('project/a', 'project/a.md', 'project', '{"id":"A-1","status":"active","owner":"person/ada"}', 1),
			('project/b', 'project/b.md', 'project', '{"id":"B-1","status":"paused","owner":"person/bob"}', 1),
			('issue/a1', 'issue/a1.md', 'issue', '{"status":"open","project":"project/a"}', 1),
			('issue/a2', 'issue/a2.md', 'issue', '{"status":"open","project":"project/a"}', 1),
			('issue/b1', 'issue/b1.md', 'issue', '{"status":"closed","project":"project/b"}', 1),
			('doc/on-a', 'doc/on-a.md', 'doc', '{"title":"A","project":"project/a","reviewers":["person/ada"]}', 1),
			('doc/on-b', 'doc/on-b.md', 'doc', '{"title":"B","project":"project/b"}', 1),
			('doc/none', 'doc/none.md', 'doc', '{"title":"None"}', 1),
			('doc/ghost', 'doc/ghost.md', 'doc', '{"title":"Ghost","project":"ghost"}', 1),
			('doc/amb', 'doc/amb.md', 'doc', '{"title":"Ambiguous","project":"dup"}', 1),
			('meeting/m1', 'meeting/m1.md', 'meeting', '{"team":"eng","with":["person/ada","person/bob"]}', 1),
			('meeting/m2', 'meeting/m2.md', 'meeting', '{"team":"eng","with":["person/bob"]}', 1),
			('meeting/m3', 'meeting/m3.md', 'meeting', '{"team":"eng","with":[]}', 1),
			('meeting/m4', 'meeting/m4.md', 'meeting', '{"team":"ops","with":["person/ada","ghost"]}', 1),
			('note', 'note.md', 'page', '{}', 1);

		INSERT INTO traits (id, file_path, parent_object_id, trait_type, value, content, line_number) VALUES
			('t-b', 'note.md', 'note', 'project', 'project/b', 'see project a', 5),
			('t-a', 'note.md', 'note', 'project', 'a', 'see project b', 6),
			('t-mixed', 'note.md', 'note', 'reviewers', '["person/ada","bob"]', '', 7),
			('t-ada', 'note.md', 'note', 'reviewers', '["person/ada"]', '', 8),
			('t-label', 'note.md', 'note', 'label', 'project/a', '', 9);

		INSERT INTO refs (source_id, field_name, target_id, target_raw, resolution_status, file_path, line_number) VALUES
			('project/a', 'owner', 'person/ada', 'person/ada', 'resolved', 'project/a.md', 1),
			('project/b', 'owner', 'person/bob', 'person/bob', 'resolved', 'project/b.md', 1),
			('issue/a1', 'project', 'project/a', 'project/a', 'resolved', 'issue/a1.md', 1),
			('issue/a2', 'project', 'project/a', 'project/a', 'resolved', 'issue/a2.md', 1),
			('issue/a2', NULL, 'project/b', 'project/b', 'resolved', 'issue/a2.md', 6),
			('issue/b1', 'project', 'project/b', 'project/b', 'resolved', 'issue/b1.md', 1),
			('doc/on-a', 'project', 'project/a', 'project/a', 'resolved', 'doc/on-a.md', 1),
			('doc/on-a', 'reviewers', 'person/ada', 'person/ada', 'resolved', 'doc/on-a.md', 1),
			('doc/on-b', 'project', 'project/b', 'project/b', 'resolved', 'doc/on-b.md', 1),
			('doc/on-b', NULL, 'project/a', 'project/a', 'resolved', 'doc/on-b.md', 6),
			('doc/ghost', 'project', NULL, 'ghost', 'missing', 'doc/ghost.md', 1),
			('doc/amb', 'project', NULL, 'dup', 'ambiguous', 'doc/amb.md', 1),
			('meeting/m1', 'with', 'person/ada', 'person/ada', 'resolved', 'meeting/m1.md', 1),
			('meeting/m1', 'with', 'person/bob', 'person/bob', 'resolved', 'meeting/m1.md', 1),
			('meeting/m2', 'with', 'person/bob', 'person/bob', 'resolved', 'meeting/m2.md', 1),
			('meeting/m4', 'with', 'person/ada', 'person/ada', 'resolved', 'meeting/m4.md', 1),
			('meeting/m4', 'with', NULL, 'ghost', 'missing', 'meeting/m4.md', 1),
			('note', 'project', 'project/b', 'project/b', 'resolved', 'note.md', 5),
			('note', NULL, 'project/a', 'project/a', 'resolved', 'note.md', 5),
			('note', 'project', 'project/a', 'a', 'resolved', 'note.md', 6),
			('note', NULL, 'project/b', 'project/b', 'resolved', 'note.md', 6),
			('note', 'reviewers', 'person/ada', 'person/ada', 'resolved', 'note.md', 7),
			('note', 'reviewers', 'person/bob', 'bob', 'resolved', 'note.md', 7),
			('note', 'reviewers', 'person/ada', 'person/ada', 'resolved', 'note.md', 8),
			('note', NULL, 'project/a', 'project/a', 'resolved', 'note.md', 9);
	`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestMembershipQueries(t *testing.T) {
	t.Parallel()
	e := NewExecutor(setupMembershipDB(t))
	e.SetSchema(membershipSchema())

	for _, tc := range []struct {
		q    string
		want []string
	}{
		// The motivating query. Body mentions of A or B never qualify.
		{"type:doc oneof(.project, type:project as $p referenced(ref from(type:issue .project==$p .status==open)))", []string{"doc/on-a"}},
		{"type:doc oneof(.project, type:project referenced(ref from(type:issue .status==open)))", []string{"doc/on-a", "doc/on-b"}},
		{"type:doc oneof(.project, type:project .status==active)", []string{"doc/on-a"}},
		{"type:doc oneof(.project, type:project .status==gone)", nil},
		{"type:doc oneof(.project, type:project)", []string{"doc/on-a", "doc/on-b"}},

		// Negation covers missing, unresolved and ambiguous references.
		{"type:doc !oneof(.project, type:project .status==active)", []string{"doc/amb", "doc/ghost", "doc/none", "doc/on-b"}},
		{"type:doc exists(.project) !oneof(.project, type:project .status==active)", []string{"doc/amb", "doc/ghost", "doc/on-b"}},

		// Nested paths, this paths and user-defined .id fields.
		{"type:doc oneof(.project.owner, type:person .team==eng)", []string{"doc/on-a"}},
		{"type:doc oneof(.project, type:project .id==A-1)", []string{"doc/on-a"}},
		{"type:doc oneof(.project, type:project oneof(.owner, type:person .status==active))", []string{"doc/on-a"}},
		{"type:issue as $i oneof(.project, type:project $i.status==closed)", []string{"issue/b1"}},
		{"type:project referenced(ref from(type:doc oneof(.project, type:project .status==active)))", []string{"project/a"}},
		{"type:project as $p referenced(ref from(type:doc oneof($p.owner, type:person .team==eng)))", []string{"project/a"}},

		// Trait values use their own reference, not others on the line.
		{"trait:project oneof(.value, type:project .status==active)", []string{"t-a"}},
		{"trait:project !oneof(.value, type:project .status==active)", []string{"t-b"}},

		// Reference arrays keep quantifier semantics.
		{"type:meeting any(.with, oneof(_, type:person .team==eng))", []string{"meeting/m1", "meeting/m4"}},
		{"type:meeting all(.with, oneof(_, type:person .status==active))", []string{"meeting/m3"}},
		{"type:meeting none(.with, oneof(_, type:person .team==eng))", []string{"meeting/m2", "meeting/m3"}},
		{"type:meeting any(.with, !oneof(_, type:person .team==eng))", []string{"meeting/m1", "meeting/m2", "meeting/m4"}},
		{"type:meeting as $m any(.with, oneof(_, type:person .team==$m.team))", []string{"meeting/m1"}},
		{"type:meeting any(.with, oneof(_, [person/bob]))", []string{"meeting/m1", "meeting/m2"}},
		{"type:meeting any(.with, oneof(_, type:person) .team==ops)", []string{"meeting/m1", "meeting/m2"}},
		{"trait:reviewers all(.value, oneof(_, type:person .status==active))", []string{"t-ada"}},
		{"trait:reviewers any(.value, oneof(_, type:person .team==ops))", []string{"t-mixed"}},

		// The literal list form is unchanged.
		{"type:issue oneof(.status, [open, blocked])", []string{"issue/a1", "issue/a2"}},
		{"type:doc oneof(.project, [project/a, project/b])", []string{"doc/on-a", "doc/on-b"}},
		{"type:doc contains(ref to([[project/a]]))", []string{"doc/on-a", "doc/on-b"}},
	} {
		t.Run(tc.q, func(t *testing.T) {
			if got := queryIDs(t, e, tc.q); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// Each document appears once even when several issues qualify its project.
func TestMembershipReturnsEachSubjectOnce(t *testing.T) {
	t.Parallel()
	e := NewExecutor(setupMembershipDB(t))
	e.SetSchema(membershipSchema())
	q, err := Parse("type:doc oneof(.project, type:project referenced(ref from(type:issue .status==open)))")
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []RunRequest{{}, {CountOnly: true}, {IDsOnly: true}} {
		run, err := e.Run(q, req)
		if err != nil {
			t.Fatal(err)
		}
		if run.Total != 2 {
			t.Fatalf("%+v: total = %d, want 2", req, run.Total)
		}
	}
}

func TestMembershipValidationErrors(t *testing.T) {
	t.Parallel()
	v := NewValidator(membershipSchema())
	for _, tc := range []struct {
		q       string
		wantErr string
	}{
		{"type:doc oneof(.reviewers, type:person)", "any(.reviewers, oneof(_, type:...))"},
		{"type:doc oneof(.title, type:project)", "requires a reference field"},
		{"type:doc oneof(.project, type:person)", "compares references to type:project, got type:person"},
		{"type:doc oneof(.project.owner, type:project)", "compares references to type:person, got type:project"},
		{"type:doc oneof(.project, type:nope)", "unknown type 'nope'"},
		{"type:doc oneof(.project, trait:project)", "requires a type: query"},
		{"type:doc oneof(.project, section .title==A)", "requires a type: query"},
		{"type:doc oneof(.missing, type:project)", "missing"},
		{"type:doc as $d oneof($d, type:project)", "needs a reference to test"},
		{"type:doc oneof($x.project, type:project)", "is not bound by an enclosing query"},
		{"type:doc as $d oneof(.project, type:project .status==$d.nope)", "nope"},
		{"trait:reviewers oneof(.value, type:person)", "any(.value, oneof(_, type:...))"},
		{"trait:label oneof(.value, type:project)", "reference-valued trait"},
		{"section oneof(.title, type:project)", "not valid for section queries"},
		{"link oneof(.ext, type:project)", "not valid for link queries"},
		{"type:meeting any(.tags, oneof(_, type:person))", "requires reference elements"},
		{"type:meeting any(.with, oneof(_, type:project))", "compares references to type:person, got type:project"},
	} {
		t.Run(tc.q, func(t *testing.T) {
			q, err := Parse(tc.q)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			err = v.Validate(q)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate error = %v, want %q", err, tc.wantErr)
			}
		})
	}

	// A reference without a declared target accepts any type query.
	for _, q := range []string{
		"type:doc oneof(.anything, type:person)",
		"trait:project oneof(.value, type:person)",
	} {
		parsed, err := Parse(q)
		if err != nil {
			t.Fatalf("Parse(%q): %v", q, err)
		}
		if err := v.Validate(parsed); err != nil {
			t.Errorf("Validate(%q) = %v", q, err)
		}
	}
}

func TestMembershipParse(t *testing.T) {
	t.Parallel()
	q, err := Parse("type:doc !oneof(.project.owner, type:person .team==eng)")
	if err != nil {
		t.Fatal(err)
	}
	m, ok := q.Predicate.(*MembershipPredicate)
	if !ok {
		t.Fatalf("predicate = %T, want *MembershipPredicate", q.Predicate)
	}
	if !m.Negated() || m.Path.String() != ".project.owner" || m.SubQuery.TypeName != "person" {
		t.Fatalf("unexpected predicate %+v", m)
	}

	for _, tc := range []struct {
		q       string
		wantErr string
	}{
		{"type:doc oneof(_, type:project)", "only valid inside any(), all() or none()"},
		{"type:doc oneof(.project, project)", "expected '[' value list or a type: query"},
		{"type:doc oneof(.project, type:project sort(.status))", "sort"},
		{"type:meeting any(.with, oneof(, type:person))", "expected .field or _"},
	} {
		t.Run(tc.q, func(t *testing.T) {
			_, err := Parse(tc.q)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Parse error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
