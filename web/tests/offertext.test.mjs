// Run with: node --test tests/offertext.test.mjs
// The ordering pages say offers in these words (src/offerText.ts); the
// message assistant says them the same way (internal/app/offer_text.go), and
// internal/app/offer_text_test.go checks it against the same samples.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { couponText, dishTag, giftText, limitTexts, offerParts, promoHours, promoText, tierText } from '../src/offerText.ts'
import { money } from '../src/moneyFmt.ts'

const { texts } = JSON.parse(readFileSync(new URL('../../internal/app/systexts/offer_texts.json', import.meta.url), 'utf8'))
const { cases } = JSON.parse(readFileSync(new URL('../../internal/app/testdata/offer_texts.json', import.meta.url), 'utf8'))
// tr is i18n's t for one language, from the texts the server reads too
const trIn = lang => (key, vars = {}) => {
  let s = texts[key]?.[lang] ?? texts[key]?.en ?? key
  for (const k in vars) s = s.split(`{${k}}`).join(String(vars[k]))
  return s
}

test('offers are said as written by hand', () => {
  for (const c of cases) {
    const tr = trIn(c.lang)
    const got = {
      promo: () => promoText(c.in, c.cur, tr), dish: () => dishTag(c.in, c.cur, tr), hours: () => promoHours(c.in, tr),
      limits: () => limitTexts(c.in, tr).join(' · '), coupon: () => couponText(c.in, c.cur, tr), tier: () => tierText(c.in, c.cur, tr),
      gift: () => giftText(c.in.name, c.in.n, tr),
    }[c.fn]()
    assert.equal(got, c.want, JSON.stringify(c))
  }
})

test('amounts', () => {
  assert.equal(money(123456789, 'PHP'), '₱1,234,567.89')
  assert.equal(money(-2050, 'USD'), '-$20.50')
  assert.equal(money(15050, 'JPY'), '¥151')
  assert.equal(money(500000, 'VND'), '₫5,000')
})

// review 5b80f72 F01-1: "my offers" said a product promotion was free
// delivery with nothing to spend
test('an offer in two parts says a product promotion as it is', () => {
  const keys = (key, vars = {}) => key + Object.keys(vars).map(k => ` ${k}=${vars[k]}`).join('')
  const zh = trIn('zh')
  const rule = (kind, value, threshold = 0, max_discount = null) => ({ kind, value, threshold, max_discount })
  assert.deepEqual(offerParts(rule('dish_second', 5000), 'PHP', keys), { gives: 'pr.dish_half', when: 'mo.any' })
  assert.deepEqual(offerParts(rule('dish_percent', 2000, 5000), 'PHP', keys), { gives: 'pr.dish_percent pct=20 zhe=8', when: 'mo.over amt=₱50' })
  assert.deepEqual(offerParts(rule('free_delivery', 0, 30000), 'PHP', keys), { gives: 'pr.free_delivery', when: 'mo.over amt=₱300' })
  assert.deepEqual(offerParts(rule('amount_off', 2000, 20000), 'PHP', keys), { gives: 'pr.amount_off_sp amt=₱20', when: 'mo.over amt=₱200' })
  assert.deepEqual(offerParts(rule('percent_off', 1000, 0, 5000), 'PHP', keys),
    { gives: 'pr.percent_off_sp pct=10 zhe=9', when: 'mo.anypr.cap_sp amt=₱50' })
  // in words: 第二件半价, 指定商品8折
  assert.equal(offerParts(rule('dish_second', 5000), 'PHP', zh).gives, '第二件半价')
  assert.equal(offerParts(rule('dish_percent', 2000), 'PHP', zh).gives, '指定商品8折')
})
