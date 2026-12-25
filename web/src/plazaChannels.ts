// Which of the plaza's channels a country has (docs/FEED_PLAZA_DESIGN.md §7.2,
// 2026-12-01): 动态 always, 新闻 (docs/NEWS_DESIGN.md §5.1), 二手闲置 and
// 求职招聘 unless the platform turned them off there
// (docs/SECONDHAND_JOBS_DESIGN.md §11); 活动 unless the platform turned
// meetups off there (docs/MEETUP_DESIGN.md HZ25, HZ62); 黄页 unless the
// platform turned the directory off there (docs/YELLOW_PAGES_DESIGN.md HY1,
// HY62); 房屋 unless the platform turned homes off there
// (docs/HOMES_DESIGN.md FY1, FY72). Asked once per country
// and place (the server keeps the answers ten minutes); until the answer
// comes, both show, so the bar does not jump on a page load.
import { reactive } from 'vue'
import { jobsHome } from './jobs'
import { mall } from './mall'
import { marketHome } from './market'
import { meetupList } from './meetups'
import { newsOn } from './news'
import { ypMode } from './yp'
import { houseMode } from './homesNav'

export const channels = reactive<{ news: boolean; market: boolean; jobs: boolean; events: boolean; yp: boolean; homes: boolean }>({ news: true, market: true, jobs: true, events: true, yp: true, homes: true })
let asked = ''

export function checkChannels(country?: string) {
  const l = mall.loc
  const cc = l?.region?.country_code || country || ''
  const key = [cc, l?.lat?.toFixed(2), l?.lng?.toFixed(2)].join('|')
  if (key === asked) return
  asked = key
  const lat = l?.lat ?? undefined, lng = l?.lng ?? undefined
  void marketHome(lat, lng, cc || undefined).then(h => { if (asked === key) channels.market = h.on }).catch(() => null)
  void jobsHome(lat, lng, cc || undefined).then(h => { if (asked === key) channels.jobs = h.on }).catch(() => null)
  void newsOn(cc).then(on => { if (asked === key) channels.news = on }).catch(() => null)
  if (cc) void meetupList({ country: cc }).then(l => { if (asked === key) channels.events = l.mode !== 'off' }).catch(() => null)
  if (cc) void ypMode(cc).then(m => { if (asked === key) channels.yp = m !== 'off' }).catch(() => null)
  if (cc) void houseMode(cc).then(m => { if (asked === key) channels.homes = m !== 'off' }).catch(() => null)
}
