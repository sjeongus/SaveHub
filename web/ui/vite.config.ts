import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Built into ../dist/app, which the Go binary embeds and serves.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": path.resolve(__dirname, "src") } },
  build: { outDir: "../dist/app", emptyOutDir: true, chunkSizeWarningLimit: 900 },
  server: {
    proxy: { "/api": "http://localhost:8080", "/files": "http://localhost:8080" },
  },
});
