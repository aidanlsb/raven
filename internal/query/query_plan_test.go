package query

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/schema"
)

func planTestSchema() *schema.Schema {
	return &schema.Schema{Types: map[string]*schema.TypeDefinition{
		"project": {Fields: map[string]*schema.FieldDefinition{}},
		"task": {Fields: map[string]*schema.FieldDefinition{
			"project": {Type: schema.FieldTypeRef, Target: "project"},
		}},
	}}
}

// scansInCorrelatedSteps returns the plan steps that read a whole index table for
// each row of an enclosing loop.
func scansInCorrelatedSteps(t *testing.T, db *sql.DB, sqlStr string, args []any) []string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+sqlStr, args...)
	if err != nil {
		t.Fatalf("explain: %v\n%s", err, sqlStr)
	}
	defer rows.Close()

	correlated := map[int]bool{}
	var bad []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		correlated[id] = correlated[parent] || strings.HasPrefix(detail, "CORRELATED")
		if !correlated[id] || !strings.HasPrefix(detail, "SCAN ") {
			continue
		}
		// Recursive walks scan their own small queue.
		switch strings.Fields(detail)[1] {
		case "up", "down", "anc", "CONSTANT":
			continue
		}
		bad = append(bad, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return bad
}

// A relationship predicate must never read a whole table once per result row.
// That makes a query quadratic in vault size.
func TestRelationshipPredicatesAvoidPerRowScans(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()

	for _, q := range []string{
		"type:project contains(trait:todo)",
		"type:project contains(section .title==Tasks)",
		"type:project has(section .title==Tasks)",
		"type:project !contains(trait:todo)",
		"section contains(trait:todo)",
		"section contains(section .level==3)",
		"section has(section .level==3)",
		"section as $s contains(trait:todo at(ref to($s)))",
		"trait:todo within(type:project)",
		"trait:todo within(section .title==Tasks)",
		"trait:todo in(section .title==Tasks)",
		"section within([[projects/website#tasks]])",
		"type:project contains(ref to(type:person))",
		"type:project contains(ref to([[people/freya]]))",
		"type:project referenced(ref from(type:date))",
		"type:project as $p referenced(ref from(type:task .project==$p))",
		"section contains(ref to(type:person))",
		"trait:todo at(ref to(type:project))",
		"type:project contains(link .ext==pdf)",
		"type:task .project==[[projects/website]]",
	} {
		t.Run(q, func(t *testing.T) {
			parsed, err := Parse(q)
			if err != nil {
				t.Fatal(err)
			}
			e := NewExecutor(db).withExecutionNow()
			e.SetSchema(planTestSchema())
			spec, err := specForQueryType(parsed.Type)
			if err != nil {
				t.Fatal(err)
			}
			sqlStr, args, err := e.buildEntityPageSQL(parsed, spec, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			if bad := scansInCorrelatedSteps(t, db, sqlStr, args); len(bad) > 0 {
				t.Fatalf("per-row table scans: %v\n%s", bad, sqlStr)
			}
		})
	}
}

// The recursive walks have no depth limit, so they must stop on their own if
// the index ever holds a parent cycle.
func TestSectionWalksTerminateOnParentCycle(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	if _, err := db.Exec(`UPDATE sections SET parent_section_id = 'projects/website#verification' WHERE id = 'projects/website#tasks'`); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int{
		"section contains(trait:todo .value==todo)":                       4, // the three-section cycle, and projects/mobile#tasks
		"section as $s contains(trait:todo !at(ref to($s)) .value==todo)": 4,
		"trait:todo within(section .title==Design)":                       0,
		"section within([[projects/website#tasks]])":                      3,
	} {
		if got := countQuery(t, db, q); got != want {
			t.Errorf("%s: got %d rows, want %d", q, got, want)
		}
	}
}

// in() on a section compares a nullable parent column. Negation must still
// keep top-level sections.
func TestNegatedSectionInKeepsTopLevelSections(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	defer db.Close()
	total := countQuery(t, db, "section")
	for _, arg := range []string{
		"[[projects/website]]", "[[projects/website#tasks]]", "type:project", "section .title==Tasks",
	} {
		in := countQuery(t, db, fmt.Sprintf("section in(%s)", arg))
		out := countQuery(t, db, fmt.Sprintf("section !in(%s)", arg))
		if in == 0 || in+out != total {
			t.Errorf("in(%s): %d in + %d out, want a nonempty split of %d", arg, in, out, total)
		}
	}
}

func countQuery(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	parsed, err := Parse(q)
	if err != nil {
		t.Fatalf("parse %s: %v", q, err)
	}
	result, err := NewExecutor(db).Run(parsed, RunRequest{CountOnly: true})
	if err != nil {
		t.Fatalf("run %s: %v", q, err)
	}
	return result.Total
}
