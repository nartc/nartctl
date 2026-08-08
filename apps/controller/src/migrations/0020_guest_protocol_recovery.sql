CREATE TABLE host_sandbox_inventory_v2 (
	host_id TEXT NOT NULL REFERENCES host_enrollments(host_id),
	sandbox_id TEXT NOT NULL,
	disk_state TEXT NOT NULL CHECK (disk_state IN ('present', 'missing')),
	disk_size_bytes INTEGER,
	recovery_state TEXT NOT NULL CHECK (recovery_state IN ('ready', 'missing', 'incompatible')),
	guest_protocol_version INTEGER,
	runtime_state TEXT NOT NULL CHECK (runtime_state IN ('absent', 'running', 'stopped')),
	process_pid INTEGER,
	process_start_time_ticks INTEGER,
	process_executable_path TEXT,
	runtime_reason TEXT NOT NULL CHECK (
		runtime_reason IN (
			'runtime-state-absent',
			'process-identity-matched',
			'process-absent',
			'process-identity-mismatch'
		)
	),
	observed_at TEXT NOT NULL,
	PRIMARY KEY (host_id, sandbox_id),
	CHECK (
		(disk_state = 'present' AND disk_size_bytes > 0) OR
		(disk_state = 'missing' AND disk_size_bytes IS NULL)
	),
	CHECK (
		(recovery_state = 'missing' AND guest_protocol_version IS NULL) OR
		(recovery_state = 'ready' AND disk_state = 'present' AND guest_protocol_version IS NULL) OR
		(recovery_state = 'incompatible' AND disk_state = 'present' AND guest_protocol_version > 0)
	),
	CHECK (
		(runtime_state = 'absent' AND process_pid IS NULL AND process_start_time_ticks IS NULL AND process_executable_path IS NULL AND runtime_reason = 'runtime-state-absent') OR
		(runtime_state = 'running' AND process_pid > 0 AND process_start_time_ticks > 0 AND process_executable_path IS NOT NULL AND runtime_reason = 'process-identity-matched') OR
		(runtime_state = 'stopped' AND process_pid > 0 AND process_start_time_ticks > 0 AND process_executable_path IS NOT NULL AND runtime_reason IN ('process-absent', 'process-identity-mismatch'))
	)
);
