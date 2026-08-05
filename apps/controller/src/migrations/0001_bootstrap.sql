CREATE TABLE IF NOT EXISTS host_enrollments (
	host_id TEXT PRIMARY KEY NOT NULL,
	name TEXT NOT NULL UNIQUE,
	tailscale_node_id TEXT NOT NULL UNIQUE,
	platform TEXT NOT NULL CHECK (
		platform IN ('linux-amd64-firecracker-v1', 'darwin-arm64-vfkit-v1')
	),
	enrollment_state TEXT NOT NULL CHECK (
		enrollment_state IN ('enrolled', 'cordoned', 'revoked')
	),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
