// The numbers in the back office's menu (docs/PERFORMANCE_DESIGN.md P15):
// one timer, one request for those that are due. In a tab nobody sees nothing
// is asked; back in view, all of them at once.
import { onBeforeUnmount, onMounted } from 'vue'
import { api } from './api'
import type { AssistNeeds } from './chat'
import type { FeeState } from './feeBar'
import { hereAs } from './presence'

export interface Badges {
  chat?: { unread: number; support_unread: number; needs?: AssistNeeds | null }
  groups?: { unread: number; ats: number }
  checklists?: { overdue: number; unseen: number }
  requests?: number
  mine?: { any: boolean; left: number; late: number }
  comments?: number
  meetups?: number
  hires?: number
  yp?: number
  // 房源 (docs/HOMES_DESIGN.md FY53)
  homes?: { unread: number; ending: number; pending: number }
  // the platform's fees, for the bar over the pages: how they stand, or for
  // those who do not see the bills whether the merchant can only look
  fees?: { state?: FeeState; locked?: boolean }
}
export type BadgePart = keyof Badges

// how old each may get, in turns of the timer
const TURN = 20000
const TURNS: Record<BadgePart, number> = { chat: 1, groups: 3, checklists: 3, requests: 3, mine: 3, comments: 6, meetups: 6, hires: 6, yp: 6, homes: 6, fees: 2 }
// and the same request says every so many turns that the person is here
// (presence.ts): well within the server's minute and a half
const HERE = 2

// useBadges asks the store's numbers for as long as the component is there.
// `wants` are the ones this person may see now; `show` gets what came. The
// answer is a function that asks some of them now.
export function useBadges(store: () => number | null | undefined, wants: () => BadgePart[], show: (b: Badges) => void) {
  let turn = 0, n = 0, timer = 0
  const shown: Partial<Record<BadgePart, number>> = {}
  async function ask(parts?: BadgePart[], here = !parts) {
    const bid = store()
    if (!bid || document.visibilityState !== 'visible') return
    const mine = wants().filter(p => !parts || parts.includes(p))
    if (!mine.length) return
    const no = ++n
    const got = await api<Badges>('GET', `/merchant/branches/${bid}/badges?parts=${mine.join(',')}`, undefined, here ? hereAs(`/merchant/branches/${bid}/presence`) : {}).catch(() => null)
    if (!got || store() !== bid) return
    // an answer that took long does not go over a newer one
    for (const p of mine) {
      if ((shown[p] ?? 0) > no) delete got[p]
      else if (p in got) shown[p] = no
    }
    show(got)
  }
  const tick = () => { turn++; void ask((Object.keys(TURNS) as BadgePart[]).filter(p => turn % TURNS[p] === 0), turn % HERE === 0) }
  const back = () => { if (document.visibilityState === 'visible') void ask() }
  onMounted(() => { void ask(); timer = window.setInterval(tick, TURN); document.addEventListener('visibilitychange', back) })
  onBeforeUnmount(() => { window.clearInterval(timer); document.removeEventListener('visibilitychange', back) })
  return (...parts: BadgePart[]) => ask(parts)
}
