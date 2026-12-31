// Run with: node --test tests/pagewords.test.mjs
// A page whose tabs and dialogs come down when they are opened (lazyPart.ts,
// docs/MERCHANT_PERF_DESIGN.md SD5) has the words it says itself from the
// start: not only in a file that comes with a tab, where the page shows the
// word's key ("kc.n.transfer") until that tab was opened.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { broughtBy } from './brought.mjs'

const src = resolve(import.meta.dirname, '../src')
const files = readdirSync(src, { recursive: true }).filter(f => /\.(ts|vue)$/.test(f) && !f.endsWith('.d.ts')).map(f => join(src, f))
const text = new Map(files.map(f => [f, readFileSync(f, 'utf8')]))

// which files say what a key means
const defs = new Map()
for (const [f, s] of text) {
  if (!s.includes('extend(') && !f.endsWith('/i18n.ts')) continue
  for (const m of s.matchAll(/(?:^|[{,])\s*'?([a-zA-Z_][\w.-]*)'?\s*:\s*\[\s*(?:\/\/.*\n\s*)?['"`]/gm)) defs.set(m[1], (defs.get(m[1]) ?? new Set()).add(f))
}
// what a file says: t('kc.new'), and t('kc.n.' + tab) for every key that begins so
function says(f) {
  const s = text.get(f), out = new Set()
  for (const m of s.matchAll(/\bt\(\s*(?:[^()'"`]*\?\s*)?'([\w.-]+)'(?:\s*:\s*'([\w.-]+)')?(\s*\+)?/g)) {
    if (m[3] && m[1].endsWith('.')) { for (const k of defs.keys()) if (k.startsWith(m[1]) && !k.slice(m[1].length).includes('.')) out.add(k) }
    else for (const k of [m[1], m[2]]) if (k && defs.has(k)) out.add(k)
  }
  return out
}

const everywhere = broughtBy(join(src, 'main.ts')), desk = broughtBy(join(src, 'views/StaffLayout.vue'))
const inDesk = f => /^views\/(OrdersView|stock\/|chat\/SendTo|groups\/GroupDesk)/.test(relative(src, f)) // stands in the desk's layout
const hosts = files.filter(f => f.endsWith('.vue') && /= lazyPart\(/.test(text.get(f)))
// not said there: a key of the same beginning that another list uses, or a
// line only the platform's desk shows, which has the words
const fine = [
  /^views\/stock\/ReportPanel\.vue kc\.rp\.p\.(short|rejected|sub|gift)$/, // 'kc.rp.p.' + this_week …
  / s\.parcel_/, // an order's state: a parcel's, on the pages of parcels
  /^views\/chat\/(ChatPane|CardMessage)\.vue cm\.(p_pcoupon|in_their_account)$/, // the platform's own coupons
]

test('a page with parts that come later has its own words', () => {
  assert.ok(hosts.length > 5 && defs.size > 5000, `${hosts.length} pages, ${defs.size} words`)
  const missing = []
  for (const page of hosts) {
    const parts = [...text.get(page).matchAll(/= lazyPart\(\(\) => import\('([^']+)'\)/g)].map(m => join(dirname(page), m[1]))
    const has = new Set([...broughtBy(page).keys(), ...everywhere.keys(), ...(inDesk(page) ? desk.keys() : [])])
    for (const f of [page, ...parts]) {
      const here = f === page ? has : new Set([...has, ...broughtBy(f).keys()])
      for (const k of says(f)) if (![...defs.get(k)].some(d => here.has(d)) && !fine.some(x => x.test(`${relative(src, f)} ${k}`))) missing.push(`${relative(src, f)} says '${k}', which only ${[...defs.get(k)].map(d => relative(src, d)).join(', ')} has`)
    }
  }
  assert.deepEqual([...new Set(missing)], [])
})
