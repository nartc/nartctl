CREATE TABLE execution_epochs (
	execution_epoch_id TEXT PRIMARY KEY NOT NULL,
	attempt_id TEXT NOT NULL REFERENCES placement_attempts(attempt_id),
	epoch_ordinal INTEGER NOT NULL CHECK (epoch_ordinal >= 0),
	fencing_token TEXT NOT NULL UNIQUE,
	body_json TEXT NOT NULL,
	UNIQUE (attempt_id, epoch_ordinal)
);
