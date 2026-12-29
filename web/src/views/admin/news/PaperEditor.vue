<script setup lang="ts">
// The text of a story as one run of blocks, typed as readers will see it
// (docs/NEWS_DESK_DESIGN.md §5.2, §13.3): paragraphs, headings, quotes and
// list lines are written straight in; Enter starts the next paragraph,
// Backspace at the start of one joins it to the one before, the arrows go
// from block to block; "/" at the start of an empty paragraph or the ＋
// beside a block inserts; "## " "- " "> " turn a paragraph into a heading,
// a list or a quote; pasted lines are paragraphs, cells from a spreadsheet
// a table; pictures dropped or pasted in are uploaded. Blocks are dragged by
// their ⋮⋮, which also opens their menu. Kept as before: NewsBlock[], the
// JSON of the readers' page. Undo is its own: the browser's knows nothing
// of blocks.
import { computed, nextTick, onMounted, onUnmounted, onUpdated, reactive, ref, toRaw, watch, type Directive } from 'vue'
import { t } from '../../../i18n'
import type { NewsBlock } from '../../../news'
import { blankBlock, blocksOf, insertsFor, isText, pasted, shortcut, slashQuery, type BlockKind, type BodyMark } from './paperText'
import type { NewsFact, NewsMark } from './newsAdmin'
const props = defineProps<{ body: NewsBlock[]; editable: boolean; upload: (f: File) => Promise<{ url: string; w: number; h: number }>; marks?: BodyMark[]; facts: NewsFact[]; lines?: () => string[] }>()
// facts: an undo brings the words back, and the facts as they were with them
// (lines: all the story said then, for the page to bring them up to now)
const emit = defineEmits<{ error: [string]; focus: [number]; mark: [number, DOMRect]; facts: [NewsFact[], string[]] }>()
const root = ref<HTMLElement | null>(null)

// The checks are drawn over the words (§6.2, §13.3): a layer under the
// page's text, from Range.getClientRects(), so copying, undo and saving know
// nothing of them; a mark whose words changed since it was found is not
// drawn until the next check. A click on marked words opens its card.

// a block keeps its key while it moves: its object is its name
const ids = new WeakMap<object, number>()
let nextId = 1
function keyOf(b: NewsBlock) {
  const r = toRaw(b)
  let k = ids.get(r)
  if (!k) { k = nextId++; ids.set(r, k) }
  return k
}
// what is typed stays as typed: the words are set only when they differ
// (undo, AI, another block joined), or the caret would jump
const vWords: Directive<HTMLElement, string | undefined> = {
  mounted(el, { value }) { el.textContent = value ?? '' },
  updated(el, { value }) { if ((el.textContent ?? '') !== (value ?? '')) el.textContent = value ?? '' },
}
const typed = (b: NewsBlock) => b.t === 'p' || b.t === 'h' || b.t === 'quote' || b.t === 'ul'
const ICON: Record<BlockKind, string> = { p: '¶', h: 'H', ul: '•', quote: '“', img: '▣', store: '店', table: '▦', bars: '▤' }
const solo = computed(() => props.body.length === 1 && props.body[0].t === 'p' && !props.body[0].x)
const ce = computed(() => props.editable ? 'plaintext-only' as const : 'false' as const)

// ---- where the caret is ----
interface Pos { i: number; j: number } // j: the line of a list, else -1
const posOf = (el: HTMLElement): Pos => ({ i: Number(el.dataset.bi), j: el.dataset.li === undefined ? -1 : Number(el.dataset.li) })
const textOf = (p: Pos) => (p.j >= 0 ? props.body[p.i]?.items?.[p.j] : props.body[p.i]?.x) ?? ''
function setText(p: Pos, v: string) {
  const b = props.body[p.i]
  if (p.j >= 0) b.items![p.j] = v
  else b.x = v
}
function offsetIn(el: HTMLElement, node: Node, off: number) {
  const r = document.createRange()
  r.selectNodeContents(el)
  r.setEnd(node, off)
  return r.toString().length
}
function selIn(el: HTMLElement): [number, number] {
  const s = getSelection()
  if (!s?.rangeCount) return [0, 0]
  const r = s.getRangeAt(0)
  if (!el.contains(r.startContainer) || !el.contains(r.endContainer)) return [0, 0]
  return [offsetIn(el, r.startContainer, r.startOffset), offsetIn(el, r.endContainer, r.endOffset)]
}
function place(el: HTMLElement, at: number) {
  el.focus({ preventScroll: true })
  const s = getSelection()
  if (!s) return
  let n = 0
  const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
  for (let x = w.nextNode(); x; x = w.nextNode()) {
    const l = x.textContent?.length ?? 0
    if (n + l >= at) { s.collapse(x, at - n); return }
    n += l
  }
  s.selectAllChildren(el)
  s.collapseToEnd()
}
const editables = () => [...(root.value?.querySelectorAll<HTMLElement>('.ed') ?? [])]
const elOf = (p: Pos) => root.value?.querySelector<HTMLElement>(p.j >= 0 ? `.ed[data-bi="${p.i}"][data-li="${p.j}"]` : `.ed[data-bi="${p.i}"]:not([data-li])`) ?? null
const blockEl = (i: number) => root.value?.querySelector<HTMLElement>(`[data-blk="${i}"]`) ?? null
async function focusAt(p: Pos, at: number | 'end' = 0) {
  await nextTick()
  const el = elOf(p)
  if (!el) return
  place(el, at === 'end' ? (el.textContent ?? '').length : at)
  el.scrollIntoView({ block: 'nearest' })
}
async function focusCard(i: number) {
  await nextTick()
  const el = blockEl(i)?.querySelector<HTMLElement>('.cardb')
  el?.focus()
  el?.scrollIntoView({ block: 'nearest' })
}
// the line the caret is on, first or last of the block
function line(el: HTMLElement, first: boolean) {
  const s = getSelection()
  const rect = s?.rangeCount ? s.getRangeAt(0).getClientRects()[0] : undefined
  if (!rect) return true
  const box = el.getBoundingClientRect(), lh = parseFloat(getComputedStyle(el).lineHeight) || 24
  return first ? rect.top - box.top < lh * 0.8 : box.bottom - rect.bottom < lh * 0.8
}
function go(el: HTMLElement, by: number) {
  const all = editables(), k = all.indexOf(el), to = all[k + by]
  if (!to) return false
  place(to, by < 0 ? (to.textContent ?? '').length : 0)
  to.scrollIntoView({ block: 'nearest' })
  return true
}

// ---- undo ----
interface Snap { body: string; facts: string; lines: string[]; at: Pos | null; off: number }
const undos: Snap[] = [], redos: Snap[] = []
let lastTyped = 0
function snap(): Snap {
  const el = document.activeElement as HTMLElement | null
  const at = el && root.value?.contains(el) && el.classList.contains('ed') ? posOf(el) : null
  return { body: JSON.stringify(props.body), facts: JSON.stringify(props.facts), lines: props.lines?.() ?? [], at, off: at && el ? selIn(el)[0] : 0 }
}
function remember() {
  const s = snap()
  if (undos[undos.length - 1]?.body !== s.body) { undos.push(s); if (undos.length > 200) undos.shift() }
  redos.length = 0
  lastTyped = 0
}
// typing is one step to undo until it pauses for a second
function typing() {
  const now = Date.now()
  if (now - lastTyped > 1000) remember()
  lastTyped = now
}
function restore(s: Snap) {
  props.body.splice(0, props.body.length, ...(JSON.parse(s.body) as NewsBlock[]))
  emit('facts', JSON.parse(s.facts) as NewsFact[], s.lines)
  if (s.at) void focusAt(s.at, s.off)
  lastTyped = 0
}
function undo() { const s = undos.pop(); if (s) { redos.push(snap()); restore(s) } }
function redo() { const s = redos.pop(); if (s) { undos.push(snap()); restore(s) } }
// another story, or one replaced by the AI's draft: a new history
watch(() => props.body, () => { undos.length = 0; redos.length = 0 })

// ---- typing ----
function onInput(e: Event) {
  const el = e.target as HTMLElement, p = posOf(el)
  // what is left of a line deleted: nothing, so the hint shows
  if (!el.textContent) el.replaceChildren()
  const v = el.textContent ?? ''
  typing()
  setText(p, v)
  const ie = e as InputEvent
  if (p.j < 0 && props.body[p.i].t === 'p' && ie.inputType === 'insertText' && ie.data === ' ') {
    const s = shortcut(v)
    if (s && selIn(el)[0] === v.length - s.rest.length) { void turn(p.i, s.t, 0, s.rest); return }
  }
  const q = p.j < 0 && props.body[p.i].t === 'p' ? slashQuery(v) : null
  if (q !== null) openMenu(p.i, 'slash', el, q)
  else if (menu.open && menu.mode === 'slash') closeMenu()
}
function onKey(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  const el = e.target as HTMLElement, p = posOf(el)
  const mod = e.ctrlKey || e.metaKey
  if (mod && !e.altKey && e.key.toLowerCase() === 'z') { e.preventDefault(); if (e.shiftKey) redo(); else undo(); return }
  if (mod && !e.altKey && e.key.toLowerCase() === 'y') { e.preventDefault(); redo(); return }
  if (menu.open && menu.mode === 'slash') {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const n = items.value.length
      if (n) menu.pick = (menu.pick + (e.key === 'ArrowDown' ? 1 : n - 1)) % n
      return
    }
    if (e.key === 'Enter') { e.preventDefault(); if (items.value.length) insert(items.value[menu.pick]); return }
    if (e.key === 'Escape') { e.preventDefault(); closeMenu(); return }
  }
  const [s, end] = selIn(el), flat = s === end, len = (el.textContent ?? '').length
  switch (e.key) {
    case 'Enter': e.preventDefault(); enter(el, p); return
    case 'Backspace': if (flat && s === 0) { e.preventDefault(); backAtStart(p) } return
    case 'Delete': if (flat && s === len) { e.preventDefault(); deleteAtEnd(p) } return
    case 'ArrowUp': if (!e.shiftKey && line(el, true) && go(el, -1)) e.preventDefault(); return
    case 'ArrowDown': if (!e.shiftKey && line(el, false) && go(el, 1)) e.preventDefault(); return
    case 'ArrowLeft': if (!e.shiftKey && flat && s === 0 && go(el, -1)) e.preventDefault(); return
    case 'ArrowRight': if (!e.shiftKey && flat && s === len && go(el, 1)) e.preventDefault(); return
  }
}
// what a phone's keyboard sends without a key, and the browser's own undo
function onBefore(e: InputEvent) {
  if (e.isComposing) return
  const el = e.target as HTMLElement
  switch (e.inputType) {
    case 'historyUndo': e.preventDefault(); undo(); return
    case 'historyRedo': e.preventDefault(); redo(); return
    case 'insertParagraph': case 'insertLineBreak': e.preventDefault(); enter(el, posOf(el)); return
    case 'deleteContentBackward': {
      const [s, end] = selIn(el)
      if (s === 0 && end === 0) { e.preventDefault(); backAtStart(posOf(el)) }
    }
  }
}
function onFocus(i: number) { lastText.value = i; emit('focus', i) }
const lastText = ref(-1)

// Enter: the words after the caret start the next paragraph (the next line of a list)
function enter(el: HTMLElement, p: Pos) {
  const b = props.body[p.i], v = textOf(p), [s, end] = selIn(el)
  const before = v.slice(0, s), after = v.slice(end)
  remember()
  if (b.t === 'ul') {
    if (!v.trim()) { leaveList(p); return }
    b.items!.splice(p.j, 1, before, after)
    void focusAt({ i: p.i, j: p.j + 1 }, 0)
    return
  }
  // an empty heading or quote goes back to a paragraph
  if (!v.trim() && b.t !== 'p') { void turn(p.i, 'p', 0, '', false); return }
  // at the very start: an empty paragraph before, the caret stays
  if (s === 0 && end === 0 && v) {
    props.body.splice(p.i, 0, { t: 'p', x: '' })
    void focusAt({ i: p.i + 1, j: -1 }, 0)
    return
  }
  setText(p, before)
  props.body.splice(p.i + 1, 0, { t: 'p', x: after })
  void focusAt({ i: p.i + 1, j: -1 }, 0)
}
// Enter on an empty line of a list: out of it, the lines after it a list of their own
function leaveList(p: Pos) {
  const b = props.body[p.i], rest = b.items!.slice(p.j + 1)
  b.items = b.items!.slice(0, p.j)
  const add: NewsBlock[] = [{ t: 'p', x: '' }]
  if (rest.length) add.push({ t: 'ul', items: rest })
  let at = p.i + 1
  if (!b.items.length) { props.body.splice(p.i, 1); at = p.i }
  props.body.splice(at, 0, ...add)
  void focusAt({ i: at, j: -1 }, 0)
}
// Backspace at the start: a heading or a quote becomes a paragraph, a
// paragraph joins the block before, a list line the line before
function backAtStart(p: Pos) {
  const b = props.body[p.i]
  if (b.t === 'ul') {
    remember()
    const items = b.items!
    if (p.j > 0) {
      const was = items[p.j - 1]
      items.splice(p.j - 1, 2, was + items[p.j])
      void focusAt({ i: p.i, j: p.j - 1 }, was.length)
      return
    }
    const x = items.shift() ?? ''
    if (!items.length) props.body.splice(p.i, 1, { t: 'p', x })
    else props.body.splice(p.i, 0, { t: 'p', x })
    void focusAt({ i: p.i, j: -1 }, 0)
    return
  }
  if (b.t !== 'p') { void turn(p.i, 'p', 0); return }
  if (p.i === 0) return
  const prev = props.body[p.i - 1]
  if (prev.t === 'p' || prev.t === 'h' || prev.t === 'quote') {
    remember()
    const n = (prev.x ?? '').length
    prev.x = (prev.x ?? '') + (b.x ?? '')
    props.body.splice(p.i, 1)
    void focusAt({ i: p.i - 1, j: -1 }, n)
  } else if (prev.t === 'ul') {
    remember()
    const items = prev.items ?? (prev.items = [])
    if (!items.length) items.push('')
    const last = items.length - 1, n = items[last].length
    items[last] += b.x ?? ''
    props.body.splice(p.i, 1)
    void focusAt({ i: p.i - 1, j: last }, n)
  } else {
    // a picture, a store, a table before: an empty paragraph goes, the card is picked
    if (!b.x) { remember(); props.body.splice(p.i, 1) }
    void focusCard(p.i - 1)
  }
}
// Delete at the end: the next block's words join this one
function deleteAtEnd(p: Pos) {
  const b = props.body[p.i], here = textOf(p)
  if (b.t === 'ul' && p.j < b.items!.length - 1) {
    remember()
    b.items!.splice(p.j, 2, here + b.items![p.j + 1])
    void focusAt(p, here.length)
    return
  }
  const next = props.body[p.i + 1]
  if (!next) return
  let more: string
  if (next.t === 'p' || next.t === 'h' || next.t === 'quote') { remember(); more = next.x ?? ''; props.body.splice(p.i + 1, 1) }
  else if (next.t === 'ul') { remember(); more = next.items?.shift() ?? ''; if (!next.items?.length) props.body.splice(p.i + 1, 1) }
  else return
  setText(p, here + more)
  void focusAt(p, here.length)
}
// a block becomes another kind; a list's lines become paragraphs
async function turn(i: number, k: 'p' | 'h' | 'ul' | 'quote', caret: number | 'end', x?: string, keep = true) {
  if (keep) remember()
  const b = props.body[i]
  const words = x ?? (b.t === 'ul' ? (b.items ?? []).join(' ') : b.x ?? '')
  if (b.t === 'ul' && k !== 'ul' && x === undefined) {
    const lines = (b.items ?? []).filter(s => s.trim())
    props.body.splice(i, 1, ...(lines.length ? lines : ['']).map(s => (k === 'quote' ? { t: k, x: s, by: '' } : { t: k, x: s })))
  } else props.body.splice(i, 1, k === 'ul' ? { t: 'ul', items: [words] } : k === 'quote' ? { t: 'quote', x: words, by: b.by ?? '' } : { t: k, x: words })
  closeMenu()
  await focusAt({ i, j: k === 'ul' ? 0 : -1 }, caret)
}

// ---- pasting and dropping ----
function onPaste(e: ClipboardEvent) {
  const el = e.target as HTMLElement, p = posOf(el)
  const pics = [...(e.clipboardData?.files ?? [])].filter(f => f.type.startsWith('image/'))
  e.preventDefault()
  // words first: a spreadsheet's cells come with a picture of themselves
  // too, and that was uploaded in place of a table (review d70f746 F24-14)
  const text = e.clipboardData?.getData('text/plain') ?? ''
  if (!text.trim() && (pics.length || !text)) { if (pics.length) void addPictures(pics, p.i); return }
  remember()
  const got = pasted(text), b = props.body[p.i], v = textOf(p), [s, end] = selIn(el)
  const before = v.slice(0, s), after = v.slice(end)
  // a space or a line's end alone goes in as a space (review bea0966 F20…F13-11: nothing did)
  if (!text.trim()) {
    const gap = text.replace(/[\r\n\t]+/g, ' ')
    setText(p, before + gap + after)
    void focusAt(p, before.length + gap.length)
    return
  }
  if ('head' in got) {
    setText(p, before + after)
    const tb: NewsBlock = { t: 'table', x: '', head: got.head, rows: got.rows }
    let at = p.i + 1
    if (b.t === 'p' && !(before + after).trim()) { props.body.splice(p.i, 1, tb); at = p.i } else props.body.splice(at, 0, tb)
    if (at === props.body.length - 1) props.body.push({ t: 'p', x: '' })
    void focusCard(at)
    return
  }
  const lines = got.lines
  if (!lines.length) return
  if (lines.length === 1) { setText(p, before + lines[0] + after); void focusAt(p, before.length + lines[0].length); return }
  if (b.t === 'ul') {
    const last = lines[lines.length - 1]
    b.items!.splice(p.j, 1, before + lines[0], ...lines.slice(1, -1), last + after)
    void focusAt({ i: p.i, j: p.j + lines.length - 1 }, last.length)
    return
  }
  setText(p, before + lines[0])
  const more = blocksOf(lines.slice(1)), tail = more[more.length - 1]
  let end2: number
  if (tail.t === 'ul') { const k = tail.items!.length - 1; end2 = tail.items![k].length; tail.items![k] += after }
  else { end2 = (tail.x ?? '').length; tail.x = (tail.x ?? '') + after }
  props.body.splice(p.i + 1, 0, ...more)
  void focusAt({ i: p.i + more.length, j: tail.t === 'ul' ? tail.items!.length - 1 : -1 }, end2)
}
// A picture on its way has a name of its own (up): an undo or a redo makes
// every block anew, and what arrives is put where that name is by then, in
// the steps to undo and redo as well. Put into the block it began with, it
// was in no story any more: an empty picture stayed (review d70f746 F24-36).
interface Loading extends NewsBlock { up?: string }
let ups = 0
const uploading = reactive(new Set<string>())
const loading = (b: NewsBlock) => uploading.has((b as Loading).up ?? '')
const isUp = (up: string) => (b: NewsBlock) => (b as Loading).up === up
function arrived(up: string, got: { url: string; w: number; h: number } | null) {
  const put = (list: NewsBlock[]) => {
    for (const b of list.filter(isUp(up)) as Loading[]) { if (got) Object.assign(b, got); delete b.up }
  }
  put(props.body)
  for (const s of [...undos, ...redos]) {
    if (!s.body.includes(up)) continue
    const list = JSON.parse(s.body) as NewsBlock[]
    put(list)
    s.body = JSON.stringify(list)
  }
}
async function addPictures(files: File[], after: number) {
  remember()
  const names = files.map(() => 'up-' + Date.now().toString(36) + '-' + ++ups)
  const blocks: Loading[] = names.map(up => ({ ...blankBlock('img'), up }))
  names.forEach(up => uploading.add(up))
  props.body.splice(after + 1, 0, ...blocks)
  if (after + blocks.length === props.body.length - 1) props.body.push({ t: 'p', x: '' })
  await Promise.all(files.map(async (f, k) => {
    const up = names[k]
    try { arrived(up, await props.upload(f)) } catch (err) {
      emit('error', (err as Error)?.message || String(err))
      const at = props.body.findIndex(isUp(up))
      if (at >= 0) props.body.splice(at, 1)
      arrived(up, null)
    }
    uploading.delete(up)
  }))
}
async function pickPicture(b: NewsBlock, e: Event) {
  const input = e.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file) return
  const up = 'up-' + Date.now().toString(36) + '-' + ++ups
  ;(b as Loading).up = up
  uploading.add(up)
  try { arrived(up, await props.upload(file)) } catch (err) { emit('error', (err as Error)?.message || String(err)); arrived(up, null) }
  uploading.delete(up)
}
// a block dragged by its ⋮⋮, or pictures from outside
const drag = reactive({ from: -1, to: -1 })
function startDrag(i: number, e: DragEvent) {
  drag.from = i
  e.dataTransfer?.setData('text/x-news-block', String(i))
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
  const el = blockEl(i)
  if (el && e.dataTransfer) e.dataTransfer.setDragImage(el, 16, 16)
}
function overBlock(i: number, e: DragEvent) {
  if (!props.editable) return
  e.preventDefault()
  if (drag.from < 0) return
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  drag.to = e.clientY < r.top + r.height / 2 ? i : i + 1
}
function onDrop(e: DragEvent) {
  if (!props.editable) return
  e.preventDefault()
  if (drag.from >= 0) {
    const { from, to } = drag
    drag.from = drag.to = -1
    if (to < 0 || to === from || to === from + 1) return
    remember()
    const [b] = props.body.splice(from, 1)
    props.body.splice(to > from ? to - 1 : to, 0, b)
    return
  }
  const pics = [...(e.dataTransfer?.files ?? [])].filter(f => f.type.startsWith('image/'))
  if (!pics.length) return
  const at = (e.target as HTMLElement).closest<HTMLElement>('[data-blk]')
  void addPictures(pics, at ? Number(at.dataset.blk) : props.body.length - 1)
}
const endDrag = () => { drag.from = drag.to = -1 }

// ---- the insert menu: "/" in an empty paragraph, ＋ beside a block, ＋ 插入 at the end ----
const menu = reactive({ open: false, mode: 'after' as 'after' | 'slash', at: -1, q: '', pick: 0, x: 0, y: 0 })
const items = computed(() => insertsFor(menu.q, k => t('ad.nw.b.' + k)))
function anchorAt(el: HTMLElement) {
  const r = el.getBoundingClientRect(), base = root.value!.getBoundingClientRect()
  return { x: Math.max(0, r.left - base.left), y: r.bottom - base.top + 4 }
}
function openMenu(at: number, mode: 'after' | 'slash', el: HTMLElement, q = '') {
  if (!props.editable) return
  bm.at = -1
  Object.assign(menu, { open: true, mode, at, q, pick: Math.min(menu.mode === mode && menu.at === at ? menu.pick : 0, 7) }, anchorAt(el))
  if (menu.pick >= items.value.length) menu.pick = 0
}
function closeMenu() { menu.open = false }
function insert(k: BlockKind) {
  const { at, mode } = menu
  closeMenu()
  remember()
  const nb = reactive(blankBlock(k))
  let i = at + 1
  if (mode === 'slash' && props.body[at]?.t === 'p') { props.body.splice(at, 1, nb); i = at } else props.body.splice(i, 0, nb)
  if (!typed(nb) && i === props.body.length - 1) props.body.push({ t: 'p', x: '' })
  if (typed(nb)) void focusAt({ i, j: k === 'ul' ? 0 : -1 }, 0)
  else void nextTick(() => blockEl(i)?.querySelector<HTMLElement>('input:not([type=file]), textarea, label.btn')?.focus())
}
// the end of the text: click under it to write on
function writeOn() {
  if (!props.editable) return
  const last = props.body[props.body.length - 1]
  if (!last || !typed(last)) props.body.push({ t: 'p', x: '' })
  const i = props.body.length - 1
  void focusAt({ i, j: props.body[i].t === 'ul' ? props.body[i].items!.length - 1 : -1 }, 'end')
}

// ---- a block's own menu, from its ⋮⋮ ----
const bm = reactive({ at: -1, x: 0, y: 0 })
function openBlockMenu(i: number, e: MouseEvent) {
  if (!props.editable) return
  closeMenu()
  if (bm.at === i) { bm.at = -1; return }
  Object.assign(bm, { at: i }, anchorAt(e.currentTarget as HTMLElement))
}
function blockDo(what: 'up' | 'down' | 'copy' | 'del') {
  const i = bm.at
  bm.at = -1
  remember()
  if (what === 'del') {
    props.body.splice(i, 1)
    if (!props.body.length) props.body.push({ t: 'p', x: '' })
    return
  }
  if (what === 'copy') { props.body.splice(i + 1, 0, JSON.parse(JSON.stringify(props.body[i]))); return }
  const j = what === 'up' ? i - 1 : i + 1
  if (j < 0 || j >= props.body.length) return
  const [b] = props.body.splice(i, 1)
  props.body.splice(j, 0, b)
}
function blockTurn(k: 'p' | 'h' | 'ul' | 'quote') { const i = bm.at; bm.at = -1; void turn(i, k, 'end') }
// a card picked: Backspace or Delete takes it out, Enter writes after it
function onCardKey(i: number, e: KeyboardEvent) {
  if (e.target !== e.currentTarget || !props.editable) return
  if (e.key === 'Backspace' || e.key === 'Delete') {
    e.preventDefault()
    remember()
    props.body.splice(i, 1)
    if (!props.body.length || !typed(props.body[props.body.length - 1])) props.body.push({ t: 'p', x: '' })
    // the caret to the end of the words before, or else to the start of those after
    let k = i - 1
    while (k >= 0 && !typed(props.body[k])) k--
    if (k >= 0) focusBlock(k, true)
    else focusBlock(props.body.findIndex(typed))
  } else if (e.key === 'Enter') {
    e.preventDefault()
    remember()
    props.body.splice(i + 1, 0, { t: 'p', x: '' })
    void focusAt({ i: i + 1, j: -1 }, 0)
  } else if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
    const all = editables(), up = e.key === 'ArrowUp'
    const to = up ? all.filter(x => Number(x.dataset.bi) < i).pop() : all.find(x => Number(x.dataset.bi) > i)
    if (to) { e.preventDefault(); place(to, up ? (to.textContent ?? '').length : 0) }
  }
}

// a table or shares: lines of cells split by | (the monthly data's drafts have them, docs/GEO_DESIGN.md §7)
const tableText = (b: NewsBlock) => (b.t === 'table' ? [b.head ?? [], ...(b.rows ?? [])] : b.rows ?? []).map(r => r.join(' | ')).join('\n')
function setTable(b: NewsBlock, v: string) {
  const lines = v.split('\n').map(s => s.trim()).filter(Boolean).map(s => s.split('|').map(c => c.trim()))
  if (b.t === 'table') { b.head = lines[0] ?? []; b.rows = lines.slice(1) } else b.rows = lines.map(r => [r[0] ?? '', r[1] ?? '0'])
}

// a click outside closes the menus
function away(e: MouseEvent) {
  const el = e.target as HTMLElement
  if (!el.closest('.ins, .gut, .bmenu, .tail')) { closeMenu(); bm.at = -1 }
}
onMounted(() => document.addEventListener('mousedown', away, true))
onUnmounted(() => document.removeEventListener('mousedown', away, true))

// the page goes to a block (a check's row, the AI's shorter paragraph) and tints what changed
function focusBlock(i: number, end = false) {
  const b = props.body[i]
  if (!b) return
  if (typed(b)) void focusAt({ i, j: b.t === 'ul' ? 0 : -1 }, end ? 'end' : 0)
  else void focusCard(i)
  blockEl(i)?.scrollIntoView({ block: 'center', behavior: 'smooth' })
}
function flash(i: number) {
  const el = blockEl(i)
  if (!el) return
  el.classList.remove('ai-flash')
  void el.offsetWidth
  el.classList.add('ai-flash')
  setTimeout(() => el.classList.remove('ai-flash'), 3000)
}
// ---- the marks (§6.2) ----
const sp = (s: string) => s.replace(/\u00a0/g, ' ')
interface Box { k: number; kind: string; x: number; y: number; w: number; h: number }
const boxes = ref<Box[]>([])
function rangeIn(el: HTMLElement, from: number, to: number): Range | null {
  const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
  const r = document.createRange()
  let n = 0, started = false
  for (let x = w.nextNode(); x; x = w.nextNode()) {
    const l = (x as Text).length
    if (!started && from <= n + l) { r.setStart(x, Math.max(0, from - n)); started = true }
    if (started && to <= n + l) { r.setEnd(x, Math.max(0, to - n)); return r }
    n += l
  }
  return null
}
// a mark is of the words as they are now
const live = (m: NewsMark) => sp(textOf({ i: m.block, j: m.item })).slice(m.from, m.to) === m.text
function draw() {
  const box = root.value?.getBoundingClientRect()
  if (!box) return
  const out: Box[] = []
  for (const m of props.marks ?? []) {
    const el = elOf({ i: m.block, j: m.item })
    if (!el || !live(m)) continue
    const r = rangeIn(el, m.from, m.to)
    if (!r) continue
    for (const c of r.getClientRects()) if (c.width > 0) out.push({ k: m.k, kind: m.kind, x: c.left - box.left, y: c.top - box.top, w: c.width, h: c.height })
  }
  // the same boxes again are not set: the page would draw itself over and over
  if (JSON.stringify(out) !== JSON.stringify(boxes.value)) boxes.value = out
}
let frame = 0
function drawSoon() { cancelAnimationFrame(frame); frame = requestAnimationFrame(draw) }
watch(() => props.marks, drawSoon)
onUpdated(drawSoon)
let seen: ResizeObserver | null = null
onMounted(() => { seen = new ResizeObserver(drawSoon); if (root.value) seen.observe(root.value); drawSoon() })
onUnmounted(() => { seen?.disconnect(); cancelAnimationFrame(frame) })
const RANK: Record<string, number> = { nosrc: 0, similar: 1, fact: 2, fact_ok: 3, style: 4 }
function markRect(k: number): DOMRect | null {
  const m = props.marks?.find(x => x.k === k)
  const el = m && elOf({ i: m.block, j: m.item })
  if (!m || !el || !live(m)) return null
  return rangeIn(el, m.from, m.to)?.getClientRects()[0] ?? el.getBoundingClientRect()
}
// a click on marked words, the caret in them, opens the most pressing mark there
function onClickMark(e: MouseEvent) {
  const el = (e.target as HTMLElement).closest<HTMLElement>('.ed')
  const s = getSelection()
  if (!el || !props.marks?.length || (s && !s.isCollapsed)) return
  const p = posOf(el), at = selIn(el)[0]
  const hits = props.marks.filter(m => m.block === p.i && m.item === p.j && m.from <= at && at <= m.to && live(m))
    .sort((a, b) => RANK[a.kind] - RANK[b.kind] || (a.to - a.from) - (b.to - b.from))
  const r = hits.length ? markRect(hits[0].k) : null
  if (r) emit('mark', hits[0].k, r)
}
// the card's buttons: put the caret on the words, or write others instead
async function selectRange(i: number, j: number, from: number, to: number) {
  await nextTick()
  const el = elOf({ i, j })
  if (!el) return
  el.focus({ preventScroll: true })
  const r = rangeIn(el, from, to), s = getSelection()
  if (r && s) { s.removeAllRanges(); s.addRange(r) }
  el.scrollIntoView({ block: 'center', behavior: 'smooth' })
}
function replaceRange(i: number, j: number, from: number, to: number, text: string) {
  const p = { i, j }
  remember()
  const before = textOf(p), after = before.slice(0, from) + text + before.slice(to)
  setText(p, after)
  void focusAt(p, from + text.length)
}
defineExpose({ focusBlock, flash, blockEl, lastText, markRect, selectRange, replaceRange })
</script>

<template>
  <div ref="root" class="paperb" :class="{ ro: !editable }" data-testid="nf-body" @drop="onDrop" @dragover.prevent @dragend="endDrag" @click="onClickMark">
    <div v-for="(b, i) in body" :key="keyOf(b)" class="blk" :data-blk="i" :data-t="b.t"
      :class="{ 'drop-before': drag.from >= 0 && drag.to === i, 'drop-after': drag.from >= 0 && drag.to === i + 1 && i === body.length - 1, dragging: drag.from === i }"
      @dragover="overBlock(i, $event)">
      <span v-if="editable" class="gut">
        <button type="button" class="g-add" :title="t('ad.nw.d.insert')" :aria-label="t('ad.nw.d.insert')" @click="openMenu(i, 'after', $event.currentTarget as HTMLElement)">＋</button>
        <button type="button" class="g-drag" draggable="true" :title="t('ad.nw.d.drag')" :aria-label="t('ad.nw.d.drag')" data-testid="nf-block-menu"
          @dragstart="startDrag(i, $event)" @click="openBlockMenu(i, $event)">⋮⋮</button>
      </span>
      <p v-if="b.t === 'p'" v-words="b.x" class="ed p" :class="{ solo }" :contenteditable="ce" :data-bi="i" data-testid="nf-p"
        :data-ph="solo ? t('ad.nw.d.ph.p') : t('ad.nw.d.ph.next')" spellcheck="false"
        @input="onInput" @keydown="onKey" @beforeinput="onBefore" @paste="onPaste" @focus="onFocus(i)"></p>
      <h2 v-else-if="b.t === 'h'" v-words="b.x" class="ed h" :contenteditable="ce" :data-bi="i" :data-ph="t('ad.nw.d.ph.h')" spellcheck="false"
        @input="onInput" @keydown="onKey" @beforeinput="onBefore" @paste="onPaste" @focus="onFocus(i)"></h2>
      <blockquote v-else-if="b.t === 'quote'" class="q">
        <span v-words="b.x" class="ed" :contenteditable="ce" :data-bi="i" :data-ph="t('ad.nw.d.ph.quote')" spellcheck="false"
          @input="onInput" @keydown="onKey" @beforeinput="onBefore" @paste="onPaste" @focus="onFocus(i)"></span>
        <input v-model="b.by" class="by" :placeholder="'— ' + t('ad.nw.b.by')" :disabled="!editable" />
      </blockquote>
      <ul v-else-if="b.t === 'ul'" class="ul">
        <li v-for="(it, j) in b.items" :key="j" v-words="it" class="ed" :contenteditable="ce" :data-bi="i" :data-li="j" :data-ph="t('ad.nw.d.ph.li')" spellcheck="false"
          @input="onInput" @keydown="onKey" @beforeinput="onBefore" @paste="onPaste" @focus="onFocus(i)"></li>
      </ul>
      <figure v-else-if="b.t === 'img'" class="cardb img" tabindex="0" @keydown="onCardKey(i, $event)">
        <img v-if="b.url" :src="b.url" alt="" />
        <div v-else class="pick">
          <span v-if="loading(b)" class="muted">{{ t('ad.nw.uploading') }}</span>
          <template v-else>
            <label class="btn sm" tabindex="0">{{ t('ad.nw.d.img_pick') }}<input type="file" accept="image/*" hidden :disabled="!editable" @change="pickPicture(b, $event)" /></label>
            <small class="muted">{{ t('ad.nw.d.ins.img') }}</small>
          </template>
        </div>
        <figcaption>
          <input v-model="b.x" :placeholder="t('ad.nw.b.caption')" :disabled="!editable" />
          <input v-model="b.credit" :placeholder="t('ad.nw.f.credit')" :class="{ need: b.url && !b.credit?.trim() }" :disabled="!editable" data-testid="nf-img-credit" />
          <label v-if="b.url && editable" class="btn link sm">{{ t('ad.nw.d.img_change') }}<input type="file" accept="image/*" hidden @change="pickPicture(b, $event)" /></label>
        </figcaption>
      </figure>
      <div v-else-if="b.t === 'store'" class="cardb store" tabindex="0" @keydown="onCardKey(i, $event)">
        <span class="ic">{{ ICON.store }}</span><b>{{ t('ad.nw.b.store') }}</b>
        <input v-model.number="b.id" type="number" min="1" :placeholder="t('ad.nw.b.store_id')" :disabled="!editable" />
      </div>
      <div v-else-if="b.t === 'table' || b.t === 'bars'" class="cardb table" tabindex="0" @keydown="onCardKey(i, $event)">
        <span class="row"><span class="ic">{{ ICON[b.t] }}</span><b>{{ t('ad.nw.b.' + b.t) }}</b>
          <input v-model="b.x" class="grow" :placeholder="t('ad.nw.b.table_cap')" :disabled="!editable" /></span>
        <textarea :value="tableText(b)" rows="5" :placeholder="t(b.t === 'table' ? 'ad.nw.b.table_ph' : 'ad.nw.b.bars_ph')" :disabled="!editable" data-testid="nf-table"
          @change="setTable(b, ($event.target as HTMLTextAreaElement).value)"></textarea>
      </div>
    </div>
    <div v-if="editable" class="tail" @click.self="writeOn">
      <button type="button" class="btn link sm" data-testid="nf-insert" @click="openMenu(body.length - 1, 'after', $event.currentTarget as HTMLElement)">{{ t('ad.nw.d.insert_btn') }}</button>
    </div>
    <div v-if="menu.open" class="ins" :style="{ top: menu.y + 'px', left: menu.x + 'px' }" data-testid="nf-insert-menu" @mousedown.prevent>
      <small class="muted">{{ t('ad.nw.d.insert') }}</small>
      <button v-for="(k, n) in items" :key="k" type="button" :data-add="k" :class="{ on: n === menu.pick }" @click="insert(k)" @mouseenter="menu.pick = n">
        <span class="ic">{{ ICON[k] }}</span><b>{{ t('ad.nw.b.' + k) }}</b><small>{{ t('ad.nw.d.ins.' + k) }}</small></button>
      <p v-if="!items.length" class="muted">{{ t('ad.nw.d.ins_none') }}</p>
    </div>
    <div v-if="bm.at >= 0" class="bmenu" :style="{ top: bm.y + 'px', left: bm.x + 'px' }" data-testid="nf-block-actions">
      <button type="button" :disabled="bm.at === 0" @click="blockDo('up')">{{ t('ad.nw.d.bm.up') }}</button>
      <button type="button" :disabled="bm.at === body.length - 1" @click="blockDo('down')">{{ t('ad.nw.d.bm.down') }}</button>
      <button type="button" @click="blockDo('copy')">{{ t('ad.nw.d.bm.copy') }}</button>
      <template v-if="body[bm.at] && typed(body[bm.at])">
        <hr />
        <button v-for="k in (['p', 'h', 'quote', 'ul'] as const).filter(k => k !== body[bm.at].t)" :key="k" type="button" :data-turn="k" @click="blockTurn(k)">
          {{ t('ad.nw.d.bm.to', { what: t('ad.nw.b.' + k) }) }}</button>
      </template>
      <hr />
      <button type="button" class="del" data-testid="nf-block-del" @click="blockDo('del')">{{ t('ad.nw.d.bm.del') }}</button>
    </div>
    <div class="marks" aria-hidden="true">
      <i v-for="(b, n) in boxes" :key="n" class="mk" :class="'mk-' + b.kind" data-testid="nf-mark" :data-kind="b.kind" :data-k="b.k"
        :style="{ left: b.x + 'px', top: b.y + 'px', width: b.w + 'px', height: b.h + 'px' }"></i>
    </div>
  </div>
</template>

<style scoped>
.paperb { position: relative; display: grid; gap: 0; font-size: 17px; line-height: 1.8; color: #2b211b; }
.blk { position: relative; padding: 2px 0; border-radius: 6px; }
/* the marks (§6.2): yellow to check, green checked, red not in the sources or too like them, blue a style note */
.marks { position: absolute; inset: 0; pointer-events: none; z-index: 2; }
.mk { position: absolute; border-radius: 2px; }
.mk-fact { background: rgba(255, 205, 0, .4); mix-blend-mode: multiply; }
.mk-nosrc, .mk-similar { background: rgba(220, 38, 38, .22); mix-blend-mode: multiply; box-shadow: inset 0 -2px 0 rgba(185, 28, 28, .7); }
.mk-fact_ok { box-shadow: inset 0 -2px 0 #3f9a4a; }
.mk-style { background: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='6' height='3'%3E%3Cpath d='M0 2.5 Q1.5 0 3 2.5 T6 2.5' fill='none' stroke='%232f6fdf' stroke-width='1.1'/%3E%3C/svg%3E") repeat-x left bottom / 6px 3px; }
.blk.dragging { opacity: .4; }
.blk.drop-before { box-shadow: 0 -3px 0 #2f6fdf; }
.blk.drop-after { box-shadow: 0 3px 0 #2f6fdf; }
.blk.ai-flash { animation: aiflash 3s ease-out; }
@keyframes aiflash { 0%, 60% { background: #efe7fb; } 100% { background: transparent; } }
.gut { position: absolute; inset-inline-end: 100%; top: 4px; display: flex; gap: 0; padding-inline-end: 6px; opacity: 0; transition: opacity .12s; }
.blk:hover > .gut, .blk:focus-within > .gut { opacity: 1; }
.gut button { width: 24px; height: 26px; border: 0; border-radius: 5px; background: none; color: #a09080; cursor: pointer; font-size: 15px; line-height: 1; padding: 0; }
.gut button:hover { background: #f1ebe2; color: #5b4636; }
.g-drag { cursor: grab; letter-spacing: -3px; }
.ed { outline: none; white-space: pre-wrap; overflow-wrap: anywhere; margin: 0; min-height: 1.8em; caret-color: #9b1c1c; }
.ed[data-ph]:empty::before { content: attr(data-ph); color: #b9ad9f; pointer-events: none; }
.ed.p:not(.solo):not(:focus):empty::before { content: none; }
.ed.h { font-size: 20px; font-weight: 700; line-height: 1.5; margin: 10px 0 2px; }
.q { margin: 6px 0; padding: 4px 0 4px 16px; border-inline-start: 3px solid #d8c6ad; color: #4a3b30; display: grid; gap: 2px; }
.q .ed { display: block; }
.q .by { border: 0; background: none; padding: 0; font-size: 14px; color: #8a7767; width: 100%; outline: none; }
.ul { margin: 0; padding-inline-start: 1.4em; }
.ul li { padding-inline-start: 2px; }
.cardb { margin: 8px 0; border: 1px solid #e8dfd2; border-radius: 10px; background: #fffdf9; padding: 10px; display: grid; gap: 8px; font-size: 14px; line-height: 1.5; outline: none; }
.cardb:focus { border-color: #2f6fdf; box-shadow: 0 0 0 3px rgba(47, 111, 223, .15); }
.cardb input, .cardb textarea { font: inherit; width: 100%; }
.img img { display: block; width: 100%; max-height: 420px; object-fit: contain; border-radius: 6px; background: #f3eee7; }
.img .pick { display: flex; gap: 10px; align-items: center; justify-content: center; min-height: 120px; border: 1px dashed #d8c6ad; border-radius: 8px; }
.img figcaption { display: grid; grid-template-columns: 1fr 180px auto; gap: 6px; align-items: center; }
.img input.need { border-color: var(--bad); background: #fff6f5; }
.store { grid-template-columns: auto auto 1fr; align-items: center; }
.table .row { display: flex; gap: 8px; align-items: center; }
.table .grow { flex: 1; }
.ic { display: inline-grid; place-items: center; width: 24px; height: 24px; border-radius: 6px; background: #f3ece2; color: #6b5444; font-size: 13px; font-weight: 700; flex: none; }
.tail { min-height: 64px; cursor: text; display: flex; align-items: flex-start; padding-top: 6px; }
.tail .btn { color: #8a7767; }
.ins, .bmenu { position: absolute; z-index: 30; background: #fff; border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 30px rgba(0, 0, 0, .14); padding: 6px; display: grid; gap: 1px; font-size: 14px; line-height: 1.4; }
.ins { width: 280px; }
.ins > small { padding: 4px 8px; }
.ins button, .bmenu button { display: flex; gap: 10px; align-items: center; border: 0; background: none; text-align: start; padding: 6px 8px; border-radius: 7px; cursor: pointer; color: var(--ink); }
.ins button.on, .ins button:hover, .bmenu button:hover:not(:disabled) { background: #f4efe8; }
.ins button small { margin-inline-start: auto; color: #9a8b7d; font-size: 12px; }
.ins p { margin: 6px 8px; }
.bmenu { min-width: 150px; }
.bmenu hr { border: 0; border-top: 1px solid var(--line); margin: 4px 0; width: 100%; }
.bmenu .del { color: var(--bad); }
.bmenu button:disabled { opacity: .4; cursor: default; }
.ro .ed { caret-color: transparent; }
@media (max-width: 760px) {
  .gut { position: static; opacity: 1; float: inline-end; }
  .img figcaption { grid-template-columns: 1fr; }
}
</style>
