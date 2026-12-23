// A reminder pressed while a page of the app is open: the service worker
// (public/sw.js, notificationclick) asks the page to go to the reminder's
// place by its own router, and the page answers that it will. Nothing is
// loaded again that way: a call in the workbench goes on, and a page with a
// form half written asks before it is left, as with any link. Before, the
// worker sent the window to the address itself, a whole new page (review
// 21f1e0c X1-1). A page that does not answer (a build before this one) is
// still sent on by the worker.
// No imports: the unit tests load it by itself.

interface GoRouter { push(to: string): unknown }
interface GoMessage { data: unknown; ports: readonly { postMessage(m: unknown): void }[] }
interface GoSource { addEventListener(type: 'message', fn: (e: GoMessage) => void): void }

// placeOf is the place a worker's message asks for: a path of this site
// ("/work?tab=me", never another site's address), '' for anything else
export function placeOf(data: unknown): string {
  const d = data as { type?: unknown; to?: unknown } | null
  if (!d || d.type !== 'hm-go' || typeof d.to !== 'string') return ''
  return d.to.startsWith('/') && !d.to.startsWith('//') && !d.to.includes('\\') ? d.to : ''
}

export function listenGo(router: GoRouter, source: GoSource | undefined = typeof navigator !== 'undefined' ? navigator.serviceWorker as unknown as GoSource | undefined : undefined) {
  if (!source) return
  source.addEventListener('message', e => {
    const to = placeOf(e.data)
    if (!to) return
    e.ports[0]?.postMessage('ok')
    void router.push(to)
  })
}
