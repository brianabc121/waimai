// The grey blocks a staff page shows until it is there (index.html draws them
// before any of the app has come, docs/MERCHANT_PERF_DESIGN.md SD7). They go
// when the first page is on the screen, not when the app is: its page's own
// file is still coming then, and the screen would go white in between.
import { nextTick } from 'vue'
import type { Router } from 'vue-router'

export function dropFrame(router: Router) {
  const h = document.documentElement
  if (!h.dataset.frame) return
  const drop = () => nextTick(() => { delete h.dataset.frame })
  void router.isReady().then(drop, drop)
}
