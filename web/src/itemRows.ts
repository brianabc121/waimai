// What was chosen with an item, written the same way on every page (brian
// 2026-12-19: as the table of 外卖下单 shows it). One row a group, its title
// in a small label: specs and tags after it, joined ("杯型  大杯"); the
// extras one a line with how many and what one item pays for them
// ("加料 │ 珍珠 ×1 · ₱15"); the item note last ("备注  分两袋装"). Specs and
// tags come first, extras after, the note last, on every page whatever order
// the item lists its groups in.
//
// Kept free of Vue and the words so the tests read it: each page passes its
// words (itemWords.ts) — the back office's language, both names on the
// kitchen's screens, the customer's own — and whether prices are shown.
import type { Item, LineNoteTag, LineOption, OptionGroup } from './types'

export interface RowAddon { id: number; code?: string; label: string; qty: number; amount?: string }
export interface ItemRow {
  key: string
  title: string
  // the specs and tags joined, or the extras one a line
  value: string | RowAddon[]
  note?: boolean
  // the order desk animates a choice as it changes
  animate?: boolean
}

export interface RowWords {
  option: (o: { name: string; name_en: string; name_tr?: string }) => string
  group: (o: { group: string; group_en: string; group_tr?: string }) => string
  tag: (x: LineNoteTag) => string
  tagGroup: (x: LineNoteTag) => string
  // between choices: "、" in Chinese, ", " otherwise
  sep: string
  // the note's title when the note has none: 备注
  note: string
  // the extras' prices; the kitchen's screens show none
  money?: (v: number) => string
}

// ranked puts the specs and tags first, the extras after, the note last,
// each kind keeping its order.
export function ranked(rows: ItemRow[]): ItemRow[] {
  const rank = (r: ItemRow) => r.note ? 2 : Array.isArray(r.value) ? 1 : 0
  return rows.map((r, i) => ({ r, i })).sort((a, b) => rank(a.r) - rank(b.r) || a.i - b.i).map(x => x.r)
}

// withQty names an extra with how many of it: "珍珠 ×1"; the server's name
// of several portions already says "×2".
export function withQty(name: string, qty: number): string {
  return name.endsWith(` ×${qty}`) ? name : `${name} ×${qty}`
}

const amountOf = (w: RowWords, v: number) => w.money && v ? w.money(v) : undefined

// tagRows are a line's tags under their titles and the note (its tags, then
// the words typed) as the last row.
export function tagRows(tags: LineNoteTag[], typed: string, w: RowWords): ItemRow[] {
  const rows: ItemRow[] = []
  const note: string[] = []
  let noteTitle = ''
  for (const x of tags) {
    if (x.note) { noteTitle ||= w.tagGroup(x); note.push(w.tag(x)); continue }
    const title = w.tagGroup(x)
    const r = rows.find(r => r.title === title)
    if (r) r.value += w.sep + w.tag(x); else rows.push({ key: 'tag-' + title, title, value: w.tag(x) })
  }
  if (typed.trim()) note.push(typed.trim())
  if (note.length) rows.push({ key: 'note', title: noteTitle || w.note, value: note.join(w.sep), note: true })
  return rows
}

// savedRows writes a line of an order (or of a quote) as it was kept: its
// options by group, an extra being what the server marked one (topping).
export function savedRows(it: { options: LineOption[]; note?: string; note_tags?: LineNoteTag[] }, w: RowWords,
  code?: (o: LineOption) => string | undefined): ItemRow[] {
  const groups = new Map<string, LineOption[]>()
  for (const o of it.options) {
    const k = JSON.stringify([o.group, o.group_en])
    const g = groups.get(k)
    if (g) g.push(o); else groups.set(k, [o])
  }
  const rows: ItemRow[] = []
  for (const [k, opts] of groups) {
    const value = opts.some(o => o.topping)
      ? opts.map((o, i) => {
        const qty = o.qty ?? 1
        return { id: i, code: code?.(o)?.trim() || undefined, label: withQty(w.option(o), qty), qty, amount: amountOf(w, o.price_delta) }
      })
      : opts.map(o => w.option(o)).join(w.sep)
    rows.push({ key: 'group-' + k, title: w.group(opts[0]), value })
  }
  return ranked([...rows, ...tagRows(it.note_tags ?? [], it.note ?? '', w)])
}

// isExtra says whether a choice of g is an extra: the server's rule
// (LineOption.Topping, internal/app/quote.go isTopping).
export const isExtra = (g: OptionGroup, o: { price_delta: number }) => g.min_select === 0 && (g.template_id != null || o.price_delta > 0)

// pickedRows writes a line not yet ordered: the item as the menu has it now,
// how many of each option (picks), the tags chosen and the words typed.
// names gives an option's or a group's name in the page's language.
export function pickedRows(item: Item, picks: Record<number, number>, tagIds: number[], typed: string, w: RowWords,
  names: { option: (o: { name: string; name_en?: string; name_tr?: string }) => string; code?: boolean }): ItemRow[] {
  const rows: ItemRow[] = []
  for (const g of item.groups) {
    const chosen = g.options.filter(o => picks[o.id])
    if (!chosen.length) continue
    const value = chosen.some(o => isExtra(g, o))
      ? chosen.map(o => ({ id: o.id, code: names.code ? o.code?.trim() || undefined : undefined, label: withQty(names.option(o), picks[o.id]),
        qty: picks[o.id], amount: amountOf(w, o.price_delta * picks[o.id]) }))
      : chosen.map(o => picks[o.id] > 1 ? `${names.option(o)} ×${picks[o.id]}` : names.option(o)).join(w.sep)
    rows.push({ key: `group-${g.id}`, title: names.option(g), value })
  }
  const note: string[] = []
  let noteTitle = ''
  for (const n of item.notes ?? []) {
    const chosen = n.tags.filter(x => tagIds.includes(x.id)).map(x => names.option(x))
    if (n.free) { noteTitle = names.option(n); note.push(...chosen); continue }
    if (chosen.length) rows.push({ key: `note-${n.id}`, title: names.option(n), value: chosen.join(w.sep) })
  }
  if (typed.trim()) note.push(typed.trim())
  if (note.length) rows.push({ key: 'note', title: noteTitle || w.note, value: note.join(w.sep), note: true })
  return ranked(rows)
}

// rowsText writes the rows on one line, for a message or a title:
// "杯型 大杯；加料 珍珠 ×1 ₱15；备注 分两袋装"
export function rowsText(rows: ItemRow[], sep = '；'): string {
  return rows.map(r => `${r.title} ${typeof r.value === 'string' ? r.value
    : r.value.map(a => [a.label, a.amount].filter(Boolean).join(' ')).join('、')}`).join(sep)
}
