// What the writing page's paper does with words (docs/NEWS_DESK_DESIGN.md
// §5, §6.1): the text is one run of blocks, kept as the readers' page has
// it; these are the pieces that need no page to be tested — what a line
// typed or pasted becomes, where a sentence is, how far a story is from
// going out. No texts here: the page says them.
import type { NewsBlock } from '../../../news'
import type { NewsMark } from './newsAdmin'

export type BlockKind = NewsBlock['t']
// the blocks one types in, as against the cards (a picture, a store, a table)
export const isText = (b: NewsBlock) => b.t === 'p' || b.t === 'h' || b.t === 'quote'
export const INSERTS: BlockKind[] = ['p', 'h', 'ul', 'quote', 'img', 'store', 'table', 'bars']

export function blankBlock(t: BlockKind, x = ''): NewsBlock {
  switch (t) {
    case 'ul': return { t, items: [x] }
    case 'quote': return { t, x, by: '' }
    case 'img': return { t, url: '', x: '', credit: '' }
    case 'store': return { t, id: 0 }
    case 'table': return { t, x: '', head: [], rows: [] }
    case 'bars': return { t, x: '', rows: [] }
    default: return { t, x }
  }
}

// a paragraph begun the way people write in chat: "## " a heading, "- " a
// list, "> " a quote
export function shortcut(x: string): { t: 'h' | 'ul' | 'quote'; rest: string } | null {
  const m = /^(#{1,3}|[-*•]|>|1[.、])[ \u00a0]/.exec(x)
  if (!m) return null
  const rest = x.slice(m[0].length)
  if (m[1].startsWith('#')) return { t: 'h', rest }
  if (m[1] === '>') return { t: 'quote', rest }
  return { t: 'ul', rest }
}

// "/" typed at the start of an empty paragraph opens the insert menu; what
// follows it narrows the menu
export function slashQuery(x: string): string | null {
  const m = /^\/(\S{0,12})$/.exec(x)
  return m ? m[1] : null
}

// the kinds a query names: by the words of the menu (in the page's
// language), the code, or its pinyin's first letters
const ALIASES: Record<BlockKind, string[]> = {
  p: ['p', 'dl', 'duanluo', 'text', 'paragraph'], h: ['h', 'xbt', 'biaoti', 'heading', 'title'], ul: ['ul', 'lb', 'liebiao', 'list'],
  quote: ['quote', 'yy', 'yinyong'], img: ['img', 'tp', 'tupian', 'picture', 'image'], store: ['store', 'dp', 'dianpu', 'shop'],
  table: ['table', 'bg', 'biaoge'], bars: ['bars', 'zbt', 'zhanbi', 'shares', 'chart'],
}
export function insertsFor(q: string, label: (t: BlockKind) => string): BlockKind[] {
  const s = q.trim().toLowerCase()
  if (!s) return INSERTS
  return INSERTS.filter(t => label(t).toLowerCase().includes(s) || ALIASES[t].some(a => a.startsWith(s)))
}

// what pasted words become: cells split by tabs (from a spreadsheet) are a
// table; anything else, a paragraph a line, the empty lines dropped
export type Pasted = { lines: string[] } | { head: string[]; rows: string[][] }
export function pasted(text: string): Pasted {
  const lines = text.replace(/\r\n?/g, '\n').split('\n').map(l => l.replace(/\s+$/, ''))
  const full = lines.filter(l => l.trim())
  if (full.length >= 2 && full.every(l => l.includes('\t'))) {
    const cells = full.map(l => l.split('\t').map(c => c.trim()))
    return { head: cells[0], rows: cells.slice(1) }
  }
  return { lines: full.map(l => l.replace(/[\t\u00a0]+/g, ' ').trim()) }
}

// pasted lines after the first, as blocks: "## " a heading, "> " a quote,
// lines begun "- " one list, the rest paragraphs
export function blocksOf(lines: string[]): NewsBlock[] {
  const out: NewsBlock[] = []
  for (const l of lines) {
    const s = shortcut(l)
    const last = out[out.length - 1]
    if (s?.t === 'ul') { if (last?.t === 'ul') last.items!.push(s.rest); else out.push({ t: 'ul', items: [s.rest] }); continue }
    out.push(!s ? { t: 'p', x: l } : s.t === 'quote' ? { t: 'quote', x: s.rest, by: '' } : { t: 'h', x: s.rest })
  }
  return out
}

// the block the likeness check's sentence is in: the most of it matched
export function blockOf(body: NewsBlock[], sentence: string): number {
  const want = sentence.replace(/\s+/g, '')
  if (!want) return -1
  let best = -1, most = 0
  body.forEach((b, i) => {
    const has = [b.x ?? '', ...(b.items ?? [])].join('').replace(/\s+/g, '')
    if (has.includes(want)) { if (want.length > most) { best = i; most = want.length } return }
    // the sentence as the check cut it may run past the block: its first 20
    const head = want.slice(0, 20)
    if (head.length >= 10 && has.includes(head) && head.length > most) { best = i; most = head.length }
  })
  return best
}

// counted as the server counts (newsTextRunes): a table's cells too
const len = (s: string) => [...s].length
const cells = (l?: string[]) => (l ?? []).reduce((m, it) => m + len(it), 0)
export const bodyRunes = (body: NewsBlock[]) =>
  body.reduce((n, b) => n + len(b.x ?? '') + cells(b.items) + cells(b.head) + (b.rows ?? []).reduce((m, r) => m + cells(r), 0), 0)

// ---- the marks in the text (§6.2) ----

// a mark of the body, k its place in the page's list of all marks
export interface BodyMark extends NewsMark { k: number }
// what typing changed in a block: the facts move with it
export interface BodyEdit { i: number; j: number; before: string; after: string }

// moveFacts follows an edit of a block's words: a fact whose words were
// changed (not only touched at an edge) is its new words, to check again;
// one whose words are all gone is dropped (docs/NEWS_DESK_DESIGN.md §6.2).
export function moveFacts<F extends { x: string; ok: boolean }>(facts: F[], before: string, after: string): { x: string; ok: boolean }[] | null {
  let p = 0
  while (p < before.length && p < after.length && before[p] === after[p]) p++
  let s = 0
  while (s < before.length - p && s < after.length - p && before[before.length - 1 - s] === after[after.length - 1 - s]) s++
  const oe = before.length - s, ne = after.length - s, d = after.length - before.length
  let moved = false
  const out: { x: string; ok: boolean }[] = []
  for (const f of facts) {
    let hit: string | null = null
    for (let o = before.indexOf(f.x); f.x && o >= 0; o = before.indexOf(f.x, o + 1)) {
      const e = o + f.x.length
      // the change and the fact share a character, or the change is inside it
      if (p < e && oe > o || p === oe && p > o && p < e) {
        hit = after.slice(Math.min(o, p), e <= oe ? ne : e + d).trim()
        break
      }
    }
    if (hit === null) { out.push(f); continue }
    moved = true
    if (hit && !out.some(x => x.x === hit)) out.push({ x: hit, ok: false })
  }
  return moved ? out : null
}

// ---- the check tab (§6.1) ----

// CheckIn is what the page knows of the story; missing are the codes the
// server answers with too (newsMissing), worked out on the page
export interface CheckIn {
  kind: string; title: string; dek: string; body: number; lim: [number, number]; impact: number; sources: number
  missing: string[]; similar: number; refs: boolean
}
// a row of 系统检查: k names its words, jump where a click goes
export interface CheckRow { k: string; ok: boolean; jump: string; vars?: Record<string, string | number> }

export function systemRows(c: CheckIn): CheckRow[] {
  const m = new Set(c.missing)
  const rows: CheckRow[] = []
  const tl = len(c.title.trim()), dl = len(c.dek.trim())
  rows.push({ k: !tl ? 'title_none' : m.has('title') ? 'title_long' : 'title', ok: !m.has('title'), jump: 'title', vars: { n: tl } })
  if (c.kind === 'link') rows.push({ k: !dl ? 'dek_none' : m.has('dek') ? 'dek_long' : 'dek', ok: !m.has('dek'), jump: 'dek', vars: { n: dl } })
  else if (dl || m.has('dek')) rows.push({ k: m.has('dek') ? 'dek_long' : 'dek', ok: !m.has('dek'), jump: 'dek', vars: { n: dl } })
  if (c.kind === 'link') rows.push({ k: m.has('link') ? 'link_none' : 'link', ok: !m.has('link'), jump: 'link' })
  else rows.push({ k: 'body', ok: !m.has('body'), jump: 'body', vars: { n: c.body, min: c.lim[0], max: c.lim[1] } })
  if (c.kind === 'report') rows.push({ k: 'impact', ok: !m.has('impact'), jump: 'impact', vars: { n: c.impact } })
  rows.push({ k: m.has('sources') ? 'sources_none' : 'sources', ok: !m.has('sources'), jump: 'sources', vars: { n: c.sources } })
  if (c.kind !== 'link') {
    const k = m.has('cover') ? 'cover' : m.has('cover_credit') ? 'cover_credit' : m.has('img_credit') ? 'img_credit' : 'pictures'
    if (k !== 'pictures' || c.kind === 'report') rows.push({ k, ok: k === 'pictures', jump: k === 'img_credit' ? 'img' : 'cover' })
  }
  if (c.kind === 'repost') rows.push({ k: m.has('license') ? 'license_none' : 'license', ok: !m.has('license'), jump: 'set:where' })
  rows.push({ k: m.has('where') || m.has('section') ? 'where_none' : 'where', ok: !m.has('where') && !m.has('section'), jump: 'set:where' })
  if ((c.kind === 'report' || c.kind === 'brief') && (c.refs || c.similar))
    rows.push({ k: c.similar ? 'similar' : 'similar_none', ok: !c.similar, jump: 'similar', vars: { n: c.similar } })
  return rows
}

// how many things keep it from going out: the rows of the system that fail,
// the facts not checked (one thing), each box not ticked
export function stillMissing(rows: CheckRow[], factsOpen: number, boxesOpen: number): number {
  return rows.filter(r => !r.ok).length + (factsOpen > 0 ? 1 : 0) + boxesOpen
}

// ---- 和上次比, 和线上比 (§10.2, §11.2) ----

// StoryWords are what a story says: the title, the lead, the text, 影响
export interface StoryWords { title: string; dek: string; body: NewsBlock[]; impact: string[] }
export interface DiffPart { k: 'same' | 'add' | 'del'; x: string }
// a line of the story compared: what it is (title, dek, body, impact) and its parts
export interface DiffLine { what: 'title' | 'dek' | 'body' | 'impact'; parts: DiffPart[] }

// the story as lines: a list's items one each, a table its rows, a picture its caption
export function storyLines(w: StoryWords): { what: DiffLine['what']; x: string }[] {
  const out: { what: DiffLine['what']; x: string }[] = [{ what: 'title', x: w.title }]
  if (w.dek) out.push({ what: 'dek', x: w.dek })
  for (const b of w.body) {
    switch (b.t) {
      case 'ul': for (const it of b.items ?? []) out.push({ what: 'body', x: '• ' + it }); break
      case 'table': case 'bars':
        if (b.x) out.push({ what: 'body', x: b.x })
        for (const r of [...(b.head ? [b.head] : []), ...(b.rows ?? [])]) out.push({ what: 'body', x: r.join(' | ') })
        break
      case 'img': out.push({ what: 'body', x: '▣ ' + (b.x || b.credit || b.url || '') }); break
      case 'store': out.push({ what: 'body', x: '▣ #' + b.id }); break
      case 'quote': out.push({ what: 'body', x: '“' + (b.x ?? '') + '”' + (b.by ? ' — ' + b.by : '') }); break
      default: if (b.x) out.push({ what: 'body', x: b.x })
    }
  }
  for (const x of w.impact) out.push({ what: 'impact', x: '• ' + x })
  return out
}

// lcs pairs the equal items of two lists, in order: [i, j] of each pair
function lcs<T>(a: T[], b: T[], eq: (x: T, y: T) => boolean): [number, number][] {
  const n = a.length, m = b.length
  const dp = new Uint32Array((n + 1) * (m + 1))
  for (let i = n - 1; i >= 0; i--)
    for (let j = m - 1; j >= 0; j--)
      dp[i * (m + 1) + j] = eq(a[i], b[j]) ? dp[(i + 1) * (m + 1) + j + 1] + 1 : Math.max(dp[(i + 1) * (m + 1) + j], dp[i * (m + 1) + j + 1])
  const out: [number, number][] = []
  for (let i = 0, j = 0; i < n && j < m;) {
    if (eq(a[i], b[j])) { out.push([i, j]); i++; j++ } else if (dp[(i + 1) * (m + 1) + j] >= dp[i * (m + 1) + j + 1]) i++
    else j++
  }
  return out
}
function push(parts: DiffPart[], k: DiffPart['k'], x: string) {
  if (!x) return
  const last = parts[parts.length - 1]
  if (last?.k === k) last.x += x
  else parts.push({ k, x })
}

// diffChars: what was taken out of a and put into b, character by character
// (a long pair is taken out and put in whole)
export function diffChars(a: string, b: string): DiffPart[] {
  const x = [...a], y = [...b]
  const parts: DiffPart[] = []
  if (x.length * y.length > 400000) { push(parts, 'del', a); push(parts, 'add', b); return parts }
  let i = 0, j = 0
  for (const [pi, pj] of lcs(x, y, (p, q) => p === q)) {
    push(parts, 'del', x.slice(i, pi).join('')); push(parts, 'add', y.slice(j, pj).join(''))
    push(parts, 'same', x[pi]); i = pi + 1; j = pj + 1
  }
  push(parts, 'del', x.slice(i).join('')); push(parts, 'add', y.slice(j).join(''))
  return parts
}

// diffStory compares two stories line by line, a changed line character by
// character; changes counts the places changed ("改了 3 处")
export function diffStory(a: StoryWords, b: StoryWords): { lines: DiffLine[]; changes: number } {
  const la = storyLines(a), lb = storyLines(b)
  const lines: DiffLine[] = []
  let changes = 0
  // the lines taken out and put in between two the same: paired in order,
  // a title with a title, the text with the text
  const order = { title: 0, dek: 1, body: 2, impact: 3 }
  const gap = (dels: typeof la, adds: typeof lb) => {
    let i = 0, j = 0
    while (i < dels.length || j < adds.length) {
      const d = dels[i], p = adds[j]
      let parts: DiffPart[]
      if (d && p && d.what === p.what) { parts = diffChars(d.x, p.x); i++; j++ }
      else if (d && (!p || order[d.what] < order[p.what])) { parts = [{ k: 'del', x: d.x }]; i++ }
      else { parts = [{ k: 'add', x: p.x }]; j++ }
      lines.push({ what: (d && (parts[0].k !== 'add' || !p) ? d : p).what, parts })
      // a run of changes with nothing the same between is one place
      changes += parts.filter((q, k) => q.k !== 'same' && (k === 0 || parts[k - 1].k === 'same')).length
    }
  }
  let i = 0, j = 0
  for (const [pi, pj] of lcs(la, lb, (p, q) => p.what === q.what && p.x === q.x)) {
    gap(la.slice(i, pi), lb.slice(j, pj))
    lines.push({ what: la[pi].what, parts: [{ k: 'same', x: la[pi].x }] })
    i = pi + 1; j = pj + 1
  }
  gap(la.slice(i), lb.slice(j))
  return { lines, changes }
}
