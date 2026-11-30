import { defineConfig } from 'vite'

// DEV_ALLOWED_HOSTS: comma-separated host names allowed to reach the dev server
// (needed when developing on a remote machine and browsing by host name).
export default defineConfig({
  server: {
    host: true,
    allowedHosts: process.env.DEV_ALLOWED_HOSTS?.split(',').filter(Boolean) ?? [],
  },
})
