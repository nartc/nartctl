ALTER TABLE host_resync_state
	ADD COLUMN restart_classification TEXT NOT NULL DEFAULT 'unknown'
	CHECK (restart_classification IN (
		'unknown',
		'same-host-boot',
		'clean-host-restart',
		'unclean-host-restart'
	));
