import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// Em desenvolvimento (npm run dev) o Vite faz o papel do gateway nginx:
// /api/<serviço>/... -> serviço local, mantendo a mesma origem (Server-Timing legível).
const upstream = (port: number) => ({
  target: `http://localhost:${port}`,
  changeOrigin: true,
  rewrite: (path: string) => path.replace(/^\/api\/[^/]+/, ''),
});

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api/ngo': upstream(8081),
      '/api/donation': upstream(8082),
      '/api/volunteer': upstream(8083),
      '/api/worker': upstream(8090),
    },
  },
});
