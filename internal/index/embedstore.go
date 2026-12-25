package index

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/aidanlsb/raven/internal/indexschema"
)

const embeddingsDBFilename = "embeddings.db"

// EmbedStore is the sibling SQLite cache of embedding vectors.
type EmbedStore struct {
	db   *sql.DB
	path string
}

// EmbeddingsPath is the vault-relative location of the vector cache.
func EmbeddingsPath(vaultPath string) string {
	return filepath.Join(vaultPath, ".raven", embeddingsDBFilename)
}

// EmbeddingsExist reports whether .raven/embeddings.db is present.
func EmbeddingsExist(vaultPath string) bool {
	_, err := os.Stat(EmbeddingsPath(vaultPath))
	return err == nil
}

// OpenEmbeddings opens the vector cache. When create is false and the file is
// missing, it returns (nil, nil) and does not create the database.
func OpenEmbeddings(vaultPath string, create bool) (*EmbedStore, error) {
	path := EmbeddingsPath(vaultPath)
	if !create {
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, fmt.Errorf("inspect embeddings database: %w", err)
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("create .raven directory: %w", err)
	}

	isNew, err := isNewDatabaseFile(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open embeddings database: %w", err)
	}
	if err := configureDatabaseConnection(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	store := &EmbedStore{db: db, path: path}
	if err := store.initialize(isNew || create); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// OpenEmbeddingsMemory opens an in-memory vector cache for tests.
func OpenEmbeddingsMemory() (*EmbedStore, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	if err := configureDatabaseConnection(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	store := &EmbedStore{db: db}
	if err := store.initialize(true); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// ResetEmbeddings deletes .raven/embeddings.db and its WAL files.
func ResetEmbeddings(vaultPath string) error {
	return removeDatabaseFiles(EmbeddingsPath(vaultPath))
}

func (s *EmbedStore) initialize(createSchema bool) error {
	if !createSchema {
		version, ok, err := storedDatabaseVersion(s.db)
		if err != nil {
			return fmt.Errorf("read embeddings database version: %w", err)
		}
		if ok && version == indexschema.CurrentEmbeddingsDBVersion {
			return nil
		}
	}
	if _, err := s.db.Exec(indexschema.EmbeddingsSchemaSQL); err != nil {
		return fmt.Errorf("initialize embeddings schema: %w", err)
	}
	if _, err := s.db.Exec(
		`INSERT OR REPLACE INTO meta (key, value) VALUES ('version', ?)`,
		strconv.Itoa(indexschema.CurrentEmbeddingsDBVersion),
	); err != nil {
		return fmt.Errorf("set embeddings database version: %w", err)
	}
	return nil
}

// Close closes the vector cache.
func (s *EmbedStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// HasEmbeddings reports whether any stored vector exists, for any model.
func (s *EmbedStore) HasEmbeddings() (bool, error) {
	if s == nil {
		return false, nil
	}
	var n int
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM embeddings)`).Scan(&n); err != nil {
		return false, fmt.Errorf("check embeddings: %w", err)
	}
	return n == 1, nil
}

// EmbeddingIdentity reports the stored vector identity. mixed is true when
// stored rows disagree on model or dimension, so they cannot be compared.
func (s *EmbedStore) EmbeddingIdentity() (model string, dims int, mixed bool, err error) {
	if s == nil {
		return "", 0, false, nil
	}
	rows, err := s.db.Query(`SELECT DISTINCT model, length(vector) FROM embeddings`)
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

// Hashes returns the content hashes that already have a vector for model.
func (s *EmbedStore) Hashes(model string) (map[string]struct{}, error) {
	out := make(map[string]struct{})
	if s == nil {
		return out, nil
	}
	rows, err := s.db.Query(`SELECT hash FROM embeddings WHERE model = ?`, model)
	if err != nil {
		return nil, fmt.Errorf("list embedding hashes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, err
		}
		out[hash] = struct{}{}
	}
	return out, rows.Err()
}

// Vectors returns the stored vectors for model, keyed by content hash.
func (s *EmbedStore) Vectors(model string) (map[string][]byte, error) {
	out := make(map[string][]byte)
	if s == nil {
		return out, nil
	}
	rows, err := s.db.Query(`SELECT hash, vector FROM embeddings WHERE model = ?`, model)
	if err != nil {
		return nil, fmt.Errorf("load embeddings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var hash string
		var blob []byte
		if err := rows.Scan(&hash, &blob); err != nil {
			return nil, err
		}
		out[hash] = blob
	}
	return out, rows.Err()
}

// StoreEmbeddings saves unit-length vectors for chunks in one transaction.
func (s *EmbedStore) StoreEmbeddings(model string, chunks []PendingChunk, vectors [][]float32) error {
	if s == nil {
		return errors.New("embeddings database is not open")
	}
	if len(chunks) != len(vectors) {
		return fmt.Errorf("store embeddings: %d chunks but %d vectors", len(chunks), len(vectors))
	}
	tx, err := s.db.Begin()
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

// PruneEmbeddings deletes vectors for other models and for hashes that are no
// longer in the current index.
func (s *EmbedStore) PruneEmbeddings(model string, liveHashes map[string]struct{}) error {
	if s == nil {
		return nil
	}
	rows, err := s.db.Query(`SELECT hash, model FROM embeddings`)
	if err != nil {
		return fmt.Errorf("list embeddings for prune: %w", err)
	}
	defer rows.Close()

	type key struct{ hash, model string }
	var stale []key
	for rows.Next() {
		var hash, rowModel string
		if err := rows.Scan(&hash, &rowModel); err != nil {
			return err
		}
		if rowModel != model {
			stale = append(stale, key{hash, rowModel})
			continue
		}
		if _, live := liveHashes[hash]; !live {
			stale = append(stale, key{hash, rowModel})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(stale) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, row := range stale {
		if _, err := tx.Exec(`DELETE FROM embeddings WHERE hash = ? AND model = ?`, row.hash, row.model); err != nil {
			return fmt.Errorf("prune embeddings: %w", err)
		}
	}
	return tx.Commit()
}

// ClearAll deletes every stored vector.
func (s *EmbedStore) ClearAll() error {
	if s == nil {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM embeddings`); err != nil {
		return fmt.Errorf("clear embeddings: %w", err)
	}
	return nil
}
