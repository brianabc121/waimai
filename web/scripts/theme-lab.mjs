// The template lab: the built pages (web/dist) and the test stores
// (src/themes/fixtures), with no database and no Go server, for drawing a
// template on every test store (docs/STORE_THEME_DESIGN.md §8.3, §8.4) and for
// looking at one by hand while making it:
//
//   npm run build && node scripts/theme-lab.mjs        then open the address it prints
//
// A store's address names the test store, the template and its colour
// scheme: /mall/s/t01~classic~orange; ~blocks after them turns every block
// on with goods, a category and a picture picked. The table's (T15) is
// /t/t15~classic~orange. Leave out the template for the classic one.
// The pages ask the lab what they would ask the server; it answers only
// what a store page needs and says which other addresses were asked.
import { execFileSync } from 'node:child_process'
import { createHash, X509Certificate } from 'node:crypto'
import { createServer } from 'node:http'
import { createSecureServer } from 'node:http2'
import { existsSync, mkdirSync, readFileSync, statSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { extname, join, normalize, resolve, sep, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'
import { FIXTURES, fixtureOf, fixtureStore, fixtureTable } from '../src/themes/fixtures/stores.mjs'
import { THEMES_DIR, themeFolders } from './theme-check.mjs'

const here = dirname(fileURLToPath(import.meta.url))
export const DIST = resolve(here, '../dist')

// ---- the templates' looks ----

const manifests = new Map()
export function manifest(key) {
  if (!manifests.has(key)) {
    const dir = join(THEMES_DIR, key)
    if (!existsSync(join(dir, 'theme.json'))) return null
    const m = JSON.parse(readFileSync(join(dir, 'theme.json'), 'utf8'))
    m.presetTokens = Object.fromEntries(m.presets.map(p => [p, JSON.parse(readFileSync(join(dir, 'presets', p + '.json'), 'utf8')).tokens]))
    manifests.set(key, m)
  }
  return manifests.get(key)
}
export const themeKeys = () => themeFolders().map(d => d.split(sep).pop())

const defaultFor = (s, channel) => s.channel_default?.[channel] ?? s.default ?? (s.type === 'items' ? [] : s.type === 'toggle' ? false : s.type === 'number' ? s.min ?? 0 : s.type === 'category' || s.type === 'media' ? 0 : '')
const defaults = (list, channel) => Object.fromEntries((list ?? []).map(s => [s.id, defaultFor(s, channel)]))

// look is what the server would send for a template: the colour scheme's
// tokens, the settings' defaults and the page's blocks, the others off (as
// internal/app/store_themes_sections.go startSections). allBlocks turns each
// on and picks for it from the store.
export function look(key, preset, channel, store, allBlocks = false) {
  const m = manifest(key)
  if (!m) throw new Error(`no template ${key}`)
  const p = preset && m.presets.includes(preset) ? preset : m.presets[0]
  const sections = []
  const kinds = [...(m.pages.home.sections ?? []), ...Object.keys(m.sections ?? {}).filter(k => !(m.pages.home.sections ?? []).includes(k))]
  const goods = store.categories.flatMap(c => c.items)
  for (const kind of kinds) {
    const sd = m.sections[kind]
    const on = allBlocks || sd.required || (m.pages.home.sections ?? []).includes(kind)
    const settings = defaults(sd.settings, channel)
    if (allBlocks) for (const s of sd.settings ?? []) {
      if (s.type === 'items') settings[s.id] = goods.slice(0, Math.min(4, s.max ?? 4)).map(i => i.id)
      if (s.type === 'category' && store.categories[0]) settings[s.id] = store.categories[0].id
      if (s.type === 'media' && store.media?.[0]) settings[s.id] = store.media[0].id
      if ((s.type === 'text' || s.type === 'textarea') && !settings[s.id]) settings[s.id] = s.type === 'text' ? '店主写的标题' : '店主写的一段话，说说店里的招牌和营业时间。'
    }
    sections.push({ id: kind, type: kind, ...(on ? {} : { off: true }), settings })
  }
  return { key, version: m.version, preset: p, tokens: { ...m.presetTokens[p] }, settings: defaults(m.settings, channel), sections }
}

// parseSlug reads "t01~gallery~night~blocks"
export function parseSlug(slug) {
  const [fx, key = 'classic', preset = '', ...rest] = decodeURIComponent(slug).split('~')
  return { fixture: fixtureOf(fx), key, preset, allBlocks: rest.includes('blocks') }
}
export const labSlug = (fixture, key, preset, allBlocks = false) => [fixture.toLowerCase(), key, preset, ...(allBlocks ? ['blocks'] : [])].join('~')

function storeFor(slug, channel) {
  const { fixture, key, preset, allBlocks } = parseSlug(slug)
  if (!fixture) return null
  const s = fixtureStore(fixture.id)
  s.branch.slug = slug
  s.theme = look(key, preset, channel, s, allBlocks)
  return s
}

// ---- the server ----

const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.mjs': 'text/javascript', '.css': 'text/css', '.json': 'application/json',
  '.svg': 'image/svg+xml', '.png': 'image/png', '.jpg': 'image/jpeg', '.jpeg': 'image/jpeg', '.webp': 'image/webp', '.ico': 'image/x-icon',
  '.woff2': 'font/woff2', '.woff': 'font/woff', '.webmanifest': 'application/manifest+json', '.txt': 'text/plain' }
const gz = new Map()

function sendFile(req, res, file) {
  const type = TYPES[extname(file)] ?? 'application/octet-stream'
  const body = readFileSync(file)
  const zip = /text|javascript|json|svg/.test(type) && /\bgzip\b/.test(req.headers['accept-encoding'] ?? '')
  const out = zip ? gz.get(file) ?? gz.set(file, gzipSync(body)).get(file) : body
  res.writeHead(200, { 'Content-Type': type, 'Content-Length': out.length, 'Cache-Control': file.includes(`${sep}assets${sep}`) ? 'public, max-age=31536000, immutable' : 'no-cache',
    ...(zip ? { 'Content-Encoding': 'gzip' } : {}) })
  res.end(out)
}
function json(res, code, v) {
  let body = Buffer.from(JSON.stringify(v))
  const zip = body.length > 1024 && /\bgzip\b/.test(res.req.headers['accept-encoding'] ?? '')
  if (zip) body = gzipSync(body)
  res.writeHead(code, { 'Content-Type': 'application/json', 'Content-Length': body.length, 'Cache-Control': 'no-store', ...(zip ? { 'Content-Encoding': 'gzip' } : {}) })
  res.end(body)
}
const notFound = res => json(res, 404, { error: { code: 'NOT_FOUND', message: 'resource not found', details: null } })

// api answers what a store page asks; asked collects the rest
function api(req, res, path, query, asked) {
  const m = path.match(/^\/api\/v1\/stores\/([^/]+)(\/[a-z-]+)?$/)
  if (m) {
    const slug = decodeURIComponent(m[1])
    const s = storeFor(slug, query.get('channel') === 'qr' || query.get('channel') === 'ipad' ? query.get('channel') : 'delivery')
    if (!s) return notFound(res)
    switch (m[2] ?? '') {
      case '': return json(res, 200, s)
      case '/stored': return json(res, 200, { currency: s.branch.currency, timezone: s.branch.timezone, enabled: false, campaign: null, balance: null, pending: null })
      case '/group': return json(res, 200, { group: null })
      case '/coupons': return json(res, 200, { coupons: [] })
      case '/facts': return json(res, 200, { lang: query.get('lang') ?? 'zh', glance: `${s.branch.name}位于${s.branch.city}。`, facts: [{ label: '营业时间', text: '全天' }] })
      case '/reviews': return json(res, 200, { summary: s.rating, reviews: [], more: false })
      case '/terms': return json(res, 200, { deliverable: false })
      case '/posts': return json(res, 200, { posts: [], more: false })
      case '/outlets': return json(res, 200, { outlets: [] })
      // its 商家拼单 still taking orders (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ17): the test stores have none
      case '/runs': return json(res, 200, { runs: [] })
      case '/booking': return json(res, 200, { staff_word: '', timezone: s.branch.timezone, staff: [{ id: 1, name: 'Amy', photo: '', level_id: 0, level_name: '', bio: '', tags: [], certified: false, stars: 0, reviews: 0 }],
        levels: [], room_kinds: [], settings: { ...(s.branch.booking_settings ?? {}), visit: true, home: false }, licensed: [], card_for: '' })
    }
  }
  if (path === '/api/v1/customer/session') return json(res, 200, { verified: false })
  if (/^\/api\/v1\/customer\/favorites\//.test(path)) return json(res, 200, { favorite: false, followed: false, followers: 128 })
  if (/^\/api\/v1\/i18n\//.test(path)) return json(res, 200, { version: 0, texts: {} })
  if (path === '/api/v1/site') return json(res, 200, { mode: 'mall', store_domain: '', noindex: true })
  if (path === '/api/v1/config') return json(res, 200, { app_push: false, maps_key: '', push_key: '', sandbox: false })
  if (path === '/api/v1/manifest') return json(res, 200, { name: '河马点餐', short_name: '河马点餐', start_url: '/', display: 'standalone', icons: [] })
  // the table (T15): in, the sitting, its stream
  if (path === '/api/v1/table-sessions/exchange' && req.method === 'POST') return json(res, 200, {})
  if (path === '/api/v1/table-sessions/current') {
    const code = decodeURIComponent((req.headers.referer ?? '').split('/t/')[1]?.split(/[?#]/)[0] ?? '')
    const s = storeFor(code, 'qr')
    return s ? json(res, 200, fixtureTable(code, s)) : notFound(res)
  }
  if (path === '/api/v1/table-sessions/current/events') {
    res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' })
    res.write(': lab\n\n')
    const tick = setInterval(() => res.write(': tick\n\n'), 15000)
    req.on('close', () => clearInterval(tick))
    return
  }
  asked.add(`${req.method} ${path}`)
  return notFound(res)
}

// ---- HTTP/2, as the customers' phones get the pages ----

// A store page asks for about 120 files before its goods show. Over HTTP/1.1
// a browser opens six connections to a site and those files queue on them
// (about 1.5 s on the phone Lighthouse plays); the platform's Caddy serves
// HTTP/2 (docs/DEPLOY.md §5), where they share one connection and do not
// queue. The quality scores (MB9) are taken over HTTP/2 so that they say how
// fast the page is where it runs (2026-12-24: the quick template's phone
// 2.6–3.0 s over HTTP/1.1, 1.7 s over HTTP/2). HTTP/2 in a browser needs TLS:
// a certificate for 127.0.0.1 made with openssl, kept in the system's temporary
// folder, that the browser trusts by its key (chromeArgs) and nothing else.
function labTls() {
  const dir = join(tmpdir(), 'hm-theme-lab-tls')
  const key = join(dir, 'key.pem'), cert = join(dir, 'cert.pem')
  if (!existsSync(cert) || statSync(cert).mtimeMs < Date.now() - 300 * 86400e3) {
    mkdirSync(dir, { recursive: true })
    try {
      execFileSync('openssl', ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-keyout', key, '-out', cert, '-days', '365',
        '-subj', '/CN=127.0.0.1', '-addext', 'subjectAltName=IP:127.0.0.1'], { stdio: 'ignore' })
    } catch (e) {
      throw new Error(`the lab serves HTTP/2 for the quality scores and needs openssl to make its certificate: ${e.message}`)
    }
  }
  const pem = readFileSync(cert)
  const spki = new X509Certificate(pem).publicKey.export({ type: 'spki', format: 'der' })
  return { key: readFileSync(key), cert: pem, pin: createHash('sha256').update(spki).digest('base64') }
}

// startLab serves the lab; port 0 takes a free one
// extra serves more folders, by the address they start at ({'/__report/': dir})
// h2 serves HTTPS and HTTP/2 (theme-render.mjs); a browser opening it is
// launched with the lab's chromeArgs
export function startLab({ port = 0, dist = DIST, extra = {}, h2 = false } = {}) {
  if (!existsSync(join(dist, 'index.html'))) throw new Error(`${dist}/index.html is missing: npm run build first`)
  const index = join(dist, 'index.html')
  const asked = new Set()
  const tls = h2 ? labTls() : null
  const serve = tls ? (fn) => createSecureServer({ key: tls.key, cert: tls.cert, allowHTTP1: true }, fn) : createServer
  const server = serve((req, res) => {
    const u = new URL(req.url ?? '/', 'http://lab')
    if (u.pathname.startsWith('/api/')) return api(req, res, u.pathname, u.searchParams, asked)
    for (const [at, dir] of Object.entries(extra)) {
      if (!u.pathname.startsWith(at)) continue
      const f = normalize(join(dir, decodeURIComponent(u.pathname.slice(at.length))))
      if (f.startsWith(resolve(dir) + sep) && existsSync(f) && statSync(f).isFile()) return sendFile(req, res, f)
      res.writeHead(404, { 'Content-Type': 'text/plain' }); return res.end('not found')
    }
    const file = normalize(join(dist, decodeURIComponent(u.pathname)))
    if (file.startsWith(dist + sep) && existsSync(file) && statSync(file).isFile()) return sendFile(req, res, file)
    // a picture or a file that is not there; every other address is a page
    if (extname(u.pathname)) { res.writeHead(404, { 'Content-Type': 'text/plain' }); return res.end('not found') }
    return sendFile(req, res, index)
  })
  // the open connections, ended at close (an HTTP/2 server has no closeAllConnections; a table's stream stays open)
  const open = new Set()
  server.on(tls ? 'secureConnection' : 'connection', c => { open.add(c); c.on('close', () => open.delete(c)) })
  return new Promise(ok => server.listen(port, '127.0.0.1', () => {
    const { port: p } = server.address()
    ok({ url: `${tls ? 'https' : 'http'}://127.0.0.1:${p}`, asked, http: tls ? 'h2' : 'http/1.1',
      // what a browser opening the lab is launched with: the lab's certificate trusted by its key
      chromeArgs: tls ? [`--ignore-certificate-errors-spki-list=${tls.pin}`] : [],
      close: () => new Promise(done => { server.close(() => done()); for (const c of open) c.destroy() }) })
  }))
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const port = Number(process.env.PORT) || 4319
  const lab = await startLab({ port })
  console.log(`The template lab: ${lab.url}`)
  for (const f of FIXTURES) console.log(`  ${f.id.padEnd(5)} ${lab.url}${f.channel === 'qr' ? '/t/' : '/mall/s/'}${f.id.toLowerCase()}~classic${f.lang ? `?lang=${f.lang}` : f.query ? `?${f.query}` : ''}   ${f.what.zh}`)
  console.log('Another template and scheme: …/mall/s/t01~starter~default; every block on: …~blocks')
}
