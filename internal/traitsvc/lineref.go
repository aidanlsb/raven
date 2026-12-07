package traitsvc

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/svcerr"
)

// Line-ref form is <file-ref>:<line> with a 1-based line number, matching the
// path:line locations used by editor open targets and picker previews
// (parsePreviewLocation / OpenInEditorAtLine), e.g. daily/2026-12-06.md:42.
// Trait IDs (file.md:trait:N) are a different suffix and are not line refs.

const (
	lineReasonOutOfRange  = "out_of_range"
	lineReasonFrontmatter = "frontmatter"
	lineReasonFencedCode  = "fenced_code"
	lineReasonHeading     = "heading"
	lineReasonBlank       = "blank"
)

func splitLineRef(ref string) (fileRef string, line int, ok bool) {
	if isTraitID(ref) {
		return "", 0, false
	}
	i := strings.LastIndex(ref, ":")
	if i <= 0 || i == len(ref)-1 {
		return "", 0, false
	}
	n, err := strconv.Atoi(ref[i+1:])
	if err != nil {
		return "", 0, false
	}
	fileRef = strings.TrimSpace(ref[:i])
	if fileRef == "" {
		return "", 0, false
	}
	return fileRef, n, true
}

func validateLineTarget(doc *parser.ParsedDocument, lines []string, file, ref string, lookup1, reportLine int) error {
	if reportLine == 0 {
		reportLine = lookup1
	}
	if lookup1 < 1 || lookup1 > len(lines) {
		return invalidLineError(ref, file, reportLine, lineReasonOutOfRange)
	}
	if lineInFrontmatter(doc, lines, lookup1) {
		return invalidLineError(ref, file, reportLine, lineReasonFrontmatter)
	}
	if lineInFencedCode(lines, lookup1) {
		return invalidLineError(ref, file, reportLine, lineReasonFencedCode)
	}
	if lineIsHeading(doc, lookup1) {
		return invalidLineError(ref, file, reportLine, lineReasonHeading)
	}
	if strings.TrimSpace(lines[lookup1-1]) == "" {
		return invalidLineError(ref, file, reportLine, lineReasonBlank)
	}
	return nil
}

func lineInFrontmatter(doc *parser.ParsedDocument, lines []string, line1 int) bool {
	if doc != nil && doc.HasFrontmatter && doc.FrontmatterEndLine > 0 {
		return line1 <= doc.FrontmatterEndLine
	}
	_, end, ok := parser.FrontmatterBounds(lines)
	if !ok || end < 0 {
		return false
	}
	return line1 <= end+1
}

func lineInFencedCode(lines []string, line1 int) bool {
	var fs parser.FenceState
	for i, line := range lines {
		if i+1 == line1 {
			if fs.InFence {
				return true
			}
			fenceLine := parser.NormalizeFenceLine(line)
			_, _, isMarker := parser.ParseFenceMarker(fenceLine)
			return isMarker
		}
		fs.UpdateFenceState(line)
	}
	return false
}

func lineIsHeading(doc *parser.ParsedDocument, line1 int) bool {
	if doc == nil {
		return false
	}
	for _, section := range doc.Sections {
		if section != nil && section.LineStart == line1 {
			return true
		}
	}
	return false
}

func invalidLineError(ref, file string, line int, reason string) error {
	message := fmt.Sprintf("cannot set a trait on line %d of %s", line, file)
	suggestion := "Use a 1-based body line, or a section/object ref to insert a trait line"
	switch reason {
	case lineReasonOutOfRange:
		message = fmt.Sprintf("line %d is out of range in %s", line, file)
		suggestion = "Use a 1-based line number within the file"
	case lineReasonFrontmatter:
		message = fmt.Sprintf("line %d is inside frontmatter", line)
		suggestion = "Set traits on body lines, not frontmatter"
	case lineReasonFencedCode:
		message = fmt.Sprintf("line %d is inside a fenced code block", line)
		suggestion = "Set traits on body lines outside fenced code blocks"
	case lineReasonHeading:
		message = fmt.Sprintf("line %d is a heading", line)
		suggestion = "Set traits below the heading with a section ref, or choose a non-heading line"
	case lineReasonBlank:
		message = fmt.Sprintf("line %d is blank", line)
		suggestion = "Set traits on a non-blank line, or use a section/object ref to insert a trait line"
	}
	return svcerr.New(codes.ErrInvalidLine, message).
		WithSuggestion(suggestion).
		WithDetails(map[string]any{
			"reason": reason,
			"line":   line,
			"file":   file,
			"ref":    ref,
		})
}
