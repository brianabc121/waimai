// How wide the customer's pages are on a computer is written in one place,
// src/pageWidth.css (docs/PAGE_WIDTH.md): a page with a width of its own
// stands out of line with the top bar, and the bar jumps from page to page.
// Run with: node --test tests/pagewidth.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../src')
const read = f => readFileSync(join(SRC, f), 'utf8').replace(/\r\n/g, '\n')

// A width of 600 or more written as a number is one of these, or a mistake.
// The file, the selector as written, and which kind of docs/PAGE_WIDTH.md §5
// it is. A page's frame is never one of them.
const MAY = {
  'styles.css': {
    '.phone.wide .bottombar > div': '手机和 iPad 的底栏',
    '.phone.wide > .section.narrow': '填表', '.phone.wide > .narrow': '填表',
    '.sheet.side': '弹窗', '.sheet.picker': '弹窗',
    '.page': '商家后台', '.adm-set .card': '商家后台',
  },
  'views/AddressSheet.vue': { '.asheet.form:has(.aform.wide)': '弹窗' },
  'views/DishDetail.vue': { '.dish': '弹窗' },
  'views/MediaCropper.vue': { '.cropper': '弹窗' },
  'views/mall/MallLocation.vue': { '.mpick': '弹窗' },
  'views/plaza/PlazaCities.vue': { '.cz-pop': '弹窗', '.cz-sheet .cz': '弹窗' },
  'views/service/PhotoBox.vue': { '.fr': '弹窗' },
  'views/CheckoutView.vue': { '.co .co-barwrap > div': '手机和 iPad 的底栏' },
  'views/groups/GroupHome.vue': { '.gh-body': '聊天里的群主页' },
  'views/jobs/SeekerCardPage.vue': { '.sk': '填表，右边看效果', '.sk-none': '填表' },
  'views/me/MePage.vue': { '.mp-body.l-narrow': '填表', '.mp-body.l-split:not(:has(> .side)) > .main': '填表' },
  'views/plaza/PlazaPage.vue': { '.pzp-body.narrow': '填表', '.pzp-mid': 'iPad' },
  'views/news/NewsArticle.vue': { '.nwa': '长文章的预览', '.nwa-rel': '长文章的预览', '.nwc': '长文章的预览', '.nwa-foot': '长文章的预览', '.nwa-bar': '手机和 iPad 的底栏' },
  'views/news/NewsAuthor.vue': { '.who p': '长文章和说明' },
  'views/news/NewsList.vue': { '.head p': '长文章和说明' },
  'views/rates/rates.css': { '.xr-about-wrap': '长文章和说明' },
  'views/plaza/FollowingHome.vue': { '.fw-main': 'iPad', '.fw.pc > .fw-main:only-child .fw-sg': '还没有关注时的推荐' },
}
// under another bar, or none (docs/PAGE_WIDTH.md §1): the merchant's own, the
// table's tablet, the sign-up of a store, the developers' documents
const NOT_OURS = [/^themes\/(tablet|fixtures)\//, /^views\/(queue|signup|developers)\//, /^views\/homes\/store\//]
// what draws the top bar or the frame under it: it takes the width from pageWidth.css
const FRAMES = ['views/me/CustomerNav.vue', 'views/me/CustomerFrame.vue', 'views/plaza/PlazaFrame.vue', 'views/plaza/PlazaPage.vue', 'views/mall/MallTop.vue', 'views/mall/MallHome.vue', 'views/mall/ServicesView.vue', 'views/parcel/ShipView.vue', 'views/im/MessagesLayout.vue', 'views/rates/rates.css']

// ---- the customer's files: what the routes before the staff's lead to, and
// the store's templates. A new page needs no line here ----
function customerFiles() {
  const routes = read('router.ts').split("path: '/merchant'")[0]
  const seen = new Set()
  const themes = readdirSync(join(SRC, 'themes'), { recursive: true }).map(f => join(SRC, 'themes', String(f))).filter(f => /\.(vue|css)$/.test(f))
  const left = [...routes.matchAll(/import\('(\.[^']+)'\)/g)].map(m => resolve(SRC, m[1])).concat(join(SRC, 'styles.css'), themes)
  while (left.length) {
    const f = left.pop()
    if (seen.has(f) || !existsSync(f) || !statSync(f).isFile() || relative(SRC, f) === 'router.ts') continue
    seen.add(f)
    for (const m of readFileSync(f, 'utf8').matchAll(/(?:from|import)\s*\(?\s*'(\.{1,2}\/[^']+)'/g)) {
      const p = resolve(dirname(f), m[1])
      left.push(...[p, p + '.ts', p + '.vue', join(p, 'index.ts')].filter(x => existsSync(x) && statSync(x).isFile()))
    }
  }
  return [...seen].map(f => relative(SRC, f).replaceAll('\\', '/'))
    .filter(f => /\.(vue|css)$/.test(f) && f !== 'pageWidth.css' && !NOT_OURS.some(r => r.test(f))).sort()
}

// ---- the rules of a file's styles, each with the @media it is in ----
function* rules(css, media = '') {
  css = css.replace(/\/\*[\s\S]*?\*\//g, '')
  for (let at = 0; ;) {
    const open = css.indexOf('{', at)
    if (open < 0) return
    let depth = 1, end = open + 1
    for (; end < css.length && depth; end++) depth += css[end] === '{' ? 1 : css[end] === '}' ? -1 : 0
    const head = css.slice(at, open).split(';').pop().trim().replace(/\s+/g, ' '), body = css.slice(open + 1, end - 1)
    if (/^@(media|supports|container|layer)/.test(head)) yield* rules(body, `${media} ${head}`)
    else if (!head.startsWith('@')) yield { sel: head, body, media }
    at = end
  }
}
const styles = f => f.endsWith('.css') ? read(f) : [...read(f).matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)].map(m => m[1]).join('\n')
// the selectors of a list, a comma inside :is(…) left alone
const each = sel => sel.split(/,(?![^(]*\))/).map(s => s.trim())
const on = (media, w) => !/print/.test(media) &&
  [...media.matchAll(/min-width: ?(\d+)/g)].every(m => w >= Number(m[1])) && [...media.matchAll(/max-width: ?(\d+)/g)].every(m => w <= Number(m[1]))

// The fixed widths left on a computer: what each selector's last rule says at
// 1440 and at 2560, so a width for a phone that a computer's rule replaces is none.
function widths(css) {
  const out = new Map(), all = [...rules(css)]
  for (const w of [1440, 2560]) {
    const now = new Map()
    for (const { sel, body, media } of all) {
      if (!on(media, w)) continue
      for (const [, prop, value] of body.matchAll(/(?:^|;)\s*([\w-]+)\s*:\s*([^;]+)/g)) {
        if (/^(max-width|width|grid-template-columns|padding(-.*)?|margin(-.*)?|inset-inline(-.*)?|left|right)$/.test(prop)) for (const s of each(sel)) now.set(`${s}\n${prop}`, value.trim())
      }
    }
    for (const [k, value] of now) {
      // off the screen on purpose, for who listens to the page
      if (/^-\d+px$/.test(value)) continue
      if ([...value.matchAll(/(\d+(?:\.\d+)?)px/g)].some(m => Number(m[1]) >= 600)) { const [sel, prop] = k.split('\n'); out.set(k, { sel, rule: `${prop}: ${value}` }) }
    }
  }
  return [...out.values()]
}

const files = customerFiles()
const found = new Map(files.map(f => [f, widths(styles(f))]))

test('the customer\'s pages are found from the routes', () => {
  assert.ok(files.length > 250, `only ${files.length} files: has router.ts changed?`)
  for (const f of ['styles.css', 'views/CheckoutView.vue', 'views/news/NewsArticle.vue', 'views/feed/PostDetail.vue', 'views/homes/HomePage.vue', 'themes/classic/StorePage.vue', 'themes/mart/Shelf.vue', ...FRAMES]) assert.ok(files.includes(f), `${f} is not among them`)
  assert.ok(!files.some(f => /^views\/(hq|kitchen|stock|rota)\//.test(f)), 'the staff\'s pages are not the customer\'s')
})

test('the reader of styles sees what a computer is given', () => {
  const of = css => widths(css).map(w => `${w.sel} ${w.rule}`)
  assert.deepEqual(of('.a { max-width: 1240px; }'), ['.a max-width: 1240px'])
  assert.deepEqual(of('.a { padding: 0 calc((100vw - 1180px) / 2); }'), ['.a padding: 0 calc((100vw - 1180px) / 2)'])
  assert.deepEqual(of('@media (min-width: 1600px) { .a, .b { max-width: 1500px; } }'), ['.a max-width: 1500px', '.b max-width: 1500px'])
  assert.deepEqual(of('.a { max-width: 760px; } @media (min-width: 1024px) { .a { max-width: none; } }'), [])
  assert.deepEqual(of('@media (max-width: 1279px) { .a { max-width: 640px; } }'), [])
  assert.deepEqual(of('.a { grid-template-columns: minmax(0, 1fr) 460px; left: -9999px; max-width: var(--page-w); }'), [])
})

test('no page has a width of its own (docs/PAGE_WIDTH.md)', () => {
  const wrong = []
  for (const [f, ws] of found) for (const w of ws) if (!MAY[f]?.[w.sel]) wrong.push(`web/src/${f}  ${w.sel} { ${w.rule} }`)
  assert.deepEqual(wrong, [], `a width written as a number. Use --page-w, --page-max or --page-gut of src/pageWidth.css, or a frame that has it (docs/PAGE_WIDTH.md §3):\n${wrong.join('\n')}\n`)
})

test('every exception is still one', () => {
  const gone = []
  for (const [f, sels] of Object.entries(MAY)) for (const sel of Object.keys(sels)) if (!found.get(f)?.some(w => w.sel === sel)) gone.push(`${f}  ${sel}`)
  assert.deepEqual(gone, [], `no longer there: take them out of MAY\n${gone.join('\n')}\n`)
})

test('the bar and the frames take their width from pageWidth.css', () => {
  for (const f of FRAMES) assert.match(styles(f), /var\(--page-(w|max|gut|pad)\)/, f)
  assert.match(read('main.ts'), /import '\.\/pageWidth\.css'/)
  // written once: nobody gives the variables another value
  for (const f of files) assert.doesNotMatch(styles(f), /(^|[\s;{])--page-(w|max|gut|pad)\s*:/, f)
  assert.match(styles('themes/sdk/components/HmPage.vue'), /--hm-page-w: var\(--page-w\)/)
  const css = read('pageWidth.css')
  for (const n of ['1192px', 'min(1680px, calc(100vw - 96px))']) assert.ok(css.includes(n), `${n}: a new width goes into docs/PAGE_WIDTH.md §1 and e2e/pagewidth.cjs too`)
})
