import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'

export default defineConfig(({ mode }) => ({
  plugins: [react()],
  resolve: {
    alias: { '@': path.resolve(__dirname, 'src') },
  },
  server: {
    port: 5173,
    host: true,
    proxy: {
      // Only proxy public API routes. Dot segments and encoded path separators
      // must not turn a public route into an administration request.
      '^/api/v1/[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*/?(?:[?]|$)': {
        target: loadEnv(mode, process.cwd(), 'VITE_').VITE_PROXY_TARGET || 'http://localhost:3000',
        changeOrigin: false,
        rewrite: (path) => path.replace(/^\/api/, ''),
      },
    },
  },
}))
