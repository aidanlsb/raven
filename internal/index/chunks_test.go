package index

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/schema"
)

func chunkTestSchema() *schema.Schema {
	return &schema.Schema{
		Types: map[string]*schema.TypeDefinition{
			"beer": {
				NameField: "name",
				Fields: map[string]*schema.FieldDefinition{
					"name":    {Type: schema.FieldTypeString},
					"style":   {Type: schema.FieldTypeString},
					"brewery": {Type: schema.FieldTypeRef},
					"with":    {Type: schema.FieldTypeRefArray},
					"rating":  {Type: schema.FieldTypeNumber},
					"tried":   {Type: schema.FieldTypeDate},
					"link":    {Type: schema.FieldTypeURL},
					"again":   {Type: schema.FieldTypeBool},
					"kind":    {Type: schema.FieldTypeEnum, Values: []string{"ale"}},
				},
			},
			"date": {},
		},
	}
}

func TestDocumentChunks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		path    string
		content string
		want    map[string]string // scope ID -> chunk text
	}{
		{
			name: "frontmatter-only note",
			path: "beer/best-coast.md",
			content: "---\ntype: beer\nname: Best Coast\nstyle: West Coast IPA\nbrewery: '[[company/drakes-brewing-co]]'\n" +
				"with: ['[[person/freya]]', '[[person/thor_odinson]]']\nrating: 4\ntried: 2026-01-02\nlink: https://x.test\nagain: true\nkind: ale\nunknown: dropped\n---\n",
			want: map[string]string{
				"beer/best-coast": "beer: Best Coast\nbrewery: drakes brewing co\nkind: ale\nstyle: West Coast IPA\nwith: freya, thor odinson",
			},
		},
		{
			name:    "sections carry the heading path but not fields",
			path:    "beer/x.md",
			content: "---\ntype: beer\nname: X\nstyle: IPA\n---\nIntro text.\n\n# Notes\n\nTop.\n\n## Aroma\n\nPine.\n\n## Empty\n",
			want: map[string]string{
				"beer/x":       "beer: X\nstyle: IPA\n\nIntro text.",
				"beer/x#notes": "X > Notes\n\nTop.",
				"beer/x#aroma": "X > Notes > Aroma\n\nPine.",
			},
		},
		{
			name:    "title heading is not repeated",
			path:    "beer/y.md",
			content: "---\ntype: beer\nname: Y\n---\n# Y\n\nBody.\n",
			want: map[string]string{
				"beer/y":   "beer: Y",
				"beer/y#y": "Y\n\nBody.",
			},
		},
		{
			name:    "daily note with no text has no chunk",
			path:    "daily/2026-01-02.md",
			content: "## Todo\n",
			want:    map[string]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc, err := parser.ParseDocumentWithOptions(tt.content, "/v/"+tt.path, "/v", &parser.ParseOptions{DailyRoot: "daily"})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, chunk := range documentChunks(doc, chunkTestSchema()) {
				got[chunk.ScopeID] = chunk.Text
			}
			if len(got) != len(tt.want) {
				t.Errorf("got %d chunks, want %d: %q", len(got), len(tt.want), got)
			}
			for id, want := range tt.want {
				if got[id] != want {
					t.Errorf("chunk %s = %q, want %q", id, got[id], want)
				}
			}
		})
	}
}

func TestDocumentChunksSplitLongFields(t *testing.T) {
	t.Parallel()

	long := strings.TrimSpace(strings.Repeat("hoppy ", 700))
	content := "---\ntype: beer\nname: X\nstyle: " + long + "\n---\nIntro text.\n"
	doc, err := parser.ParseDocument(content, "/v/beer/x.md", "/v")
	if err != nil {
		t.Fatal(err)
	}
	chunks := documentChunks(doc, chunkTestSchema())
	if len(chunks) < 3 || !strings.Contains(chunks[len(chunks)-1].Text, "Intro text.") {
		t.Fatalf("got %d chunks, want the field split and the intro kept", len(chunks))
	}
	for _, chunk := range chunks {
		if chunk.ScopeID != "beer/x" || !strings.HasPrefix(chunk.Text, "beer: X\n") || len(chunk.Text) > maxChunkBodyBytes+len("beer: X\n\n") {
			t.Fatalf("chunk scope %q, %d bytes, starts %q", chunk.ScopeID, len(chunk.Text), chunk.Text[:20])
		}
	}
}

func TestSplitChunkBody(t *testing.T) {
	t.Parallel()

	paragraph := strings.TrimSpace(strings.Repeat("word ", 200))
	tests := []struct {
		name      string
		body      string
		wantParts int
	}{
		{name: "empty", body: "", wantParts: 1},
		{name: "short", body: "short", wantParts: 1},
		{name: "paragraphs", body: strings.Join([]string{paragraph, paragraph, paragraph}, "\n\n"), wantParts: 2},
		{name: "one long line", body: strings.TrimSpace(strings.Repeat("word ", 900)), wantParts: 3},
		{name: "no spaces, multibyte", body: strings.Repeat("語", 1500), wantParts: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			parts := splitChunkBody(tt.body)
			if len(parts) != tt.wantParts {
				t.Fatalf("got %d parts, want %d", len(parts), tt.wantParts)
			}
			squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
			if squash(strings.Join(parts, " ")) != squash(tt.body) {
				t.Fatal("splitting lost or changed text")
			}
			for _, part := range parts {
				if len(part) > maxChunkBodyBytes || !utf8.ValidString(part) {
					t.Fatalf("part of %d bytes (valid UTF-8: %v) breaks the cap", len(part), utf8.ValidString(part))
				}
			}
		})
	}
}

func TestFuseRankings(t *testing.T) {
	t.Parallel()

	keyword := []rankedHit{{scopeID: "exact", keywordRow: 1}, {scopeID: "both", keywordRow: 2}}
	semantic := []rankedHit{{scopeID: "both", chunkID: 7}, {scopeID: "paraphrase", chunkID: 8}}
	hits := fuseRankings(keyword, semantic)

	var order []string
	for _, hit := range hits {
		order = append(order, hit.scopeID)
	}
	if strings.Join(order, ",") != "both,exact,paraphrase" {
		t.Fatalf("order = %v", order)
	}
	if want := 1.0/62 + 1.0/61; math.Abs(hits[0].score-want) > 1e-12 || hits[0].keywordRow != 2 || hits[0].chunkID != 7 {
		t.Fatalf("fused hit = %+v, want score %v with both sources", hits[0], want)
	}
}
