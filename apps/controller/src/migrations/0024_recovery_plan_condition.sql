ALTER TABLE host_sandbox_recovery_plans
	ADD COLUMN condition_kind TEXT
	CHECK (condition_kind IS NULL OR condition_kind IN (
		'waiting-for-host',
		'needs-secret-unlock',
		'needs-ssh-unlock',
		'needs-guest-upgrade',
		'needs-agent-resume',
		'needs-attention',
		'preview-verification-failed',
		'host-disk-critical',
		'recovery-failed',
		'lost',
		'unrecognized-after-controller-restore'
	));
