// Run with: node --test tests/channelwords.test.mjs
// Opening one of the plaza's channels does not download the others' words and
// code (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP17): what its page imports, all
// the way down but for what is fetched later (import(…)), has no other
// channel's file, nor the phone rules (libphonenumber). What more than one
// channel says goes in src/plazaNav.ts.
import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'

const src = resolve(import.meta.dirname, '../src')
const own = {
  'views/market/MarketHome.vue': 'market.ts',
  'views/jobs/JobsHome.vue': 'jobs.ts',
  'views/homes/HomesHome.vue': 'homes.ts',
  'views/yp/YpHome.vue': 'yp.ts',
  'views/news/NewsHome.vue': 'news.ts',
  'views/meetups/MeetupsHome.vue': 'meetups.ts',
}
const heavy = ['phoneMsg.ts', 'phone.ts']

function importsOf(file) {
  let s = readFileSync(file, 'utf8')
  if (file.endsWith('.vue')) s = [...s.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)].map(m => m[1]).join('\n')
  const out = []
  for (const m of s.matchAll(/^\s*(?:import|export)\s+(type\s+)?([^'"]*?from\s*)?['"](\.[^'"]+)['"]/gm)) {
    // types are gone once built
    const names = /^\s*\{([\s\S]*?)\}\s*from/.exec(m[2] ?? '')?.[1].split(',').map(x => x.trim()).filter(Boolean)
    if (m[1] || names?.length && names.every(x => x.startsWith('type '))) continue
    const p = join(dirname(file), m[3])
    const f = [p, p + '.ts', p + '/index.ts'].find(x => existsSync(x) && /\.(ts|vue)$/.test(x))
    if (f) out.push(f)
  }
  return out
}

/** every file the page has from the start, and which one brought it */
function broughtBy(page) {
  const by = new Map([[page, null]])
  for (const f of by.keys()) for (const g of importsOf(f)) if (!by.has(g)) by.set(g, f)
  return by
}

for (const [page, mine] of Object.entries(own)) {
  test(`${page} brings no other channel's file`, () => {
    const by = broughtBy(join(src, page))
    assert.ok(by.has(join(src, mine)), `${mine} is its own`)
    assert.ok(by.has(join(src, 'plazaNav.ts')), 'and it has the bar')
    for (const other of [...Object.values(own).filter(f => f !== mine), ...heavy]) {
      const way = []
      for (let f = join(src, other); f && by.has(f); f = by.get(f)) way.push(relative(src, f))
      assert.deepEqual(way, [], `${other} comes with it: ${way.join(' ← ')}`)
    }
  })
}
