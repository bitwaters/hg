import { defineConfig } from 'vite';
import type { ProxyOptions } from 'vite';

const backend: ProxyOptions = {
  target: process.env.HONGGUO_BACKEND || 'http://127.0.0.1:17890', changeOrigin: true,
  configure(proxy) { proxy.on('proxyReq', request => request.removeHeader('origin')); },
};

export default defineConfig({
  base: '/',
  build: {
    outDir: '../web/app',
    emptyOutDir: true,
    rollupOptions: {
      input: {
        main: 'index.html',
        verify: 'verify.html',
      },
      output: {
        manualChunks: (id: string) => (id.includes('node_modules/hls.js') ? 'hls' : undefined),
      },
    },
  },
  server: { proxy: Object.fromEntries(['/api', '/verify', '/style.css', '/app.js'].map(path => [path, backend])) },
});
