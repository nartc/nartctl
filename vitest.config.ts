import { fileURLToPath, URL } from "node:url";
import solid from "vite-plugin-solid";

import { defineConfig } from "vitest/config";

export default defineConfig({
	plugins: [solid()],
	resolve: {
		alias: {
			"@nartctl/controller-client": fileURLToPath(
				new URL("./packages/controller-client/src/index.ts", import.meta.url),
			),
			"@nartctl/domain": fileURLToPath(
				new URL("./packages/domain/src/index.ts", import.meta.url),
			),
			"@nartctl/installer": fileURLToPath(
				new URL("./packages/installer/src/index.ts", import.meta.url),
			),
			"@nartctl/protocol": fileURLToPath(
				new URL("./packages/protocol/src/index.ts", import.meta.url),
			),
		},
		conditions: ["development"],
	},
	test: {
		projects: [
			{
				extends: true,
				test: {
					environment: "node",
					include: [
						"packages/**/*.test.ts",
						"apps/cli/**/*.test.ts",
						"apps/controller/**/*.test.ts",
						"tooling/**/*.test.mjs",
					],
					name: "node",
				},
			},
			{
				extends: true,
				test: {
					environment: "jsdom",
					include: ["apps/dashboard/**/*.test.{ts,tsx}"],
					name: "dashboard",
					setupFiles: ["./apps/dashboard/test/setup.ts"],
				},
			},
		],
	},
});
