// What an item offers to choose (docs/OPTION_TEMPLATE_DESIGN.md): its option
// groups (its own and those of priced option templates) and its free
// templates, in the item's order, then the item note every item has. Helpers
// to order them, to check a choice, and to name the chosen tags of a line.
// Texts are [zh, en]; the other languages are in locales/*.json.
import { extend, isZh, mn, t } from './i18n'
import type { Item, LineNoteTag, NoteGroup, OptionGroup } from './types'

extend({
  'nt.free': ['不加钱，可以不选', 'No extra charge, all optional'],
  'nt.single': ['单选', 'Pick one'], 'nt.multi': ['可多选', 'Pick any'],
  'nt.choose': ['选口味', 'Choose'],
  'nt.done': ['完成', 'Done'], 'nt.enter_note': ['按回车，把“{s}”记成备注', 'Press Enter to keep "{s}" as a note'],
  'nt.chars': ['{n}/{max}', '{n}/{max}'],
  'nt.portions': ['可选多份', 'More than one allowed'],
  'nt.edit_note': ['写备注', 'Add a note'],
  'nt.mins': ['+{n} 分钟', '+{n} min'],
})

// minsOf says what a choice adds to the time (services), "+15 min", or ''.
export const minsOf = (n?: number) => n ? t('nt.mins', { n }) : ''

// presets are the choices an item has picked to start with (中杯), one each.
export function presets(it: Item): Record<number, number> {
  const out: Record<number, number> = {}
  for (const g of it.groups) {
    const on = g.options.filter(o => o.preset && !o.sold_out)
    for (const o of on.slice(0, g.max_select || on.length)) out[o.id] = 1
  }
  return out
}

// A block of the choice sheet: an option group, a free template, or the
// item note (always last).
export type Block = { kind: 'group'; group: OptionGroup; index: number } | { kind: 'tags'; notes: NoteGroup } | { kind: 'note'; notes: NoteGroup }

export function blocks(it: Item): Block[] {
  const out: (Block & { pos: number })[] = []
  it.groups.forEach((g, index) => out.push({ kind: 'group', group: g, index, pos: g.pos ?? index }))
  for (const n of it.notes ?? []) if (!n.free) out.push({ kind: 'tags', notes: n, pos: n.pos })
  out.sort((a, b) => a.pos - b.pos)
  const note = itemNote(it)
  if (note) out.push({ kind: 'note', notes: note, pos: Number.MAX_SAFE_INTEGER })
  return out
}

// itemNote is the note every item has: tags the store keeps and a box to type in.
export const itemNote = (it: Item | undefined): NoteGroup | undefined => it?.notes?.find(n => n.free)

// hasChoices: the item asks something before it goes in the cart. An item
// with only the item note goes straight in; its note can be written in the cart.
export const hasChoices = (it: Item) => it.groups.length > 0 || (it.notes ?? []).some(n => !n.free && n.tags.length > 0)

// rule says how many of a group or template may be picked.
export function rule(min: number, max: number): string {
  if (min > 0 && min === max) return `${t('required')} · ${t('pick_n', { n: min })}`
  if (min > 0) return max ? `${t('required')} · ${t('up_to_n', { n: max })}` : t('required')
  if (max === 1) return `${t('optional')} · ${t('nt.single')}`
  return max ? `${t('optional')} · ${t('up_to_n', { n: max })}` : `${t('optional')} · ${t('nt.multi')}`
}
export const tagRule = (g: NoteGroup) => rule(g.min_select ?? 0, g.max_select ?? (g.multi ? 0 : 1))

// tagsMissing: a free template customers must choose from, not chosen.
export function tagsMissing(it: Item, chosen: number[]): NoteGroup | null {
  for (const g of it.notes ?? []) {
    const min = g.min_select ?? 0
    if (min > 0 && g.tags.filter(x => chosen.includes(x.id)).length < min) return g
  }
  return null
}

// The chosen tags of an order line, for the customer (their language) or the
// store (the menu's own words).
export function tagNames(tags: LineNoteTag[] | undefined, customer = false): string[] {
  return (tags ?? []).map(x => customer ? (x.name_tr || x.name) : x.name)
}

// noteLine is "少糖 · 去冰 · 珍珠多一点": the tags first, the customer's own words after.
export function noteLine(it: { note?: string; note_tags?: LineNoteTag[] }, customer = false): string {
  return [...tagNames(it.note_tags, customer), it.note?.trim() ?? ''].filter(Boolean).join(' · ')
}

// orderNoteText is an order's note for the store or the customer: the tags
// of the store's notes for the whole order under their titles ("餐具：2 份"),
// then the words typed.
export function orderNoteText(o: { note?: string; note_tags?: LineNoteTag[] }, customer = false): string {
  const rows: { title: string; names: string[] }[] = []
  for (const x of o.note_tags ?? []) {
    const title = customer ? (x.group_tr || x.group) : x.group
    const name = customer ? (x.name_tr || x.name) : x.name
    const r = rows.find(r => r.title === title)
    if (r) r.names.push(name); else rows.push({ title, names: [name] })
  }
  const [colon, comma] = isZh() ? ['：', '、'] : [': ', ', ']
  return [...rows.map(r => (r.title ? r.title + colon : '') + r.names.join(comma)), o.note?.trim() ?? ''].filter(Boolean).join(' · ')
}

// A row of a line's extras: a template's title and what was chosen under it;
// note is the item note's row (its tags, then the typed words).
export interface TagRow { title: string; names: string[]; note?: boolean }

// lineTagRows groups an order line's tags under their titles, the item note last.
export function lineTagRows(it: { note?: string; note_tags?: LineNoteTag[] }, customer = false): TagRow[] {
  const rows: TagRow[] = []
  let note: TagRow | null = null
  for (const x of it.note_tags ?? []) {
    const title = customer ? (x.group_tr || x.group) : x.group
    const name = customer ? (x.name_tr || x.name) : x.name
    if (x.note) { note ??= { title, names: [], note: true }; note.names.push(name); continue }
    const r = rows.find(r => r.title === title && !r.note)
    if (r) r.names.push(name); else rows.push({ title, names: [name] })
  }
  const typed = it.note?.trim()
  if (typed) { note ??= { title: '', names: [], note: true }; note.names.push(typed) }
  if (note) rows.push(note)
  return rows
}

// cartTagRows does the same for a cart line, from the item as it is on the menu now.
export function cartTagRows(item: Item | undefined, ids: number[] | undefined, typed = ''): TagRow[] {
  const rows: TagRow[] = []
  for (const g of item?.notes ?? []) {
    const names = g.tags.filter(x => ids?.includes(x.id)).map(x => mn(x))
    if (g.free) {
      if (typed.trim()) names.push(typed.trim())
      if (names.length) rows.push({ title: mn(g), names, note: true })
    } else if (names.length) rows.push({ title: mn(g), names })
  }
  if (!item?.notes?.some(g => g.free) && typed.trim()) rows.push({ title: '', names: [typed.trim()], note: true })
  return rows
}

// cartTags names the tags of a cart line, flat.
export function cartTags(item: Item | undefined, ids: number[] | undefined): string[] {
  return cartTagChips(item, ids).map(x => x.name)
}

// cartTagChips is cartTags with each tag's id, in the store's order: a chip's
// ✕ drops its own tag, not the one picked at that place (review 5b80f72 F02-2).
export function cartTagChips(item: Item | undefined, ids: number[] | undefined): { id: number; name: string }[] {
  if (!item || !ids?.length) return []
  const out: { id: number; name: string }[] = []
  for (const g of item.notes ?? []) for (const x of g.tags) if (ids.includes(x.id)) out.push({ id: x.id, name: mn(x) })
  return out
}

// toggleTag picks or drops a tag; in a pick-one group it replaces the other,
// and a group with a limit takes no more than it.
export function toggleTag(chosen: number[], g: NoteGroup, id: number): number[] {
  if (chosen.includes(id)) return chosen.filter(x => x !== id)
  const mine = chosen.filter(x => g.tags.some(t => t.id === x))
  if (!g.multi) return [...chosen.filter(x => !mine.includes(x)), id]
  if (g.max_select && mine.length >= g.max_select) return chosen
  return [...chosen, id]
}

// notePlaceholder is the hint in the item note's box.
export const notePlaceholder = (n: NoteGroup | undefined) => n ? (n.placeholder_tr || n.placeholder || t('note_ph')) : t('note_ph')
