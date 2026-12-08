package traitsvc

import (
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/svcerr"
)

func TestSplitLineRef(t *testing.T) {
	t.Parallel()
	tests := []struct {
		ref     string
		file    string
		line    int
		ok      bool
		traitID bool
	}{
		{ref: "daily/2026-12-06.md:42", file: "daily/2026-12-06.md", line: 42, ok: true},
		{ref: "projects/raven:7", file: "projects/raven", line: 7, ok: true},
		{ref: "daily/2026-12-06.md:0", file: "daily/2026-12-06.md", line: 0, ok: true},
		{ref: "daily/2026-12-06.md:trait:0", traitID: true},
		{ref: "projects/raven#launch", ok: false},
		{ref: "projects/raven", ok: false},
		{ref: "notes/todo.md", ok: false},
		{ref: ":42", ok: false},
		{ref: "file.md:", ok: false},
		{ref: "file.md:1a", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			t.Parallel()
			if tt.traitID && !isTraitID(tt.ref) {
				t.Fatal("expected trait ID")
			}
			file, line, ok := splitLineRef(tt.ref)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v (file=%q line=%d)", ok, tt.ok, file, line)
			}
			if !tt.ok {
				return
			}
			if file != tt.file || line != tt.line {
				t.Fatalf("got %q:%d, want %q:%d", file, line, tt.file, tt.line)
			}
		})
	}
}

func TestLineInFencedCode(t *testing.T) {
	t.Parallel()
	lines := []string{
		"before",
		"```python",
		"@decorator",
		"def foo():",
		"```",
		"after",
	}
	inside := map[int]bool{2: true, 3: true, 4: true, 5: true}
	for i := 1; i <= len(lines); i++ {
		got := lineInFencedCode(lines, i)
		if got != inside[i] {
			t.Fatalf("line %d in fence = %v, want %v", i, got, inside[i])
		}
	}
}

func TestValidateLineTargetReasons(t *testing.T) {
	t.Parallel()
	content := "---\ntype: page\n---\n# Task\n\n- item\n\n```\ncode\n```"
	doc, err := parser.ParseDocument(content, "notes/task.md", "")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	lines := strings.Split(content, "\n")

	tests := []struct {
		line   int
		reason string
	}{
		{line: 0, reason: lineReasonOutOfRange},
		{line: 99, reason: lineReasonOutOfRange},
		{line: 2, reason: lineReasonFrontmatter},
		{line: 4, reason: lineReasonHeading},
		{line: 5, reason: lineReasonBlank},
		{line: 8, reason: lineReasonFencedCode},
		{line: 9, reason: lineReasonFencedCode},
	}
	for _, tt := range tests {
		err := validateLineTarget(doc, lines, "notes/task.md", "notes/task.md:1", tt.line, tt.line)
		if err == nil {
			t.Fatalf("line %d: expected %s", tt.line, tt.reason)
		}
		svcErr, ok := svcerr.AsError(err)
		if !ok || svcErr.Code != codes.ErrInvalidLine {
			t.Fatalf("line %d: %v, want INVALID_LINE", tt.line, err)
		}
		if got, _ := svcErr.Details["reason"].(string); got != tt.reason {
			t.Fatalf("line %d reason = %q, want %q (%v)", tt.line, got, tt.reason, err)
		}
	}

	if err := validateLineTarget(doc, lines, "notes/task.md", "notes/task.md:6", 6, 6); err != nil {
		t.Fatalf("line 6 should be valid: %v", err)
	}
}
