package index

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/aidanlsb/raven/internal/indexschema"
	"github.com/aidanlsb/raven/internal/model"
)

const (
	// rrfK is the reciprocal rank fusion constant. Larger values flatten the
	// difference between neighboring ranks.
	rrfK = 60

	// semanticCandidates bounds the vector side of a search. Every chunk has
	// some similarity to every query, so an unbounded list would match the
	// whole vault.
	semanticCandidates = 100

	semanticSnippetWords = 32
)

// PendingChunk is chunk text that has no vector for the current model.
type PendingChunk struct {
	Hash string
	Text string
}

// EmbeddingCoverage counts distinct chunk texts by whether they have a vector.
type EmbeddingCoverage struct {
	Embedded int
	Missing  int
}

// DistinctChunkCount is the number of unique chunk texts in the index.
func (d *Database) DistinctChunkCount() (int, error) {
	var n int
	if err := d.db.QueryRow(`SELECT COUNT(DISTINCT hash) FROM chunks`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count chunks: %w", err)
	}
	return n, nil
}

// HasEmbeddings reports whether any stored vector exists, for any model.
func (d *Database) HasEmbeddings() (bool, error) {
	var n int
	if err := d.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM embeddings)`).Scan(&n); err != nil {
		return false, fmt.Errorf("check embeddings: %w", err)
	}
	return n == 1, nil
}

// EmbeddingIdentity reports the stored vector identity. mixed is true when
// stored rows disagree on model or dimension, so they cannot be compared.
func (d *Database) EmbeddingIdentity() (model string, dims int, mixed bool, err error) {
	rows, err := d.db.Query(`SELECT DISTINCT model, length(vector) FROM embeddings`)
	if err != nil {
		return "", 0, false, fmt.Errorf("read embedding identity: %w", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var rowModel string
		var blobLen int
		if err := rows.Scan(&rowModel, &blobLen); err != nil {
			return "", 0, false, err
		}
		count++
		if count > 1 {
			return "", 0, true, rows.Err()
		}
		model = rowModel
		if blobLen%4 != 0 {
			return "", 0, true, nil
		}
		dims = blobLen / 4
	}
	if err := rows.Err(); err != nil {
		return "", 0, false, err
	}
	return model, dims, false, nil
}

// AnyChunk returns one indexed chunk, or ok=false when the vault has none.
func (d *Database) AnyChunk() (PendingChunk, bool, error) {
	var chunk PendingChunk
	err := d.db.QueryRow(`SELECT hash, text FROM chunks ORDER BY id LIMIT 1`).Scan(&chunk.Hash, &chunk.Text)
	if err == sql.ErrNoRows {
		return PendingChunk{}, false, nil
	}
	if err != nil {
		return PendingChunk{}, false, fmt.Errorf("read chunk: %w", err)
	}
	return chunk, true, nil
}

// AllChunks returns every distinct chunk text, whether or not it has a vector.
func (d *Database) AllChunks() ([]PendingChunk, error) {
	rows, err := d.db.Query(`
		SELECT c.hash, MIN(c.text)
		FROM chunks c
		GROUP BY c.hash
		ORDER BY MIN(c.id)
	`)
	if err != nil {
		return nil, fmt.Errorf("list chunks: %w", err)
	}
	defer rows.Close()

	var chunks []PendingChunk
	for rows.Next() {
		var chunk PendingChunk
		if err := rows.Scan(&chunk.Hash, &chunk.Text); err != nil {
			return nil, err
		}
		chunks = append(chunks, chunk)
	}
	return chunks, rows.Err()
}

// EmbeddingCoverage reports how much of the indexed text has a vector for model.
func (d *Database) EmbeddingCoverage(model string) (EmbeddingCoverage, error) {
	var total int
	var coverage EmbeddingCoverage
	err := d.db.QueryRow(`
		SELECT COUNT(*), COUNT(e.hash)
		FROM (SELECT DISTINCT hash FROM chunks) c
		LEFT JOIN embeddings e ON e.hash = c.hash AND e.model = ?
	`, model).Scan(&total, &coverage.Embedded)
	if err != nil {
		return EmbeddingCoverage{}, fmt.Errorf("count embeddings: %w", err)
	}
	coverage.Missing = total - coverage.Embedded
	return coverage, nil
}

// PendingChunks returns every distinct chunk text with no vector for model.
func (d *Database) PendingChunks(model string) ([]PendingChunk, error) {
	rows, err := d.db.Query(`
		SELECT c.hash, MIN(c.text)
		FROM chunks c
		WHERE NOT EXISTS (SELECT 1 FROM embeddings e WHERE e.hash = c.hash AND e.model = ?)
		GROUP BY c.hash
		ORDER BY MIN(c.id)
	`, model)
	if err != nil {
		return nil, fmt.Errorf("list chunks without embeddings: %w", err)
	}
	defer rows.Close()

	var pending []PendingChunk
	for rows.Next() {
		var chunk PendingChunk
		if err := rows.Scan(&chunk.Hash, &chunk.Text); err != nil {
			return nil, err
		}
		pending = append(pending, chunk)
	}
	return pending, rows.Err()
}

// StoreEmbeddings saves unit-length vectors for chunks in one transaction.
func (d *Database) StoreEmbeddings(model string, chunks []PendingChunk, vectors [][]float32) error {
	if len(chunks) != len(vectors) {
		return fmt.Errorf("store embeddings: %d chunks but %d vectors", len(chunks), len(vectors))
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, chunk := range chunks {
		if _, err := tx.Exec(
			`INSERT OR REPLACE INTO embeddings (hash, model, vector) VALUES (?, ?, ?)`,
			chunk.Hash, model, encodeVector(vectors[i]),
		); err != nil {
			return fmt.Errorf("store embedding: %w", err)
		}
	}
	return tx.Commit()
}

// PruneEmbeddings deletes vectors for other models and for text that is no
// longer in the vault.
func (d *Database) PruneEmbeddings(model string) error {
	_, err := d.db.Exec(`
		DELETE FROM embeddings
		WHERE model <> ? OR NOT EXISTS (SELECT 1 FROM chunks c WHERE c.hash = embeddings.hash)
	`, model)
	if err != nil {
		return fmt.Errorf("prune embeddings: %w", err)
	}
	return nil
}

func encodeVector(vector []float32) []byte {
	out := make([]byte, 4*len(vector))
	for i, v := range vector {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(v))
	}
	return out
}

// VectorSearchRequest is a semantic or hybrid search over stored vectors.
type VectorSearchRequest struct {
	Query      string
	ObjectType string
	Model      string
	Vector     []float32
	// Hybrid fuses the vector ranking with the keyword ranking for Query.
	Hybrid bool
	Limit  int
	Offset int
}

// VectorSearchResult is one page of matches, ranked by Score.
type VectorSearchResult struct {
	Matches []model.SearchMatch
	Total   int
	// Mismatched counts stored vectors whose length differs from the query
	// vector. They cannot be compared, which means the provider changed the
	// model behind the same name.
	Mismatched int
}

// rankedHit is one scope in the fused ranking, before its display fields load.
type rankedHit struct {
	scopeID string
	score   float64
	// keywordRow is the fts_content rowid, or 0 when only the vector matched.
	keywordRow int64
	// chunkID is the best-matching chunk, or 0 when only the keywords matched.
	chunkID int64
}

// VectorSearch ranks scopes by similarity, optionally fused with keywords.
//
// With an object type, both rankings return file-level objects, matching
// SearchPage: a hit inside a section counts for the note that contains it.
func (d *Database) VectorSearch(req VectorSearchRequest) (VectorSearchResult, error) {
	if req.Limit <= 0 {
		req.Limit = 20
	}
	if req.Offset < 0 {
		req.Offset = 0
	}
	req.ObjectType = strings.TrimSpace(req.ObjectType)

	hits, mismatched, err := d.nearestScopes(req)
	if err != nil {
		return VectorSearchResult{}, err
	}
	ftsQuery := indexschema.BuildFTSSearchQuery(req.Query)
	if req.Hybrid {
		keywordHits, err := d.keywordScopes(ftsQuery, req.ObjectType)
		if err != nil {
			return VectorSearchResult{}, err
		}
		hits = fuseRankings(keywordHits, hits)
	}

	result := VectorSearchResult{Total: len(hits), Mismatched: mismatched}
	if req.Offset >= len(hits) {
		return result, nil
	}
	page := hits[req.Offset:min(req.Offset+req.Limit, len(hits))]
	result.Matches, err = d.loadRankedHits(page, ftsQuery, req.ObjectType != "")
	return result, err
}

// nearestScopes scans every vector for the model and returns the closest
// scopes, scored by their best chunk.
func (d *Database) nearestScopes(req VectorSearchRequest) ([]rankedHit, int, error) {
	scopeColumn, typeFilter := "c.scope_id", ""
	args := []any{req.Model}
	if req.ObjectType != "" {
		scopeColumn = "c.file_object_id"
		typeFilter = "JOIN objects o ON o.id = c.file_object_id AND o.type = ?"
		args = append(args, req.ObjectType)
	}
	rows, err := d.db.Query(`
		SELECT c.id, `+scopeColumn+`, e.vector
		FROM chunks c
		JOIN embeddings e ON e.hash = c.hash AND e.model = ?
		`+typeFilter, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("semantic search failed: %w", err)
	}
	defer rows.Close()

	mismatched := 0
	best := make(map[string]rankedHit)
	for rows.Next() {
		var chunkID int64
		var scopeID string
		var blob sql.RawBytes
		if err := rows.Scan(&chunkID, &scopeID, &blob); err != nil {
			return nil, 0, err
		}
		if len(blob) != 4*len(req.Vector) {
			mismatched++
			continue
		}
		var score float64
		for i, q := range req.Vector {
			score += float64(q) * float64(math.Float32frombits(binary.LittleEndian.Uint32(blob[4*i:])))
		}
		if current, seen := best[scopeID]; !seen || score > current.score ||
			(score == current.score && chunkID < current.chunkID) {
			best[scopeID] = rankedHit{scopeID: scopeID, score: score, chunkID: chunkID}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	hits := make([]rankedHit, 0, len(best))
	for _, hit := range best {
		hits = append(hits, hit)
	}
	sortHits(hits)
	return hits[:min(len(hits), semanticCandidates)], mismatched, nil
}

// keywordScopes returns every keyword match in rank order, without snippets.
func (d *Database) keywordScopes(ftsQuery, objectType string) ([]rankedHit, error) {
	typeFilter := ""
	args := []any{ftsQuery}
	if objectType != "" {
		typeFilter = "AND f.object_id IN (SELECT id FROM objects WHERE type = ?)"
		args = append(args, objectType)
	}
	rows, err := d.db.Query(`
		SELECT f.rowid, f.object_id
		FROM fts_content f
		WHERE fts_content MATCH ? `+typeFilter+`
		ORDER BY bm25(fts_content), f.rowid
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("search failed: %w", err)
	}
	defer rows.Close()

	var hits []rankedHit
	for rows.Next() {
		var hit rankedHit
		if err := rows.Scan(&hit.keywordRow, &hit.scopeID); err != nil {
			return nil, err
		}
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

// fuseRankings merges two ranked lists with reciprocal rank fusion. Only the
// positions matter: BM25 and cosine scores are not on comparable scales.
func fuseRankings(keyword, semantic []rankedHit) []rankedHit {
	fused := make(map[string]rankedHit, len(keyword)+len(semantic))
	for _, ranking := range [][]rankedHit{keyword, semantic} {
		for i, hit := range ranking {
			merged := fused[hit.scopeID]
			merged.scopeID = hit.scopeID
			merged.score += 1 / float64(rrfK+i+1)
			merged.keywordRow = max(merged.keywordRow, hit.keywordRow)
			merged.chunkID = max(merged.chunkID, hit.chunkID)
			fused[hit.scopeID] = merged
		}
	}
	hits := make([]rankedHit, 0, len(fused))
	for _, hit := range fused {
		hits = append(hits, hit)
	}
	sortHits(hits)
	return hits
}

func sortHits(hits []rankedHit) {
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].scopeID < hits[j].scopeID
	})
}

// loadRankedHits fills in display fields. Keyword matches keep the FTS snippet
// and rank. Vector-only matches show the start of their best chunk.
func (d *Database) loadRankedHits(hits []rankedHit, ftsQuery string, fileLevel bool) ([]model.SearchMatch, error) {
	matches := make([]model.SearchMatch, 0, len(hits))
	for _, hit := range hits {
		match := model.SearchMatch{ObjectID: hit.scopeID}
		score := hit.score
		match.Score = &score

		if hit.keywordRow != 0 {
			err := d.db.QueryRow(`
				SELECT title, file_path, snippet(fts_content, 2, '»', '«', '...', 32), bm25(fts_content)
				FROM fts_content
				WHERE fts_content MATCH ? AND rowid = ?
			`, ftsQuery, hit.keywordRow).Scan(&match.Title, &match.FilePath, &match.Snippet, &match.Rank)
			if err != nil {
				return nil, fmt.Errorf("load search result %s: %w", hit.scopeID, err)
			}
		} else {
			var title, fileTitle, text string
			var bodyOffset int
			err := d.db.QueryRow(`
				SELECT title, file_title, file_path, text, body_offset FROM chunks WHERE id = ?
			`, hit.chunkID).Scan(&title, &fileTitle, &match.FilePath, &text, &bodyOffset)
			if err != nil {
				return nil, fmt.Errorf("load search result %s: %w", hit.scopeID, err)
			}
			match.SemanticOnly = true
			match.Title = title
			if fileLevel {
				match.Title = fileTitle
			}
			match.Snippet = leadingWords(text[min(bodyOffset, len(text)):], semanticSnippetWords)
		}

		if err := d.loadSectionLocation(&match); err != nil {
			return nil, err
		}
		matches = append(matches, match)
	}
	return matches, nil
}

func (d *Database) loadSectionLocation(match *model.SearchMatch) error {
	var lineEnd, subtreeLineEnd sql.NullInt64
	err := d.db.QueryRow(`
		SELECT file_object_id, line_start, line_end, subtree_line_end FROM sections WHERE id = ?
	`, match.ObjectID).Scan(&match.FileObjectID, &match.LineStart, &lineEnd, &subtreeLineEnd)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load section %s: %w", match.ObjectID, err)
	}
	match.IsSection = true
	if lineEnd.Valid {
		v := int(lineEnd.Int64)
		match.LineEnd = &v
	}
	if subtreeLineEnd.Valid {
		v := int(subtreeLineEnd.Int64)
		match.SubtreeLineEnd = &v
	}
	return nil
}

func leadingWords(text string, limit int) string {
	words := strings.Fields(text)
	if len(words) <= limit {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:limit], " ") + "..."
}
