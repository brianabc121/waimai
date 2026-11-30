// What a page tells search engines (docs/SEO_DESIGN.md). The server puts the
// first page's canonical address and robots tag into index.html, marked
// data-p; once the customer goes on to another page, they are the app's.
import type { Router } from 'vue-router'
import { site } from './site'

// Pages search engines must keep out of: ordering, orders, sign-in, the back
// offices, anything with a token in its address. internal/app/seo.go and
// deploy/nginx.conf have the same list.
const privatePage = /^\/(merchant|admin|kitchen|work|rider|login|signup|account|me|orders|checkout|o|t|q|screen|ipad|chat|g|groups|ticket)(\/|$)|^\/(mall\/)?s\/[^/]+\/checkout|^\/market\/(new|\d+\/edit)(\/|$)|^\/plaza\/(write|edit)(\/|$)/
export const isPrivatePage = (path: string) => privatePage.test(path)

function robots(content: string) {
  let m = document.querySelector<HTMLMetaElement>('meta[name=robots]:not([data-p])')
  if (!content) { m?.remove(); return }
  if (!m) { m = document.createElement('meta'); m.name = 'robots'; document.head.appendChild(m) }
  m.content = content
}

// canonical sets the address search engines should know the page by.
export function canonical(href: string) {
  let l = document.querySelector<HTMLLinkElement>('link[rel=canonical]')
  if (!l) { l = document.createElement('link'); l.rel = 'canonical'; document.head.appendChild(l) }
  l.href = href
}

export function watchPages(router: Router) {
  router.afterEach((to, from) => {
    // the server's tags were for the first page
    if (from.matched.length) document.querySelectorAll('[data-p]').forEach(e => e.remove())
    robots(site.noindex || isPrivatePage(to.path) ? 'noindex' : '')
  })
}
