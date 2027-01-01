// A list read a page at a time (review bea0966 F25a-15, F25a-16): the next
// page goes on with what the list on the screen was asked with, not with
// what the filters say by now; one reading at a time, so a second press adds
// no page twice; and an answer that comes after a newer question is dropped,
// so the list is always the one picked last.
// No other module of ours (tests/pager.test.mjs).
import { ref, type Ref } from 'vue'

export interface Pager<L> { list: Ref<L | null>; busy: Ref<boolean>; load: (more?: boolean) => Promise<boolean> }

export function pager<Q, L extends { more: boolean }, B extends string | number = number>(o: {
  // what the filters ask for now; null: they do not say it right (the page says so), and nothing is read
  ask: () => Q | null
  // the page after `before` (0 or '': the first)
  read: (q: Q, before: B | 0) => Promise<L>
  // where the next page goes on from
  last: (l: L) => B | undefined
  join: (sofar: L, next: L) => L
  failed: (e: unknown) => void
}): Pager<L> {
  const list = ref(null) as Ref<L | null>, busy = ref(false)
  let asked: Q | null = null, seq = 0
  // true once this reading is what the list shows
  async function load(more = false): Promise<boolean> {
    const had = list.value
    if (more && (busy.value || !had || asked === null)) return false
    const q = more ? asked : o.ask()
    if (q === null) return false
    // every row dealt with and taken off the list leaves none to go on from:
    // what is left is then the first page, asked as the list was (review
    // 1184f67 F25a-3)
    const before = more && had ? o.last(had) ?? 0 : 0
    const mine = ++seq, fresh = () => mine === seq
    busy.value = true
    try {
      const l = await o.read(q, before)
      if (!fresh()) return false
      asked = q
      list.value = more && had && before ? o.join(had, l) : l
      return true
    } catch (e) {
      if (fresh()) o.failed(e)
      return false
    } finally { if (fresh()) busy.value = false }
  }
  return { list, busy, load }
}

// numberIn reads the number of a merchant, a person or a plan as somebody
// types or copies it, "12" or "#12": 0 when nothing is written, null when it
// is no such number (so a list is not read as if nothing was asked).
export function numberIn(s: string): number | null {
  const v = s.trim().replace(/^#\s*/, '')
  if (!s.trim()) return 0
  return /^\d{1,15}$/.test(v) && Number(v) > 0 ? Number(v) : null
}
