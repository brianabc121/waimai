// The back office's menu of 房源 (docs/HOMES_DESIGN.md FY52): a real estate
// agent's first-level group, "市场营销 → 房源" for any other store, and its
// red number. On its own: the frame shows it on every page and should not
// load the words of the pages (docs/PERFORMANCE_DESIGN.md P17).
import { ref } from 'vue'
import { extend } from './i18n'

// the menu's numbers (badges?parts=homes): conversations not read, homes
// that end in three days, homes waiting for the platform
export const homesBadge = ref({ unread: 0, ending: 0, pending: 0 })

extend({
  'fy.sm.nav': ['房源', 'Homes'],
  'fy.sm.nav_list': ['房源列表', 'All homes'], 'fy.sm.nav_talks': ['房源会话', 'Conversations'], 'fy.sm.nav_stats': ['数据', 'Numbers'],
  'fy.sm.guide': ['开店引导', 'Getting started'], 'fy.sm.profile': ['店铺资料', 'Business details'],
  'fy.sm.bar': ['房产中介门店：不进商城、不卖东西，房源在广场的“房屋”频道里。', 'Real estate store: not in the marketplace and sells nothing; your homes are in the plaza\'s Homes channel.'],
})
