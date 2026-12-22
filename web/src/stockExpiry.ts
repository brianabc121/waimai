// Shelf life (docs/INVENTORY_DESIGN.md §13, fourth batch): a stock item may
// be kept by its expiry; goods in carry the date (or the day made + its
// shelf days), the first to expire goes out first, near the date the store
// is told, past it a write-off with the reason 过期 is one tap.
import { extend, t } from './i18n'
import type { StockBatch } from './stock'

// "还有 2 天" / "今天到期" / "过期 3 天"
export function daysText(b: Pick<StockBatch, 'days'>): string {
  if (b.days < 0) return t('kc.ex.past', { n: -b.days })
  if (b.days === 0) return t('kc.ex.today')
  return t('kc.ex.left', { n: b.days })
}

export * from './writeOff'

extend({
  'kc.ex.on': ['管保质期', 'Track expiry'],
  'kc.ex.on_hint': ['按批次记到期日，先到期的先出；快到期提醒，过期了一键报损', 'Batches by expiry date, the first to expire goes first; told when near, one tap to write off when past'],
  'kc.ex.shelf': ['保质几天', 'Keeps (days)'],
  'kc.ex.shelf_ph': ['不填：每次收货写到期日', 'Blank: write the date at each delivery'],
  'kc.ex.near': ['提前几天提醒', 'Tell me days before'],
  'kc.ex.expires': ['到期日', 'Expires'],
  'kc.ex.made': ['生产日期', 'Made on'],
  'kc.ex.by_made': ['按生产日期', 'By the day made'],
  'kc.ex.by_expiry': ['按到期日', 'By the expiry'],
  'kc.ex.auto': ['不填就按今天 + {n} 天', 'Blank: today + {n} days'],
  'kc.ex.title': ['临期和过期', 'Expiring and expired'],
  'kc.ex.left': ['还有 {n} 天', '{n} days left'],
  'kc.ex.today': ['今天到期', 'Expires today'],
  'kc.ex.past': ['过期 {n} 天', 'Expired {n} days ago'],
  'kc.ex.write_off': ['报损', 'Write off'],
  'kc.ex.write_off_all': ['全部过期的一起报损', 'Write off everything expired'],
  'kc.ex.more': ['一张报损单最多 {max} 行，还有 {n} 批没带进来：这张交了以后再点一次', 'A write-off holds {max} lines: {n} more batches are not on this one. Send it, then tap again for the rest'],
  'kc.ex.held': ['另有 {n} 批已经写在等店长批的报损单里，没有再带进来', '{n} more batches are on a write-off waiting for a manager already, and are not on this one'],
  'kc.ex.waiting': ['报损待批 {qty}', '{qty} on a write-off to approve'],
  'kc.ex.waiting_all': ['报损待批', 'Write-off to approve'],
  'kc.err.BATCH_HELD': ['“{name}”这一批已经写在等店长批的报损单 {no} 里了，还能报 {left}。等店长批了那张再报，或者把数量改小', 'This batch of “{name}” is on write-off {no}, which waits for a manager: {left} of it can still be written off. Wait for that one, or write less'],
  'kc.ex.batches': ['批次', 'Batches'],
  'kc.ex.no_date': ['没有日期', 'No date'],
  'kc.ex.from': ['来自 {no}', 'From {no}'],
  'kc.ex.none': ['没有剩下的批次', 'No batch left'],
  'kc.st.near': ['临期', 'Near expiry'],
  'kc.st.expired': ['过期', 'Expired'],
})
