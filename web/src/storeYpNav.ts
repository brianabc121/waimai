// The menu's name of 市场营销 → 黄页 (docs/YELLOW_PAGES_DESIGN.md HY49), on
// its own: the back office's frame shows it on every page, and should not
// load the words of the page itself (docs/PERFORMANCE_DESIGN.md P17).
import { extend } from './i18n'

extend({
  'yp.sm.nav': ['黄页', 'Directory'],
})
