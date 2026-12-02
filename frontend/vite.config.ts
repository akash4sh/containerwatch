import tailwind from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { loadEnv } from 'vite';
import { defineConfig } from 'vitest/config';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'CONTAINERWATCH_');
  const proxy = {
    '^/api(?:/|$)': {
      target: env.CONTAINERWATCH_API_TARGET || 'http://127.0.0.1:8080',
    },
  };
  return {
    plugins: [react(), tailwind()],
    server: { host: 'localhost', port: 5173, strictPort: true, proxy },
    preview: { host: 'localhost', port: 5173, strictPort: true, proxy },
    test: { environment: 'jsdom', setupFiles: ['./src/test-setup.ts'] },
  };
});
