package query

import (
	"slices"
	"testing"
)

func TestNestedScopesAndExactSources(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	_, err := db.Exec(`
		INSERT INTO traits (id,file_path,parent_object_id,trait_type,value,content,line_number)
		VALUES ('due25','projects/website.md','projects/website#tasks','due','2026-01-01','Build landing page',25);
		INSERT INTO objects (id,file_path,type,fields,line_start) VALUES
			('doc/a_b','doc/a_b.md','doc','{}',1),('doc/a%b','doc/a%b.md','doc','{}',1),('doc/axb','doc/axb.md','doc','{}',1);
		INSERT INTO refs (source_id,target_id,target_raw,file_path,line_number) VALUES
			('doc/axb#top','people/loki','people/loki','doc/axb.md',7),
			('projects/website#verification','people/loki','people/loki','projects/website.md',49);
	`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)
	for _, tc := range []struct {
		q    string
		want []string
	}{
		{"type:project has(section has(section))", []string{"projects/website"}},
		{"type:project contains(section contains(section))", []string{"projects/website"}},
		{"type:project has(section .title==Tasks contains(section .title==Verification))", []string{"projects/website"}},
		{"type:project has(section has(section has(section)))", []string{"projects/website"}},
		{"type:project !contains(section contains(section))", []string{"projects/mobile"}},
		{"trait:todo at(trait:priority at(trait:due))", []string{"trait5"}},
		{"trait:todo at(trait:priority at(trait:priority))", nil},
		{"type:person referenced(ref from(section .title==Tasks))", []string{"people/loki"}},
		{"type:person referenced(ref from([[projects/website#tasks]]))", []string{"people/loki"}},
		{"type:person referenced(ref from([[projects/website#design]]))", nil},
		{"type:project as $p contains(section .file_object_id==$p .title==Verification)", []string{"projects/website"}},
		{"type:doc contains(ref to([[people/loki]]))", []string{"doc/axb"}},
		{"type:person referenced(ref from([[doc/a_b]]))", nil},
		{"type:person referenced(ref from([[doc/a%b]]))", nil},
		{"type:person referenced(ref from([[doc/axb]]))", []string{"people/loki"}},
	} {
		t.Run(tc.q, func(t *testing.T) {
			if got := queryIDs(t, e, tc.q); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRelationshipComposition(t *testing.T) {
	t.Parallel()
	db, sch := setupRelationshipDB(t)
	defer db.Close()
	_, err := db.Exec(`INSERT INTO refs (source_id, target_id, target_raw, file_path, line_number)
		VALUES ('person/ada','person/ada','person/ada','person/ada.md',8)`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)
	e.SetSchema(sch)
	for _, tc := range []struct {
		q    string
		want []string
	}{
		{"type:person as $p referenced(ref .field==related to($p))", []string{"person/bob"}},
		{"type:person referenced(ref .field==related)", []string{"person/bob"}},
		{"type:person as $p referenced(ref from(type:task $p==[[person/bob]]))", []string{"person/bob"}},
		{"type:task any(.collaborators, _==.lead)", nil},
		{"type:task as $t any(.collaborators, _==$t.owner)", []string{"task/one"}},
		{"type:task as $t any(.collaborators, .lead==$t.owner)", []string{"task/one"}},
		{"type:task as $t all(.collaborators, .team==$t.owner.team)", []string{"task/two"}},
		{"type:task as $t none(.collaborators, .team!=$t.owner.team)", []string{"task/two"}},
		{"type:task as $t any(.collaborators, .team!=$t.owner.team)", []string{"task/one"}},
		{"type:person as $p referenced(ref from(type:task any(.collaborators, _==$p)))", []string{"person/ada", "person/bob"}},
		{"type:company as $c referenced(ref from(type:task .project.company==$c))", nil},
		{"type:company as $c referenced(ref from(type:task .project.company==$c | .status==open))", nil},
		{"type:company as $c referenced(ref from(type:project as $p .company==$c referenced(ref from(type:task .project==$p .status==open))))", []string{"company/acme"}},
		{"type:company as $c !referenced(ref from(type:project as $p .company==$c referenced(ref from(type:task .project==$p .status==open))))", []string{"company/beta"}},
		{"type:task as $t any(.collaborators, exists(.lead) .lead==$t.owner)", []string{"task/one"}},
		{"type:task .owner.team==.owner.team", []string{"task/one", "task/two"}},
		{"type:task .owner.lead.team==.owner.lead.team", []string{"task/two"}},
		{"type:task .project.company==.project.company", []string{"task/one", "task/two"}},
	} {
		t.Run(tc.q, func(t *testing.T) {
			if got := queryIDs(t, e, tc.q); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// The same targets occur in prose, a same-named inline trait and a second
// ref[] field. Only the frontmatter field may satisfy a named traversal.
func TestNamedReferenceSources(t *testing.T) {
	t.Parallel()
	db, sch := setupRelationshipDB(t)
	defer db.Close()
	_, err := db.Exec(`
		INSERT INTO traits (id, file_path, parent_object_id, trait_type, value, content, line_number)
		VALUES ('inline-owner','task/one.md','task/one','owner','person/bob','',7);
		INSERT INTO refs (source_id, field_name, target_id, target_raw, file_path, line_number) VALUES
			('task/one','owner','person/bob','person/bob','task/one.md',7),
			('task/one',NULL,'project/old','project/old','task/one.md',8),
			('task/two#notes',NULL,'project/web','project/web','task/two.md',10);
	`)
	if err != nil {
		t.Fatal(err)
	}
	e := NewExecutor(db)
	e.SetSchema(sch)
	for _, tc := range []struct {
		q    string
		want []string
	}{
		{"type:task contains(ref to(type:project .status==active))", []string{"task/one", "task/two"}},
		{"type:project referenced(ref from(type:task .status==open))", []string{"project/old", "project/web"}},
		{"type:project as $p referenced(ref from(type:task .project==$p .status==open))", []string{"project/web"}},
		{"type:person as $p referenced(ref from(type:task .owner==$p .status==open))", []string{"person/ada"}},
		{"type:task .owner==[[person/bob]]", []string{"task/two"}},
		{"type:task .owner.name==Bob", []string{"task/two"}},
		{"type:task any(.collaborators, .name==Bob)", []string{"task/one"}},
	} {
		t.Run(tc.q, func(t *testing.T) {
			if got := queryIDs(t, e, tc.q); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
