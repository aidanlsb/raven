package cli

import (
	"fmt"

	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/schema"
	"github.com/aidanlsb/raven/internal/ui"
)

func retrievalLinks() ui.RetrievalLinks {
	return ui.RetrievalLinks{
		Location: func(relPath string, line int) string {
			return formatLocationLinkSimpleStyled(relPath, line, ui.Muted.Render)
		},
		VaultFile: func(label, key string, line int) string {
			return formatVaultFileLinkSimpleStyled(label, key, line, nil)
		},
	}
}

func printQueryObjectResults(queryStr, typeName string, results []model.Object, sch *schema.Schema, total int, projected ui.Projected) {
	ui.PrintQueryObjectResults(queryStr, typeName, results, sch, retrievalLinks(), total, projected)
}

func printQueryTraitResults(queryStr, traitName string, results []model.Trait, total int, projected ui.Projected) {
	ui.PrintQueryTraitResults(queryStr, traitName, results, retrievalLinks(), total, projected)
}

func printQuerySectionResults(queryStr string, results []model.Section, total int, projected ui.Projected) {
	ui.PrintQuerySectionResults(queryStr, results, retrievalLinks(), total, projected)
}

func printQueryLinkResults(queryStr string, results []model.Link, total int, projected ui.Projected) {
	ui.PrintQueryLinkResults(queryStr, results, retrievalLinks(), total, projected)
}

func printQueryRefResults(queryStr string, results []model.Ref, total int, projected ui.Projected) {
	ui.PrintQueryRefResults(queryStr, results, retrievalLinks(), total, projected)
}

func printSearchResults(queryStr string, results []model.SearchMatch, total int) {
	ui.PrintSearchResults(queryStr, results, retrievalLinks(), total)
}

func printObjectTable(results []model.Object, sch *schema.Schema) {
	ui.PrintObjectTable(results, sch, retrievalLinks())
}

func printBacklinksResults(target string, links []model.Reference) {
	ui.PrintBacklinksResults(target, links, retrievalLinks())
}

func printBacklinksGroups(groups []model.BacklinksGroup, errors []model.ReferenceInputError) {
	ui.PrintBacklinksGroups(groups, errors, retrievalLinks())
}

func printOutlinksResults(source string, links []model.Reference) {
	ui.PrintOutlinksResults(source, links, retrievalLinks())
}

func printOutlinksGroups(groups []model.OutlinksGroup, errors []model.ReferenceInputError) {
	ui.PrintOutlinksGroups(groups, errors, retrievalLinks())
}

func pipeItemsForObjectResults(results []model.Object, sch *schema.Schema) []PipeableItem {
	nameField, _ := ui.ObjectTableColumns(results, sch)
	pipeItems := make([]PipeableItem, len(results))
	for i, r := range results {
		pipeItems[i] = PipeableItem{
			Num:      i + 1,
			ID:       r.ID,
			Content:  ui.ObjectTableName(r, nameField),
			Location: fmt.Sprintf("%s:%d", r.FilePath, r.LineStart),
		}
	}
	return pipeItems
}

func pipeItemsForSectionResults(results []model.Section) []PipeableItem {
	pipeItems := make([]PipeableItem, len(results))
	for i, r := range results {
		pipeItems[i] = PipeableItem{
			Num:      i + 1,
			ID:       r.ID,
			Content:  r.Title,
			Location: fmt.Sprintf("%s:%d", r.FilePath, r.LineStart),
		}
	}
	return pipeItems
}

func pipeItemsForRefResults(results []model.Ref) []PipeableItem {
	pipeItems := make([]PipeableItem, len(results))
	for i, r := range results {
		content := r.RawTarget
		if r.Display != nil && *r.Display != "" && *r.Display != r.RawTarget {
			content = *r.Display + " (" + r.RawTarget + ")"
		}
		line := 0
		if r.Line != nil {
			line = *r.Line
		}
		pipeItems[i] = PipeableItem{
			Num:      i + 1,
			ID:       r.SourceID,
			Content:  content,
			Location: fmt.Sprintf("%s:%d", r.FilePath, line),
		}
	}
	return pipeItems
}

func pipeItemsForLinkResults(results []model.Link) []PipeableItem {
	pipeItems := make([]PipeableItem, len(results))
	for i, r := range results {
		content := r.Display
		if content == "" {
			content = r.RawTarget
		} else if content != r.RawTarget {
			content += " (" + r.RawTarget + ")"
		}
		pipeItems[i] = PipeableItem{
			Num:      i + 1,
			ID:       r.SourceID,
			Content:  content,
			Location: fmt.Sprintf("%s:%d", r.FilePath, r.Line),
		}
	}
	return pipeItems
}

func pipeItemsForTraitResults(results []model.Trait) []PipeableItem {
	pipeItems := make([]PipeableItem, len(results))
	for i, r := range results {
		pipeItems[i] = PipeableItem{
			Num:      i + 1,
			ID:       r.ID,
			Content:  TruncateContent(r.Content, 60),
			Location: fmt.Sprintf("%s:%d", r.FilePath, r.Line),
		}
	}
	return pipeItems
}
