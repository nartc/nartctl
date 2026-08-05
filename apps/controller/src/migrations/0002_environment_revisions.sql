CREATE TABLE environment_revisions (
	revision_id TEXT PRIMARY KEY NOT NULL,
	environment_id TEXT NOT NULL,
	revision INTEGER NOT NULL CHECK (revision > 0),
	name TEXT NOT NULL,
	created_at TEXT NOT NULL,
	variants_json TEXT NOT NULL,
	UNIQUE (environment_id, revision)
);
