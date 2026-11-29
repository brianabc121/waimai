// A store getting ready takes no orders, except through its owner's link to
// try ordering (docs/MERCHANT_SIGNUP_DESIGN.md §6.1, §7.5): the store's page
// with ?try=<token>. The token is kept for the tab, so that the cart and the
// checkout, which have no ?try= of their own, send it too.
import { site } from './site'

const key = (slug: string) => 'try:' + slug

export function tryToken(slug: string): string {
  const q = new URLSearchParams(location.search).get('try') ?? ''
  try {
    if (q) sessionStorage.setItem(key(slug), q)
    return q || sessionStorage.getItem(key(slug)) || ''
  } catch { return q }
}

// The store's page with the token, for the request that reads it.
export function withTry(slug: string, path: string): string {
  const tk = tryToken(slug)
  return tk ? path + (path.includes('?') ? '&' : '?') + 'try=' + encodeURIComponent(tk) : path
}

// The link the owner scans: the store's own page when the platform has a
// domain for those, otherwise the store in the mall.
export function tryLink(p: { slug: string; store_no?: number; try_token?: string }): string {
  const tail = '?try=' + encodeURIComponent(p.try_token ?? '')
  if (p.store_no && site.store_domain) return `https://${p.store_no}.${site.store_domain}/${tail}`
  return `${location.origin}/mall/s/${p.slug}${tail}`
}
