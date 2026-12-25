import path from "node:path";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

import { mockAPI } from "./mock/plugin.ts";

export default defineConfig({
  plugins: [react(), tailwindcss(), ...(process.env.CROWSNEST_API_URL ? [] : [mockAPI()])],
  server: process.env.CROWSNEST_API_URL
    ? { proxy: { "/api/v1": { target: process.env.CROWSNEST_API_URL, changeOrigin: true, rewrite: (path) => path.replace(/^\/api\/v1/, "") } } }
    : undefined,
  resolve: { alias: { "@": path.resolve(import.meta.dirname, "src") } },
  build: {
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: "vendor-react", test: /node_modules[\\/](react|react-dom|react-router|scheduler)[\\/]/ },
            { name: "vendor-icons", test: /node_modules[\\/]@tabler[\\/]icons-react[\\/]/ },
            { name: "vendor-query", test: /node_modules[\\/]@tanstack[\\/]/ },
            { name: "vendor-ui", test: /node_modules[\\/](@base-ui|@floating-ui)[\\/]/ },
          ],
        },
      },
    },
  },
});
