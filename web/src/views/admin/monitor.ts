// What the sidebar shows next to the monitoring links. Pages that load the
// same numbers anyway update it, so the badge never lags behind the page.
import { reactive } from 'vue'
import { get } from '../../api'
import type { WorkerStatus } from './types'
import { waiting } from './themeAdmin'

export const monitor = reactive({ failedJobs: 0, supportUnread: 0, newApplications: 0, walletProblems: 0, newStores: 0, aiProblems: 0, community: 0, appeals: 0, communityPaused: false, openAlerts: 0, themesWaiting: 0, feePayWaiting: 0, heatWaiting: 0, followWaiting: 0, tgTopups: 0, tgRefunds: 0, tgcTopups: 0, tgcRefunds: 0 })

// loadNewApplications counts the applications to join nobody has contacted
// yet (most come from the company website), for the "Customers" link.
export async function loadNewApplications() {
  monitor.newApplications = (await get<{ new: number }>('/admin/applications?status=pending&page_size=1')).new
}

// loadNewStores counts the new stores waiting for the platform: a warning
// sign to look at or a request to open (docs/MERCHANT_SIGNUP_DESIGN.md §9.2).
export async function loadNewStores() {
  monitor.newStores = (await get<{ counts: Record<string, number> }>('/admin/new-stores?page_size=1')).counts.todo ?? 0
}

// loadSupportUnread keeps the number on "platform support" current.
export async function loadSupportUnread() {
  monitor.supportUnread = (await get<{ unread: number }>('/admin/support/unread')).unread
}

// loadWalletCheck keeps the number of balance-book problems on "Ledger":
// anything but 0 means the books need looking at now.
export async function loadWalletCheck() {
  const r = await get<{ last: { problems: string[] | null } | null }>('/admin/wallet-check')
  monitor.walletProblems = r.last?.problems?.length ?? 0
}

// loadAIProblems counts what the relay pool needs an administrator for:
// keys it turned off, models in use that no line serves.
export async function loadAIProblems() {
  monitor.aiProblems = (await get<{ problems: number }>('/admin/ai/relays/alerts')).problems
}

// loadOpenAlerts counts the open API's alerts nobody clicked 知道了 on
// (docs/OPEN_API_DESIGN.md §9.5): the red dot on 开放平台 → 调用监控.
export async function loadOpenAlerts() {
  monitor.openAlerts = (await get<{ unread: number }>('/admin/open-api/alerts/unread')).unread
}

// loadCommunity counts what waits in the community's queue: hidden by
// reports or held before going out (docs/FEED_PLAZA_DESIGN.md §11.7), and appeals.
export async function loadCommunity() {
  const c = (await get<{ counts: Record<string, number> }>('/admin/community/queue?page_size=1')).counts
  monitor.community = (c.p1 ?? 0) + (c.p2 ?? 0)
  // hot posts that wait for the platform before they are read further away
  // (docs/PLAZA_HEAT_DESIGN.md §9.4)
  monitor.heatWaiting = c.heat_wait ?? 0
  // accounts whose followers look made up, and those reported for following
  // to pester (docs/FOLLOW_DESIGN.md §15)
  monitor.followWaiting = c.follow_wait ?? 0
  monitor.appeals = c.appeals ?? 0
  // the platform's switch (§12.5): while it is on every page says so
  monitor.communityPaused = (await get<{ paused?: boolean }>('/admin/community/settings')).paused ?? false
}

export async function loadWorkerStatus(): Promise<WorkerStatus> {
  const s = await get<WorkerStatus>('/admin/worker')
  monitor.failedJobs = s.queue.failed + s.faults.length
  return s
}

// poll calls fn now and then every `seconds`, skipping turns while the tab is
// hidden and catching up as soon as it is shown again. Returns the stop function.
export function poll(fn: () => unknown, seconds: number): () => void {
  const run = () => { if (!document.hidden) void fn() }
  const timer = window.setInterval(run, seconds * 1000)
  document.addEventListener('visibilitychange', run)
  run()
  return () => { window.clearInterval(timer); document.removeEventListener('visibilitychange', run) }
}

// loadThemesWaiting counts the templates whose version in this build waits
// for the platform's review and the watch's alerts not yet read
// (docs/STORE_THEME_DESIGN.md §17.11, §17.13): the number on 店铺模板 › 模板审核.
export async function loadThemesWaiting() {
  const r = await get<{ themes: { review: string; dev?: boolean; state: string }[]; alerts: { read_at: string | null }[] }>('/admin/themes')
  monitor.themesWaiting = waiting(r.themes, r.alerts)
}

// loadFeePayWaiting counts the payments of platform fees that merchants
// sent in and nobody has decided yet (docs/PLATFORM_FEE_DESIGN.md §4.7).
export async function loadFeePayWaiting() {
  monitor.feePayWaiting = (await get<{ waiting: number }>('/admin/fees/payments?status=submitted')).waiting
}

// loadTgWaiting counts the top-ups of 推广金 merchants sent in that nobody
// has confirmed yet, and the requests to be paid back nobody has sent yet
// (docs/MALL_ADS_DESIGN.md §12); the same of the people's 个人推广金
// (docs/LISTING_ADS_DESIGN.md TG94, TG95).
// Each number by itself: one that cannot be read keeps back no other
// (review bea0966 F06…F11a-18).
export async function loadTgWaiting() {
  const one = (path: string, put: (n: number) => void) => get<{ waiting: number }>(path).then(r => put(r.waiting))
  const all = await Promise.allSettled([
    one('/admin/tg/topups?status=submitted', n => { monitor.tgTopups = n }), one('/admin/tg/refunds?status=asked', n => { monitor.tgRefunds = n }),
    one('/admin/tgc/topups?status=submitted', n => { monitor.tgcTopups = n }), one('/admin/tgc/refunds?status=asked', n => { monitor.tgcRefunds = n }),
  ])
  for (const r of all) if (r.status === 'rejected') throw r.reason
}
