// The customers on Telegram among a store's messages (docs/TELEGRAM_DESIGN.md
// §7, mockup 07): their list, beside the store's own conversations. Read by
// itself: it is short, and a store without a bot asks for nothing but the
// first look.
import { computed, ref } from 'vue'
import { readTele, teleBase, teleChats, markTele, type TeleChat } from '../../telegram'
import { openTurns } from '../../retry'

export type TeleState = '' | 'none' | 'has' | 'bad_token' | 'stopped'

export function useTeleDesk(bid: number) {
  const base = teleBase(bid)
  const list = ref<TeleChat[]>([]), state = ref<TeleState>('')
  const turns = openTurns()
  async function load() {
    const mine = turns.refresh()
    const r = await teleChats(base)
    if (mine()) { list.value = r.chats; state.value = r.state ?? '' }
  }
  const isUnread = (g: TeleChat) => g.unread > 0 || !!g.marked
  const unread = computed(() => list.value.reduce((n, g) => n + (g.unread || (g.marked ? 1 : 0)), 0))
  // in use: the tab of their own shows
  const on = computed(() => list.value.length > 0 || (state.value !== '' && state.value !== 'none'))
  function shown(q: string, unreadOnly: boolean): TeleChat[] {
    const w = q.trim().toLowerCase().replace(/^@/, '')
    return list.value.filter(g => (!unreadOnly || isUnread(g)) && (!w || [g.name, g.tg_name, g.username ?? '', g.linked_name ?? ''].some(s => s.toLowerCase().includes(w))))
  }
  async function mark(g: TeleChat) { await (isUnread(g) ? readTele(base, g.id) : markTele(base, g.id)); await load() }
  async function readAll(): Promise<number> {
    const all = list.value.filter(isUnread)
    for (const g of all) await readTele(base, g.id)
    if (all.length) await load()
    return all.length
  }
  return { base, list, state, on, unread, isUnread, shown, load, mark, readAll }
}

// merge puts them into the store's list by the time of the last message, the
// store's own rows staying in the order the server gave them
export interface DeskLine<C> { key: string; c?: C; g?: TeleChat }
export function deskLines<C extends { id: number; last_at: string }>(ours: C[], theirs: TeleChat[]): DeskLine<C>[] {
  const out: DeskLine<C>[] = []
  let i = 0
  const at = (s?: string | null) => Date.parse(s ?? '') || 0
  for (const c of ours) {
    while (i < theirs.length && at(theirs[i].last_at) > at(c.last_at)) out.push({ key: 't' + theirs[i].id, g: theirs[i++] })
    out.push({ key: 'c' + c.id, c })
  }
  while (i < theirs.length) out.push({ key: 't' + theirs[i].id, g: theirs[i++] })
  return out
}
