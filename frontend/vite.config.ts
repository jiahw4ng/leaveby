import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

// The build goes into the Go package, which embeds it: the bot serves
// dist/index.html at /map and dist/assets/* at /assets/.
export default defineConfig({
  plugins: [react()],
  base: "/",
  build: {
    outDir: "../internal/web/dist",
    emptyOutDir: true,
    assetsDir: "assets",
  },
  test: {
    environment: "node",
  },
});
