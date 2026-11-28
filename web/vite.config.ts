import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development, Vite serves the app on :5173 and proxies API calls to the
// Go server on :8080, so the browser sees a single origin (needed for the
// SameSite=Strict auth cookie later).
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      "/api": "http://localhost:8080",
      "/health": "http://localhost:8080",
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    sourcemap: false,
  },
});
