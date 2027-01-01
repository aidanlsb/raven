package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/query"
	"github.com/aidanlsb/raven/internal/querysvc"
	"github.com/aidanlsb/raven/internal/ui"
)

// renderCanonicalQueryHuman renders a successful canonical query response as
// human-readable output (tables, IDs, counts, or an interactive picker). The
// canonical handler emits a typed service result, so this dispatcher
// type-asserts the payload rather than rehydrating a generic map envelope. The
// canonical handler already loaded and validated the schema; the schema.Load
// calls here are best-effort display enrichment.
func renderCanonicalQueryHuman(queryStr string, data interface{}, browse bool) error {
	switch payload := data.(type) {
	case querysvc.QueryCountResult:
		fmt.Println(payload.Total)
		return nil
	case querysvc.QueryIDsResult:
		for _, id := range payload.IDs {
			fmt.Println(id)
		}
		return nil
	case querysvc.QueryObjectResult:
		objects := objectsFromItems(payload.Items)
		projected := ui.NewProjected(objectProjected(payload.Items))
		label := queryLabelOrParse(payload.Type, queryStr)
		sch, _ := loadSchemaSafe(getVaultPath())
		if browse {
			if len(objects) == 0 {
				printQueryObjectResults(queryStr, label, objects, sch, payload.Total, projected)
				return nil
			}
			return browseQueryResults(browseItemsForObjectResults(objects, sch), objectBrowseHeaders(objects, sch), objectBrowseLayout(objects, sch))
		}
		if ShouldUsePipeFormat() {
			WritePipeableList(os.Stdout, withProjectedPipeColumns(pipeItemsForObjectResults(objects, sch), projected))
			return nil
		}
		printQueryObjectResults(queryStr, label, objects, sch, payload.Total, projected)
		return nil
	case querysvc.QueryTraitResult:
		traits := traitsFromItems(payload.Items)
		projected := ui.NewProjected(traitProjected(payload.Items))
		label := queryLabelOrParse(payload.Trait, queryStr)
		if browse {
			if len(traits) == 0 {
				printQueryTraitResults(queryStr, label, traits, payload.Total, projected)
				return nil
			}
			return browseQueryResults(browseItemsForTraitResults(traits), traitBrowseHeaders(), ui.TraitLayout())
		}
		if ShouldUsePipeFormat() {
			WritePipeableList(os.Stdout, withProjectedPipeColumns(pipeItemsForTraitResults(traits), projected))
			return nil
		}
		printQueryTraitResults(queryStr, label, traits, payload.Total, projected)
		return nil
	case querysvc.QuerySectionResult:
		sections := sectionsFromItems(payload.Items)
		projected := ui.NewProjected(sectionProjected(payload.Items))
		if browse {
			if len(sections) == 0 {
				printQuerySectionResults(queryStr, sections, payload.Total, projected)
				return nil
			}
			return browseQueryResults(browseItemsForSectionResults(sections), sectionBrowseHeaders(), ui.SearchLayout())
		}
		if ShouldUsePipeFormat() {
			WritePipeableList(os.Stdout, withProjectedPipeColumns(pipeItemsForSectionResults(sections), projected))
			return nil
		}
		printQuerySectionResults(queryStr, sections, payload.Total, projected)
		return nil
	case querysvc.QueryLinkResult:
		links := linksFromItems(payload.Items)
		projected := ui.NewProjected(linkProjected(payload.Items))
		if browse {
			if len(links) == 0 {
				printQueryLinkResults(queryStr, links, payload.Total, projected)
				return nil
			}
			return browseQueryResults(browseItemsForLinkResults(links), linkBrowseHeaders(), ui.SearchLayout())
		}
		if ShouldUsePipeFormat() {
			WritePipeableList(os.Stdout, withProjectedPipeColumns(pipeItemsForLinkResults(links), projected))
			return nil
		}
		printQueryLinkResults(queryStr, links, payload.Total, projected)
		return nil
	case querysvc.QueryRefResult:
		refs := refsFromItems(payload.Items)
		projected := ui.NewProjected(refProjected(payload.Items))
		if browse {
			if len(refs) == 0 {
				printQueryRefResults(queryStr, refs, payload.Total, projected)
				return nil
			}
			return browseQueryResults(browseItemsForRefResults(refs), refBrowseHeaders(), ui.SearchLayout())
		}
		if ShouldUsePipeFormat() {
			WritePipeableList(os.Stdout, withProjectedPipeColumns(pipeItemsForRefResults(refs), projected))
			return nil
		}
		printQueryRefResults(queryStr, refs, payload.Total, projected)
		return nil
	default:
		return handleErrorMsg(ErrInternal, "unexpected query result shape", "")
	}
}

// queryLabelOrParse returns the explicit type/trait label from the typed
// payload when present, falling back to the parsed query root otherwise. Saved
// queries carry no type/trait discriminator, so the label is recovered from the
// resolved query string.
func queryLabelOrParse(label, queryStr string) string {
	if label != "" {
		return label
	}
	parsed, err := query.Parse(queryStr)
	if err != nil {
		return ""
	}
	return parsed.TypeName
}

func listSavedQueries(queries []querysvc.SavedQueryPayload) error {
	fmt.Println(ui.SectionHeader("Saved queries"))
	if len(queries) == 0 {
		fmt.Println(ui.Bullet(ui.Hint("(none defined)")))
		fmt.Printf("\n%s\n", ui.Hint("Define queries in raven.yaml under 'queries:'"))
		return nil
	}
	for _, q := range queries {
		desc := q.Description
		if desc == "" {
			desc = q.Query
		}
		if len(q.Args) > 0 {
			fmt.Println(ui.Bullet(fmt.Sprintf("%s %s %s", ui.Bold.Render(q.Name), desc, ui.Hint("(args: "+strings.Join(q.Args, ", ")+")"))))
			continue
		}
		fmt.Println(ui.Bullet(fmt.Sprintf("%s %s", ui.Bold.Render(q.Name), desc)))
	}
	return nil
}

// objectsFromItems adapts the typed query payload items into the model rows the
// shared retrieval renderers consume. It is a thin field copy with no map
// decoding: the canonical handler emits typed service items in-process.
func objectsFromItems(items []querysvc.ObjectItem) []model.Object {
	results := make([]model.Object, 0, len(items))
	for _, item := range items {
		results = append(results, model.Object{
			ID:        item.ID,
			Type:      item.Type,
			Fields:    item.Fields,
			FilePath:  item.FilePath,
			LineStart: item.Line,
		})
	}
	return results
}

func traitsFromItems(items []querysvc.TraitItem) []model.Trait {
	results := make([]model.Trait, 0, len(items))
	for _, item := range items {
		trait := model.Trait{
			ID:            item.ID,
			TraitType:     item.TraitType,
			Content:       item.Content,
			FilePath:      item.FilePath,
			Line:          item.Line,
			ParentScopeID: item.ScopeID,
		}
		trait.SetIndexValueString(item.Value)
		results = append(results, trait)
	}
	return results
}

func sectionsFromItems(items []querysvc.SectionItem) []model.Section {
	results := make([]model.Section, 0, len(items))
	for _, item := range items {
		results = append(results, model.Section{
			ID:              item.ID,
			FileObjectID:    item.FileObjectID,
			FilePath:        item.FilePath,
			Slug:            item.Slug,
			Title:           item.Title,
			Level:           item.Level,
			LineStart:       item.LineStart,
			LineEnd:         item.LineEnd,
			SubtreeLineEnd:  item.SubtreeLineEnd,
			ParentSectionID: item.ParentSectionID,
		})
	}
	return results
}

func refsFromItems(items []querysvc.RefItem) []model.Ref {
	results := make([]model.Ref, 0, len(items))
	for _, item := range items {
		results = append(results, model.Ref{
			SourceID:      item.SourceID,
			SourceType:    item.SourceType,
			FilePath:      item.FilePath,
			Line:          item.Line,
			PositionStart: item.PositionStart,
			PositionEnd:   item.PositionEnd,
			Field:         item.Field,
			RawTarget:     item.RawTarget,
			Display:       item.Display,
			TargetID:      item.TargetID,
			TargetType:    item.TargetType,
			Resolution:    item.Resolution,
		})
	}
	return results
}

func linksFromItems(items []querysvc.LinkItem) []model.Link {
	results := make([]model.Link, 0, len(items))
	for _, item := range items {
		results = append(results, model.Link{
			SourceID:      item.SourceID,
			SourceType:    item.SourceType,
			FilePath:      item.FilePath,
			Line:          item.Line,
			PositionStart: item.PositionStart,
			PositionEnd:   item.PositionEnd,
			RawTarget:     item.RawTarget,
			Display:       item.Display,
			IsImage:       item.IsImage,
			Scheme:        item.Scheme,
			Ext:           item.Ext,
			NormalizedKey: item.NormalizedKey,
		})
	}
	return results
}

// withProjectedPipeColumns appends one pipe column per projection, after the
// standard columns, so the ID stays in the second column.
func withProjectedPipeColumns(items []PipeableItem, projected ui.Projected) []PipeableItem {
	if len(projected.Names) == 0 {
		return items
	}
	for i := range items {
		items[i].Extra = projected.Cells(i)
	}
	return items
}

func objectProjected(items []querysvc.ObjectItem) []map[string][]any {
	rows := make([]map[string][]any, len(items))
	for i, item := range items {
		rows[i] = item.Projected
	}
	return rows
}

func traitProjected(items []querysvc.TraitItem) []map[string][]any {
	rows := make([]map[string][]any, len(items))
	for i, item := range items {
		rows[i] = item.Projected
	}
	return rows
}

func sectionProjected(items []querysvc.SectionItem) []map[string][]any {
	rows := make([]map[string][]any, len(items))
	for i, item := range items {
		rows[i] = item.Projected
	}
	return rows
}

func refProjected(items []querysvc.RefItem) []map[string][]any {
	rows := make([]map[string][]any, len(items))
	for i, item := range items {
		rows[i] = item.Projected
	}
	return rows
}

func linkProjected(items []querysvc.LinkItem) []map[string][]any {
	rows := make([]map[string][]any, len(items))
	for i, item := range items {
		rows[i] = item.Projected
	}
	return rows
}
