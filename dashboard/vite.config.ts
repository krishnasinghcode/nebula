import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    host: "127.0.0.1",
    proxy: {
      // Dev convenience; orbit serves on 127.0.0.1:7420.
      // Override for containerized dev servers: ORBIT_API_TARGET=http://host.docker.internal:7420
      "/v1": process.env.ORBIT_API_TARGET ?? "http://127.0.0.1:7420",
      // Vault object storage proxy; vault serves on 127.0.0.1:9000.
      "/vault": {
        target: process.env.VAULT_API_TARGET ?? "http://127.0.0.1:9000",
        rewrite: (p) => p.replace(/^\/vault/, ""),
      },
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: "./src/test/setup.ts",
    globals: true,
    exclude: ["**/node_modules/**", "**/dist/**", "e2e/**"],
  },
});
