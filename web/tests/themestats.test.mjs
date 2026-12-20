// What the store page's shells tell of their templates (src/themes/stats.ts;
// docs/STORE_THEME_DESIGN.md §9, §17.13): one request an open, sent when it
// ends, with counts only.
import assert from 'node:assert/strict'
import { test } from 'node:test'

const sent = []
globalThis.fetch = async (url, init) => { sent.push({ url, init }); return { ok: true } }
globalThis.requestAnimationFrame = (fn) => setTimeout(fn, 0)
const { endTheme, openTheme, themeAdded, themeBroke, themeCheckout, themeDrawn, themeFellBack } = await import('../src/themes/stats.ts')

const body = (i) => JSON.parse(sent[i].init.body)

test('an open is told once, when it ends', async () => {
  openTheme('night', '1.2.0')
  themeAdded(); themeAdded(); themeCheckout()
  themeDrawn()
  await new Promise(r => setTimeout(r, 10))
  assert.equal(sent.length, 0, 'nothing while the page is on screen')
  endTheme()
  endTheme()
  assert.equal(sent.length, 1)
  assert.equal(sent[0].url, '/api/v1/theme-beacon')
  assert.equal(sent[0].init.method, 'POST')
  assert.equal(sent[0].init.keepalive, true)
  assert.equal(sent[0].init.credentials, 'omit', 'nothing on who the guest is')
  assert.equal(sent[0].init.headers['X-Requested-With'], 'waimai-web')
  const e = body(0).e
  assert.equal(e.length, 1)
  assert.deepEqual({ ...e[0], ms: undefined }, { t: 'night', v: '1.2.0', o: 1, x: 0, f: 0, a: 1, c: 1, ms: undefined })
  assert.equal(e[0].ms.length, 1)
  assert.ok(e[0].ms[0] >= 0, 'the first open counts from the page start')
})

test('a template that broke and gave way; the next open tells the one before', () => {
  sent.length = 0
  openTheme('gallery', '1.0.0')
  themeBroke(); themeFellBack()
  openTheme('classic', '1.0.0')
  assert.equal(sent.length, 1)
  assert.deepEqual(body(0).e[0], { t: 'gallery', v: '1.0.0', o: 1, x: 1, f: 1, a: 0, c: 0, ms: [] })
  endTheme()
  assert.deepEqual(body(1).e[0], { t: 'classic', v: '1.0.0', o: 1, x: 0, f: 0, a: 0, c: 0, ms: [] })
})

test('nothing open: nothing counted or sent', () => {
  sent.length = 0
  themeAdded(); themeCheckout(); themeBroke(); endTheme()
  assert.equal(sent.length, 0)
})
