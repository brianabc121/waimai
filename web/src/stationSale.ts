// 按工作台上下架 (docs/BULK_OFFSALE_DESIGN.md §13): when nobody who works a
// kitchen station is in, pick the station, see its goods, untick the ones to
// keep and take the rest off sale; when they are back, put on sale again the
// ones taken off here.
import { extend } from './i18n'

extend({
  'mx.tab_stations': ['按工作台上下架', 'On/off by station'],
  'mx.sn.tip': ['负责某个工作台的人没来，这个台的商品就做不了。勾选工作台，下架它的商品；人回来了，切到“上架回来”一次放回去。', 'When nobody who works a station is in, its items cannot be made. Tick the station and take its items off sale; when they are back, switch to “Back on sale” and put them back at once.'],
  'mx.sn.pick': ['选工作台', 'Pick stations'],
  'mx.sn.none': ['还没有工作台。到“设置 → 后厨工作台”新增，再在商品里选它在哪个台做。', 'No stations yet. Add them under Settings → Kitchen stations, then set each item\'s station.'],
  'mx.sn.people': ['负责：', 'Works it: '],
  'mx.sn.nobody': ['还没有人负责，到“员工”页给员工设岗位', 'Nobody yet: give staff this post on the Staff page'],
  'mx.sn.in': ['在班', 'In'],
  'mx.sn.out': ['没上班', 'Not in'],
  'mx.sn.none_in': ['没人在班', 'Nobody in'],
  'mx.sn.on_sale': ['{n}/{m} 件在售', '{n} of {m} on sale'],
  'mx.sn.mode_off': ['下架', 'Take off sale'],
  'mx.sn.mode_on': ['上架回来', 'Back on sale'],
  'mx.sn.pick_first': ['先在上面勾选工作台', 'Tick a station above first'],
  'mx.sn.empty': ['这些工作台没有商品', 'These stations make no items'],
  'mx.sn.col_good': ['商品', 'Item'],
  'mx.sn.col_station': ['工作台', 'Station'],
  'mx.sn.col_cat': ['分类', 'Category'],
  'mx.sn.col_now': ['现在', 'Now'],
  'mx.sn.on': ['在售', 'On sale'],
  'mx.sn.sold': ['在售 · 售罄', 'On sale · sold out'],
  'mx.sn.off': ['已下架', 'Off sale'],
  'mx.sn.off_here': ['已下架 · 在这里下的', 'Off sale · taken off here'],
  'mx.sn.hq_off': ['总部已在本店下架', 'Taken off sale here by head office'],
  'ls.e.STATION_GOODS_CHANGED': ['有商品已经不在这几个工作台做了，列表已经刷新，请重新勾选', 'Some items are no longer made at these stations. The list was refreshed: tick again'],
  'mx.sn.must': ['总部要求各店必卖，不能下架', 'Head office has every store sell it, so it cannot be taken off sale'],
  'mx.sn.on_hint': ['在这里下架的默认勾上；之前因为别的原因下架的不勾，要放回去自己勾。', 'Those taken off here are ticked; ones off sale for other reasons are not: tick them yourself to put them back.'],
  'mx.sn.ticked': ['已勾 {n} 件', '{n} ticked'],
  'mx.sn.all': ['全选', 'Tick all'],
  'mx.sn.clear': ['全不选', 'Untick all'],
  'mx.sn.confirm_off': ['确认下架 {n} 件', 'Take {n} off sale'],
  'mx.sn.confirm_on': ['确认上架 {n} 件', 'Put {n} back on sale'],
  'mx.sl.v.station': ['按工作台上下架', 'By station'],
})

// GET items/station-goods: the active stations, who works each and who is
// in (Clocks: the store clocks in, else nobody is ever in), the goods of
// those picked (OffHere: the last change was 下架 from this page)
export interface StationPerson { name: string; in: boolean }
export interface StationBrief { id: number; name: string; name_en: string; people: StationPerson[]; goods: number; on_sale: number }
export interface StationGood {
  id: number; name: string; code: string; category: string; station_id: number
  published: boolean; sold_out: boolean; must_sell: boolean; hq_off: boolean; off_here: boolean
}
export interface StationGoods { stations: StationBrief[]; clocks: boolean; goods: StationGood[] }
