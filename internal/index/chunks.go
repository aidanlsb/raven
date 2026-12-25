package index

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/aidanlsb/raven/internal/dates"
	"github.com/aidanlsb/raven/internal/fieldvalue"
	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/schema"
)

// maxChunkBodyBytes caps the note text in one chunk. It is about 500 tokens of
// English, which fits the smallest context windows of common embedding models.
const maxChunkBodyBytes = 2000

// textChunk is one unit of text to embed. ScopeID is the object or section a
// match on the chunk returns.
type textChunk struct {
	ScopeID    string
	Title      string
	FileTitle  string
	FileObject string
	Text       string
	BodyOffset int
}

func (c textChunk) hash() string {
	sum := sha256.Sum256([]byte(c.Text))
	return hex.EncodeToString(sum[:])
}

func indexChunksWithStmt(stmt *sql.Stmt, doc *parser.ParsedDocument, sch *schema.Schema) error {
	for _, chunk := range documentChunks(doc, sch) {
		if _, err := stmt.Exec(
			chunk.ScopeID,
			chunk.FileObject,
			doc.FilePath,
			chunk.Title,
			chunk.FileTitle,
			chunk.Text,
			chunk.BodyOffset,
			chunk.hash(),
		); err != nil {
			return err
		}
	}
	return nil
}

// documentChunks splits a document into one object chunk plus one chunk per
// section that has text of its own. Long text is split into several chunks with
// the same scope.
func documentChunks(doc *parser.ParsedDocument, sch *schema.Schema) []textChunk {
	lines := strings.Split(doc.RawContent, "\n")
	titles := make(map[string]string, len(doc.Objects))

	var chunks []textChunk
	for _, obj := range doc.Objects {
		title := objectFTSTitle(obj, sch)
		titles[obj.ID] = title

		fields := objectChunkFields(obj, title, sch)
		preamble := documentPreamble(doc, lines)
		if title == obj.ID && fields == "" && preamble == "" {
			// Only an ID, such as a daily note with nothing before its headings.
			continue
		}
		header := obj.Type + ": " + title
		separator := "\n\n"
		if fields != "" {
			separator = "\n"
		}
		for i, part := range splitChunkBody(strings.TrimSpace(fields + "\n\n" + preamble)) {
			chunk := textChunk{ScopeID: obj.ID, FileObject: obj.ID, Title: title, FileTitle: title}
			// The first snippet shows the type and name, which may be all there
			// is. Later snippets start at the note's own text.
			if i > 0 {
				separator = "\n\n"
				chunk.BodyOffset = len(header) + len(separator)
			}
			chunk.Text = strings.TrimSpace(header + separator + part)
			chunks = append(chunks, chunk)
		}
	}

	sections := make(map[string]*model.Section, len(doc.Sections))
	for _, section := range doc.Sections {
		sections[section.ID] = section
	}
	for _, section := range doc.Sections {
		body := sectionBody(lines, section)
		if body == "" {
			continue
		}
		fileTitle := titles[section.FileObjectID]
		header := sectionHeadingPath(section, sections, fileTitle)
		for _, part := range splitChunkBody(body) {
			chunks = append(chunks, textChunk{
				ScopeID:    section.ID,
				FileObject: section.FileObjectID,
				Title:      section.Title,
				FileTitle:  fileTitle,
				Text:       header + "\n\n" + part,
				BodyOffset: len(header) + 2,
			})
		}
	}
	return chunks
}

// objectChunkFields renders the text-bearing schema fields, one per line.
func objectChunkFields(obj *model.Object, title string, sch *schema.Schema) string {
	if sch == nil || sch.Types[obj.Type] == nil {
		return ""
	}
	typeDef := sch.Types[obj.Type]
	names := make([]string, 0, len(typeDef.Fields))
	for name := range typeDef.Fields {
		names = append(names, name)
	}
	sort.Strings(names)

	var fieldLines []string
	for _, name := range names {
		value, ok := obj.Fields[name]
		if !ok || name == typeDef.NameField || typeDef.Fields[name] == nil {
			continue
		}
		if text := chunkFieldText(value, typeDef.Fields[name].Type); text != "" && text != title {
			fieldLines = append(fieldLines, name+": "+text)
		}
	}
	return strings.Join(fieldLines, "\n")
}

// chunkFieldText renders a field for embedding, or "" for field types that RQL
// filters handle better than similarity does.
func chunkFieldText(value fieldvalue.FieldValue, fieldType schema.FieldType) string {
	isRef := false
	switch fieldType {
	case schema.FieldTypeString, schema.FieldTypeStringArray, schema.FieldTypeEnum, schema.FieldTypeEnumArray:
	case schema.FieldTypeRef, schema.FieldTypeRefArray:
		isRef = true
	default:
		return ""
	}

	items, ok := value.AsArray()
	if !ok {
		items = []fieldvalue.FieldValue{value}
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.AsString()
		if !ok {
			continue
		}
		if isRef || item.IsRef() {
			text = readableRefTarget(text)
		}
		if text = strings.Join(strings.Fields(text), " "); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, ", ")
}

// readableRefTarget turns "company/drakes-brewing-co" into "drakes brewing co".
// It uses the reference as written, not the target's title, so renaming a
// target's title does not change the chunks of every note that links to it.
func readableRefTarget(target string) string {
	target = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(target), "[["), "]]")
	target, _, _ = strings.Cut(target, "|")
	base := path.Base(strings.TrimSuffix(target, ".md"))
	if base == "." || base == "/" || dates.IsValidDate(base) {
		return strings.Trim(base, "./")
	}
	return strings.NewReplacer("-", " ", "_", " ", "#", " ").Replace(base)
}

// documentPreamble returns the body text before the first heading.
func documentPreamble(doc *parser.ParsedDocument, lines []string) string {
	start := 0
	if doc.HasFrontmatter {
		start = doc.FrontmatterEndLine
	}
	end := len(lines)
	for _, section := range doc.Sections {
		if section.LineStart-1 < end {
			end = section.LineStart - 1
		}
	}
	if start >= end {
		return ""
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}

// sectionBody returns a section's own text without its heading or subsections.
func sectionBody(lines []string, section *model.Section) string {
	content := extractSectionContent(lines, section.LineStart, section.LineEnd)
	heading, body, _ := strings.Cut(content, "\n")
	if !strings.HasPrefix(strings.TrimSpace(heading), "#") {
		// A setext heading puts its underline on the second line.
		_, body, _ = strings.Cut(body, "\n")
	}
	return strings.TrimSpace(body)
}

// sectionHeadingPath renders "Note title > Parent heading > Heading".
func sectionHeadingPath(section *model.Section, sections map[string]*model.Section, fileTitle string) string {
	var titles []string
	for current := section; current != nil; {
		titles = append([]string{current.Title}, titles...)
		if current.ParentSectionID == nil {
			break
		}
		current = sections[*current.ParentSectionID]
	}
	if fileTitle != "" && fileTitle != titles[0] {
		titles = append([]string{fileTitle}, titles...)
	}
	return strings.Join(titles, " > ")
}

// splitChunkBody splits text at the largest boundary that keeps each part under
// maxChunkBodyBytes: paragraphs, then lines, then words. It always returns at
// least one part, which is empty for empty text.
func splitChunkBody(body string) []string {
	return splitAtBoundaries(body, []string{"\n\n", "\n", " "})
}

func splitAtBoundaries(text string, separators []string) []string {
	if len(text) <= maxChunkBodyBytes {
		return []string{text}
	}
	if len(separators) == 0 {
		return splitAtRunes(text)
	}

	sep := separators[0]
	var parts []string
	current := ""
	flush := func() {
		if strings.TrimSpace(current) != "" {
			parts = append(parts, strings.Trim(current, "\n"))
		}
		current = ""
	}
	for _, piece := range strings.Split(text, sep) {
		if len(piece) > maxChunkBodyBytes {
			flush()
			parts = append(parts, splitAtBoundaries(piece, separators[1:])...)
			continue
		}
		if current != "" && len(current)+len(sep)+len(piece) > maxChunkBodyBytes {
			flush()
		}
		if current != "" {
			current += sep
		}
		current += piece
	}
	flush()
	return parts
}

func splitAtRunes(text string) []string {
	var parts []string
	for len(text) > maxChunkBodyBytes {
		end := maxChunkBodyBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		parts = append(parts, text[:end])
		text = text[end:]
	}
	return append(parts, text)
}
