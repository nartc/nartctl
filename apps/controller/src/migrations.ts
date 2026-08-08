import { readFile } from "node:fs/promises";

import { SqliteMigrator } from "@effect/sql-sqlite-node";
import { Effect } from "effect";
import * as SqlClient from "effect/unstable/sql/SqlClient";

const loadMigration = Effect.fn("Controller.loadMigration")(function* (name: string) {
	const sql = yield* SqlClient.SqlClient;
	const contents = yield* Effect.tryPromise({
		try: () => readFile(new URL(`./migrations/${name}.sql`, import.meta.url), "utf8"),
		catch: (cause) => cause,
	});
	yield* sql.unsafe<Record<string, unknown>>(contents).withoutTransform;
});

export const controllerMigrations = SqliteMigrator.fromRecord({
	"1_bootstrap": loadMigration("0001_bootstrap"),
	"2_environment_revisions": loadMigration("0002_environment_revisions"),
	"3_base_image_builds": loadMigration("0003_base_image_builds"),
	"4_base_image_build_index": loadMigration("0004_base_image_build_index"),
	"5_host_desired_revisions": loadMigration("0005_host_desired_revisions"),
	"6_sandbox_exercises": loadMigration("0006_sandbox_exercises"),
	"7_host_resync_state": loadMigration("0007_host_resync_state"),
	"8_host_sandbox_inventory": loadMigration("0008_host_sandbox_inventory"),
	"9_host_restart_evidence": loadMigration("0009_host_restart_evidence"),
	"10_host_restart_classification": loadMigration("0010_host_restart_classification"),
	"11_host_sandbox_recovery_plans": loadMigration("0011_host_sandbox_recovery_plans"),
	"12_controller_sandboxes": loadMigration("0012_controller_sandboxes"),
	"13_host_sandbox_recovery_metadata": loadMigration("0013_host_sandbox_recovery_metadata"),
	"14_work_order_ownership": loadMigration("0014_work_order_ownership"),
	"15_agent_runs": loadMigration("0015_agent_runs"),
	"16_placement_attempts": loadMigration("0016_placement_attempts"),
	"17_execution_epochs": loadMigration("0017_execution_epochs"),
	"18_placement_attempts_host_index": loadMigration("0018_placement_attempts_host_index"),
	"19_work_order_launches": loadMigration("0019_work_order_launches"),
	"20_guest_protocol_recovery": loadMigration("0020_guest_protocol_recovery"),
	"21_copy_guest_protocol_recovery": loadMigration("0021_copy_guest_protocol_recovery"),
	"22_drop_legacy_sandbox_inventory": loadMigration("0022_drop_legacy_sandbox_inventory"),
	"23_publish_guest_protocol_recovery": loadMigration("0023_publish_guest_protocol_recovery"),
	"24_recovery_plan_condition": loadMigration("0024_recovery_plan_condition"),
});

export const runControllerMigrations = SqliteMigrator.run({
	loader: controllerMigrations,
});
