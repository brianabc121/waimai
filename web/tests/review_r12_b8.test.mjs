// Run with: node --test tests/review_r12_b8.test.mjs
// Review d70f746, batch 8: the small sums of the platform's heat page, the
// template looks, a phone number on the website's form, and what a private
// address is. The service worker's are in sw.test.mjs, the fee bar's in
// feebar.test.mjs, the change's in changesplit.test.mjs.
import test from 'node:test'
import assert from 'node:assert/strict'
import { blank, blanks, handDays, pushKms, pushOf, pushValue, tierBoxes, tierStart, tiersOf } from '../src/views/admin/community/heatForm.ts'
import { cleanLook, filledLook, lookChanges, sameLook } from '../src/views/themes/themeLook.ts'
import { typedNumber } from '../src/dial.ts'
import { isPrivatePage } from '../src/privatePage.ts'

// 热度 2.0 (docs/PLAZA_RECO_DESIGN.md §7.4): 周边 · 全国 · 各地, the first two
// worked out every night, the last at a heat the platform wrote
const tiers = [
  { scope: 'km', km: 300, auto: true, pct: 15, floor: 30, people: 10, gate: 'auto' },
  { scope: 'country', auto: true, pct: 5, floor: 80, people: 30, gate: 'auto' },
  { scope: 'world', heat: 500, people: 100, gate: 'review' },
]
const rules = (o = {}) => ({
  points: { like: 1, comment: 3 }, half_hours: 48, window_days: 14, new_factor: 0.5, fan_factor: 0.7, far_factor: 1.2,
  q_min: 0.5, q_max: 2, q_pad: 50, q_views: 30, base_default: 0.2, neg_cap: 30,
  tiers, near_km: 300, step_views: 50, step_min: 0.5, stop_days: 90, rank_min: 200,
  far_max: 2, new_share: 60, gamed_days: 30, countries: {},
  surge_people: 0, surge_cold: '', mutual_people: 0, mutual_share: '', ...o,
})

test('F06…F09b-8: an emptied box is an empty box, not 0', () => {
  assert.equal(blank(''), true)
  assert.equal(blank(NaN), true)
  assert.equal(blank(0), false)
  // 0 itself is a choice, and a box of a check that is off may be empty
  assert.equal(blanks(rules()), 0)
  assert.equal(blanks(rules({ points: { like: '', comment: 3 } })), 1)
  assert.equal(blanks(rules({ surge_people: 5, mutual_people: 3 })), 2)
  assert.equal(blanks(rules({ surge_people: 5, surge_cold: 2, window_days: '' })), 1)
  assert.equal(blanks(rules({ half_hours: '', fan_factor: '', q_pad: '', rank_min: '' })), 4)
  // the tiers too, of a country's own table as well. A tier has the boxes of
  // what it is: a distance only by km, the night's two numbers or a heat
  assert.deepEqual(tierBoxes(tiers[0]), [300, 15, 30, 10])
  assert.deepEqual(tierBoxes(tiers[1]), [5, 80, 30])
  assert.deepEqual(tierBoxes(tiers[2]), [500, 100])
  assert.equal(blanks(rules({ tiers: [{ scope: 'km', km: '', heat: '', people: 0, gate: 'auto' }, { scope: 'country', km: '', auto: true, pct: 5, floor: '', heat: '', people: '', gate: 'auto' }] })), 4)
  assert.equal(blanks(rules({ countries: { SG: { tiers: [{ scope: 'km', km: '', heat: 50, people: 0, gate: 'auto' }] } } })), 1)
})

test('F06…F09b-6: a post goes by the table of its own country', () => {
  const sg = [{ scope: 'km', km: 3, heat: 10, people: 0, gate: 'review' }]
  const r = rules({ countries: { SG: { tiers: sg }, MY: {} } })
  assert.equal(tiersOf(r, 'SG'), sg)
  assert.equal(tiersOf(r, 'PH'), tiers)
  assert.equal(tiersOf(r, 'MY'), tiers)
})

test('F06…F09b-4: a push by hand starts at a choice that is offered', () => {
  // 周边 is the rules' distance and always there: the table's other distances besides
  const more = [{ scope: 'km', km: 100, heat: 50, people: 0, gate: 'auto' }, ...tiers, { scope: 'km', km: 100, heat: 60, people: 0, gate: 'auto' }]
  assert.deepEqual(pushKms(more, 300), [100])
  assert.deepEqual(pushKms(tiers, 300), [])
  assert.deepEqual(pushKms(tiers, 200), [300])
  assert.deepEqual(pushKms([], 300), [])
  for (const p of [{ scope: 'near', km: 0 }, { scope: 'km', km: 100 }, { scope: 'country', km: 0 }, { scope: 'world', km: 0 }]) {
    assert.deepEqual(pushOf(pushValue(p)), p)
  }
  // anything else is 周边, never a blank
  for (const v of ['', 'km:', 'km:0', 'km:x', 'moon']) assert.deepEqual(pushOf(v), { scope: 'near', km: 0 })
})

test('RC21: where a tier starts today', () => {
  // the night's number; before a night its floor; a tier at a heat its own
  assert.equal(tierStart(tiers[0], 46), 46)
  assert.equal(tierStart(tiers[0], undefined), 30)
  assert.equal(tierStart(tiers[0], 0), 30)
  assert.equal(tierStart(tiers[2], 310), 500)
})

test('F06…F09b-3: the last day offered is one the server takes', () => {
  for (const now of [new Date(2026, 11, 25, 0, 5), new Date(2026, 11, 25, 7, 30), new Date(2026, 11, 25, 23, 59, 30)]) {
    const d = handDays(now)
    assert.deepEqual(d, { min: '2026-12-26', max: '2027-01-23' })
    // it lasts to the end of its day; the server takes up to 30 days from now
    assert.ok(new Date(`${d.max}T23:59:59`).getTime() <= now.getTime() + 30 * 86400_000)
  }
})

const def = (settings) => ({ key: 'quick', version: '1.1.0', channels: ['delivery'], kinds: ['goods'], fit: [], needs: {}, fonts: ['system'], presets: [{ key: 'red', tokens: { brand: '#c0392b' } }], settings })
const pictures = { id: 'pictures', type: 'toggle', default: false }, codes = { id: 'codes', type: 'toggle', default: true, channel_default: { qr: false } }

test('F15+F16-15: a page setting put in the template since is not a change of the owner’s', () => {
  const d = def([pictures, codes])
  const look = (o = {}) => ({ theme: 'quick', version: '', preset: 'red', settings: {}, sections: [], ...o })
  // published before the template had "codes"; the server filled it into the draft
  const published = look({ settings: { pictures: true } }), draft = look({ settings: { pictures: true, codes: true } })
  assert.equal(sameLook(cleanLook(d, published), cleanLook(d, draft)), false, 'as they were kept, they differ')
  const full = l => filledLook(d, cleanLook(d, l))
  assert.ok(sameLook(full(published), full(draft)))
  assert.deepEqual(lookChanges(full(published), full(draft)), [])
  // turned off by the owner it is one
  assert.deepEqual(lookChanges(full(published), full(look({ settings: { pictures: true, codes: false } }))), [{ kind: 'setting', id: 'codes', value: false }])
  // the default is the channel's, and the look itself is left as it was
  assert.deepEqual(filledLook(d, published, 'qr').settings, { pictures: true, codes: false })
  assert.deepEqual(published.settings, { pictures: true })
})

test('X1-10: an extension is not counted into the number, digits of any script are', () => {
  // fourteen digits at most at home: with "ext 1234" it had fifteen and was refused
  assert.deepEqual(typedNumber('0917 123 4567 ext 1234'), { text: '0917 123 4567 ext 1234', intl: false, digits: '09171234567', country: '' })
  assert.equal(typedNumber('+86 10 6505 1234 转 805').digits, '861065051234')
  assert.equal(typedNumber('๐๘๑๒๓๔๕๖๗๘').digits, '0812345678')
  assert.equal(typedNumber('០១២ ៣៤៥ ៦៧៨').digits, '012345678')
  assert.equal(typedNumber('၀၉ ၇၉၁ ၂၃၄ ၅၆၇').digits, '09791234567')
  assert.equal(typedNumber('٠٥٠ ١٢٣ ٤٥٦٧').digits, '0501234567')
  assert.equal(typedNumber('+๖๖ ๘๑ ๒๓๔ ๕๖๗๘').country, 'TH')
  // what goes to the server is as typed
  assert.equal(typedNumber(' ๐๘๑๒๓๔๕๖๗๘ ').text, '๐๘๑๒๓๔๕๖๗๘')
  assert.equal(typedNumber('ext 12').digits, '12')
  assert.equal(typedNumber('no number').digits, '')
})

test('X1-11: a calling code in brackets or after a dash is one', () => {
  for (const typed of ['(+63) 917 123 4567', '（+63）917 123 4567', '00-63 917 123 4567', '00 (63) 917 123 4567', '-0063 917 123 4567', '\u202a+63 917 123 4567\u202c']) {
    const n = typedNumber(typed)
    assert.deepEqual([n.intl, n.digits, n.country], [true, '639171234567', 'PH'], typed)
  }
  // an area code in brackets is not
  assert.deepEqual(typedNumber('(02) 8123 4567'), { text: '(02) 8123 4567', intl: false, digits: '0281234567', country: '' })
  assert.equal(typedNumber('000 123').intl, false)
})

test('starting, changing and managing a meetup are nobody else’s pages', () => {
  for (const p of ['/events/new', '/events/9NXVGKXV/edit', '/events/9NXVGKXV/manage']) assert.equal(isPrivatePage(p), true, p)
  for (const p of ['/events/9NXVGKXV', '/events', '/events/ph/makati', '/events/newtown1']) assert.equal(isPrivatePage(p), false, p)
})
