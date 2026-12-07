package traitsvc

import (
	"testing"
)

func TestSetTraitOnLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		line     string
		trait    string
		value    string
		wantLine string
		existed  bool
		oldValue string
	}{
		{
			name:     "replace valued trait",
			line:     "- [ ] Task @todo(open)",
			trait:    "todo",
			value:    "done",
			wantLine: "- [ ] Task @todo(done)",
			existed:  true,
			oldValue: "open",
		},
		{
			name:     "append new trait",
			line:     "- [ ] Task @todo(open)",
			trait:    "due",
			value:    "2026-12-10",
			wantLine: "- [ ] Task @todo(open) @due(2026-12-10)",
		},
		{
			name:     "valueless trait",
			line:     "Note text",
			trait:    "highlight",
			wantLine: "Note text @highlight",
		},
		{
			name:     "replace valueless with valued",
			line:     "@highlight leftover",
			trait:    "highlight",
			value:    "true",
			wantLine: "@highlight(true) leftover",
			existed:  true,
		},
		{
			name:     "empty line becomes trait-only",
			line:     "",
			trait:    "due",
			value:    "2026-12-10",
			wantLine: "@due(2026-12-10)",
		},
		{
			name:     "trait-only line appends with space",
			line:     "@priority(high)",
			trait:    "due",
			value:    "2026-12-10",
			wantLine: "@priority(high) @due(2026-12-10)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := setTraitOnLine(tt.line, tt.trait, tt.value)
			if got.Line != tt.wantLine {
				t.Fatalf("line = %q, want %q", got.Line, tt.wantLine)
			}
			if got.Existed != tt.existed {
				t.Fatalf("existed = %v, want %v", got.Existed, tt.existed)
			}
			if got.OldValue != tt.oldValue {
				t.Fatalf("oldValue = %q, want %q", got.OldValue, tt.oldValue)
			}
		})
	}
}

func TestIsTraitOnlyLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		line string
		want bool
	}{
		{line: "@due(2026-12-10)", want: true},
		{line: "@priority(high) @due(2026-12-10)", want: true},
		{line: "  @highlight  ", want: true},
		{line: "- @todo(open)", want: false},
		{line: "# Heading", want: false},
		{line: "", want: false},
		{line: "Some text @todo(open)", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			t.Parallel()
			if got := isTraitOnlyLine(tt.line); got != tt.want {
				t.Fatalf("isTraitOnlyLine(%q) = %v, want %v", tt.line, got, tt.want)
			}
		})
	}
}
