// Run with: node --test tests/helperadmin.test.mjs
// The helper's two settings with numbers in them, as the platform's page
// reads and writes them (src/views/admin/helperLimits.ts, docs/HELPER_DESIGN.md
// ZS24, ZS39, ZS44): what is not said is the default, the defaults are
// written as nothing, and what the server reads comes back the same.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { ASK_DEFAULT, LEARN_DEFAULT, TIP_DEFAULT, asTestLines, askLimits, askLimitsText, fixesMarkdown, learnKinds, learnKindsText, learnLimits, learnLimitsText, pct, points, tipLimits, tipLimitsText, wordsOf } from '../src/views/admin/helperLimits.ts'

test('the model calls of a day', () => {
  assert.deepEqual(askLimits(''), ASK_DEFAULT)
  assert.deepEqual(askLimits('visitor:3 store:100'), { visitor: 3, customer: 20, staff: 50, store: 100 })
  assert.deepEqual(askLimits('visitor:x nobody:4 customer:-1'), ASK_DEFAULT)
  assert.equal(askLimitsText(ASK_DEFAULT), '')
  assert.equal(askLimitsText({ ...ASK_DEFAULT, staff: 0 }), 'visitor:5 customer:20 staff:0 store:300')
  assert.deepEqual(askLimits(askLimitsText({ visitor: 1, customer: 2, staff: 3, store: 4 })), { visitor: 1, customer: 2, staff: 3, store: 4 })
})

test('the tips: seconds still, minutes between, a day at most', () => {
  assert.deepEqual(tipLimits(''), TIP_DEFAULT)
  assert.deepEqual(tipLimits('idle:10,20,30').idle, [10, 20, 30])
  assert.deepEqual(tipLimits('idle:10,20 day:1,1,1'), { ...TIP_DEFAULT, day: [1, 1, 1] })
  assert.equal(tipLimitsText(tipLimits('')), '')
  const l = tipLimits('')
  l.gap[1] = 7
  assert.equal(tipLimitsText(l), 'idle:20,30,45 gap:3,7,10 day:3,5,2')
  // minutes between may have a fraction, as the server reads them; seconds
  // and times a day not (review bea0966 F31-31)
  assert.deepEqual(tipLimits('gap:1.5,5,0.25').gap, [1.5, 5, 0.25])
  assert.equal(tipLimitsText(tipLimits('gap:1.5,5,10')), 'idle:20,30,45 gap:1.5,5,10 day:3,5,2')
  assert.deepEqual(tipLimits('idle:10.5,20,30').idle, TIP_DEFAULT.idle)
  // the default is not changed by it
  assert.deepEqual(TIP_DEFAULT.gap, [3, 5, 10])
})

// 自动学's numbers and kinds (docs/HELPER_GROW_DESIGN.md §8, 第二批): only
// what is not the default is written back, as the server reads it
test('the learning: its numbers and its kinds', () => {
  assert.deepEqual(learnLimits(''), LEARN_DEFAULT)
  assert.deepEqual(learnLimits('people:5 watch_days:7 nobody:2 stores:x'), { ...LEARN_DEFAULT, people: 5, watch_days: 7 })
  assert.equal(learnLimitsText(LEARN_DEFAULT), '')
  assert.equal(learnLimitsText({ ...LEARN_DEFAULT, order_share: 70, people: 4 }), 'people:4 order_share:70')
  // 第三批: an answer's numbers, as the server's defaults (docs/HELPER_GROW_DESIGN.md ZS59, ZS74)
  assert.deepEqual([LEARN_DEFAULT.card_people, LEARN_DEFAULT.card_stores, LEARN_DEFAULT.cards, LEARN_DEFAULT.trial_days, LEARN_DEFAULT.trial_uses], [5, 2, 5, 14, 20])
  assert.equal(learnLimitsText({ ...LEARN_DEFAULT, trial_uses: 30 }), 'trial_uses:30')
  // 第三批下: tips (ZS61), three a night
  assert.equal(LEARN_DEFAULT.tips, 3)
  assert.equal(learnLimitsText({ ...LEARN_DEFAULT, tips: 1 }), 'tips:1')
  assert.deepEqual(learnKinds(''), ['word', 'order', 'exp', 'card', 'tip'])
  assert.deepEqual(learnKinds('order bogus'), ['order'])
  assert.deepEqual(learnKinds('none'), [])
  assert.equal(learnKindsText(['tip', 'exp', 'card', 'word', 'order']), '')
  assert.equal(learnKindsText(['exp', 'word']), 'word exp')
  assert.equal(learnKindsText(['card', 'word', 'order']), 'word order card')
  assert.equal(learnKindsText([]), 'none')
})

// 每周一体检 (ZS78): points of a hundred, as the check compares them: 2 of 3
// is 66.7, 0 of nothing is 0
test('the weekly check: points', () => {
  assert.equal(points(2, 3), 66.7)
  assert.equal(points(297, 330), 90)
  assert.equal(points(0, 0), 0)
})

// 给开发的改进单 (ZS64): only what is not done, by kind in the list's order,
// as Markdown for the people who write the code
test('the list for the people who write the code, as text', () => {
  const f = (o) => ({ id: 1, week: '2026-12-28', side: 'merchant', key: 'k', entry: '', title: '', people: 0, status: 'new', again: false, detail: {}, by: '', updated_at: '', ...o })
  const md = fixesMarkdown([
    f({ kind: 'wish', detail: { phrase: '导出发票', lang: 'zh', stores: 2 }, people: 4 }),
    f({ kind: 'broken_step', entry: 'm.h.order_print', title: '补打小票', people: 3, detail: { anchor: 'od.print' } }),
    f({ kind: 'test', entry: 'm.h.station', title: '后厨工作台', detail: { q: '打不出单', lang: 'zh' } }),
    f({ kind: 'hard', entry: 'm.h.order_print', title: '补打小票', people: 6, detail: { where: '订单 › 订单列表' }, asked: ['怎么补打'] }),
    f({ kind: 'no_button', entry: 'm.h.x', title: 'X', people: 9, status: 'done' }),
  ])
  assert.equal(md, [
    '# 功能助手给开发的改进单', '',
    '## 带路断了', '', '- [带路断了] merchant `m.h.order_print`「补打小票」的一步 `od.print` 页面上找不到（7 天 3 人）：目录的 anchor 和页面对不上，或者手机上藏起来了', '',
    '## 最难找', '', '- [最难找] merchant `m.h.order_print`「补打小票」（在 订单 › 订单列表）7 天 6 人问过，问法：“怎么补打”：考虑把按钮挪个地方或改个名字', '',
    '## 该抄进测试集的测试句', '', '- [测试句] merchant zh “打不出单” → `m.h.station`「后厨工作台」：抄进 internal/help/testdata/questions.json', '',
    '## 想要的功能', '', '- [想要的功能] merchant zh “导出发票”（4 人、2 个商户或设备）', '',
  ].join('\n'))
  assert.equal(fixesMarkdown([]), '# 功能助手给开发的改进单\n')
})

test('words in a box, and a share', () => {
  assert.deepEqual(wordsOf('沽清，估清、 sold out\n\n86;'), ['沽清', '估清', 'sold out', '86'])
  assert.equal(pct(1, 3), '33%')
  assert.equal(pct(0, 0), '—')
})

// the questions people asked, copied as lines of the test set: as the file
// writes its own, and read back the same
test('real questions as lines of the test set', () => {
  const file = readFileSync(new URL('../../internal/help/testdata/questions.json', import.meta.url), 'utf8').split('\n')
  const one = { side: 'admin', lang: 'zh', q: '汇率在哪里改', want: ['a.p.rates'] }
  assert.ok(file.includes(asTestLines([one]).replace(', "from": "asked"', '') + ','), 'written as the file writes them')
  const two = [one, { side: 'customer', lang: 'en', q: 'where is "my" coupon', want: ['c.p.coupons', 'c.p.offers'] }]
  const back = JSON.parse('[' + asTestLines(two) + ']')
  assert.deepEqual(back, two.map(x => ({ ...x, from: 'asked' })))
  assert.equal(asTestLines([]), '')
})
