// The menu's name of 市场营销 → 竞价推广 on its own: the back office's frame
// shows it on every page and should not load the words of the ads pages
// (docs/PERFORMANCE_DESIGN.md P17, the page weight check).
import { extend } from './i18n'

extend({
  'tg.nav': ['竞价推广', 'Sponsored listings'],
  // a real estate agent's 房源 → 推广 and the helper's names (docs/LISTING_ADS_DESIGN.md §9.3)
  'tg.ch.nav_homes': ['推广房源', 'Promote homes'],
  'tg.ch.nav_yp': ['推广黄页', 'Promote the directory entry'],
  'tg.ch.nav_jobs': ['推广招聘', 'Promote jobs'],
})
