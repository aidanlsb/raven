package query

import (
	"database/sql"
	"slices"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/aidanlsb/raven/internal/indexschema"
)

func TestRefRootQueries(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	e := NewExecutor(db)

	run, err := e.Run(mustParse(t, "ref to([[people/freya]])"), RunRequest{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(run.Refs) == 0 {
		t.Fatal("expected ref rows pointing at people/freya")
	}
	for _, row := range run.Refs {
		if row.TargetID == nil || *row.TargetID != "people/freya" {
			t.Fatalf("unexpected target: %#v", row)
		}
		if row.RawTarget == "" || row.SourceID == "" || row.FilePath == "" {
			t.Fatalf("incomplete ref row: %#v", row)
		}
	}
}

func TestRefRootKeyExamples(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	_, err := db.Exec(`
		INSERT INTO objects (id, file_path, type, fields, line_start) VALUES
			('meetings/standup', 'meetings/standup.md', 'meeting', '{}', 1),
			('person/x', 'person/x.md', 'person', '{}', 1);
		INSERT INTO sections (id, file_object_id, file_path, slug, title, level, line_start, line_end, subtree_line_end) VALUES
			('meetings/standup#notes', 'meetings/standup', 'meetings/standup.md', 'notes', 'Notes', 2, 5, 8, 8);
		INSERT INTO refs (source_id, target_id, target_raw, file_path, line_number) VALUES
			('meetings/standup#notes', 'person/x', 'person/x', 'meetings/standup.md', 6);
	`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)

	got := queryIDsAllowSections(t, e, "section within(type:meeting) has(ref to(type:person))")
	if !slices.Equal(got, []string{"meetings/standup#notes"}) {
		t.Fatalf("section has(ref) = %v, want [meetings/standup#notes]", got)
	}

	run, err := e.Run(mustParse(t, "ref to([[person/x]]) within(type:meeting)"), RunRequest{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(run.Refs) != 1 || run.Refs[0].SourceID != "meetings/standup#notes" {
		t.Fatalf("ref to/within = %#v", run.Refs)
	}

	people := queryIDs(t, e, "type:person referenced(ref from(type:meeting))")
	if !slices.Equal(people, []string{"person/x"}) {
		t.Fatalf("referenced from meeting = %v, want [person/x]", people)
	}
}

func TestRefResolutionQueries(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(indexschema.SchemaSQL); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		INSERT INTO objects (id, file_path, type, fields, line_start) VALUES
			('projects/site', 'projects/site.md', 'project', '{}', 1),
			('projects/clean', 'projects/clean.md', 'project', '{}', 1),
			('person/x', 'person/x.md', 'person', '{}', 1);
		INSERT INTO refs (source_id, target_id, target_raw, resolution_status, file_path, line_number) VALUES
			('projects/site', 'person/x', 'person/x', 'resolved', 'projects/site.md', 4),
			('projects/site', NULL, 'ghost', 'missing', 'projects/site.md', 5),
			('projects/site', NULL, 'dup', 'ambiguous', 'projects/site.md', 6),
			('projects/clean', 'person/x', 'person/x', 'resolved', 'projects/clean.md', 4);
	`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)

	missing, err := e.Run(mustParse(t, "ref .resolution==missing"), RunRequest{})
	if err != nil {
		t.Fatalf("Run missing: %v", err)
	}
	if len(missing.Refs) != 1 || missing.Refs[0].RawTarget != "ghost" || missing.Refs[0].Resolution != "missing" {
		t.Fatalf("missing refs = %#v", missing.Refs)
	}

	broken := queryIDs(t, e, "type:project contains(ref .resolution!=resolved)")
	if !slices.Equal(broken, []string{"projects/site"}) {
		t.Fatalf("contains unresolved = %v, want [projects/site]", broken)
	}

	ambiguous, err := e.Run(mustParse(t, "ref .resolution==ambiguous"), RunRequest{})
	if err != nil {
		t.Fatalf("Run ambiguous: %v", err)
	}
	if len(ambiguous.Refs) != 1 || ambiguous.Refs[0].Resolution != "ambiguous" {
		t.Fatalf("ambiguous refs = %#v", ambiguous.Refs)
	}
}

func mustParse(t *testing.T, q string) *Query {
	t.Helper()
	parsed, err := Parse(q)
	if err != nil {
		t.Fatalf("Parse(%q): %v", q, err)
	}
	return parsed
}

func queryIDsAllowSections(t *testing.T, e *Executor, qstr string) []string {
	t.Helper()
	q := mustParse(t, qstr)
	run, err := e.Run(q, RunRequest{})
	if err != nil {
		t.Fatalf("Run(%q): %v", qstr, err)
	}
	ids := make([]string, 0, len(run.Sections)+len(run.Objects))
	for _, sec := range run.Sections {
		ids = append(ids, sec.ID)
	}
	for _, obj := range run.Objects {
		ids = append(ids, obj.ID)
	}
	return ids
}
