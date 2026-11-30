import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react()],
  server: {
    // Listen on all interfaces so the dev server is reachable from other machines.
    host: true,
    // DEV_ALLOWED_HOSTS: comma-separated host names allowed to reach the dev server.
    allowedHosts: process.env.DEV_ALLOWED_HOSTS?.split(',').filter(Boolean) ?? [],
    // During development the Go API runs separately; proxy API calls to it.
    proxy: {
      '/api': 'http://localhost:8080',
      '/healthz': 'http://localhost:8080',
    },
  },
})
