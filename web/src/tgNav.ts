// The menu's name of 市场营销 → 竞价推广 on its own: the back office's frame
// shows it on every page and should not load the words of the ads pages
// (docs/PERFORMANCE_DESIGN.md P17, the page weight check).
import { extend } from './i18n'

extend({
  'tg.nav': ['竞价推广', 'Sponsored listings'],
})
