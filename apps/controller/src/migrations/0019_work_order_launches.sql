CREATE TABLE work_order_launches (
	work_order_id TEXT PRIMARY KEY NOT NULL REFERENCES work_orders(work_order_id),
	host_id TEXT NOT NULL REFERENCES host_enrollments(host_id),
	sandbox_id TEXT NOT NULL UNIQUE,
	launch_json TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed')),
	observation_json TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX work_order_launches_host_status
	ON work_order_launches(host_id, status, work_order_id);
