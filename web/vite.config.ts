import { defineConfig } from 'vite';

export default defineConfig({
  server: {
    port: Number(process.env.WEB_PORT ?? 5173),
    strictPort: true,
    proxy: {
      '/v1': { target: process.env.API_TARGET ?? 'http://127.0.0.1:8080', ws: true },
    },
  },
});
