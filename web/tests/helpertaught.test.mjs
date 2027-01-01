// Run with: node --test tests/helpertaught.test.mjs
// "刚才问的是这个吗？" (src/help/taught.ts, docs/HELPER_GROW_DESIGN.md ZS53):
// which entry a press or a page is, after nothing was found; ten minutes;
// whether the hippo may ask; and the real catalogs: a 保存 several how-tos
// end on is never one of them alone.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { lastOf, mayAsk, MIN, open, pageOf, reached, short, stepsHere, TEACH_FOR } from '../src/help/taught.ts'

const cat = side => JSON.parse(readFileSync(new URL(`../../internal/help/catalog/${side}.json`, import.meta.url), 'utf8')).entries
const step = (...as) => as.map(anchor => ({ anchor }))
const E = [
  { id: 'fees', kind: 'howto', page: '/m/settings', steps: step('set-fees', 'set-save') },
  { id: 'pause', kind: 'howto', page: '/m/settings', steps: step('set-pause', 'set-save') },
  { id: 'hours', kind: 'howto', page: '/m/settings', steps: step('set-phone', 'set-hours', 'set-save') },
  { id: 'print', kind: 'howto', page: '/m/orders', steps: step('ord-more', 'ord-print') },
  { id: 'anywhere', kind: 'howto', steps: step('top-lang') },
  { id: 'p.settings', kind: 'page', page: '/m/settings' },
  { id: 'p.tg', kind: 'page', page: '/m/tg' },
  { id: 'p.tg_plan', kind: 'page', page: '/m/tg', query: { tab: 'plan' } },
  { id: 'p.tg_homes', kind: 'page', page: '/m/tg', query: { tab: 'plan', ch: 'homes' } },
  { id: 'p.tg_tab', kind: 'page', page: '/m/tg', hash: '#stats' },
]
const id = e => e?.id ?? null

test('a last step of its own counts wherever it is pressed', () => {
  assert.equal(id(reached(E, ['ord-print'], new Set(['ord-print']), '/m/orders')), 'print')
  // the button inside a card named too: the names of what is around it
  assert.equal(id(reached(E, ['ord-print', 'ord-card'], new Set(['ord-print', 'ord-card']), '/m/orders')), 'print')
  // on another page too: the customer's 取消 is how the orders page's how-to
  // ends, and is on the order's own page (review 1184f67 F31-3)
  assert.equal(id(reached(E, ['ord-print'], new Set(['ord-print']), '/m/orders/12')), 'print')
  // one with no page counts on any page
  assert.equal(id(reached(E, ['top-lang'], new Set(['top-lang']), '/m/orders')), 'anywhere')
  // not a last step
  assert.equal(reached(E, ['ord-more'], new Set(['ord-more']), '/m/orders'), null)
})

test('保存 several how-tos end on needs an earlier step of the one meant', () => {
  assert.equal(reached(E, ['set-save'], new Set(['set-save']), '/m/settings'), null)
  assert.equal(id(reached(E, ['set-save'], new Set(['set-fees', 'set-save']), '/m/settings')), 'fees')
  // the one with most of its steps touched: 营业时间 has two
  assert.equal(id(reached(E, ['set-save'], new Set(['set-fees', 'set-phone', 'set-hours', 'set-save']), '/m/settings')), 'hours')
  // on another page it is that page's 保存, whatever was touched
  assert.equal(reached(E, ['set-save'], new Set(['set-fees', 'set-save']), '/m/orders'), null)
  // two as likely: none
  assert.equal(reached(E, ['set-save'], new Set(['set-fees', 'set-pause', 'set-save']), '/m/settings'), null)
})

test('a page opened by oneself: its query, the most of it, then its tab; never the page asked on', () => {
  const q = s => new URLSearchParams(s)
  assert.equal(id(pageOf(E, '/m/settings', q(''), '', '/m/orders')), 'p.settings')
  assert.equal(pageOf(E, '/m/settings', q(''), '', '/m/settings'), null)
  assert.equal(id(pageOf(E, '/m/tg', q(''), '', '/m/orders')), 'p.tg')
  assert.equal(id(pageOf(E, '/m/tg', q('tab=plan'), '', '/m/orders')), 'p.tg_plan')
  assert.equal(id(pageOf(E, '/m/tg', q('ch=homes&tab=plan'), '', '/m/orders')), 'p.tg_homes')
  assert.equal(id(pageOf(E, '/m/tg', q(''), '#stats', '/m/orders')), 'p.tg_tab')
  assert.equal(pageOf(E, '/m/nowhere', q(''), '', '/m/orders'), null)
})

test('a page with a how-to’s place touched on it is that how-to, not the page', () => {
  assert.equal(stepsHere(E, new Set(['set-fees']), '/m/settings'), true)
  assert.equal(stepsHere(E, new Set(['ord-more']), '/m/settings'), false)
  assert.equal(stepsHere(E, new Set(), '/m/settings'), false)
})

test('ten minutes after nothing was found, not one more', () => {
  const m = { ask: 7, q: '外卖费', page: '/m/orders', path: '/m/orders', lang: 'zh', at: 1_000_000 }
  assert.equal(TEACH_FOR, 10 * MIN)
  assert.equal(open(m, m.at + 10 * MIN), true)
  assert.equal(open(m, m.at + 10 * MIN + 1), false)
  assert.equal(open(null, m.at), false)
})

test('may ask: on, not 安静, once a day, nothing keeping it quiet, in that order', () => {
  const a = { on: true, tips: '', askedDay: '2026-12-28', day: '2026-12-29', quiet: '' }
  assert.equal(mayAsk(a), '')
  assert.equal(mayAsk({ ...a, tips: 'more' }), '')
  assert.equal(mayAsk({ ...a, on: false, tips: 'quiet' }), 'off')
  assert.equal(mayAsk({ ...a, tips: 'quiet', askedDay: a.day }), 'quiet')
  assert.equal(mayAsk({ ...a, askedDay: a.day, quiet: 'typing' }), 'today')
  assert.equal(mayAsk({ ...a, quiet: 'typing' }), 'busy')
})

test('the words shown back: sixteen characters at most', () => {
  assert.equal(short('  外卖费在哪里改  '), '外卖费在哪里改')
  assert.equal(short('一二三四五六七八九十一二三四五六七'), '一二三四五六七八九十一二三四五六…')
  assert.equal(short('😀'.repeat(20)).length, 16 * 2 + 1)
})

test('the real catalogs: every last step names a place, and a shared 保存 never stands alone', () => {
  for (const side of ['customer', 'merchant', 'hq', 'work', 'admin']) {
    const es = cat(side)
    for (const e of es.filter(e => e.steps?.length)) {
      assert.ok(lastOf(e), `${side} ${e.id}: a last step with no place`)
      const shared = es.filter(x => x.steps?.length && lastOf(x) === lastOf(e) && (x.page ?? '') === (e.page ?? '')).length > 1
      const got = reached(es, [lastOf(e)], new Set([lastOf(e)]), e.page ?? '/')
      if (shared) assert.equal(got, null, `${side} ${e.id}: ${lastOf(e)} is shared, pressed alone it is none`)
    }
  }
  // the customer's how-tos that start on 订单 and end on the order's page
  const c = cat('customer')
  for (const [a, want] of [['od-cancel', 'c.h.order_cancel'], ['od-aftersale', 'c.h.refund'], ['od-chat', 'c.h.contact_store'], ['od-edit', 'c.h.order_edit'], ['od-addon', 'c.h.add_items']]) {
    assert.equal(id(reached(c, [a], new Set([a]), '/o/abc123')), want, a)
  }
  // 商家后台的“保存”: 外卖费 after its own step
  const m = cat('merchant'), fees = m.find(e => e.id === 'm.h.fees')
  assert.equal(id(reached(m, ['set-save'], new Set(['set-fees', 'set-save']), fees.page)), 'm.h.fees')
})
