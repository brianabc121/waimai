// A message's menu, quoting, reactions and recalling on the pages of the
// conversations this system keeps itself: with a rider, second-hand and job
// ones, the groups (docs/IM_UX_DESIGN.md §6.6–§6.9). The store's chat and
// support (ChatPane) do the same with the chat engine's messages.
import { onBeforeUnmount, ref, type Ref } from 'vue'
import type { MsgReact } from '../chat'
import { t } from '../i18n'
import { usePress } from './press'
import './msgs'

export interface ActOptions<M> {
  // what the menu offers for a message
  canReact: (m: M) => boolean
  canQuote: (m: M) => boolean
  canRecall: (m: M) => boolean
  copyText: (m: M) => string
  // the pictures sent together with it, recalled together (§6.10); itself alone by default
  album?: (m: M) => M[]
  // a reaction shows at once: apply changes the message and gives back how to undo it
  apply: (m: M, emoji: string) => () => void
  react: (m: M, emoji: string) => Promise<unknown>
  recall: (m: M) => Promise<unknown>
  // after a recall: what the page does (keeps the words for "重新编辑", marks it)
  recalled?: (m: M) => void
  // after quoting starts: the page puts the cursor in the box
  quoted?: (m: M) => void
}

export function useMsgActions<M>(o: ActOptions<M>) {
  const menu = ref(null) as Ref<{ m: M; all: M[]; at: DOMRect } | null>
  const quoting = ref(null) as Ref<M | null>
  // a line that goes away by itself: what went wrong, or "copied"
  const toast = ref('')
  let toastTimer = 0
  function say(text: string) { toast.value = text; clearTimeout(toastTimer); toastTimer = window.setTimeout(() => { toast.value = '' }, 2200) }
  onBeforeUnmount(() => clearTimeout(toastTimer))

  const hasMenu = (m: M) => o.canReact(m) || o.canQuote(m) || o.canRecall(m) || !!o.copyText(m)
  function open(m: M, at: DOMRect) { if (hasMenu(m)) menu.value = { m, all: o.album?.(m) ?? [m], at } }
  // the "⌄" beside a bubble: the menu at the message it belongs to
  function openAt(e: Event, m: M) {
    const el = (e.currentTarget as HTMLElement).closest('[data-mid], [data-seq]') as HTMLElement | null
    if (el) open(m, el.getBoundingClientRect())
  }
  function quote(m: M) {
    menu.value = null
    if (!o.canQuote(m)) return
    quoting.value = m
    o.quoted?.(m)
  }
  const press = usePress<M>(open, quote)
  async function react(m: M, emoji: string) {
    menu.value = null
    if (!o.canReact(m)) return
    const undo = o.apply(m, emoji)
    try { await o.react(m, emoji) } catch (e) { undo(); say((e as Error).message) }
  }
  async function recall(ms: M[]) {
    menu.value = null
    for (const m of ms.filter(o.canRecall)) {
      try {
        await o.recall(m)
        if (quoting.value === m) quoting.value = null
        o.recalled?.(m)
      } catch (e) { say((e as Error).message); return }
    }
  }
  async function copy(m: M) {
    menu.value = null
    await copyText(o.copyText(m))
    say(t('ix.a_copied'))
  }
  return { menu, quoting, toast, say, hasMenu, open, openAt, quote, press, react, recall, copy }
}

// copyText puts words on the clipboard, the old way where the new one is refused.
export async function copyText(text: string) {
  try { await navigator.clipboard.writeText(text); return } catch { /* below */ }
  const ta = document.createElement('textarea')
  ta.value = text; ta.style.position = 'fixed'; ta.style.opacity = '0'
  document.body.appendChild(ta); ta.select()
  try { document.execCommand('copy') } catch { /* nothing more to try */ }
  ta.remove()
}

// sideReacts is a one-to-one conversation's reactions after `side` reacts
// with emoji ("" takes it back): one each side, w being the side.
export function sideReacts(was: { e: string; w: string }[] | undefined, side: string, emoji: string) {
  const out = (was ?? []).filter(r => r.w !== side)
  if (emoji) out.push({ e: emoji, w: side })
  return out.length ? out : undefined
}

// countReacts is a group message's reactions after the reader reacts with
// emoji ("" takes it back): counted, the reader's marked.
export function countReacts(was: MsgReact[] | undefined, emoji: string) {
  let next = (was ?? []).map(r => r.mine ? { ...r, n: r.n - 1, mine: false } : r).filter(r => r.n > 0)
  if (emoji) {
    const x = next.find(r => r.e === emoji)
    next = x ? next.map(r => r === x ? { ...r, n: r.n + 1, mine: true } : r) : [...next, { e: emoji, n: 1, mine: true }]
  }
  return next.length ? next : undefined
}

// useUnsent keeps the words of the messages recalled on this page, for
// "重新编辑" (§6.9): only here, and only for a while.
export function useUnsent() {
  const words = ref<Record<string, string>>({})
  return {
    words,
    keep(id: string | number, text: string) { if (text) words.value = { ...words.value, [id]: text } },
    take(id: string | number): string {
      const text = words.value[id] ?? ''
      const rest = { ...words.value }
      delete rest[id]
      words.value = rest
      return text
    },
  }
}
