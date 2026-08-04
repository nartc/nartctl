import { fileURLToPath, URL } from "node:url";

import { defineConfig } from "vite";
import solid from "vite-plugin-solid";

export default defineConfig({
  build: {
    outDir: "../../dist/dashboard",
    emptyOutDir: true,
  },
  plugins: [solid()],
  resolve: {
    alias: {
      "@nartctl/controller-client": fileURLToPath(
        new URL("../../packages/controller-client/src/index.ts", import.meta.url),
      ),
      "@nartctl/domain": fileURLToPath(
        new URL("../../packages/domain/src/index.ts", import.meta.url),
      ),
      "@nartctl/protocol": fileURLToPath(
        new URL("../../packages/protocol/src/index.ts", import.meta.url),
      ),
    },
  },
});
