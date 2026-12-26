// Which helper a page has (docs/HELPER_DESIGN.md §5), for App.vue to know
// whether to load it at all: nothing else comes in with this file.
export type Side = 'customer' | 'merchant' | 'hq' | 'work' | 'admin'

// sideOf: the helper of a page, '' where there is none (§5): the kitchen's
// screen, the queue screen, printing, the theme editor, the developers' pages
// and the sign-in pages (the back office's and the platform's). The
// platform's back office has its own from the fourth batch (Q4).
export function sideOf(path: string): Side | '' {
  if (path === '/kitchen' || path === '/screen' || path.startsWith('/run-print/') || path.startsWith('/ticket/') ||
    path.startsWith('/merchant/templates/edit/') || path.startsWith('/developers') || path === '/admin/login' ||
    path === '/login' || path.startsWith('/login/') || path === '/signup') return ''
  if (path === '/merchant' || path.startsWith('/merchant/')) return 'merchant'
  if (path === '/hq' || path.startsWith('/hq/')) return 'hq'
  if (path === '/work' || path.startsWith('/work/')) return 'work'
  if (path === '/admin' || path.startsWith('/admin/')) return 'admin'
  return 'customer'
}

// the five desks where people work fast take the top bar's "?" instead of
// the floating button (ZS8)
export const DESKS = ['/merchant/order/dine', '/merchant/order/delivery', '/merchant/order/platform', '/merchant/queue', '/merchant/dispatch']
export const isDesk = (path: string) => DESKS.some(d => path === d || path.startsWith(d + '/'))

