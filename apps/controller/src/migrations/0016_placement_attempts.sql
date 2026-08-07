CREATE TABLE placement_attempts (
	attempt_id TEXT PRIMARY KEY NOT NULL,
	agent_run_id TEXT NOT NULL REFERENCES agent_runs(agent_run_id),
	host_id TEXT NOT NULL REFERENCES host_enrollments(host_id),
	sandbox_id TEXT NOT NULL UNIQUE,
	attempt_ordinal INTEGER NOT NULL CHECK (attempt_ordinal >= 0),
	body_json TEXT NOT NULL,
	UNIQUE (agent_run_id, attempt_ordinal)
);
