import { defineConfig } from "vitest/config";
import { resolve } from "node:path";

export default defineConfig({
  // middleware.ts must live at the project root for Next to pick it up, so
  // its test does too.
  test: {
    environment: "node",
    // CI's web container is OOM-killed when vitest forks one jsdom worker per core.
    maxWorkers: 2,
    include: ["app/**/*.test.{ts,tsx}", "lib/**/*.test.{ts,tsx}", "components/**/*.test.{ts,tsx}", "*.test.{ts,tsx}"],
  },
  resolve: { alias: { "@": resolve(__dirname, ".") } },
});
