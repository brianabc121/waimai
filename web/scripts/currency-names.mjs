// Writes internal/app/systexts/currency_names.json: every currency's name in
// the 12 languages, from Intl.DisplayNames, the same names the rates page
// shows in the browser (docs/EXCHANGE_RATE_DESIGN.md §15). The server's first
// screen of /rates (internal/app/fx_seo.go) reads it. Run it again after a
// Node upgrade: node scripts/currency-names.mjs
import { writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(fileURLToPath(import.meta.url))
const out = join(root, '../../internal/app/systexts/currency_names.json')
const langs = ['zh', 'en', 'zh-Hant', 'th', 'vi', 'fr', 'ar', 'es', 'ru', 'ja', 'my', 'km']
const names = {}
for (const code of Intl.supportedValuesOf('currency')) {
  const m = {}
  for (const l of langs) {
    const n = new Intl.DisplayNames([l], { type: 'currency', fallback: 'none' }).of(code)
    if (n && n !== code) m[l] = n
  }
  if (Object.keys(m).length) names[code] = m
}
writeFileSync(out, JSON.stringify(names, null, 0).replace(/\},"/g, '},\n"') + '\n')
console.log(`${Object.keys(names).length} currencies → ${out}`)
