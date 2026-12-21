import { fileURLToPath, URL } from 'node:url'

import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'
import vueDevTools from 'vite-plugin-vue-devtools'
import tailwindcss from '@tailwindcss/vite'

// https://vite.dev/config/
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')

  // Single-domain Go baseline: in production the SPA and Go API are served
  // from ONE origin. To mirror that in dev, Vite proxies
  // the API paths to the backend so the browser only ever talks to
  // http://localhost:5173 — no CORS, same-origin session/CSRF cookies, exactly
  // like production. `changeOrigin: false` keeps the Host header as
  // localhost:5173 so it matches SANCTUM_STATEFUL_DOMAINS in backend/.env.
  const apiTarget = env.VITE_DEV_PROXY_TARGET || 'http://localhost:8082'

  return {
    plugins: [vue(), vueDevTools(), tailwindcss()],
    resolve: {
      // Pin this module to its tracked TypeScript source. Local legacy `.js`
      // copies may exist outside Git and otherwise shadow the checkout API.
      alias: {
        '@/api/checkout': fileURLToPath(new URL('./src/api/checkout.ts', import.meta.url)),
        '@/api/shipments': fileURLToPath(new URL('./src/api/shipments.ts', import.meta.url)),
        '@/dashboard/navConfig': fileURLToPath(new URL('./src/dashboard/navConfig.ts', import.meta.url)),
        './routeDefs': fileURLToPath(new URL('./src/router/routeDefs.ts', import.meta.url)),
        './routes': fileURLToPath(new URL('./src/router/routes.ts', import.meta.url)),
        '@': fileURLToPath(new URL('./src', import.meta.url)),
      },
    },
    server: {
      port: Number(env.VITE_DEV_PORT) || 5173,
      proxy: {
        '/api': { target: apiTarget, changeOrigin: false },
        '/sanctum': { target: apiTarget, changeOrigin: false },
        '/storage': { target: apiTarget, changeOrigin: false },
        '/up': { target: apiTarget, changeOrigin: false },
      },
    },
  }
})
