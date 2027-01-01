package query

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/aidanlsb/raven/internal/fieldvalue"
	"github.com/aidanlsb/raven/internal/model"
	"github.com/aidanlsb/raven/internal/sqlutil"
)

// wrapQueryExecError wraps a database execution error with a concise, stable
// message. The generated SQL is intentionally omitted so it does not leak into
// user/agent-facing DATABASE_ERROR messages; the underlying DB error is
// preserved via %w for programmatic inspection.
func wrapQueryExecError(err error) error {
	if err == nil {
		return nil
	}
	if IsFTSQuerySyntaxError(err) {
		return newExecutionError(
			"invalid full-text search query",
			"Quote special characters or simplify the content() query and retry.",
			err,
		)
	}
	return fmt.Errorf("query failed: %w", err)
}

// IsFTSQuerySyntaxError reports whether err is an SQLite FTS MATCH syntax
// failure rather than a corrupt index.
func IsFTSQuerySyntaxError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(strings.TrimSpace(err.Error()))
	return strings.Contains(message, "fts5: syntax error") ||
		strings.Contains(message, "malformed match expression") ||
		strings.Contains(message, "unterminated string") ||
		strings.Contains(message, "no such column:")
}

func scanObjectRows(rows *sql.Rows) ([]model.Object, error) {
	return sqlutil.ScanRows(rows, func(rows *sql.Rows) (model.Object, error) {
		var r model.Object
		var fieldsJSON string
		if err := rows.Scan(&r.ID, &r.Type, &fieldsJSON, &r.FilePath, &r.LineStart); err != nil {
			return model.Object{}, err
		}
		fields, err := fieldvalue.FieldsFromJSON([]byte(fieldsJSON))
		if err != nil || fields == nil {
			fields = make(map[string]fieldvalue.FieldValue)
		}
		r.Fields = fields
		return r, nil
	})
}

func scanTraitRows(rows *sql.Rows) ([]model.Trait, error) {
	return sqlutil.ScanRows(rows, func(rows *sql.Rows) (model.Trait, error) {
		var r model.Trait
		var value sql.NullString
		if err := rows.Scan(&r.ID, &r.TraitType, &value, &r.Content, &r.FilePath, &r.Line, &r.ParentScopeID); err != nil {
			return model.Trait{}, err
		}
		if value.Valid {
			s := value.String
			r.SetIndexValueString(&s)
		}
		return r, nil
	})
}

func scanSectionRows(rows *sql.Rows) ([]model.Section, error) {
	return sqlutil.ScanRows(rows, func(rows *sql.Rows) (model.Section, error) {
		var r model.Section
		if err := rows.Scan(
			&r.ID,
			&r.FileObjectID,
			&r.FilePath,
			&r.Slug,
			&r.Title,
			&r.Level,
			&r.LineStart,
			&r.LineEnd,
			&r.SubtreeLineEnd,
			&r.ParentSectionID,
		); err != nil {
			return model.Section{}, err
		}
		return r, nil
	})
}

func scanRefRows(rows *sql.Rows) ([]model.Ref, error) {
	return sqlutil.ScanRows(rows, func(rows *sql.Rows) (model.Ref, error) {
		var r model.Ref
		var sourceType, field, display, targetID, targetType sql.NullString
		var line, start, end sql.NullInt64
		if err := rows.Scan(
			&r.SourceID,
			&sourceType,
			&r.FilePath,
			&line,
			&start,
			&end,
			&field,
			&r.RawTarget,
			&display,
			&targetID,
			&targetType,
			&r.Resolution,
			&r.RowID,
		); err != nil {
			return model.Ref{}, err
		}
		if sourceType.Valid {
			r.SourceType = sourceType.String
		}
		if line.Valid {
			v := int(line.Int64)
			r.Line = &v
		}
		if start.Valid {
			v := int(start.Int64)
			r.PositionStart = &v
		}
		if end.Valid {
			v := int(end.Int64)
			r.PositionEnd = &v
		}
		if field.Valid {
			r.Field = &field.String
		}
		if display.Valid {
			r.Display = &display.String
		}
		if targetID.Valid {
			r.TargetID = &targetID.String
		}
		if targetType.Valid {
			r.TargetType = &targetType.String
		}
		return r, nil
	})
}

func scanLinkRows(rows *sql.Rows) ([]model.Link, error) {
	return sqlutil.ScanRows(rows, func(rows *sql.Rows) (model.Link, error) {
		var r model.Link
		if err := rows.Scan(
			&r.SourceID,
			&r.SourceType,
			&r.FilePath,
			&r.Line,
			&r.PositionStart,
			&r.PositionEnd,
			&r.RawTarget,
			&r.Display,
			&r.IsImage,
			&r.Scheme,
			&r.Ext,
			&r.NormalizedKey,
			&r.RowID,
		); err != nil {
			return model.Link{}, err
		}
		return r, nil
	})
}

func scanIDRows(rows *sql.Rows) ([]string, error) {
	return sqlutil.ScanRows(rows, func(rows *sql.Rows) (string, error) {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		return id, nil
	})
}

func (e *Executor) executeCountQuery(sqlStr string, args []interface{}) (int, error) {
	var count int
	if err := e.db.QueryRow(sqlStr, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}
