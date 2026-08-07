CREATE TABLE host_sandbox_recovery_plans (
	host_id TEXT NOT NULL REFERENCES host_enrollments(host_id),
	sandbox_id TEXT NOT NULL,
	current_boot_id TEXT NOT NULL,
	controller_incarnation_id TEXT NOT NULL,
	desired_state TEXT CHECK (desired_state IN ('running', 'parked', 'destroyed')),
	desired_revision INTEGER CHECK (desired_revision >= 0),
	observed_present INTEGER NOT NULL CHECK (observed_present IN (0, 1)),
	disposition TEXT NOT NULL CHECK (disposition IN (
		'adopt-running',
		'cold-boot-disk',
		'retain-parked',
		'preserve-unrecognized',
		'blocked'
	)),
	reason TEXT NOT NULL CHECK (length(reason) > 0),
	planned_at TEXT NOT NULL,
	PRIMARY KEY (host_id, sandbox_id),
	CHECK (
		(desired_state IS NULL AND desired_revision IS NULL) OR
		(desired_state IS NOT NULL AND desired_revision IS NOT NULL)
	),
	CHECK (
		(disposition = 'preserve-unrecognized' AND desired_state IS NULL AND observed_present = 1) OR
		disposition <> 'preserve-unrecognized'
	)
);
