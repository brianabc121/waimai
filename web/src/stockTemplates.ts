// Templates of the documents a store writes again and again (出入库模板,
// docs/INVENTORY_FORM_DESIGN.md §13, the third batch): an order to one
// supplier, goods in without an order, a transfer to another store, a
// write-off. A form starts from one (用模板), or from the
// last one of its kind (照上次), and is sent as ever; a document sent with
// none may be kept as one (存成模板), one sent from a template may change it
// (下次也这样). No prices are kept.
import { shallowRef } from 'vue'
import { extend, t } from './i18n'
import { get, put } from './api'
import { haveOf, MILLI, qtyNum, toMilli, type StockItem } from './stock'

export type TplKind = 'order' | 'receive' | 'transfer' | 'waste'
export const TPL_KINDS: TplKind[] = ['order', 'receive', 'transfer', 'waste']
// par 补到标准量, fixed 固定数, blank 空着每次填
export type TplHow = 'par' | 'fixed' | 'blank'
export interface TplLine {
  stock_item_id: number; name: string; unit: string; unit_id: number | null; unit_name: string; factor: number
  how: TplHow; unit_qty: number | null; off?: boolean
}
export interface StockTemplate {
  id: number; kind: TplKind; name: string; supplier_id: number | null; supplier_name: string
  other_branch: number | null; other_name: string; reason_id: number | null
  uses: number; used_at: string | null; updated_at: string; lines: TplLine[]
  // 到订货日提醒 (an order template's, §13.6)
  remind?: boolean
  // the head office's (总部模板, §13.7): the stores it is for; here: this
  // store has it; edit: u may change it
  hq?: boolean; scope?: TemplateScope; here?: boolean; edit?: boolean
}
export interface TemplateScope { all: boolean; groups: number[]; branches: number[] }
export interface TplPlace { id: number; name: string }
// what a head office's template can be for, to who keeps them (the boss, its administrators)
export interface TemplateHQ { stores: TplPlace[]; groups: TplPlace[] }
export interface FillLine { stock_item_id: number; unit_id: number | null; how: TplHow; unit_qty: number | null; off?: boolean }
export interface TemplateFill {
  template_id: number | null; kind: TplKind; supplier_id: number | null; supplier_name: string
  other_branch: number | null; reason_id: number | null; from?: string; lines: FillLine[]
}
// a draft order written from a template for the next delivery day, not sent yet (到订货日提醒, §13.6)
export interface OrderDue { doc_id: number; no: string; template: string; supplier: string; deliver_on: string; before: string }
// a document written again and again with no template yet (存成模板？, §13.4):
// who it is for (target, the key 不用 turns down), how often in the last 4
// weeks, and the template the latest makes
export interface TemplateSuggestion {
  kind: TplKind; target: string; supplier_id: number | null; supplier_name: string
  other_branch: number | null; other_name: string; reason_id: number | null; docs: number; last: string; lines: FillLine[]
}
// how copying a template to one store went (复制到别的店, §13.7): the copy and
// how many lines were left blank there (no usual level), or why not
export interface TemplateCopy { branch_id: number; name: string; id?: number; code?: string; blank?: number }
// a template a form was started from: what it was, to change it after (下次也这样)
export interface TplUsed { tpl: StockTemplate | null; fill: TemplateFill }

// the usual level of a stock item at this store, as the server reckons it
export function parOf(it: StockItem | undefined): number | null {
  const l = it?.level
  if (!l) return null
  if (l.par_qty != null) return l.par_qty
  if (l.par_days != null && l.daily_use != null) return l.par_days * l.daily_use
  return null
}
export const hasPar = (it: StockItem | undefined) => it?.level?.par_qty != null || it?.level?.par_days != null
// what a line filled up to the usual level comes to today: whole units of factor, rounded up
export function fillUp(it: StockItem | undefined, factor: number): number | null {
  const par = parOf(it)
  if (par == null) return null
  const need = par - (haveOf(it?.level) ?? 0) - (it?.level?.on_way ?? 0)
  return need <= 0 ? 0 : Math.ceil(need / factor) * MILLI
}
// how a new line of a kind starts (§13.2): an order filled up to the usual
// level where one is set, goods in and a transfer so many, a write-off blank
export function howFor(kind: TplKind, it: StockItem | undefined): TplHow {
  if (kind === 'waste') return 'blank'
  if (kind === 'order' && hasPar(it)) return 'par'
  return 'fixed'
}
// a line's quantity from a fill, as a form writes it
export const fillQty = (l: FillLine) => l.unit_qty == null ? '' : qtyNum(l.unit_qty)

// the lines a template keeps of a document as sent, written as a template's
// lines: those it had keep how they are filled (a fixed one this time's
// number), new ones start the way their kind does
export interface SentLine { stock_item_id: number; unit_id: number; qty: string }
export function linesFrom(kind: TplKind, sent: SentLine[], had: TplLine[], itemOf: (id: number) => StockItem | undefined) {
  const out: { stock_item_id: number; unit_id: number | null; how: TplHow; unit_qty: number | null }[] = []
  const seen = new Set<number>()
  for (const l of sent) {
    if (!l.stock_item_id || seen.has(l.stock_item_id)) continue
    const it = itemOf(l.stock_item_id)
    if (!it) continue
    seen.add(l.stock_item_id)
    const old = had.find(x => x.stock_item_id === l.stock_item_id)
    let how: TplHow = old?.how ?? howFor(kind, it)
    if (how === 'par' && !hasPar(it) && kind !== 'transfer') how = 'fixed'
    const n = toMilli(l.qty)
    if (how === 'fixed' && !(n > 0)) how = old?.how === 'fixed' && old.unit_id === (l.unit_id || null) ? 'fixed' : 'blank'
    out.push({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, how,
      unit_qty: how !== 'fixed' ? null : n > 0 ? n : old?.unit_qty ?? null })
  }
  return out
}
// whether a document as sent is not what its template says (to ask 下次也这样)
export function differs(kind: TplKind, sent: SentLine[], tpl: StockTemplate, itemOf: (id: number) => StockItem | undefined): boolean {
  const now = linesFrom(kind, sent, tpl.lines, itemOf)
  const had = tpl.lines.filter(l => !l.off)
  if (now.length !== had.length) return true
  return now.some((l, i) => l.stock_item_id !== had[i].stock_item_id || l.unit_id !== had[i].unit_id || l.how !== had[i].how ||
    (l.how === 'fixed' && l.unit_qty !== had[i].unit_qty))
}
// the template changed to the document as sent (下次也这样)
export async function keepAsSent(base: string, tpl: StockTemplate, sent: SentLine[], itemOf: (id: number) => StockItem | undefined) {
  const lines = linesFrom(tpl.kind, sent, tpl.lines, itemOf)
  if (!lines.length) return
  await put(`${base}/stock/templates/${tpl.id}`, { name: tpl.name, supplier_id: tpl.supplier_id, supplier_name: tpl.supplier_name,
    other_branch: tpl.other_branch, reason_id: tpl.reason_id, lines })
}

// ---- 存成模板？ after a document is sent with no template (§13.4) ----
export interface TplOfferData {
  base: string; kind: TplKind; name: string
  supplier_id?: number | null; supplier_name?: string; other_branch?: number | null; reason_id?: number | null
  lines: SentLine[]; items: StockItem[]
}
export const tplOffer = shallowRef<TplOfferData | null>(null)
// asked once for each kind and who it is for: not again once there is a
// template for them, or once 不用 was said on this computer
const forOf = (o: { supplier_id?: number | null; supplier_name?: string; other_branch?: number | null; reason_id?: number | null }) =>
  String(o.supplier_id || o.other_branch || o.reason_id || (o.supplier_name ?? '').trim().toLowerCase() || 0)
export const offerNoKey = (o: TplOfferData) => `kc.tpl.no.${o.kind}.${forOf(o)}`
export async function offerTemplate(o: TplOfferData) {
  if (!o.lines.some(l => l.stock_item_id && toMilli(l.qty) > 0)) return
  try { if (localStorage.getItem(offerNoKey(o))) return } catch { /* asked */ }
  try {
    const had = (await get<{ templates: StockTemplate[] }>(`${o.base}/stock/templates?kind=${o.kind}`)).templates
    if (had.some(x => forOf(x) === forOf(o))) return
  } catch { return }
  tplOffer.value = o
}

export const tplKindName = (k: TplKind) => t('kc.tp.k.' + k)
// "补到标准量 · 现在会填 5 袋"
export const howName = (h: TplHow) => t('kc.tp.how.' + h)

extend({
  'kc.tp.sub': ['常做的单存成模板，下次点一下整张填好，只改不一样的几行', 'Keep the documents you write again and again: one tap fills them, you change only what differs'],
  'kc.tp.use': ['用模板', 'Use a template'],
  'kc.tp.last': ['照上次', 'Same as last time'],
  'kc.tp.last_none': ['还没有上一张', 'No earlier one yet'],
  'kc.tp.last_from': ['照上次（{no}）填好了', 'Filled as last time ({no})'],
  'kc.tp.skip': ['一样一样来', 'Start blank'],
  'kc.tp.all': ['全部 {n} 张', 'All {n}'],
  'kc.tp.none': ['这种单还没有模板', 'No template for this kind yet'],
  'kc.tp.lines': ['{n} 样', '{n} items'],
  'kc.tp.used': ['模板：{name}', 'Template: {name}'],
  'kc.tp.off': ['{n} 样已停用，没带上', '{n} no longer used, left out'],
  'kc.tp.replace': ['换成模板的单子？已经填的会清掉', 'Start from the template? What is written goes'],
  'kc.tp.blank_n': ['没填的 {n} 样不记', '{n} left blank are not recorded'],
  'kc.tp.keep': ['下次也这样（改模板“{name}”）', 'Next time too (change template “{name}”)'],
  'kc.tp.kept': ['模板“{name}”改好了', 'Template “{name}” changed'],
  // the kinds
  'kc.tp.k.order': ['订货', 'Orders'],
  'kc.tp.k.receive': ['收货（没有订货单的）', 'Goods in (no order)'],
  'kc.tp.k.transfer': ['调拨', 'Transfers'],
  'kc.tp.k.waste': ['报损', 'Write-offs'],
  'kc.tp.count_go': ['去盘点', 'Go to counts'],
  // how many
  'kc.tp.how.par': ['补到标准量', 'Up to usual level'],
  'kc.tp.how.fixed': ['固定数', 'Fixed number'],
  'kc.tp.how.blank': ['空着每次填', 'Blank, write each time'],
  'kc.tp.col.how': ['怎么填', 'How many'],
  'kc.tp.col.today': ['今天会填', 'Today'],
  'kc.tp.col.par': ['标准量', 'Usual'],
  // the list
  'kc.tp.new': ['新建模板', 'New template'],
  'kc.tp.f.all': ['全部', 'All'],
  'kc.tp.f.order': ['订货', 'Orders'],
  'kc.tp.f.receive': ['收货', 'Goods in'],
  'kc.tp.f.move': ['调拨', 'Transfers'],
  'kc.tp.f.waste': ['报损', 'Write-offs'],
  'kc.tp.f.count': ['盘点表', 'Count sheets'],
  'kc.tp.ks.order': ['订货', 'Order'],
  'kc.tp.ks.receive': ['收货', 'Goods in'],
  'kc.tp.ks.transfer': ['调拨', 'Transfer'],
  'kc.tp.ks.waste': ['报损', 'Write-off'],
  'kc.tp.ks.count': ['盘点表', 'Count sheet'],
  'kc.tp.col.name': ['模板', 'Template'],
  'kc.tp.col.for': ['给谁 / 原因', 'For / reason'],
  'kc.tp.col.n': ['几样', 'Items'],
  'kc.tp.col.last': ['上次用', 'Last used'],
  'kc.tp.empty': ['还没有模板。点“新建模板”，或者交单时“存成模板”', 'No templates yet: make one, or keep a document as one when you send it'],
  'kc.tp.count_note': ['盘点表就是盘点的模板，照旧在“盘点”里改，这里一起列出来', 'Count sheets are the counts’ templates: they are changed under Counts and listed here too'],
  'kc.tp.edit': ['改模板', 'Edit template'],
  'kc.tp.uses': ['用了 {n} 次', 'Used {n}×'],
  'kc.tp.never': ['还没用过', 'Not used yet'],
  'kc.tp.drop_confirm': ['删掉模板“{name}”？用它做过的单不受影响', 'Delete template “{name}”? Documents made from it stay'],
  'kc.tp.saved': ['模板存好了', 'Template saved'],
  'kc.tp.dropped': ['模板删掉了', 'Template deleted'],
  'kc.tp.kind': ['哪种单', 'Kind'],
  'kc.tp.kind_gone': ['{n} 行这种模板放不下，会被拿掉', '{n} rows do not fit this kind and are taken out'],
  'kc.tp.kind_how': ['{n} 行的数量方式这种模板没有，会改成别的', '{n} rows are filled in a way this kind does not have, and get another'],
  'kc.tp.kind_and': ['；', '; '],
  'kc.tp.kind_confirm': ['换成这种模板以后：{what}。再换回来也不会恢复，继续吗？', 'After this change: {what}. Changing back does not bring them back. Go on?'],
  'kc.tp.name': ['名字', 'Name'],
  'kc.tp.name_ph': ['如：鸿发干货 · 周一', 'e.g. Dry goods · Monday'],
  'kc.tp.for_sup': ['供应商', 'Supplier'],
  'kc.tp.for_name': ['从哪里来（没有供应商时写）', 'Where from (no supplier)'],
  'kc.tp.for_store': ['对方门店', 'Other store'],
  'kc.tp.for_reason': ['默认原因', 'Default reason'],
  'kc.tp.no_reason': ['每次选', 'Chosen each time'],
  'kc.tp.need': ['写名字、选好对象，至少一样库存品', 'Name it, choose who it is for and at least one stock item'],
  'kc.tp.up': ['上移', 'Up'],
  'kc.tp.down': ['下移', 'Down'],
  'kc.tp.move_hint': ['照货架顺序排：Alt+↑ / Alt+↓ 挪当前行', 'Shelf order: Alt+↑ / Alt+↓ moves the row'],
  'kc.tp.off_line': ['已停用', 'Not used'],
  'kc.tp.off_drop': ['停用的库存品存的时候会拿掉', 'Stock items no longer used are taken out when saved'],
  'kc.tp.today_hint': ['“今天会填”按现在的账面和在途算', '“Today” is worked out from the book and what is on the way now'],
  'kc.tp.par_other': ['按对方门店的标准量算', 'From the other store’s usual level'],
  // 存成模板？
  'kc.tp.offer': ['存成模板？下次点一下就填好', 'Keep as a template? Next time one tap fills it'],
  'kc.tp.offer_qty': ['数量', 'Quantities'],
  'kc.tp.offer_same': ['照这次的', 'As this time'],
  'kc.tp.offer_blank': ['空着', 'Blank'],
  'kc.tp.offer_par': ['补到标准量', 'Up to usual level'],
  'kc.tp.offer_par_hint': ['没设标准量的按这次的数', 'Without a usual level: this time’s number'],
  'kc.tp.offer_save': ['存成模板', 'Keep'],
  'kc.tp.offer_no': ['不用', 'No thanks'],
  'kc.tp.offer_done': ['存好了，在“库存 → 模板”里能改', 'Kept: change it in Stock → Templates'],
  // 今天没有 and 到订货日提醒 (§13.3, §13.6)
  'kc.tp.none_today': ['今天没有', 'None today'],
  'kc.tp.none_done': ['今天没有，没有建单', 'None today: no document made'],
  'kc.tp.remind': ['到订货日提醒', 'Remind on order days'],
  'kc.tp.remind_hint': ['送货日前一天、“几点前订”前 1 小时，按这张模板生成订货草稿，推给管进货的人；不会自动发给供应商', 'The day before a delivery day, an hour before "order by", a draft order is written from this template and whoever buys is told; nothing is sent to the supplier'],
  'kc.tp.remind_on': ['订货日提醒', 'Reminds'],
  'kc.tp.due_line': ['该订货了：“{name}” · {supplier} · {day} 送 · {time} 前发出', 'Time to order: "{name}" · {supplier} · for {day} · send by {time}'],
  'kc.tp.due_open': ['看草稿 {no}', 'Open draft {no}'],
  // 存成模板？ on the templates page (§13.4)
  'kc.tp.sg.title': ['存成模板？', 'Keep as a template?'],
  'kc.tp.sg.line': ['{kind} · {who}：最近 4 周写了 {n} 张差不多的，存成模板，下次点一下就填好', '{kind} · {who}: {n} much the same in the last 4 weeks. Keep it as a template and one tap fills it next time'],
  'kc.tp.sg.items': ['照最近一张：{items}', 'As the latest: {items}'],
  'kc.tp.sg.save': ['存成模板', 'Keep as template'],
  'kc.tp.sg.no': ['不用', 'No thanks'],
  'kc.tp.sg.dropped': ['好的，这一组不再提', 'OK, not asked about this one again'],
  // 复制到别的店 (§13.7)
  'kc.tp.cp.btn': ['复制到别的店', 'Copy to other stores'],
  'kc.tp.cp.title': ['把“{name}”复制到', 'Copy “{name}” to'],
  'kc.tp.cp.hint': ['东西和数量照这张；“补到标准量”的按那家店的标准量算，那家店没设标准量的改成空着', 'The same items and numbers; “up to usual level” uses that store’s level, and is left blank where it has none'],
  'kc.tp.cp.go': ['复制', 'Copy'],
  'kc.tp.cp.pick': ['选要复制到的店', 'Choose the stores'],
  'kc.tp.cp.off': ['没开库存', 'Stock not on'],
  'kc.tp.cp.done': ['已复制到 {name}', 'Copied to {name}'],
  'kc.tp.cp.blank': ['已复制到 {name}，其中 {n} 行那家店没设标准量，改成空着', 'Copied to {name}; {n} lines left blank (no usual level there)'],
  'kc.tp.cp.failed': ['{name} 没复制：{why}', '{name} not copied: {why}'],
  'kc.tp.cp.why': ['那家店用不了这张模板', 'that store cannot use it'],
  // 总部模板 (§13.7)
  'kc.tp.hq.pill': ['总部', 'Head office'],
  'kc.tp.hq.for': ['用于', 'For'],
  'kc.tp.hq.own': ['本店', 'This store'],
  'kc.tp.hq.hq': ['总部模板（几家店一起用）', 'Head office template (several stores)'],
  'kc.tp.hq.hint': ['总部模板各店只能用，只有老板和总部管理员能改；改了以后各店下次打开就是新的。“补到标准量”按每家店自己的标准量算，没设的那家空着', 'The stores use it as it is; only the boss and head office administrators change it, and the stores open the new one next time. “Up to usual level” uses each store’s own level (blank where it has none)'],
  'kc.tp.hq.all': ['所有门店', 'Every store'],
  'kc.tp.hq.groups': ['门店组', 'Store groups'],
  'kc.tp.hq.stores': ['门店', 'Stores'],
  'kc.tp.hq.pick': ['选总部模板用于哪些门店或门店组', 'Choose the stores or groups the template is for'],
  'kc.tp.hq.not_here': ['不用于本店', 'Not for this store'],
  'kc.tp.hq.own_copy': ['复制一份', 'Make a copy'],
  'kc.tp.hq.own_copy_hint': ['复制成本店自己的模板，可以改；本店以后用自己这份，总部改了不跟着变', 'Copy it as this store’s own to change it; the store uses its own from then on, and the head office’s changes no longer reach it'],
  'kc.tp.hq.copied': ['复制好了，本店以后用自己这份，可以改', 'Copied: this store uses its own from now on, and can change it'],
  'kc.tp.hq.no_remind': ['总部模板不能开“到订货日提醒”，复制一份到本店再开', 'A head office template does not remind: copy it to the store to turn that on'],
  'kc.err.HQ_STOCK_TEMPLATE': ['总部模板只有老板和总部管理员能改，要改点“复制一份”', 'Only the boss and head office administrators change a head office template: make a copy to change it'],
  'kc.err.TEMPLATE_EXISTS': ['已经有同名的模板', 'There is a template by that name already'],
  'kc.err.TEMPLATE_PAR': ['这样库存品还没设标准量：先设标准量，或者改成固定数', 'This stock item has no usual level: set one, or use a fixed number'],
})
