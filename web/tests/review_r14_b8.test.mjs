// Run with: node --test tests/review_r14_b8.test.mjs
// Review 1184f67 (R14), batch 8: the script in index.html (X1-1, X1-4) and
// what brings the files of a page's parts down (src/bring.ts, F33-1, F33-7).
import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'
import { came, whole } from '../src/bring.ts'
import { isChunkError } from '../src/stale.ts'

const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8')
const script = html.match(/<script>([\s\S]*?)<\/script>/)[1]

// the script in a browser just big enough for it
function open(path, { width = 1440, signedIn = true } = {}) {
  const set = {}, heard = {}, session = new Map()
  let reloads = 0
  const ctx = {
    location: { pathname: path, search: '', reload: () => { reloads++ } }, document: { cookie: '', documentElement: { setAttribute: (k, v) => { set[k] = v } } },
    localStorage: { getItem: k => k === 'session_user' && signedIn ? '{}' : null }, navigator: { languages: ['zh-CN'] }, innerWidth: width,
    sessionStorage: { getItem: k => session.get(k) ?? null, setItem: (k, v) => session.set(k, v) },
    addEventListener: (type, fn) => { heard[type] = fn }, URLSearchParams, Date, Number, String, RegExp, decodeURIComponent, encodeURIComponent,
  }
  vm.runInNewContext(script, ctx)
  return { frame: set['data-frame'], lang: set['data-lang'], say: message => { heard.error({ message }); return reloads } }
}

test('X1-1: the grey blocks of every staff page, with a language in front or not', () => {
  for (const [path, frame] of [['/hq', 'office'], ['/hq/stores', 'office'], ['/hq/finance', 'office'], ['/th/hq/stores', 'office'], ['/merchant/orders', 'office'],
    ['/zh-Hant/merchant', 'office'], ['/work', 'work'], ['/en/work/tasks', 'work'], ['/kitchen', 'kitchen'], ['/', undefined], ['/s/makati', undefined],
    ['/th/s/hq', undefined], ['/hqx/stores', undefined]]) assert.equal(open(path).frame, frame, path)
  assert.equal(open('/hq/stores', { width: 800 }).frame, 'phone')
  assert.equal(open('/hq/stores', { signedIn: false }).frame, undefined)
})

const TWO_BUILDS = {
  chrome: "Uncaught SyntaxError: The requested module './core.js' does not provide an export named 'x'",
  firefox: "SyntaxError: The requested module 'http://localhost/assets/core.js' doesn't provide an export named: 'x'",
  safari: "SyntaxError: Importing binding name 'x' is not found.",
}
test('X1-4: files of two builds are known in every browser’s words, and the page is loaded again once', () => {
  for (const [who, message] of Object.entries(TWO_BUILDS)) {
    const p = open('/')
    assert.equal(p.say(message), 1, who)
    assert.equal(p.say(message), 1, who + ': once in half a minute')
    assert.ok(isChunkError(new SyntaxError(message)), who)
  }
  assert.equal(open('/').say("Uncaught TypeError: x is not a function"), 0)
  assert.ok(!isChunkError(new TypeError('x is not a function')))
})

test('F33-1: an error page in a file’s place is not the file', () => {
  assert.ok(came({ responseStatus: 200, decodedBodySize: 9000 }))
  assert.ok(!came({ responseStatus: 502, decodedBodySize: 150 }))
  assert.ok(!came({ decodedBodySize: 150 }), 'a browser that does not say')
})

test('F33-7: a download that stands still is given up, a slow one is not', async t => {
  const s = createServer((q, r) => {
    if (q.url === '/502') { r.statusCode = 502; r.end('Bad Gateway'); return }
    r.write('a')
    if (q.url === '/slow') { let n = 0; const i = setInterval(() => { r.write('b'); if (++n === 6) { clearInterval(i); r.end() } }, 60) }
    // /still: nothing more ever comes
  })
  await new Promise(ok => s.listen(0, '127.0.0.1', ok))
  t.after(() => { s.closeAllConnections(); s.close() })
  const at = `http://127.0.0.1:${s.address().port}`
  await whole(at + '/slow', 200) // 360 ms in all, never 200 without a word
  await assert.rejects(whole(at + '/still', 200), /abort/i)
  await assert.rejects(whole(at + '/502', 200), /502/)
})
