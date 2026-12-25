package index

import (
	"encoding/json"
	"fmt"
)

// SearchScope limits a search to a set of searchable text units: object IDs
// and section IDs. A nil *SearchScope searches the whole vault. A scope with no
// IDs matches nothing.
type SearchScope struct {
	ids []string
}

// Len reports how many text units the scope covers.
func (s *SearchScope) Len() int {
	if s == nil {
		return 0
	}
	return len(s.ids)
}

// sqlFilter returns an "AND column IN (...)" clause and its argument, or an
// empty clause for a nil scope.
func (s *SearchScope) sqlFilter(column string) (string, []any, error) {
	if s == nil {
		return "", nil, nil
	}
	encoded, err := json.Marshal(s.ids)
	if err != nil {
		return "", nil, fmt.Errorf("encode search scope: %w", err)
	}
	return " AND " + column + " IN (SELECT value FROM json_each(?))", []any{string(encoded)}, nil
}

// SearchScopeForObjects scopes a search to the text of the given objects: each
// object's own row plus every section of its file.
func (d *Database) SearchScopeForObjects(objectIDs []string) (*SearchScope, error) {
	return d.searchScope(`
		SELECT o.id FROM objects o WHERE o.id IN (SELECT value FROM json_each(?1))
		UNION
		SELECT s.id FROM sections s WHERE s.file_object_id IN (SELECT value FROM json_each(?1))
	`, objectIDs)
}

// SearchScopeForSections scopes a search to the text of the given sections:
// each section plus the subsections nested under it.
func (d *Database) SearchScopeForSections(sectionIDs []string) (*SearchScope, error) {
	return d.searchScope(`
		SELECT DISTINCT d.id
		FROM sections s
		JOIN sections d
		  ON d.file_path = s.file_path
		 AND d.line_start >= s.line_start
		 AND d.line_start <= COALESCE(s.subtree_line_end, s.line_end, 2147483647)
		WHERE s.id IN (SELECT value FROM json_each(?1))
	`, sectionIDs)
}

func (d *Database) searchScope(query string, ids []string) (*SearchScope, error) {
	scope := &SearchScope{ids: []string{}}
	if len(ids) == 0 {
		return scope, nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("encode search scope: %w", err)
	}
	rows, err := d.db.Query(query, string(encoded))
	if err != nil {
		return nil, fmt.Errorf("build search scope: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		scope.ids = append(scope.ids, id)
	}
	return scope, rows.Err()
}
