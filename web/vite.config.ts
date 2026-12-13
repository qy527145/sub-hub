import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// scripts/dev.ts injects these from subhub.config.json. The fallbacks keep
// `bun run dev` inside web/ usable when Vite is started on its own.
// Deliberately not VITE_-prefixed so they never leak into the built bundle.
const apiTarget = process.env.SUBHUB_DEV_API_TARGET || "http://127.0.0.1:8080";
const webPort = Number(process.env.SUBHUB_DEV_WEB_PORT) || 5173;

const proxy = {
  target: apiTarget,
  changeOrigin: false,
};

export default defineConfig({
  plugins: [react()],
  server: {
    port: webPort,
    strictPort: true,
    proxy: {
      "/api": proxy,
      "/sub": proxy,
      "/sub-qr": proxy,
    },
  },
  build: {
    outDir: "dist",
    sourcemap: false,
    chunkSizeWarningLimit: 900,
  },
});
