package indexschema

// CurrentEmbeddingsDBVersion is the schema version of .raven/embeddings.db.
// Bump this only when EmbeddingsSchemaSQL changes the SQLite schema shape.
const CurrentEmbeddingsDBVersion = 1

// EmbeddingsSchemaSQL is the authoritative schema for the sibling vector cache.
// Vectors are keyed by content hash and the provider's opaque model identity.
const EmbeddingsSchemaSQL = ConnectionPragmasSQL + `
	CREATE TABLE IF NOT EXISTS meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS embeddings (
		hash TEXT NOT NULL,
		model TEXT NOT NULL,
		vector BLOB NOT NULL,
		PRIMARY KEY (hash, model)
	);
`
