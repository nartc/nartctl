CREATE TABLE agent_runs (
	agent_run_id TEXT PRIMARY KEY NOT NULL,
	work_order_id TEXT NOT NULL UNIQUE REFERENCES work_orders(work_order_id),
	body_json TEXT NOT NULL
);
