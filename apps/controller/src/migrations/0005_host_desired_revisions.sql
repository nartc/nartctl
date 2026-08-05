CREATE TABLE host_desired_revisions (
	host_id TEXT PRIMARY KEY NOT NULL REFERENCES host_enrollments(host_id),
	revision INTEGER NOT NULL CHECK (revision >= 0)
);
