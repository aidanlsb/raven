package traitsvc

import (
	"strings"

	"github.com/aidanlsb/raven/internal/parser"
)

func formatTraitAnnotation(name, value string) string {
	if strings.TrimSpace(value) == "" {
		return "@" + name
	}
	return "@" + name + "(" + value + ")"
}

func isTraitOnlyLine(line string) bool {
	if strings.TrimSpace(line) == "" {
		return false
	}
	anns := parser.ParseTraitAnnotations(line, 1)
	if len(anns) == 0 {
		return false
	}
	return strings.TrimSpace(anns[0].Content) == ""
}

type lineTraitEdit struct {
	Line     string
	Existed  bool
	OldValue string
}

func setTraitOnLine(line, name, value string) lineTraitEdit {
	formatted := formatTraitAnnotation(name, value)
	anns := parser.ParseTraitAnnotations(line, 1)
	oldValue := ""
	existed := false
	// Replace from the right so earlier offsets stay valid.
	for i := len(anns) - 1; i >= 0; i-- {
		ann := anns[i]
		if ann.TraitName != name {
			continue
		}
		existed = true
		oldValue = ann.ValueString()
		start := annotationStart(line, ann)
		end := ann.EndOffset
		if start < 0 || end > len(line) || start > end {
			continue
		}
		line = line[:start] + formatted + line[end:]
	}
	if existed {
		return lineTraitEdit{Line: line, Existed: true, OldValue: oldValue}
	}
	if strings.TrimSpace(line) == "" {
		return lineTraitEdit{Line: formatted}
	}
	return lineTraitEdit{Line: strings.TrimRight(line, " \t") + " " + formatted}
}

func annotationStart(line string, ann parser.TraitAnnotation) int {
	start := ann.StartOffset
	end := ann.EndOffset
	if start < 0 {
		start = 0
	}
	if end > len(line) {
		end = len(line)
	}
	if start >= end {
		return start
	}
	at := strings.IndexByte(line[start:end], '@')
	if at < 0 {
		return start
	}
	return start + at
}

func insertLine(lines []string, idx int, line string) []string {
	if idx < 0 {
		idx = 0
	}
	if idx > len(lines) {
		idx = len(lines)
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:idx]...)
	out = append(out, line)
	out = append(out, lines[idx:]...)
	return out
}
