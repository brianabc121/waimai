// The mall or a store's own page (docs/ORDER_TYPES_DESIGN.md §5). One build
// serves both: the server tells from the address which one this is. On a
// store's own page (67891.abcfood.com, or the merchant's domain) the customer
// sees that store only, with no way into the mall or to other stores.
import { reactive } from 'vue'
import { get } from './api'
import { extend } from './i18n'

extend({
  'site.order': ['点餐', 'Order'],
  'sl.title': ['店铺链接', 'Store link'],
  'site.powered': ['由河马点餐系统提供', 'Powered by Hippo Order'],
})

export interface SiteStore { slug: string; store_no: number; name: string; name_en: string }
// noindex: the whole site keeps out of search engines (a test site)
export interface SiteInfo { mode: 'mall' | 'web'; store?: SiteStore; store_domain: string; noindex?: boolean }

export const site = reactive<SiteInfo>({ mode: 'mall', store_domain: '' })

// loadSite asks once, before the first page: a failure leaves the mall. A
// page the server filled in carries the answer already (docs/SEO_DESIGN.md
// §6.2), which saves a round trip before the first screen.
export async function loadSite() {
  const boot = bootData()
  if (boot?.site?.mode) { Object.assign(site, boot.site); return }
  try { Object.assign(site, await get<SiteInfo>('/site')) } catch { /* the mall */ }
}

function bootData(): { site?: SiteInfo } | null {
  try { return JSON.parse(document.getElementById('boot')?.textContent || 'null') } catch { return null }
}

export const ownSite = () => site.mode === 'web' && !!site.store
export const ownSlug = () => site.store?.slug ?? ''

// The store page and its checkout: the root of the store's own page, or the
// store inside the mall.
export const storePath = (slug: string) => ownSite() ? '/' : `/mall/s/${slug}`
export const checkoutPath = (slug: string) => ownSite() ? '/checkout' : `/mall/s/${slug}/checkout`
export const offersPath = (slug: string) => ownSite() ? '/offers' : `/mall/s/${slug}/offers`
// booking a service at the store (docs/BOOKING_DESIGN.md §7.1)
export const bookPath = (slug: string) => ownSite() ? '/book' : `/mall/s/${slug}/book`

// storeURL is the address a merchant shares: the store's own page. On a
// development machine without the platform's domain, <no>.localhost works in
// the browser; otherwise the old link, which leads to the store in the mall.
export function storeURL(b: { store_no?: number; slug: string }): string {
  if (b.store_no && site.store_domain) return `https://${b.store_no}.${site.store_domain}`
  if (b.store_no && /^(localhost|127\.0\.0\.1)$/.test(location.hostname)) {
    return `${location.protocol}//${b.store_no}.localhost${location.port ? ':' + location.port : ''}`
  }
  return `${location.origin}/s/${b.slug}`
}

// the store's page that opens with 发起拼单: its 拼单码 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31)
export function storeStartURL(b: { store_no?: number; slug: string }, code: string): string {
  const u = storeURL(b)
  return `${u}${/^https?:\/\/[^/]+$/.test(u) ? '/' : ''}?start=${code}`
}

// The customer's pages of the platform rather than of one store, which a
// store's own page does not have. Its messages keep to the store and the
// platform's support (docs/IM_UX_DESIGN.md §5.9).
// The plaza and people's pages are the platform's too (docs/FEED_PLAZA_DESIGN.md §7.1).
// The events channel too; an event by itself (/events/ABCD2345) opens, as a
// store's own events are linked from its posts (review d70f746 F12-14).
const mallOnly = /^\/(mall(\/|$)|s\/|plaza(\/|$)|news(\/|$)|events(\/?$|\/new$|\/[a-z]{2}\/)|u\/|me\/(favorites|wallet|support|reviews|apply|about|feedback|help|privacy|blocks|news|level|events)(\/|$))/
export function ownSiteRedirect(path: string): string | null {
  if (!ownSite()) return null
  if (path === '/checkout' || path === '/me/support/chat') return null
  if (mallOnly.test(path)) return '/'
  // the riders of the store's orders are there too
  if (path.startsWith('/chat/') && path !== `/chat/${ownSlug()}` && !path.startsWith('/chat/rider/')) return '/'
  // the jobs channel is the mall's; a store's own page shows its own jobs (docs/SECONDHAND_JOBS_DESIGN.md §5.4)
  if (path === '/jobs') return '/'
  // and so are its cities' pages (docs/SEO_DESIGN.md §8.9)
  if (/^\/jobs\/[a-z]{2}\//.test(path)) return '/'
  // the second-hand channel is the mall's too: never on a store's own site
  if (path === '/market' || path.startsWith('/market/') || path === '/me/listings' || path.startsWith('/me/deals/')) return '/'
  return null
}
export const onOwnSite = (path: string) => !ownSite() || ownSiteRedirect(path) === null
