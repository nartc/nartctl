CREATE INDEX base_image_builds_host_status_idx
	ON base_image_builds (host_id, status, sequence);
