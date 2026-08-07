CREATE TABLE sandboxes (
	sandbox_id TEXT PRIMARY KEY NOT NULL,
	work_order_id TEXT NOT NULL,
	host_id TEXT NOT NULL REFERENCES host_enrollments(host_id),
	template_revision_id TEXT NOT NULL,
	desired_state TEXT NOT NULL CHECK (desired_state IN ('running', 'parked', 'destroyed')),
	desired_revision INTEGER NOT NULL CHECK (desired_revision >= 0),
	observed_lifecycle TEXT NOT NULL CHECK (observed_lifecycle IN (
		'queued',
		'preparing-disk',
		'booting-vm',
		'waiting-for-guest-agent',
		'configuring-guest',
		'materializing-inputs',
		'running-init',
		'starting-workload',
		'running-readiness',
		'ready',
		'parking',
		'parked',
		'resuming',
		'recovering',
		'destroying',
		'destroyed',
		'failed'
	)),
	current_attempt_id TEXT,
	current_epoch_id TEXT,
	guest_boot_id TEXT
);

CREATE INDEX sandboxes_host_id_idx ON sandboxes (host_id, sandbox_id);
