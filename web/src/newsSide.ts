// What stands beside a news on a computer (docs/NEWS_WIDE_DESIGN.md §3): the
// day's important ones, without the news being read and without what 相关新闻
// shows over them; and from 1600 up, on the left, the briefs and the next few
// of the news' home that neither of the two has.
import type { NewsCard } from './news'

export const MORE_NEWS = 5
type Home = { top?: NewsCard; flash: NewsCard[]; items: NewsCard[] }

export function besideNews(id: number, related: NewsCard[], today: NewsCard[], home: Home | null) {
  const used = new Set([id, ...related.map(c => c.id)])
  const important = today.filter(c => !used.has(c.id))
  for (const c of important) used.add(c.id)
  const flash = (home?.flash ?? []).filter(c => c.id !== id)
  for (const c of flash) used.add(c.id)
  const more: NewsCard[] = []
  for (const c of [home?.top, ...(home?.items ?? [])]) {
    if (!c || used.has(c.id) || more.length === MORE_NEWS) continue
    used.add(c.id)
    more.push(c)
  }
  return { today: important, flash, more }
}
