// 盘点：键盘、按位置分人、路线顺序 (docs/INVENTORY_FORM_DESIGN.md §9, Q9–Q11)
import { extend } from './i18n'

// a count sheet's route: its places in order, who counts each, their stock items in order
export interface RouteItem { id: number; name: string; unit: string }
export interface RoutePlace { place_id: number; name: string; user_id: number | null; items: RouteItem[] }
export interface CountRoute { places: RoutePlace[] }

export { PAD, press, hasOp, inOrder, type PadKey } from './countPad'

extend({
  'kc.cr.none': ['没有了', 'None left'],
  'kc.cr.back': ['退格', 'Back'],
  'kc.cr.calc': ['刚才按的：{expr} {unit} = {sum} {unit}', 'Just typed: {expr} {unit} = {sum} {unit}'],
  'kc.cr.calc_none': ['刚才按的：没有了，记 0', 'Just typed: none left, 0'],
  'kc.cr.calc_bad': ['{expr} 算不出来，重新按', '{expr} does not work out; type it again'],
  'kc.cr.close_unsaved': ['手上这一格没有存上（原因见上面的提示）。不存了，直接关掉？', 'The box in hand was not saved (see the message above). Close without it?'],
  'kc.cr.total': ['合计 {q}', 'In all {q}'],
  'kc.cr.split_hint': ['店主把这张盘点表按位置分了人，几个人可以同时盘，各盘各的。全部盘完再一起交。', 'The owner gave the places of this count sheet to people: several count at once, each a place. Hand it in when all are counted.'],
  'kc.cr.done': ['盘完', 'Counted'],
  'kc.cr.doing': ['在盘', 'Counting'],
  'kc.cr.nobody': ['没人盘', 'Nobody yet'],
  'kc.cr.given': ['分给 {name}', 'For {name}'],
  'kc.cr.yours': ['分给你', 'Yours'],
  'kc.cr.start': ['开始盘', 'Start'],
  'kc.cr.anyone': ['没分人 · 谁有空谁盘', 'Nobody given · whoever is free'],
  'kc.cr.by': ['{name} 在盘', '{name} is counting'],
  'kc.cr.progress': ['{n} / {all} 样', '{n} / {all}'],
  'kc.cr.take': ['我来盘这里', 'I\'ll count here'],
  'kc.cr.go': ['去盘', 'Count'],
  'kc.cr.places': ['各位置', 'All places'],
  'kc.cr.left_places': ['还有 {n} 处没盘完', '{n} places not counted yet'],
  'kc.cr.submit_left': ['交上（还有 {n} 处没盘完）', 'Hand in ({n} places left)'],
  'kc.cr.submit_places': ['还有 {n} 处没盘完，没盘的不改账面。现在交上？', '{n} places are not counted; what is not counted keeps its book. Hand it in now?'],
  'kc.cr.place_done': ['{place} 盘完了', '{place} is counted'],
  'kc.cr.reorder': ['调顺序', 'Reorder'],
  'kc.cr.reorder_done': ['排好了', 'Done'],
  'kc.cr.reorder_hint': ['照货架上的先后排，点 ↑ ↓ 挪一样', 'Put them as they stand on the shelves: ↑ ↓ moves one'],
  'kc.cr.up': ['往前', 'Up'],
  'kc.cr.down': ['往后', 'Down'],
  'kc.cr.keep_route': ['以后都照这个顺序？（改盘点表）', 'Keep this order from now on? (changes the count sheet)'],
  'kc.cr.kept_route': ['盘点表的顺序改好了', 'The count sheet\'s order is kept'],
  'kc.cr.this_only': ['只改了这一次的顺序', 'The order changed for this count only'],
  // the count sheet's route in the back office (效果图 09)
  'kc.cr.route': ['路线和谁来盘', 'Route and who counts'],
  'kc.cr.route_hint': ['位置的先后、每处的先后照货架排，盘的人在手机上照这个顺序一处一处走。分了人的位置，别人打开也能盘（请假时有人顶上），只是先给分到的人。', 'Places and what is in each as the shelves have them: the phone walks them in this order. A place given to someone may still be counted by others (to stand in); it is theirs first.'],
  'kc.cr.route_new': ['先存好盘点表，再排路线和分人', 'Save the count sheet first, then set its route and people'],
  'kc.cr.route_none': ['这张盘点表现在没有要盘的库存品', 'This count sheet covers no stock item now'],
  'kc.cr.who': ['谁来盘', 'Who counts'],
  'kc.cr.anyone_opt': ['谁都可以', 'Anyone'],
  'kc.cr.no_place': ['没放位置的', 'Kept nowhere'],
})
