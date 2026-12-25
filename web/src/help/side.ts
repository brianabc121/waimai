// Which helper a page has (docs/HELPER_DESIGN.md §5), for App.vue to know
// whether to load it at all: nothing else comes in with this file.
export type Side = 'customer' | 'merchant' | 'hq' | 'work'

// sideOf: the helper of a page, '' where there is none (§5): the kitchen's
// screen, the queue screen, printing, the theme editor, the platform's back
// office (its helper comes with the fourth batch) and the back office's sign-in.
export function sideOf(path: string): Side | '' {
  if (path === '/kitchen' || path === '/screen' || path.startsWith('/run-print/') || path.startsWith('/ticket/') ||
    path.startsWith('/merchant/templates/edit/') || path.startsWith('/admin') || path.startsWith('/developers') ||
    path === '/login' || path.startsWith('/login/') || path === '/signup') return ''
  if (path === '/merchant' || path.startsWith('/merchant/')) return 'merchant'
  if (path === '/hq' || path.startsWith('/hq/')) return 'hq'
  if (path === '/work' || path.startsWith('/work/')) return 'work'
  return 'customer'
}

// the five desks where people work fast take the top bar's "?" instead of
// the floating button (ZS8)
export const DESKS = ['/merchant/order/dine', '/merchant/order/delivery', '/merchant/order/platform', '/merchant/queue', '/merchant/dispatch']
export const isDesk = (path: string) => DESKS.some(d => path === d || path.startsWith(d + '/'))

