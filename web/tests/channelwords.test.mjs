// Run with: node --test tests/channelwords.test.mjs
// Opening one of the plaza's channels does not download the others' words and
// code (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP17): what its page imports, all
// the way down but for what is fetched later (import(…)), has no other
// channel's file, nor the phone rules (libphonenumber). What more than one
// channel says goes in src/plazaNav.ts.
import test from 'node:test'
import assert from 'node:assert/strict'
import { join, relative, resolve } from 'node:path'
import { broughtBy } from './brought.mjs'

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
