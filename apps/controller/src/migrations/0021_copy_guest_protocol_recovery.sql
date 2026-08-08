INSERT INTO host_sandbox_inventory_v2 (
	host_id, sandbox_id, disk_state, disk_size_bytes, recovery_state,
	guest_protocol_version, runtime_state, process_pid, process_start_time_ticks,
	process_executable_path, runtime_reason, observed_at
)
SELECT host_id, sandbox_id, disk_state, disk_size_bytes, recovery_state,
	NULL, runtime_state, process_pid, process_start_time_ticks,
	process_executable_path, runtime_reason, observed_at
FROM host_sandbox_inventory;
