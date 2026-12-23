package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Projected holds per-row projection values for query tables. Each name
// becomes a column placed before the location column. The zero value adds
// no columns.
type Projected struct {
	Names []string
	// Rows is aligned with the rendered result rows.
	Rows []map[string][]any
}

// NewProjected builds table columns from per-row projected values. Column
// order is the sorted projection names.
func NewProjected(rows []map[string][]any) Projected {
	seen := map[string]struct{}{}
	for _, row := range rows {
		for name := range row {
			seen[name] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return Projected{}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return Projected{Names: names, Rows: rows}
}

// Cells returns the formatted projected values for row i, one per name.
// Rows with no values show "-".
func (p Projected) Cells(i int) []string {
	cells := make([]string, len(p.Names))
	for j, name := range p.Names {
		var values []any
		if i < len(p.Rows) {
			values = p.Rows[i][name]
		}
		cells[j] = formatProjectedValues(values)
	}
	return cells
}

// insertColumns places the projection columns before the last column.
func (p Projected) insertColumns(columns []ColumnDef) []ColumnDef {
	if len(p.Names) == 0 {
		return columns
	}
	extra := make([]ColumnDef, len(p.Names))
	for i, name := range p.Names {
		minWidth := max(len(name), 4)
		extra[i] = ColumnDef{
			Name:       "projected:" + name,
			WidthRatio: 0.15,
			MinWidth:   minWidth,
			MaxWidth:   40,
			Align:      AlignLeft,
		}
	}
	return insertBeforeLast(columns, extra)
}

func (p Projected) insertHeaders(headers []string) []string {
	if len(p.Names) == 0 {
		return headers
	}
	return insertBeforeLast(headers, p.Names)
}

func (p Projected) insertCells(cells []string, row int) []string {
	if len(p.Names) == 0 {
		return cells
	}
	return insertBeforeLast(cells, p.Cells(row))
}

func insertBeforeLast[T any](items, extra []T) []T {
	if len(items) == 0 {
		return append(append([]T{}, extra...), items...)
	}
	out := make([]T, 0, len(items)+len(extra))
	out = append(out, items[:len(items)-1]...)
	out = append(out, extra...)
	return append(out, items[len(items)-1])
}

func formatProjectedValues(values []any) string {
	if len(values) == 0 {
		return "-"
	}
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = formatProjectedValue(v)
	}
	return strings.Join(parts, ", ")
}

func formatProjectedValue(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	case []any:
		parts := make([]string, len(val))
		for i, item := range val {
			parts[i] = formatProjectedValue(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	default:
		return fmt.Sprint(val)
	}
}
