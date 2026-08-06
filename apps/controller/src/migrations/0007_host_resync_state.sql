CREATE TABLE host_resync_state (
	host_id TEXT PRIMARY KEY NOT NULL REFERENCES host_enrollments(host_id),
	current_boot_id TEXT NOT NULL,
	previous_boot_id TEXT,
	boot_changed INTEGER NOT NULL CHECK (boot_changed IN (0, 1)),
	controller_incarnation_id TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('awaiting-snapshot', 'synchronized')),
	connected_at TEXT NOT NULL,
	synchronized_at TEXT
);
