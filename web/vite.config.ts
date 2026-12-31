import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { source } from './scripts/i18n.mjs'
import { splitTexts } from './scripts/texts.mjs'
import { coreFile } from './scripts/core.mjs'
import { partFiles } from './scripts/parts.mjs'

// virtual:i18n-source is every interface text with its Chinese and English,
// read from the code the way `npm run i18n source` does, and (as `sys`) the
// texts the server sends itself in every language; only the platform's
// language page loads it.
function i18nSource() {
  const id = 'virtual:i18n-source'
  return {
    name: 'i18n-source',
    resolveId: (s: string) => (s === id ? '\0' + id : null),
    load: (s: string) => {
      if (s !== '\0' + id) return null
      const sys = JSON.parse(readFileSync(new URL('../internal/app/systexts/texts.json', import.meta.url), 'utf8'))
      return `export default ${JSON.stringify(source())}\nexport const sys = ${JSON.stringify(sys)}`
    },
  }
}

const api = process.env.API_URL || 'http://localhost:8080'

// In development the API runs on :8080; requests stay same-origin through this proxy.
export default defineConfig({
  plugins: [vue(), i18nSource(), splitTexts(), coreFile(), partFiles()],
  // a store page's template imports the SDK by this name (docs/STORE_THEME_API.md)
  resolve: { alias: { '@hm/theme': fileURLToPath(new URL('./src/themes/sdk/index.ts', import.meta.url)) } },
  server: {
    proxy: {
      '/api': { target: api, changeOrigin: false },
    },
  },
})
