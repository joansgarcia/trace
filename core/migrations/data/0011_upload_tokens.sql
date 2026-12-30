CREATE TABLE upload_tokens (
	project_id TEXT PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
	token      TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL
) STRICT;
