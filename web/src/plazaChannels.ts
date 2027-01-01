// Which of the plaza's channels a country has (docs/FEED_PLAZA_DESIGN.md §7.2,
// 2026-12-01): 动态 always, 新闻 (docs/NEWS_DESIGN.md §5.1), 二手闲置 and
// 求职招聘 unless the platform turned them off there
// (docs/SECONDHAND_JOBS_DESIGN.md §11); 活动 unless the platform turned
// meetups off there (docs/MEETUP_DESIGN.md HZ25, HZ62); 黄页 unless the
// platform turned the directory off there (docs/YELLOW_PAGES_DESIGN.md HY1,
// HY62); 房屋 unless the platform turned homes off there
// (docs/HOMES_DESIGN.md FY1, FY72). One small question a country, answered
// from the server's memory (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP1): asking
// each channel took six, two of them working out a whole card. Until the
// answer comes, all show, so the bar does not jump on a page load. One that
// did not come is asked for again by the next page that looks (review
// 1184f67 F06…-3).
import { reactive } from 'vue'
import { get } from './api'
import { mall } from './mall'

interface PlazaChannels { news: boolean; market: boolean; jobs: boolean; events: boolean; yp: boolean; homes: boolean }
export const channels = reactive<PlazaChannels>({ news: true, market: true, jobs: true, events: true, yp: true, homes: true })
let asked: string | undefined
let wait = 0

// The country is known once the page has its city, a moment after it opens:
// asking before that too made two questions of one. Where none comes, it is
// asked all the same.
export function checkChannels(country?: string) {
  const cc = mall.loc?.region?.country_code || country || ''
  if (cc === asked) return
  clearTimeout(wait)
  if (cc) ask(cc)
  else if (asked === undefined) wait = window.setTimeout(ask, 2000, '')
}
function ask(cc: string) {
  asked = cc
  void get<PlazaChannels>('/plaza/channels?country=' + encodeURIComponent(cc))
    .then(on => { if (asked === cc) Object.assign(channels, on) }, () => { if (asked === cc) asked = undefined })
}
