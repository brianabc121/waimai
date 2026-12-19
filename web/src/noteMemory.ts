// 常用备注 (docs/NOTE_MEMORY_DESIGN.md): the phrases one person wrote by hand
// before, as the server keeps them (GET /merchant/note-memory), and which of
// them a note shows: for an item note this item's first, then the others';
// the store's own tags never; at the dine-in desk the store's 常写的 fill up
// what is left. Pure, for web/tests/notememory.test.mjs.

export type MemField = 'item' | 'round' | 'table' | 'order' | 'inner'

export interface MemRow {
  text: string
  item_id?: number
  uses: number
  score: number
  last_at: string
}

// NoteMemory is the server's answer: each note's phrases, the most written
// lately first.
export interface NoteMemory {
  item: MemRow[]
  round?: MemRow[]
  table?: MemRow[]
  order: MemRow[]
  inner?: MemRow[]
  // a customer's 记住我写的备注 (Q10); staff have none
  remember?: boolean
}

// How many a note shows (§5); the rest are in 管理.
export const MEM_LIMIT: Record<MemField, number> = { item: 6, order: 8, inner: 6, round: 4, table: 4 }

// memShown are the phrases a note shows: for an item note those written on
// this item first, then those written on other items; none of the store's
// tags (skip), each once, limit at most.
export function memShown(mem: NoteMemory | null | undefined, field: MemField, opts: { itemId?: number; skip?: string[]; limit?: number } = {}): string[] {
  const rows = mem?.[field] ?? []
  const skip = new Set((opts.skip ?? []).map(s => s.trim()))
  const limit = opts.limit ?? MEM_LIMIT[field]
  const ordered = field === 'item' && opts.itemId
    ? [...rows.filter(r => r.item_id === opts.itemId), ...rows.filter(r => r.item_id !== opts.itemId)]
    : rows
  const out: string[] = []
  for (const r of ordered) {
    if (out.length >= limit) break
    if (!skip.has(r.text) && !out.includes(r.text)) out.push(r.text)
  }
  return out
}

// storeFill are the store's 常写的 that fill the row up to limit after the
// person's own (Q2): none already among them or the store's tags.
export function storeFill(mine: string[], store: string[], limit: number, skip: string[] = []): string[] {
  const no = new Set([...mine, ...skip.map(s => s.trim())])
  const out: string[] = []
  for (const s of store) {
    if (mine.length + out.length >= limit) break
    if (!no.has(s) && !out.includes(s)) out.push(s)
  }
  return out
}

// MemLine is one phrase in 管理: how often and when it was last written.
export interface MemLine { field: MemField; text: string; uses: number; last_at: string }

// MemSection is one group in 管理: a note (an item note split into this
// item's and the other items' when one is open).
export interface MemSection { key: 'item_this' | 'item_other' | MemField; field: MemField; lines: MemLine[] }

// memSections are a person's phrases by note for 管理, in the order of
// fields. An item note's phrase written on several items is one line, its
// uses added up and its latest day kept.
export function memSections(mem: NoteMemory | null | undefined, fields: MemField[], itemId?: number): MemSection[] {
  const out: MemSection[] = []
  const merge = (rows: MemRow[], field: MemField, skip = new Set<string>()): MemLine[] => {
    const by = new Map<string, MemLine>()
    for (const r of rows) {
      if (skip.has(r.text)) continue
      const x = by.get(r.text)
      if (!x) by.set(r.text, { field, text: r.text, uses: r.uses, last_at: r.last_at })
      else {
        x.uses += r.uses
        if (r.last_at > x.last_at) x.last_at = r.last_at
      }
    }
    return [...by.values()]
  }
  for (const f of fields) {
    const rows = mem?.[f] ?? []
    if (f === 'item' && itemId) {
      const mine = merge(rows.filter(r => r.item_id === itemId), f)
      const other = merge(rows.filter(r => r.item_id !== itemId), f, new Set(mine.map(l => l.text)))
      if (mine.length) out.push({ key: 'item_this', field: f, lines: mine })
      if (other.length) out.push({ key: 'item_other', field: f, lines: other })
    } else {
      const lines = merge(rows, f)
      if (lines.length) out.push({ key: f, field: f, lines })
    }
  }
  return out
}

// forgetLocal takes a phrase out of one note at once, before the server
// answers (an item note's phrase goes for every item, as on the server).
export function forgetLocal(mem: NoteMemory, field: MemField, text: string): NoteMemory {
  const rows = mem[field]
  return rows ? { ...mem, [field]: rows.filter(r => r.text !== text) } : mem
}
