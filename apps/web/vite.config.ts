import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'
import { thirdPartyLicenses } from './scripts/licenses.ts'

// API_PROXY_TARGET: where the Go API listens (compose sets http://api:8080).
const apiTarget = process.env.API_PROXY_TARGET ?? 'http://localhost:18080'

export default defineConfig({
  plugins: [react(), thirdPartyLicenses()],
  // The Typst compiler worker imports its WASM glue dynamically; ES workers keep that working.
  worker: { format: 'es' },
  server: {
    // Listen on all interfaces so the dev server is reachable from other machines.
    host: true,
    // DEV_ALLOWED_HOSTS: comma-separated host names allowed to reach the dev server.
    allowedHosts: process.env.DEV_ALLOWED_HOSTS?.split(',').filter(Boolean) ?? [],
    // Read a changed file only once it stops changing: edits written in quick succession
    // (or truncate, then write) otherwise left the dev server serving a partial module.
    watch: { awaitWriteFinish: { stabilityThreshold: 150, pollInterval: 50 } },
    // During development the Go API runs separately; proxy API calls to it.
    proxy: {
      '/api': apiTarget,
      '/healthz': apiTarget,
    },
  },
})
