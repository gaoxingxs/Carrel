import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 8788,
    host: true,
  },
  build: {
    outDir: "dist",
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ["react", "react-dom", "zustand"],
          motion: ["framer-motion", "vaul", "lucide-react"],
          xterm: ["@xterm/xterm", "@xterm/addon-fit"],
          crypto: ["@noble/curves", "@noble/ciphers", "@noble/hashes"],
        },
      },
    },
  },
});
