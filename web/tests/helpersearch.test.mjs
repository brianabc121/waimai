// Run with: node --test tests/helpersearch.test.mjs
// The helper's search (src/help/search.ts, docs/HELPER_DESIGN.md ZS11) over
// the real catalogs, as the server sends them: entries and the texts they
// name. A word in another language than the page's still finds its entry.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fit, isQuestion, matches, norm, onPage, search, sure, says } from '../src/help/search.ts'

const texts = JSON.parse(readFileSync(new URL('../../internal/help/texts.json', import.meta.url), 'utf8'))
const cat = side => ({ ...JSON.parse(readFileSync(new URL(`../../internal/help/catalog/${side}.json`, import.meta.url), 'utf8')), texts, on: true, look: 'pet', version: '' })
const top = (side, q, lang = 'zh', path) => search(cat(side), q, { lang, path }).slice(0, 3).map(h => h.e.id)

test('what people type finds its entry in the first three', () => {
  const cases = [
    ['customer', '改收货地址', 'zh', 'c.p.addresses'],
    ['customer', '怎么改地址', 'zh', 'c.p.addresses'],
    ['customer', 'address', 'en', 'c.p.addresses'],
    ['customer', '优惠券在哪', 'zh', 'c.p.coupons'],
    ['customer', '联系骑手', 'zh', 'c.f.contact_rider'],
    ['customer', '我的订单', 'zh', 'c.p.orders'],
    ['customer', '发票', 'zh', 'c.n.invoice'],
    ['merchant', '怎么改营业时间', 'zh', 'm.f.hours'],
    ['merchant', 'opening hours', 'en', 'm.f.hours'],
    ['merchant', '加员工', 'zh', 'm.p.staff'],
    ['merchant', '库存', 'zh', 'm.p.stock'],
    ['merchant', '桌台', 'zh', 'm.p.tables'],
    ['merchant', '删除门店', 'zh', 'm.n.delete_store'],
    ['hq', '价格方案', 'zh', 'h.p.plans'],
    // the platform's back office (Q4): its pages by their names in the menu
    ['admin', '汇率', 'zh', 'a.p.rates'],
    ['admin', '失败的任务', 'zh', 'a.p.worker'],
    ['admin', 'token usage', 'en', 'a.p.ai_usage'],
  ]
  for (const [side, q, lang, want] of cases) assert.ok(top(side, q, lang).includes(want), `${side} “${q}”: ${top(side, q, lang).join(' ')}`)
})

test('a word in another language finds it too', () => {
  // the page is in Chinese, the person types English, and the other way round
  assert.ok(top('customer', 'address', 'zh').includes('c.p.addresses'))
  assert.ok(top('merchant', '营业时间', 'en').includes('m.f.hours'))
  // Thai, from the texts the catalog names (the stock pages' own names)
  assert.ok(search(cat('merchant'), 'สต็อก', { lang: 'th' }).some(h => h.e.id.startsWith('m.p.stock')))
})

test('nothing for nonsense, at most eight, the page first on a tie', () => {
  assert.deepEqual(search(cat('merchant'), 'qqqzzz', { lang: 'en' }), [])
  assert.deepEqual(search(cat('merchant'), '   ', { lang: 'zh' }), [])
  assert.ok(search(cat('merchant'), '设置', { lang: 'zh' }).length <= 8)
})

// The common questions (docs/HELPER_DESIGN.md 11.3 item 6): 300 of them on
// the first four sides, in Chinese 150, English 60 and 10 in each other
// language, and the platform's back office's since the fourth batch; then the
// questions people asked, from the platform's questions not found (from:
// asked). At least 90 in a hundred find what they want in the first three. A
// miss is mended in the catalog's words, not in the question.
test('the common questions: at least 90% find their entry in the first three', () => {
  const { questions } = JSON.parse(readFileSync(new URL('../../internal/help/testdata/questions.json', import.meta.url), 'utf8'))
  const written = questions.filter(x => !x.from && x.side !== 'admin')
  assert.equal(written.length, 300)
  const n = {}
  for (const x of written) n[x.lang] = (n[x.lang] ?? 0) + 1
  assert.equal((n.zh ?? 0) + (n['zh-Hant'] ?? 0), 150, 'Chinese')
  assert.equal(n.en, 60, 'English')
  for (const l of ['ja', 'fr', 'es', 'ru', 'vi', 'th', 'ar', 'my', 'km']) assert.equal(n[l], 10, l)
  assert.ok(questions.filter(x => x.side === 'admin').length >= 30, 'the platform\'s back office')
  for (const x of questions) assert.ok(!x.from || x.from === 'asked', `${x.q}: from is asked or nothing`)
  const cats = {}, misses = []
  for (const x of questions) {
    const c = cats[x.side] ??= cat(x.side)
    for (const w of x.want) assert.ok(c.entries.some(e => e.id === w), `${x.q}: no entry ${w} on the ${x.side} side`)
    const got = search(c, x.q, { lang: x.lang }).slice(0, 3).map(h => h.e.id)
    if (!x.want.some(w => got.includes(w))) misses.push(`${x.side} ${x.lang} “${x.q}” → ${got.join(' ') || 'nothing'} (want ${x.want.join(' ')})`)
  }
  const rate = 1 - misses.length / questions.length
  assert.ok(rate >= 0.9, `${(rate * 100).toFixed(1)}% found, misses:\n${misses.join('\n')}`)
})

// A page gets the names of its own language, the English and the Chinese
// (docs/MERCHANT_PERF_DESIGN.md SD6): asked in that language it finds what
// it would with all twelve, and in Chinese whatever language it is in.
test('the names of one language are enough to find things in it', () => {
  const { questions } = JSON.parse(readFileSync(new URL('../../internal/help/testdata/questions.json', import.meta.url), 'utf8'))
  const cut = l => Object.fromEntries(Object.entries(texts).map(([k, x]) => [k, Object.fromEntries(Object.entries(x).filter(([y]) => y === l || y === 'en' || y === 'zh'))]))
  const found = (c, x, lang) => search(c, x.q, { lang }).slice(0, 3).some(h => x.want.includes(h.e.id))
  for (const lang of ['th', 'ar', 'ja', 'en']) {
    const cats = {}, all = {}, some = cut(lang)
    for (const x of questions.filter(x => x.lang === lang || x.lang === 'zh')) {
      all[x.side] ??= cat(x.side); cats[x.side] ??= { ...cat(x.side), texts: some }
      if (found(all[x.side], x, lang)) assert.ok(found(cats[x.side], x, lang), `a page in ${lang}, ${x.side} side: “${x.q}” is not found any more`)
    }
  }
})

test('the parts it is made of', () => {
  assert.equal(norm('  Opening-Hours？ '), 'opening hours')
  assert.equal(fit('营业时间', '营业时间'), 1)
  assert.ok(fit('怎么改营业时间', '营业时间') > 0.7, 'a question that holds the word')
  assert.ok(fit('opening', 'opening hours') > 0.7, 'the start of the words')
  assert.equal(fit('打印机', '库存'), 0)
  assert.ok(fit('今天鱼卖完了', '卖完了') > 0.6, 'the question words gone on both sides')
  assert.ok(fit('annuler ma commande', 'annuler une commande que le magasin n’a pas encore acceptée') > 0.6, 'small words of other languages')
  assert.ok(fit('تغيير السعر', 'تغيير سعر منتج') > 0.6, 'Arabic al-')
  assert.equal(norm('grab上的价格'), 'grab 上的价格')
  assert.ok(matches('/mall/s/:slug', '/mall/s/tea-house'))
  assert.ok(!matches('/mall/s/:slug', '/mall/s'))
  assert.ok(!matches('/merchant/menu', '/merchant/menus'))
  const c = cat('merchant'), on = c.entries.find(e => e.on?.length)
  if (on) assert.ok(onPage(c, on.on[0]).includes(on))
})

test('问: the card at once when the first hit is called just so, else the model (§7.3)', () => {
  const hits = (side, q) => search(cat(side), q, { lang: 'zh' })
  // a name the catalog has, and nothing close behind
  for (const [side, q] of [['merchant', '烹饪进度'], ['merchant', '售罄'], ['customer', '收货地址'], ['customer', '广场']]) assert.ok(sure(hits(side, q), q), q)
  // two that fit as well, a question, nothing found
  for (const [side, q] of [['merchant', '营业时间'], ['merchant', '为什么顾客看不到我的店？'], ['merchant', '怎么退钱给顾客'], ['customer', 'qqqzzz']]) assert.ok(!sure(hits(side, q), q), q)
  for (const q of ['为什么看不到订单', '能退款吗', 'why is my store hidden', 'can I change it?', 'ทำไมไม่เห็นร้าน', '收货地址？']) assert.ok(isQuestion(q), q)
  for (const q of ['收货地址', 'opening hours', '标记售罄', 'refund']) assert.ok(!isQuestion(q), q)
})

// Review bea0966 F31-25: the language changed without a new page, the words of
// it count for all they are worth, as after a new page. F31-26: a phone's
// curly apostrophe.
test('another language, and a curly apostrophe', () => {
  const fresh = q => search(cat('merchant'), q, { lang: 'en' }).slice(0, 5).map(h => [h.e.id, h.score])
  const kept = cat('merchant')
  for (const q of ['refund', 'opening hours', 'print receipt', 'add staff']) {
    search(kept, q, { lang: 'zh' })
    assert.deepEqual(search(kept, q, { lang: 'en' }).slice(0, 5).map(h => [h.e.id, h.score]), fresh(q), q)
  }
  for (const q of ['can’t add item', "can't add item", 'it doesn’t print', 'the shop won’t open']) assert.ok(isQuestion(q), q)
})

// A phrase learned is found in the question it was taken out of, and in no
// other word (review 1184f67 B57c-5, -6): as the server has it
// (internal/help/review_r14_b3_test.go TestR14SaidHas)
test('a question says a phrase', () => {
  for (const [q, p, want] of [
    ['退款的记录在哪', '退款 记录', true],
    ['退款记录在哪里看', '退款 记录', true],
    ['退款的历史记录', '退款 记录', false],
    ['how to change the delivery fee for a branch', 'delivery fee branch', true],
    ['fees and taxes', 'fees taxes', true],
    ['注文の履歴はどこ', '注文 履歴', true],
    ['multiple branches', 'tip', false],
    ['where is the tip', 'tip', true],
    ['how to reorder', 'order', false],
    ['border color', 'order', false],
    ['my orders', 'order', true],
    ['my order', 'orders', true],
    ['branch categories', 'category', true],
    ['all branches', 'branch', true],
    ['外卖配送费设置', '配送费', true],
    ['grab上的价格', 'grab', true],
    ['grab上的价格', '上 价格', true],
    ['目的地怎么改', '目的地', true],
    ['где заказы', 'заказ', true],
    ['где заказчик', 'заказ', false],
    ['餐盒费', '', false],
    ['', '餐盒费', false],
  ]) assert.equal(says(q, p), want, `${q} · ${p}`)
})

// An order learned (docs/HELPER_GROW_DESIGN.md ZS58): in a question that says
// its phrase, the entries found among those it names go in its order, in the
// places they had; nothing comes up that was not found; a question without
// the phrase is as it was.
test('an order learned: what people chose first, among what was found', () => {
  const c = cat('merchant')
  const was = search(c, '怎么退货', { lang: 'zh' }).map(h => h.e.id)
  assert.ok(was.length >= 2, was.join(' '))
  const second = was[1]
  const learned = { ...c, order: [{ lang: 'zh', phrase: '退货', entries: [second, was[0], 'm.nobody.here'] }] }
  const now = search(learned, '怎么退货', { lang: 'zh' })
  assert.equal(now[0].e.id, second)
  assert.equal(now[1].e.id, was[0])
  assert.deepEqual(now.slice(2).map(h => h.e.id), was.slice(2))
  assert.ok(!now.some(h => h.e.id === 'm.nobody.here'))
  // the places keep their scores: the first is as sure as it was
  assert.equal(now[0].score, search(c, '怎么退货', { lang: 'zh' })[0].score)
  assert.deepEqual(search(learned, '营业时间', { lang: 'zh' }).map(h => h.e.id), search(c, '营业时间', { lang: 'zh' }).map(h => h.e.id))
})
