ALTER TABLE host_sandbox_inventory
	ADD COLUMN recovery_state TEXT NOT NULL DEFAULT 'missing'
	CHECK (
		recovery_state = 'missing' OR
		(recovery_state = 'ready' AND disk_state = 'present')
	);
