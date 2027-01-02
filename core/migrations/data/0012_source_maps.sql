CREATE TABLE source_maps (
	project_id  TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
	release     TEXT NOT NULL,
	file        TEXT NOT NULL,
	debug_id    TEXT NOT NULL,
	uploaded_at TEXT NOT NULL,
	content     BLOB NOT NULL
) STRICT;

CREATE UNIQUE INDEX source_maps_debug_id ON source_maps (project_id, debug_id) WHERE debug_id != '';
CREATE UNIQUE INDEX source_maps_without_debug_id ON source_maps (project_id, release, file) WHERE debug_id = '';
CREATE INDEX source_maps_file ON source_maps (project_id, release, file, uploaded_at);
