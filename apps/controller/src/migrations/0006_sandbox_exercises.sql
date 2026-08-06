CREATE TABLE sandbox_exercises (
	sequence INTEGER PRIMARY KEY AUTOINCREMENT,
	exercise_id TEXT NOT NULL UNIQUE,
	base_image_build_id TEXT NOT NULL REFERENCES base_image_builds(build_id),
	host_id TEXT NOT NULL REFERENCES host_enrollments(host_id),
	base_image_id TEXT NOT NULL,
	disk_digest TEXT NOT NULL,
	platform TEXT NOT NULL CHECK (platform = 'linux-amd64-firecracker-v1'),
	prepared_image_revision TEXT NOT NULL,
	configured_template_revision_id TEXT NOT NULL,
	guest_version TEXT NOT NULL,
	vcpus INTEGER NOT NULL CHECK (vcpus > 0),
	memory_mib INTEGER NOT NULL CHECK (memory_mib > 0),
	disk_gib INTEGER NOT NULL CHECK (disk_gib > 0),
	status TEXT NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed')),
	first_guest_boot_id TEXT,
	cold_guest_boot_id TEXT,
	first_command_json TEXT,
	cold_command_json TEXT,
	detail TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX sandbox_exercises_host_status_idx
	ON sandbox_exercises (host_id, status, sequence);
