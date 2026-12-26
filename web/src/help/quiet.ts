// When the hippo says nothing however long a person stops (docs/HELPER_DESIGN.md
// ZS40): paying, filling in an address, signing in, a video or a call, the
// camera, typing, a dialog. The pages are QUIET (make help-check finds each in
// the router); a part of a page that wants quiet is marked data-help-quiet.

// QUIET: the pages, as the router has them
export const QUIET = [
  '/checkout', '/mall/s/:slug/checkout', '/mall/s/:slug/book', '/book', '/o/:token/append',
  '/login', '/login/forgot', '/signup', '/login/pick', '/account/login',
  '/me/addresses', '/me/close',
]

const quietRes = QUIET.map(p => new RegExp('^' + p.replace(/:[A-Za-z_]\w*/g, '[^/]+') + '/?$'))
export const quietPage = (path: string) => quietRes.some(r => r.test(path))

// pageRe: a page of the router as a tip names it (/o/:token)
export const pageRe = (p: string) => new RegExp('^' + p.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').replace(/:[A-Za-z_]\w*/g, '[^/]+') + '/?$')

// busyNow: what on the page itself keeps it quiet: a box being typed in, a
// video or the camera playing, a part marked data-help-quiet
export function busyNow(doc: Document = document): string {
  const a = doc.activeElement as HTMLElement | null
  if (a && a !== doc.body && (a.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName))) {
    const type = (a as HTMLInputElement).type
    if (a.tagName !== 'INPUT' || !/^(button|submit|checkbox|radio|range|reset|image|file|color)$/.test(type)) return 'typing'
  }
  for (const v of Array.from(doc.querySelectorAll('video'))) {
    if (!v.paused && !v.ended && v.getBoundingClientRect().width > 0) return 'video'
  }
  for (const q of Array.from(doc.querySelectorAll('[data-help-quiet]'))) {
    if ((q as HTMLElement).getBoundingClientRect().width > 0) return 'quiet'
  }
  return ''
}
