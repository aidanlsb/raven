package traitsvc

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aidanlsb/raven/internal/atomicfile"
	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/contenthash"
	"github.com/aidanlsb/raven/internal/dates"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/mutation"
	"github.com/aidanlsb/raven/internal/mutationguard"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/paths"
	"github.com/aidanlsb/raven/internal/refresolve"
	"github.com/aidanlsb/raven/internal/schema"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultlock"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

const traitIDMarker = ":trait:"

type ValueValidationError struct {
	TraitType string
	Cause     error
}

func (e *ValueValidationError) Error() string {
	return fmt.Sprintf("invalid value for trait '@%s': %v", e.TraitType, e.Cause)
}

func (e *ValueValidationError) Suggestion() string {
	return fmt.Sprintf("Use a value compatible with trait '@%s' in schema.yaml", e.TraitType)
}

type BulkResult struct {
	ID       string `json:"id"`
	FilePath string `json:"file_path"`
	Line     int    `json:"line"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	OldValue string `json:"old_value,omitempty"`
	NewValue string `json:"new_value,omitempty"`
}

type BulkPreviewItem struct {
	ID        string `json:"id"`
	FilePath  string `json:"file_path"`
	Line      int    `json:"line"`
	TraitType string `json:"trait_type"`
	Content   string `json:"content"`
	OldValue  string `json:"old_value"`
	NewValue  string `json:"new_value"`
	Added     bool   `json:"added"`
}

type BulkPreview struct {
	Action  string            `json:"action"`
	Items   []BulkPreviewItem `json:"items"`
	Skipped []BulkResult      `json:"skipped,omitempty"`
	Total   int               `json:"total"`
}

type BulkSummary struct {
	Action    string             `json:"action"`
	Results   []BulkResult       `json:"items"`
	Total     int                `json:"total"`
	Modified  int                `json:"modified"`
	Skipped   int                `json:"skipped"`
	Errors    int                `json:"errors"`
	ChangeSet mutation.ChangeSet `json:"-"`
}

type UpdateResult struct {
	Preview *BulkPreview
	Summary *BulkSummary
}

type UpdateRequest struct {
	Refs      []string
	TraitName string
	Value     string
	Confirm   bool
	Bulk      bool
	IfMatch   string
}

type fileBuf struct {
	relPath           string
	absPath           string
	lines             []string
	origLen           int
	insertsBeforeOrig []int
	dirty             bool
}

func (f *fileBuf) content() string {
	return strings.Join(f.lines, "\n")
}

func (f *fileBuf) currentIdxFromOrig(orig1 int) int {
	orig0 := orig1 - 1
	extra := 0
	for _, before := range f.insertsBeforeOrig {
		if before <= orig0 {
			extra++
		}
	}
	return orig0 + extra
}

func (f *fileBuf) recordInsertAtCurrent(cur0 int) {
	origBefore := 0
	for orig1 := 1; orig1 <= f.origLen+1; orig1++ {
		if f.currentIdxFromOrig(orig1) >= cur0+1 {
			origBefore = orig1 - 1
			break
		}
		origBefore = orig1
	}
	f.insertsBeforeOrig = append(f.insertsBeforeOrig, origBefore)
}

type plannedEdit struct {
	ref        string
	relPath    string
	line       int
	oldValue   string
	newValue   string
	added      bool
	traitID    string
	content    string
	skip       bool
	skipReason string
	errReason  string
}

func Update(rt *vaultruntime.Runtime, req UpdateRequest) (*UpdateResult, error) {
	if err := vaultruntime.Require(rt); err != nil {
		return nil, svcerr.Wrap(codes.ErrInvalidInput, "vault runtime is required", err)
	}
	if err := rt.OpenDB(); err != nil {
		return nil, svcerr.Wrap(codes.ErrDatabase, "failed to open index database", err).
			WithSuggestion("Run 'rvn reindex' to rebuild the database")
	}

	traitName := strings.TrimSpace(req.TraitName)
	if traitName == "" {
		return nil, svcerr.New(codes.ErrMissingArgument, "no trait specified").
			WithSuggestion("Usage: rvn update <ref> <trait> [value]")
	}
	if err := validateTraitName(traitName); err != nil {
		return nil, err
	}

	def, err := lookupTraitDef(rt.Schema, traitName, req.Refs)
	if err != nil {
		return nil, err
	}
	resolvedValue, err := resolvedAndValidatedTraitValue(req.Value, traitName, def, rt.Schema)
	if err != nil {
		return nil, err
	}

	if req.Confirm || strings.TrimSpace(req.IfMatch) != "" {
		release, lockErr := vaultlock.AcquireVault(rt.VaultPath)
		if lockErr != nil {
			return nil, svcerr.Wrap(codes.ErrFileWrite, "failed to lock vault for write", lockErr).
				WithSuggestion("Close other writers and try again")
		}
		defer release()
	}

	files := make(map[string]*fileBuf)
	var skipped []BulkResult
	edits := make([]plannedEdit, 0, len(req.Refs))

	for _, ref := range req.Refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		edit, skip, applyErr := planRef(rt, files, ref, traitName, resolvedValue, req.Bulk)
		if applyErr != nil {
			return nil, applyErr
		}
		if skip != nil {
			skipped = append(skipped, *skip)
			continue
		}
		edits = append(edits, *edit)
	}

	if strings.TrimSpace(req.IfMatch) != "" {
		if req.Bulk || len(files) != 1 {
			return nil, svcerr.New(codes.ErrInvalidInput, "--if-match requires a single target file").
				WithSuggestion("Pass --if-match only on a single-target update")
		}
		for _, buf := range files {
			if err := contenthash.Check(buf.absPath, req.IfMatch); err != nil {
				return nil, err
			}
		}
	}

	if !req.Confirm {
		preview := buildPreviewFromEdits(traitName, edits, skipped)
		return &UpdateResult{Preview: preview}, nil
	}
	summary, err := applyEdits(files, edits, skipped)
	if err != nil {
		return nil, err
	}
	return &UpdateResult{Summary: summary}, nil
}

func validateTraitName(name string) error {
	if name == "" {
		return svcerr.New(codes.ErrMissingArgument, "no trait specified").
			WithSuggestion("Usage: rvn update <ref> <trait> [value]")
	}
	for _, r := range name {
		if r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		return svcerr.New(codes.ErrInvalidInput, fmt.Sprintf("invalid trait name %q", name)).
			WithSuggestion("Usage: rvn update <ref> <trait> [value]")
	}
	return nil
}

func lookupTraitDef(sch *schema.Schema, name string, refs []string) (*schema.TraitDefinition, error) {
	if sch == nil {
		return nil, unknownTraitError(name, refs)
	}
	def, ok := sch.Traits[name]
	if !ok || def == nil {
		return nil, unknownTraitError(name, refs)
	}
	return def, nil
}

func unknownTraitError(name string, refs []string) error {
	suggestion := "Define the trait in schema.yaml or run 'rvn schema traits'"
	if len(refs) == 1 && isTraitID(refs[0]) {
		suggestion = fmt.Sprintf("Usage: rvn update <ref> <trait> [value]. Example: rvn update %s todo done", refs[0])
	} else {
		suggestion = "Usage: rvn update <ref> <trait> [value]. " + suggestion
	}
	return svcerr.New(codes.ErrTraitNotFound, fmt.Sprintf("unknown trait %q", name)).
		WithSuggestion(suggestion)
}

func planRef(rt *vaultruntime.Runtime, files map[string]*fileBuf, ref, traitName, newValue string, bulk bool) (*plannedEdit, *BulkResult, error) {
	if isTraitID(ref) {
		return planTraitID(rt, files, ref, traitName, newValue, bulk)
	}
	if fileRef, line, ok := splitLineRef(ref); ok {
		return planLineRef(rt, files, ref, fileRef, line, traitName, newValue, bulk)
	}
	return planObjectOrSection(rt, files, ref, traitName, newValue, bulk)
}

func planTraitID(rt *vaultruntime.Runtime, files map[string]*fileBuf, ref, traitName, newValue string, bulk bool) (*plannedEdit, *BulkResult, error) {
	trait, err := rt.DB.GetTrait(ref)
	if err != nil {
		return nil, nil, svcerr.Wrap(codes.ErrDatabase, "failed to fetch trait from index", err).
			WithSuggestion("Run 'rvn reindex' to rebuild the database")
	}
	if trait == nil {
		filePath, _, _ := splitTraitID(ref)
		skip := BulkResult{ID: ref, FilePath: filePath, Status: "skipped", Reason: "trait not found in index"}
		if !bulk {
			return nil, nil, svcerr.New(codes.ErrTraitNotFound, fmt.Sprintf("trait %q not found", ref)).
				WithSuggestion("Run 'rvn query' to get current trait IDs")
		}
		return nil, &skip, nil
	}
	if err := mutationguard.ValidateContentMutationFilePath(rt.VaultPath, rt.VaultCfg, trait.FilePath); err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: trait.FilePath, Line: trait.Line, Status: "skipped", Reason: err.Error()}, nil
	}

	buf, err := loadFile(rt, files, trait.FilePath)
	if err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: trait.FilePath, Line: trait.Line, Status: "error", Reason: err.Error()}, nil
	}

	lineIdx := buf.currentIdxFromOrig(trait.Line)
	edit, err := applyInlineOnCurrentLine(rt, buf, lineIdx, ref, traitName, newValue)
	if err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: trait.FilePath, Line: trait.Line, Status: "error", Reason: err.Error()}, nil
	}
	return edit, nil, nil
}

func planLineRef(rt *vaultruntime.Runtime, files map[string]*fileBuf, ref, fileRef string, line int, traitName, newValue string, bulk bool) (*plannedEdit, *BulkResult, error) {
	resolved, err := refresolve.Resolve(fileRef, rt, false)
	if err != nil {
		if bulk && (refresolve.IsRefNotFound(err) || refresolve.IsAmbiguousRef(err)) {
			return nil, &BulkResult{ID: ref, Status: "skipped", Reason: err.Error()}, nil
		}
		return nil, nil, refresolve.NormalizeServiceError(err, fileRef)
	}

	relPath, err := filepath.Rel(rt.VaultPath, resolved.FilePath)
	if err != nil {
		relPath = resolved.FilePath
	}
	relPath = paths.NormalizeVaultRelPath(relPath)

	if err := mutationguard.ValidateContentMutationFilePath(rt.VaultPath, rt.VaultCfg, relPath); err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: relPath, Line: line, Status: "skipped", Reason: err.Error()}, nil
	}

	buf, err := loadFile(rt, files, relPath)
	if err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: relPath, Line: line, Status: "error", Reason: err.Error()}, nil
	}

	if line < 1 || line > buf.origLen {
		return nil, nil, invalidLineError(ref, relPath, line, lineReasonOutOfRange)
	}

	lineIdx := buf.currentIdxFromOrig(line)
	if lineIdx < 0 || lineIdx >= len(buf.lines) {
		return nil, nil, invalidLineError(ref, relPath, line, lineReasonOutOfRange)
	}

	doc := parseBuf(rt, buf)
	if err := validateLineTarget(doc, buf.lines, relPath, ref, lineIdx+1, line); err != nil {
		return nil, nil, err
	}

	edit, err := applyInlineOnCurrentLine(rt, buf, lineIdx, ref, traitName, newValue)
	if err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: relPath, Line: line, Status: "error", Reason: err.Error()}, nil
	}
	return edit, nil, nil
}

func applyInlineOnCurrentLine(rt *vaultruntime.Runtime, buf *fileBuf, lineIdx int, ref, traitName, newValue string) (*plannedEdit, error) {
	if lineIdx < 0 || lineIdx >= len(buf.lines) {
		return nil, invalidLineError(ref, buf.relPath, lineIdx+1, lineReasonOutOfRange)
	}
	edit := setTraitOnLine(buf.lines[lineIdx], traitName, newValue)
	line1 := lineIdx + 1
	if edit.Existed && edit.OldValue == newValue {
		return &plannedEdit{
			ref:        ref,
			relPath:    buf.relPath,
			line:       line1,
			oldValue:   edit.OldValue,
			newValue:   newValue,
			added:      false,
			traitID:    traitIDOnLine(parseBuf(rt, buf), rt.Schema, line1, traitName),
			content:    parser.StripTraitAnnotations(edit.Line),
			skip:       true,
			skipReason: "already has target value",
		}, nil
	}

	buf.lines[lineIdx] = edit.Line
	buf.dirty = true
	doc := parseBuf(rt, buf)
	id := traitIDOnLine(doc, rt.Schema, line1, traitName)
	return &plannedEdit{
		ref:      ref,
		relPath:  buf.relPath,
		line:     line1,
		oldValue: edit.OldValue,
		newValue: newValue,
		added:    !edit.Existed,
		traitID:  id,
		content:  parser.StripTraitAnnotations(edit.Line),
	}, nil
}

func planObjectOrSection(rt *vaultruntime.Runtime, files map[string]*fileBuf, ref, traitName, newValue string, bulk bool) (*plannedEdit, *BulkResult, error) {
	resolved, err := refresolve.Resolve(ref, rt, false)
	if err != nil {
		if bulk && (refresolve.IsRefNotFound(err) || refresolve.IsAmbiguousRef(err)) {
			return nil, &BulkResult{ID: ref, Status: "skipped", Reason: err.Error()}, nil
		}
		return nil, nil, refresolve.NormalizeServiceError(err, ref)
	}

	relPath, err := filepath.Rel(rt.VaultPath, resolved.FilePath)
	if err != nil {
		relPath = resolved.FilePath
	}
	relPath = paths.NormalizeVaultRelPath(relPath)

	if err := mutationguard.ValidateContentMutationFilePath(rt.VaultPath, rt.VaultCfg, relPath); err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: relPath, Status: "skipped", Reason: err.Error()}, nil
	}

	buf, err := loadFile(rt, files, relPath)
	if err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: relPath, Status: "error", Reason: err.Error()}, nil
	}

	doc := parseBuf(rt, buf)
	scopeID := resolved.ObjectID
	if !resolved.IsSection {
		scopeID = fileObjectID(doc, resolved.FileObjectID)
	}

	existing := existingScopeTraits(doc, rt.Schema, scopeID, traitName)

	placeLine, insert, err := placementLine(doc, buf.lines, resolved, scopeID)
	if err != nil {
		if !bulk {
			return nil, nil, err
		}
		return nil, &BulkResult{ID: ref, FilePath: relPath, Status: "error", Reason: err.Error()}, nil
	}

	if scopeTraitExistsElsewhere(existing, placeLine) {
		return nil, nil, duplicateTraitError(existing, traitName)
	}

	var (
		edit  lineTraitEdit
		line1 int
	)
	if insert {
		edit = setTraitOnLine("", traitName, newValue)
		idx := placeLine - 1
		if idx < 0 {
			idx = 0
		}
		buf.lines = insertLine(buf.lines, idx, edit.Line)
		buf.recordInsertAtCurrent(idx)
		buf.dirty = true
		line1 = idx + 1
	} else {
		idx := placeLine - 1
		if idx < 0 || idx >= len(buf.lines) {
			return nil, nil, svcerr.New(codes.ErrInvalidInput, "placement line out of range")
		}
		edit = setTraitOnLine(buf.lines[idx], traitName, newValue)
		if edit.Existed && edit.OldValue == newValue {
			id := traitIDOnLine(doc, rt.Schema, placeLine, traitName)
			return &plannedEdit{
				ref:        ref,
				relPath:    buf.relPath,
				line:       placeLine,
				oldValue:   edit.OldValue,
				newValue:   newValue,
				added:      false,
				traitID:    id,
				content:    parser.StripTraitAnnotations(edit.Line),
				skip:       true,
				skipReason: "already has target value",
			}, nil, nil
		}
		buf.lines[idx] = edit.Line
		buf.dirty = true
		line1 = placeLine
	}

	doc = parseBuf(rt, buf)
	id := traitIDOnLine(doc, rt.Schema, line1, traitName)
	return &plannedEdit{
		ref:      ref,
		relPath:  buf.relPath,
		line:     line1,
		oldValue: edit.OldValue,
		newValue: newValue,
		added:    !edit.Existed,
		traitID:  id,
		content:  parser.StripTraitAnnotations(edit.Line),
	}, nil, nil
}

func duplicateTraitError(existing []*model.Trait, traitName string) error {
	ids := make([]string, 0, len(existing))
	for _, t := range existing {
		if t == nil || t.ID == "" {
			continue
		}
		ids = append(ids, t.ID)
	}
	message := fmt.Sprintf("trait '@%s' already exists", traitName)
	suggestion := "Update an existing trait by ID instead of adding a duplicate"
	if len(ids) == 1 {
		message = fmt.Sprintf("trait '@%s' already exists at %s", traitName, ids[0])
		suggestion = fmt.Sprintf("Update the existing trait with: rvn update %s %s <value>", ids[0], traitName)
	} else if len(ids) > 1 {
		message = fmt.Sprintf("trait '@%s' already exists %d times: %s", traitName, len(ids), strings.Join(ids, ", "))
		suggestion = fmt.Sprintf("Update existing traits by ID, e.g. pipe IDs to: rvn update --stdin %s <value> --confirm", traitName)
	}
	return svcerr.New(codes.ErrTraitExists, message).
		WithSuggestion(suggestion).
		WithDetails(map[string]any{"existing_trait_ids": ids})
}

func scopeTraitExistsElsewhere(existing []*model.Trait, placeLine int) bool {
	for _, t := range existing {
		if t != nil && t.Line != placeLine {
			return true
		}
	}
	return false
}

func placementLine(doc *parser.ParsedDocument, lines []string, resolved *refresolve.ResolveResult, scopeID string) (line int, insert bool, err error) {
	if resolved.IsSection {
		return sectionPlacement(doc, lines, scopeID)
	}
	return objectPlacement(doc, lines)
}

func sectionPlacement(doc *parser.ParsedDocument, lines []string, sectionID string) (int, bool, error) {
	var section *model.Section
	for _, s := range doc.Sections {
		if s != nil && s.ID == sectionID {
			section = s
			break
		}
	}
	if section == nil {
		return 0, false, svcerr.New(codes.ErrRefNotFound, fmt.Sprintf("target section not found: %s", sectionID)).
			WithSuggestion("Use an existing section slug/id")
	}

	firstBody := section.LineStart // 1-indexed heading → 0-based first body = LineStart
	endExclusive := len(lines)
	if section.LineEnd != nil {
		endExclusive = *section.LineEnd
		if endExclusive > len(lines) {
			endExclusive = len(lines)
		}
	}
	return placementInRange(lines, firstBody, endExclusive)
}

func objectPlacement(doc *parser.ParsedDocument, lines []string) (int, bool, error) {
	firstBody := 0
	if doc != nil && doc.HasFrontmatter {
		firstBody = doc.FrontmatterEndLine
		if firstBody < 0 {
			firstBody = 0
		}
	}
	endExclusive := len(lines)
	if doc != nil {
		for _, section := range doc.Sections {
			if section == nil {
				continue
			}
			headingIdx := section.LineStart - 1
			if headingIdx >= firstBody && headingIdx < endExclusive {
				endExclusive = headingIdx
			}
		}
	}
	return placementInRange(lines, firstBody, endExclusive)
}

func placementInRange(lines []string, start, endExclusive int) (int, bool, error) {
	if start < 0 {
		start = 0
	}
	if endExclusive > len(lines) {
		endExclusive = len(lines)
	}
	if start > endExclusive {
		start = endExclusive
	}
	if start >= len(lines) || start >= endExclusive {
		return start + 1, true, nil
	}
	for i := start; i < endExclusive; i++ {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		if isTraitOnlyLine(lines[i]) {
			return i + 1, false, nil
		}
		break
	}
	return start + 1, true, nil
}

func existingScopeTraits(doc *parser.ParsedDocument, sch *schema.Schema, scopeID, traitName string) []*model.Trait {
	if doc == nil {
		return nil
	}
	var matches []*model.Trait
	n := 0
	for _, t := range doc.Traits {
		if t == nil {
			continue
		}
		if sch != nil {
			if _, defined := sch.Traits[t.TraitType]; !defined {
				continue
			}
		}
		id := fmt.Sprintf("%s:trait:%d", doc.FilePath, n)
		n++
		if t.TraitType != traitName || t.ParentScopeID != scopeID {
			continue
		}
		clone := *t
		clone.ID = id
		matches = append(matches, &clone)
	}
	return matches
}

func traitIDOnLine(doc *parser.ParsedDocument, sch *schema.Schema, line int, name string) string {
	if doc == nil {
		return ""
	}
	found := ""
	n := 0
	for _, t := range doc.Traits {
		if t == nil {
			continue
		}
		if sch != nil {
			if _, defined := sch.Traits[t.TraitType]; !defined {
				continue
			}
		}
		id := fmt.Sprintf("%s:trait:%d", doc.FilePath, n)
		n++
		if t.Line == line && t.TraitType == name {
			found = id
		}
	}
	return found
}

func fileObjectID(doc *parser.ParsedDocument, fallback string) string {
	if doc != nil && len(doc.Objects) > 0 && doc.Objects[0] != nil && doc.Objects[0].ID != "" {
		return doc.Objects[0].ID
	}
	return fallback
}

func parseBuf(rt *vaultruntime.Runtime, buf *fileBuf) *parser.ParsedDocument {
	doc, err := parser.ParseDocumentWithOptions(buf.content(), buf.absPath, rt.VaultPath, rt.ParseOptions)
	if err != nil {
		return nil
	}
	return doc
}

func loadFile(rt *vaultruntime.Runtime, files map[string]*fileBuf, relPath string) (*fileBuf, error) {
	relPath = paths.NormalizeVaultRelPath(relPath)
	if buf, ok := files[relPath]; ok {
		return buf, nil
	}
	abs := relPath
	if !filepath.IsAbs(relPath) {
		abs = filepath.Join(rt.VaultPath, relPath)
	}
	content, err := atomicfile.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, svcerr.Wrap(codes.ErrFileNotFound, fmt.Sprintf("file does not exist: %s", relPath), err)
		}
		return nil, svcerr.Wrap(codes.ErrFileRead, fmt.Sprintf("failed to read file: %s", relPath), err)
	}
	lines := strings.Split(string(content), "\n")
	buf := &fileBuf{
		relPath: relPath,
		absPath: abs,
		lines:   lines,
		origLen: len(lines),
	}
	files[relPath] = buf
	return buf, nil
}

func buildPreviewFromEdits(traitName string, edits []plannedEdit, extraSkipped []BulkResult) *BulkPreview {
	items := make([]BulkPreviewItem, 0, len(edits))
	skipped := append([]BulkResult{}, extraSkipped...)
	for _, edit := range edits {
		if edit.skip {
			skipped = append(skipped, BulkResult{
				ID:       edit.traitID,
				FilePath: edit.relPath,
				Line:     edit.line,
				Status:   "skipped",
				Reason:   edit.skipReason,
				OldValue: edit.oldValue,
				NewValue: edit.newValue,
			})
			continue
		}
		if edit.errReason != "" {
			skipped = append(skipped, BulkResult{
				ID:       edit.ref,
				FilePath: edit.relPath,
				Line:     edit.line,
				Status:   "error",
				Reason:   edit.errReason,
			})
			continue
		}
		id := edit.traitID
		if id == "" {
			id = edit.ref
		}
		items = append(items, BulkPreviewItem{
			ID:        id,
			FilePath:  edit.relPath,
			Line:      edit.line,
			TraitType: traitName,
			Content:   edit.content,
			OldValue:  edit.oldValue,
			NewValue:  edit.newValue,
			Added:     edit.added,
		})
	}
	return &BulkPreview{Action: "update-trait", Items: items, Skipped: skipped, Total: len(items)}
}

func applyEdits(files map[string]*fileBuf, edits []plannedEdit, extraSkipped []BulkResult) (*BulkSummary, error) {
	results := make([]BulkResult, 0, len(edits)+len(extraSkipped))
	results = append(results, extraSkipped...)
	modified := 0
	skipped := len(extraSkipped)
	errored := 0
	changes := mutation.NewChangeSet()

	written := make(map[string]error)
	for rel, buf := range files {
		if !buf.dirty {
			continue
		}
		if err := atomicfile.WriteFile(buf.absPath, []byte(buf.content()), 0o644); err != nil {
			written[rel] = err
			continue
		}
		changes.AddChanged(rel)
		written[rel] = nil
	}

	for _, edit := range edits {
		id := edit.traitID
		if id == "" {
			id = edit.ref
		}
		if writeErr, ok := written[edit.relPath]; ok && writeErr != nil {
			results = append(results, BulkResult{
				ID: id, FilePath: edit.relPath, Line: edit.line,
				Status: "error", Reason: fmt.Sprintf("failed to write file: %v", writeErr),
			})
			errored++
			continue
		}
		if edit.skip {
			results = append(results, BulkResult{
				ID: id, FilePath: edit.relPath, Line: edit.line,
				Status: "skipped", Reason: edit.skipReason,
				OldValue: edit.oldValue, NewValue: edit.newValue,
			})
			skipped++
			continue
		}
		if edit.errReason != "" {
			results = append(results, BulkResult{
				ID: id, FilePath: edit.relPath, Line: edit.line,
				Status: "error", Reason: edit.errReason,
			})
			errored++
			continue
		}
		results = append(results, BulkResult{
			ID: id, FilePath: edit.relPath, Line: edit.line,
			Status: "modified", OldValue: edit.oldValue, NewValue: edit.newValue,
		})
		modified++
	}

	return &BulkSummary{
		Action:    "update-trait",
		Results:   results,
		Total:     len(edits) + len(extraSkipped),
		Modified:  modified,
		Skipped:   skipped,
		Errors:    errored,
		ChangeSet: changes,
	}, nil
}

func resolvedAndValidatedTraitValue(rawValue, traitType string, def *schema.TraitDefinition, sch *schema.Schema) (string, error) {
	if def == nil && sch != nil {
		def = sch.Traits[traitType]
	}
	if def == nil {
		return rawValue, nil
	}

	if strings.TrimSpace(rawValue) == "" {
		if def.IsBoolean() {
			return "", nil
		}
		return "", &ValueValidationError{
			TraitType: traitType,
			Cause:     fmt.Errorf("trait '@%s' expects a value", traitType),
		}
	}

	resolved := rawValue
	if def.Type == schema.FieldTypeDate {
		if dateValue, ok, _ := dates.CalendarDateForInput(rawValue, time.Now()); ok {
			resolved = dateValue
		}
	}

	parsed := parser.ParseTraitValue(resolved)
	if err := schema.ValidateTraitValue(def, parsed); err != nil {
		return "", &ValueValidationError{TraitType: traitType, Cause: err}
	}
	return resolved, nil
}

func isTraitID(ref string) bool {
	_, _, ok := splitTraitID(ref)
	return ok
}

func splitTraitID(ref string) (filePath string, index int, ok bool) {
	i := strings.LastIndex(ref, traitIDMarker)
	if i <= 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(ref[i+len(traitIDMarker):])
	if err != nil || n < 0 {
		return "", 0, false
	}
	filePath = ref[:i]
	if filePath == "" {
		return "", 0, false
	}
	return filePath, n, true
}

// ResolveTraitIDs remains for tests that pin index lookup of trait IDs.
func ResolveTraitIDs(db *index.Database, ids []string) ([]model.Trait, []BulkResult, error) {
	results := make([]model.Trait, 0, len(ids))
	var skipped []BulkResult

	for _, id := range ids {
		if !isTraitID(id) {
			skipped = append(skipped, BulkResult{ID: id, Status: "skipped", Reason: "invalid trait ID format"})
			continue
		}

		trait, err := db.GetTrait(id)
		if err != nil {
			return nil, nil, svcerr.Wrap(codes.ErrDatabase, "failed to fetch trait from index", err).WithSuggestion("Run 'rvn reindex' to rebuild the database")
		}
		if trait == nil {
			filePath, _, _ := splitTraitID(id)
			skipped = append(skipped, BulkResult{ID: id, FilePath: filePath, Status: "skipped", Reason: "trait not found in index"})
			continue
		}

		results = append(results, *trait)
	}

	return results, skipped, nil
}
