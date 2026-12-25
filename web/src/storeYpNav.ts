// The menu's name of 市场营销 → 黄页 (docs/YELLOW_PAGES_DESIGN.md HY49) and
// its number, the entries people said are wrong not yet answered, on their
// own: the back office's frame shows them on every page, and should not load
// the words of the page itself (docs/PERFORMANCE_DESIGN.md P17).
import { ref } from 'vue'
import { extend } from './i18n'

export const ypFlagged = ref(0)

extend({
  'yp.sm.nav': ['黄页', 'Directory'],
})
