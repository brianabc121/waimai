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
// after the two frames themeDrawn waits for, however slow the machine (a fixed 10 ms is not)
const frames = () => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))

test('an open is told once, when it ends', async () => {
  openTheme('night', '1.2.0')
  themeAdded(); themeAdded(); themeCheckout()
  themeDrawn()
  await frames()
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

// ---- review 21f1e0c F15-7: what the first screen's time is counted from ----

const sleep = ms => new Promise(r => setTimeout(r, ms))

test('a store page opened after other pages of the app is timed from when it was opened', async () => {
  // a tab of its own for this test: nothing opened in it yet
  const m = await import('../src/themes/stats.ts?after-other-pages')
  await sleep(200) // the guest looks around the mall first
  m.movedInApp() // the router: one page of the app was left for another
  sent.length = 0
  const opened = performance.now()
  m.openTheme('mart', '1.0.0')
  m.themeDrawn()
  await frames()
  m.endTheme()
  const ms = body(0).e[0].ms[0]
  assert.ok(ms < opened, `counted from the open (${ms} ms), not from the start of the tab ${Math.round(opened)} ms before`)
})

test('the page a tab starts with is timed from the tab’s start', async () => {
  const m = await import('../src/themes/stats.ts?first-page')
  sent.length = 0
  const opened = performance.now()
  m.openTheme('mart', '1.0.0')
  m.themeDrawn()
  await frames()
  m.endTheme()
  // sent in whole milliseconds: drawn within the same one, it can round to below the open
  assert.ok(body(0).e[0].ms[0] >= Math.round(opened))
})

test('a page drawn behind another tab is told without a time', async () => {
  globalThis.document = { visibilityState: 'hidden', addEventListener() {} }
  globalThis.window = { addEventListener() {} }
  try {
    const m = await import('../src/themes/stats.ts?behind')
    sent.length = 0
    m.openTheme('mart', '1.0.0')
    m.themeDrawn()
    await frames()
    // looked at only now: the frames come, minutes after it was drawn
    globalThis.document.visibilityState = 'visible'
    m.themeDrawn()
    await frames()
    m.endTheme()
    assert.equal(sent.length, 1)
    assert.deepEqual(body(0).e[0].ms, [])
    assert.equal(body(0).e[0].o, 1, 'the open itself counts')
  } finally {
    delete globalThis.document
    delete globalThis.window
  }
})
