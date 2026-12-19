// The customers' app on the home screen (docs/IM_UX_DESIGN.md §7.1–7.3):
// the "add to home screen" file for the page in view (河马点餐 on the mall,
// the store itself on its own page; the workbench keeps its own), the
// browser's offer to install, the three steps an iPhone needs instead, and
// the number on the icon.
import { reactive, watch } from 'vue'
import type { Router } from 'vue-router'
import { extend, locale } from './i18n'
import { inboxCount } from './inboxBadge'
import { ding } from './im/prefs'
import { me } from './views/me/me'
import { customer, loadCustomer } from './customer'
import { dropHere, keepHere } from './presence'

extend({
  'hg.app': ['河马点餐', 'Hippo Order'],
  'hi.install': ['安装', 'Install'], 'hi.how': ['怎么做', 'How'],
})

export const home = reactive({
  canInstall: false, // the browser offered to install (Android and computers)
  standalone: false, // opened from the home screen
  ios: false, // an iPhone or iPad: only "share → add to home screen"
  guide: false, // the three steps are on screen
})

const nav = navigator as Navigator & { standalone?: boolean; setAppBadge?: (n?: number) => Promise<void>; clearAppBadge?: () => Promise<void> }
home.standalone = nav.standalone === true || matchMedia('(display-mode: standalone)').matches
home.ios = /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)

// staff pages are not the customers' app
const staffPath = (p: string) => /^\/(merchant|admin|work|screen|rider|kitchen|ipad|login|signup|account)(\/|$)/.test(p)
let customerArea = !staffPath(location.pathname)

interface PromptEvent extends Event { prompt: () => Promise<void>; userChoice: Promise<{ outcome: string }> }
let offer: PromptEvent | null = null
window.addEventListener('beforeinstallprompt', e => {
  if (!customerArea) return // the workbench keeps the browser's own offer
  e.preventDefault()
  offer = e as PromptEvent
  home.canInstall = true
})
window.addEventListener('appinstalled', () => { offer = null; home.canInstall = false })

// install shows the browser's own question; false when it cannot be asked
export async function install(): Promise<boolean> {
  if (!offer) return false
  const o = offer
  offer = null; home.canInstall = false
  try { await o.prompt(); return (await o.userChoice).outcome === 'accepted' } catch { return false }
}

// ---- the iPhone's three steps ----
const GUIDE = 'ix-home-guide'
// afterSend: a customer's first message on an iPhone browser brings the
// steps once (§7.1); the message settings can bring them any time
export function afterSend() {
  if (!home.ios || home.standalone) return
  try { if (localStorage.getItem(GUIDE)) return; localStorage.setItem(GUIDE, '1') } catch { return }
  home.guide = true
}
export function showGuide() { home.guide = true }

// ---- the file, the icon and the colour for the page in view ----
function link(rel: string): HTMLLinkElement {
  let l = document.head.querySelector<HTMLLinkElement>(`link[rel="${rel}"]`)
  if (!l) { l = document.createElement('link'); l.rel = rel; document.head.appendChild(l) }
  return l
}
function meta(name: string, content: string) {
  let m = document.head.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)
  if (!m) { m = document.createElement('meta'); m.name = name; document.head.appendChild(m) }
  if (m.content !== content) m.content = content
}
let touchFor = ''
async function touchIcon(href: string) {
  if (touchFor === href) return
  touchFor = href
  try {
    const m = await (await fetch(href)).json() as { short_name?: string; icons?: { src: string }[] }
    if (m.icons?.[0]) link('apple-touch-icon').href = m.icons[0].src
    if (m.short_name) meta('apple-mobile-web-app-title', m.short_name)
  } catch { /* the browser's default icon */ }
}
function forPage(path: string) {
  customerArea = !staffPath(path)
  if (!customerArea) {
    // the workbench adds its own file (views/work/push.ts); the back office has none.
    // Come from a customer page, the customers' file is taken off the workbench
    // too: it must not install as the customers' app (review 58fcf7d L9)
    const l = document.head.querySelector<HTMLLinkElement>('link[rel="manifest"]')
    if (l && (!path.startsWith('/work') || l.getAttribute('href')?.startsWith('/api/v1/manifest'))) l.remove()
    meta('theme-color', '#d9480f')
    return
  }
  // a manifest is fetched without cookies: the language goes in the address
  const href = `/api/v1/manifest?lang=${encodeURIComponent(locale.value)}`
  const l = link('manifest')
  if (l.getAttribute('href') !== href) l.setAttribute('href', href)
  meta('theme-color', '#a02c20')
  meta('apple-mobile-web-app-capable', 'yes')
  meta('mobile-web-app-capable', 'yes')
  void touchIcon(href)
  // opening without signal needs the page kept on the device (public/sw.js)
  if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js').catch(() => {})
}

// ---- the number on the icon (§7.3) ----
function badge(n: number) {
  try {
    if (n > 0) void nav.setAppBadge?.(n)?.catch(() => {})
    else void nav.clearAppBadge?.()?.catch(() => {})
  } catch { /* not every browser has it */ }
}

// 在线 (docs/IM_UX_DESIGN.md §6.18): a signed-in customer on the customers'
// pages says they are here; the back office and the workbench say it for
// their people themselves (StaffLayout, WorkView, AdminLayout).
const HERE = '/customer/presence'
function customerHere() {
  if (customerArea && customer.verified) keepHere(HERE)
  else dropHere(HERE)
}

export function setupHomeApp(router: Router) {
  router.afterEach(to => { forPage(to.path); customerHere() })
  watch(() => customer.verified, customerHere)
  void router.isReady().then(() => { customerHere(); if (customerArea) void loadCustomer() })
  // it loads beside the entry script: the first page may be there already
  void router.isReady().then(() => forPage(router.currentRoute.value.path))
  watch(locale, () => { if (customerArea) forPage(router.currentRoute.value.path) })
  watch([inboxCount, () => me.profile?.id], ([n, id], [was, wasId]) => {
    if (!customerArea) return
    badge(id ? n : 0)
    // a new unread conversation while the page is open (§7.5); not the
    // number read at sign-in or on the first visit
    if (id && id === wasId && n > was) ding()
  })
}
