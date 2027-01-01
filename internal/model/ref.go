package model

// Ref is one indexed Raven reference mention: a body wikilink or a
// frontmatter ref field. Query results use this row shape. It is distinct
// from Link, which covers external files and URLs only.
type Ref struct {
	// SourceID is the object or section fragment that contains the mention.
	SourceID string `json:"source_id"`

	// SourceType is the Raven type of SourceID, or "section".
	SourceType string `json:"source_type"`

	FilePath string `json:"file_path"`

	// Line is the 1-indexed source line. Nil for some frontmatter refs.
	Line *int `json:"line,omitempty"`

	PositionStart *int `json:"position_start,omitempty"`
	PositionEnd   *int `json:"position_end,omitempty"`

	// Field is the frontmatter field name. Empty for body wikilinks.
	Field *string `json:"field,omitempty"`

	RawTarget string `json:"raw_target"`

	Display *string `json:"display,omitempty"`

	// TargetID is the resolved object or section id. Nil when unresolved.
	TargetID *string `json:"target_id,omitempty"`

	// TargetType is the Raven type of TargetID, or "section".
	TargetType *string `json:"target_type,omitempty"`

	// Resolution is the index resolution_status: resolved, ambiguous, or missing.
	Resolution string `json:"resolution"`

	// RowID is the index row identity of a ref read by a query. It is stable
	// only within one index snapshot and is never serialized.
	RowID int64 `json:"-"`
}
