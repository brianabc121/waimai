// Run with: node --test tests/review_r11_b8.test.mjs
// Code review 21f1e0c, batch 8: the small helpers the pages share. Every
// number and text expected here is worked out by hand.
import test from 'node:test'
import assert from 'node:assert/strict'
import * as d from '../src/dial.ts'
import { trunkPrefix } from '../src/phone.ts'
import { readTimes } from '../src/clockTimes.ts'
import { keepJSON, keepSet } from '../src/keep.ts'
import { fmtArea, fmtDist } from '../src/geo.ts'
import { fileName } from '../src/fileName.ts'
import { lines } from '../src/canvasText.ts'
import { personKey, saysTitle, who } from '../src/contacts.ts'
import { rowRefused, inTime, LATE } from '../src/countRows.ts'
import { nextTicks, afterOrder } from '../src/suggestTicks.ts'
import { kindLoss } from '../src/tplKind.ts'
import { rowShown } from '../src/sentRows.ts'
import { pageWithSource } from '../src/leadPage.ts'
import { placeOf, listenGo } from '../src/swGo.ts'
import { hexColour, pct, pctDown, trialChecks } from '../src/views/admin/themeAdmin.ts'

test('F12-2: a Beijing landline keeps its 0, a mobile has none', () => {
  assert.equal(d.localPhone('+861012345678', 'CN'), '010 1234 5678')
  assert.equal(d.localPhone('+8613800138000', 'CN'), '138 0013 8000')
  assert.equal(d.localPhone('+862112345678', 'CN'), '021 1234 5678')
})

test('F12-10: no 0 in front where the country dials none', () => {
  assert.equal(d.localPhone('+48123456789', 'PL'), '123 456 789')
  assert.equal(d.localPhone('+56912345678', 'CL'), '912 345 678')
  assert.equal(d.localPhone('+420601123456', 'CZ'), '601 123 456')
  assert.equal(d.localPhone('+6791234567', 'FJ'), '123 4567')
  // Hungary's is 06 and Belarus's 8: not a 0, so none is written
  assert.equal(d.localPhone('+36301234567', 'HU'), '301 234 567')
  // Sweden does write one (070-123 45 67)
  assert.equal(d.localPhone('+46701234567', 'SE'), '0701 234 567')
  assert.equal(d.localPhone('+639668029171', 'PH'), '0966 802 9171')
  // every country of the picker: a 0 exactly where libphonenumber says the
  // country's prefix is 0 (a landline's digits, so China is not its mobile)
  for (const [cc, dial] of Object.entries(d.CODES)) {
    assert.equal(d.localPhone('+' + dial + '23456789', cc).startsWith('0'), trunkPrefix(cc) === '0', cc)
  }
})

test('F12-11: times typed on a Chinese keyboard are times', () => {
  assert.deepEqual(readTimes('10：00，14：00'), { times: ['10:00', '14:00'], bad: [] })
  assert.deepEqual(readTimes('９：３０、18:00'), { times: ['09:30', '18:00'], bad: [] })
  assert.deepEqual(readTimes('25：00 abc'), { times: [], bad: ['25:00', 'abc'] })
})

test('F12-14: a kept value of another shape is the fallback', () => {
  const m = new Map()
  globalThis.localStorage = { getItem: k => m.has(k) ? m.get(k) : null, setItem: (k, v) => m.set(k, String(v)), removeItem: k => m.delete(k) }
  keepSet('n', 'null'); keepSet('o', '{"a":1}'); keepSet('l', '[1]'); keepSet('s', '3')
  assert.deepEqual(keepJSON('n', []), [])
  assert.deepEqual(keepJSON('o', []), [])
  assert.deepEqual(keepJSON('l', {}), {})
  assert.deepEqual(keepJSON('n', { y: 1 }), { y: 1 })
  assert.equal(keepJSON('n', 'all'), 'all')
  // the shape asked for is given back as kept
  assert.deepEqual(keepJSON('l', [9]), [1])
  assert.deepEqual(keepJSON('o', {}), { a: 1 })
  // a caller that takes anything (a plain fallback, or null) gets what is kept
  assert.equal(keepJSON('s', 'all'), 3)
  assert.equal(keepJSON('n', null), null)
  assert.deepEqual(keepJSON('o', null), { a: 1 })
})

test('F12-15: the unit follows the number as written', () => {
  assert.equal(fmtArea(99960), '0.1 km²')
  assert.equal(fmtArea(99940), '99900 m²')
  assert.equal(fmtArea(40), '40 m²')
  assert.equal(fmtArea(1234567), '1.2 km²')
  assert.equal(fmtArea(9960000), '10 km²')
  assert.equal(fmtArea(25000000), '25 km²')
  assert.equal(fmtDist(999.6), '1.0 km')
  assert.equal(fmtDist(999.4), '999 m')
  assert.equal(fmtDist(1540), '1.5 km')
})

test('F12-18: a long file name keeps its ending', () => {
  const long = '培'.repeat(130) + '.pdf'
  const got = fileName(long)
  assert.equal([...got].length, 120)
  assert.equal(got, '培'.repeat(116) + '.pdf')
  assert.equal(fileName('手册.pdf'), '手册.pdf')
  // no ending, or one too long to be a file type: the first 120 characters
  assert.equal(fileName('训'.repeat(130)), '训'.repeat(120))
  assert.equal(fileName('训'.repeat(130) + '.' + 'x'.repeat(20)), '训'.repeat(120))
  // never half of an emoji
  const e = fileName('😀'.repeat(130) + '.mp4')
  assert.equal(e, '😀'.repeat(116) + '.mp4')
  assert.doesNotThrow(() => encodeURIComponent(e))
})

test('F12-12: a word goes down to the next line whole', () => {
  const w = s => [...s].length // one unit a character
  assert.deepEqual(lines(w, 'Government announces new regulations', 31, 3), ['Government announces new', 'regulations'])
  // a word longer than a line still breaks, and Chinese breaks anywhere
  assert.deepEqual(lines(w, 'abc defghijklmnop', 6, 4), ['abc', 'defghi', 'jklmno', 'p'])
  assert.deepEqual(lines(w, '台式卤肉饭配溏心蛋和酸菜', 5, 2), ['台式卤肉饭', '配溏心蛋…'])
  assert.deepEqual(lines(w, '卤肉饭，加蛋', 3, 3), ['卤肉饭，', '加蛋'])
  // a Latin word inside Chinese text, with a space before it
  assert.deepEqual(lines(w, '今天的新闻 Manila 很热', 9, 3), ['今天的新闻', 'Manila 很热'])
  // the last line allowed is cut where it is full, not at a word
  assert.deepEqual(lines(w, 'one two three four five', 9, 2), ['one two', 'three fo…'])
})

test('F12-13: the cut never leaves half an emoji', () => {
  const units = s => s.length // an emoji is two units wide
  const got = lines(units, '一二三四五六七八😀九', 5, 2)
  assert.deepEqual(got, ['一二三四五', '六七八…'])
  assert.ok(!/[\uD800-\uDBFF](?![\uDC00-\uDFFF])/.test(got.join('')))
})

test('F12-16: Mr or Ms right after a Chinese name is a title', () => {
  assert.deepEqual(who('陈Mr', ''), { base: '陈', title: 'mr' })
  assert.deepEqual(who('王Miss', ''), { base: '王', title: 'ms' })
  assert.deepEqual(who('李Ms.', ''), { base: '李', title: 'ms' })
  assert.equal(personKey('陈Mr', ''), personKey('陈先生', ''))
  assert.equal(saysTitle('陈Mr'), true)
  // the end of a Latin name is still not one
  assert.deepEqual(who('John Williams', ''), { base: 'john williams', title: '' })
  assert.equal(saysTitle('Amr'), false)
  assert.equal(saysTitle('Adams'), false)
  assert.deepEqual(who('Lisa Ms', ''), { base: 'lisa', title: 'ms' })
  assert.deepEqual(who('Lisa Wong (Ms)', ''), { base: 'lisa wong', title: 'ms' })
})

test('F12-4: chimes asked for before the first tap do not pile up', async () => {
  let made = 0, wake = [], ctx = null
  class Fake {
    state = 'suspended'; currentTime = 0; destination = {}
    constructor() { ctx = this }
    resume() { return new Promise(ok => wake.push(ok)) }
    createOscillator() { made++; return { frequency: { value: 0 }, connect() {}, start() {}, stop() {} } }
    createGain() { return { gain: { setValueAtTime() {}, exponentialRampToValueAtTime() {} }, connect() {} } }
  }
  globalThis.window = { AudioContext: Fake }
  const { tones } = await import('../src/tones.ts')
  const realNow = Date.now
  let now = 1_000_000
  Date.now = () => now
  const tick = () => new Promise(r => setTimeout(r, 0))
  try {
    // eight orders arrive on a page nobody has touched: nothing is scheduled
    for (let i = 0; i < 8; i++) tones([[880, 0, 0.2, 0.3]])
    assert.equal(made, 0)
    assert.equal(wake.length, 8)
    // a minute later someone taps: the context wakes and every waiting
    // resume() answers at once, as browsers do. The old chimes are gone.
    now += 60_000
    ctx.state = 'running'
    for (const ok of wake.splice(0)) ok()
    await tick()
    assert.equal(made, 0)
    // the next order chimes once (two notes)
    tones([[880, 0, 0.2, 0.3], [1320, 0.2, 0.2, 0.3]])
    assert.equal(made, 2)
    // a context asleep that wakes at once (a tab brought back) still plays
    ctx.state = 'suspended'
    tones([[660, 0, 0.2, 0.3]])
    assert.equal(made, 2)
    now += 200
    ctx.state = 'running'
    for (const ok of wake.splice(0)) ok()
    await tick()
    assert.equal(made, 3)
  } finally { Date.now = realNow }
})

// ---- the stock pages ----

test('F05a+F05b-4: only a row the server refused is dropped from the phone', () => {
  // a server that is down, a sign-in that ran out, a wait asked for, no network: kept;
  // a merchant that may only look, a permission taken away: too (review d70f746 F05a+F05b-10)
  for (const e of [{ status: 502 }, { status: 500 }, { status: 401 }, { status: 402 }, { status: 403 }, { status: 408 }, { status: 425 }, { status: 429 }, { status: 0, code: 'NETWORK' }, new TypeError('Failed to fetch'), null])
    assert.equal(rowRefused(e), false, JSON.stringify(e))
  // the count was handed in, the line is gone, the number is not one: dropped
  for (const e of [{ status: 409 }, { status: 422 }, { status: 404 }, { status: 400 }])
    assert.equal(rowRefused(e), true, JSON.stringify(e))
})

test('F05a+F05b-10: a wait has an end', async () => {
  assert.equal(await inTime(Promise.resolve(7), 50), 7)
  assert.equal(await inTime(new Promise(() => {}), 20), LATE)
  await assert.rejects(inTime(Promise.reject(new Error('no')), 50), /no/)
  // late, and failing after that: nobody waits for it any more, and nothing is thrown about it
  let fail
  const slow = new Promise((_, reject) => { fail = reject })
  assert.equal(await inTime(slow, 10), LATE)
  fail(new Error('too late'))
  await new Promise(r => setTimeout(r, 5))
})

test('F05a+F05b-5: a quantity left as suggested follows the new suggestion; one the person changed stays', () => {
  const first = nextTicks({}, [{ key: '3:7', qty: '8', unit: 21 }, { key: '3:9', qty: '2', unit: null }])
  assert.deepEqual(first, { '3:7': { on: true, qty: '8', was: '8', unit: 21 }, '3:9': { on: true, qty: '2', was: '2', unit: null } })
  // unticked, the number untouched: 10 is suggested now, and it stays unticked
  first['3:7'].on = false
  // 3:9 changed to 5 by hand
  first['3:9'].qty = 5
  const second = nextTicks(first, [{ key: '3:7', qty: '10', unit: 21 }, { key: '3:9', qty: '4', unit: null }])
  assert.deepEqual(second['3:7'], { on: false, qty: '10', was: '10', unit: 21 })
  assert.deepEqual(second['3:9'], { on: true, qty: 5, was: '2', unit: null })
  // the supplier's unit is another now (cartons, not bottles): 5 bottles are not 5 cartons
  const third = nextTicks(second, [{ key: '3:9', qty: '1', unit: 30 }])
  assert.deepEqual(third, { '3:9': { on: true, qty: '1', was: '1', unit: 30 } })
})

test('F05a+F05b-11: after an order, a line left out on purpose stays left out', () => {
  const was = { a: { on: true, qty: '3', was: '3', unit: 1 }, b: { on: false, qty: '6', was: '6', unit: 1 }, c: { on: true, qty: '1', was: '1', unit: 1 } }
  const left = afterOrder(was, ['a', 'c'])
  assert.deepEqual(Object.keys(left), ['b'])
  // read again: b is still suggested and still unticked; d is new and ticked
  const now = nextTicks(left, [{ key: 'b', qty: '6', unit: 1 }, { key: 'd', qty: '2', unit: 1 }])
  assert.equal(now.b.on, false)
  assert.equal(now.d.on, true)
})

test('F05a+F05b-13: what a template loses with another kind is counted before it is lost', () => {
  // 60 rows of an order template, the first 25 filled up to the usual level;
  // a write-off template holds 20 rows and has no "up to the usual level":
  // 60 - 20 = 40 rows leave, and the 20 that stay (rows 1 to 20, all "par") change
  const rows = Array.from({ length: 60 }, (_, i) => ({ stock_item_id: i + 1, how: i < 25 ? 'par' : 'fixed' }))
  assert.deepEqual(kindLoss(rows, () => true, ['fixed', 'blank'], 20), { gone: 40, how: 20 })
  // back to an order: nothing more is lost (but the 40 are gone, which is why it asks)
  assert.deepEqual(kindLoss(rows.slice(0, 20).map(r => ({ ...r, how: 'blank' })), () => true, ['par', 'fixed', 'blank'], 100), { gone: 0, how: 0 })
  // a transfer cannot hold item 2
  assert.deepEqual(kindLoss([{ stock_item_id: 1, how: 'par' }, { stock_item_id: 2, how: 'fixed' }, { stock_item_id: 3, how: 'blank' }], id => id !== 2, ['par', 'fixed', 'blank'], 100), { gone: 1, how: 0 })
  // an empty row takes a place: of [item, empty, item] with room for 2, one item leaves
  assert.deepEqual(kindLoss([{ stock_item_id: 1, how: 'fixed' }, { stock_item_id: 0, how: 'blank' }, { stock_item_id: 2, how: 'fixed' }], () => true, ['fixed', 'blank'], 2), { gone: 1, how: 0 })
})

test('F05a+F05b-15: the server\'s line is the row the person sees', () => {
  // rows 2 and 3 were left empty and did not go: the server's line 2 (from 0) is row 5
  const a = { n: 'a' }, b = { n: '' }, c = { n: '' }, d = { n: 'd' }, e = { n: 'e' }
  const all = [a, b, c, d, e], sent = [a, d, e]
  assert.equal(rowShown(all, sent, 2), 5)
  assert.equal(rowShown(all, sent, 1), 4)
  assert.equal(rowShown(all, sent, 0), 1)
  for (const line of [3, -1, 1.5, '2', null, undefined]) assert.equal(rowShown(all, sent, line), null)
})

// ---- the platform's pages ----

test('F06+F07a+F07b-14: a share that passed "below 0.5%" is not written 0.5%', () => {
  // 10 of 2150 opens: 0.465%. 10 x 1000 = 10000 < 2150 x 5 = 10750, so it passes
  assert.equal(trialChecks({ opens: 2150, errors: 10, fallbacks: 0, adds: 0, checkouts: 0, p75_ms: 0 }, { opens: 0, errors: 0, fallbacks: 0, adds: 0, checkouts: 0, p75_ms: 0 }).bad, true)
  assert.equal(pct(10, 2150), '0.5%')
  assert.equal(pctDown(10, 2150), '0.4%')
  // 11 of 2150: 11000 is not below 10750, it fails, and "0.5%" is what it is
  assert.equal(trialChecks({ opens: 2150, errors: 11, fallbacks: 0, adds: 0, checkouts: 0, p75_ms: 0 }, { opens: 0, errors: 0, fallbacks: 0, adds: 0, checkouts: 0, p75_ms: 0 }).bad, false)
  assert.equal(pct(11, 2150), '0.5%')
  assert.equal(pctDown(0, 100), '0.0%')
  assert.equal(pctDown(3, 0), '')
})

test('F06+F07a+F07b-15: a colour written by hand', () => {
  assert.equal(hexColour('#c00'), '#cc0000')
  assert.equal(hexColour('A02C20'), '#a02c20')
  assert.equal(hexColour(' #A02c20 '), '#a02c20')
  assert.equal(hexColour('fa3'), '#ffaa33')
  for (const bad of ['#c0', '#a02c2', '#gggggg', 'red', '', '#a02c200']) assert.equal(hexColour(bad), '', bad)
})

// ---- the website and the reminders ----

test('X1-3, X1-10: a number goes to the server as it was typed', () => {
  // Côte d'Ivoire: the 0 is part of the number
  assert.deepEqual(d.typedNumber('07 08 09 10 11'), { text: '07 08 09 10 11', intl: false, digits: '0708091011', country: '' })
  assert.deepEqual(d.typedNumber(' +225 07 08 09 10 11 '), { text: '+225 07 08 09 10 11', intl: true, digits: '2250708091011', country: 'CI' })
  // written whole under a box that says another country: the number says the country
  assert.equal(d.typedNumber('+63 917 123 4567').country, 'PH')
  assert.deepEqual(d.typedNumber('0063 917 123 4567'), { text: '0063 917 123 4567', intl: true, digits: '639171234567', country: 'PH' })
  // +1 is many countries': it says none
  assert.equal(d.typedNumber('+1 415 555 2671').country, '')
  assert.equal(d.typedNumber('+1 415 555 2671').intl, true)
  // a national number, in full-width digits too
  assert.deepEqual(d.typedNumber('０９１７１２３４５６７'), { text: '09171234567', intl: false, digits: '09171234567', country: '' })
})

test('X1-7: only a region says where', () => {
  assert.equal(d.tagRegion('en-MY'), 'MY')
  assert.equal(d.tagRegion('zh-Hant-TW'), 'TW')
  assert.equal(d.tagRegion('en-US-u-ca-gregory'), 'US')
  // Burmese is not Malaysia, and a numbering system is not Niue
  assert.equal(d.tagRegion('my'), '')
  assert.equal(d.tagRegion('km'), '')
  assert.equal(d.tagRegion('th-u-nu-thai'), '')
  assert.equal(d.CODES[d.tagRegion('th-u-nu-thai')], undefined)
  assert.equal(d.CODES.NU, '683')
  // a region that is no country of the list, and what is no tag at all
  assert.equal(d.CODES[d.tagRegion('es-419')], undefined)
  assert.equal(d.tagRegion('not a tag!!'), '')
})

test('X1-8: a long source is cut at a whole character', () => {
  assert.equal(pageWithSource('/zh/demo/', null), '/zh/demo/')
  assert.equal(pageWithSource('/zh/demo/', ''), '/zh/demo/')
  assert.equal(pageWithSource('/zh/demo/', 'wechat'), '/zh/demo/?utm_source=wechat')
  // "/zh/demo/?utm_source=" is 21 characters; of 200, 179 are left, and 外 is
  // 9 as %E5%A4%96: 19 of them fit (171), the 20th would not
  const long = pageWithSource('/zh/demo/', '外'.repeat(150))
  assert.equal(long.length, 21 + 19 * 9)
  assert.equal(decodeURIComponent(long.split('=')[1]), '外'.repeat(19))
  // an emoji is 12 as %F0%9F%98%80: 14 fit (168)
  const faces = pageWithSource('/zh/demo/', '😀'.repeat(40))
  assert.equal(faces.length, 21 + 14 * 12)
  assert.equal(decodeURIComponent(faces.split('=')[1]), '😀'.repeat(14))
  // 100 characters at most, as the site keeps
  assert.equal(pageWithSource('/zh/demo/', 'a'.repeat(150)), '/zh/demo/?utm_source=' + 'a'.repeat(100))
  // half an emoji (cut by an older page) is left out, not thrown on
  assert.equal(pageWithSource('/zh/demo/', 'ad\ud83d'), '/zh/demo/?utm_source=ad')
})

test('X1-1: the page goes where the worker asks, and only within the site', () => {
  assert.equal(placeOf({ type: 'hm-go', to: '/work?tab=me' }), '/work?tab=me')
  for (const bad of [{ type: 'hm-go', to: '//evil.test/x' }, { type: 'hm-go', to: 'https://evil.test/' }, { type: 'hm-go', to: '/\\evil.test' },
    { type: 'hm-go', to: 7 }, { type: 'other', to: '/work' }, null, 'hm-go'])
    assert.equal(placeOf(bad), '', JSON.stringify(bad))
  const pushed = [], said = []
  let handler
  listenGo({ push: to => { pushed.push(to) } }, { addEventListener: (type, fn) => { assert.equal(type, 'message'); handler = fn } })
  handler({ data: { type: 'hm-go', to: '/merchant/messages?c=3' }, ports: [{ postMessage: m => said.push(m) }] })
  handler({ data: { type: 'hm-go', to: 'https://evil.test/' }, ports: [{ postMessage: m => said.push(m) }] })
  assert.deepEqual(pushed, ['/merchant/messages?c=3'])
  assert.deepEqual(said, ['ok'])
  // no service worker in this browser: nothing to listen to, and no error
  listenGo({ push() {} }, undefined)
})
