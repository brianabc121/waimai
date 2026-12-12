// The fifth batch's second half (docs/INVENTORY_DESIGN.md §9.3, Q16, §6):
// a photo of a delivery note read into the lines of a receipt (a draft that
// people check), and the store's recipes as an Excel sheet and back.
// Quantities in thousandths, prices in cents.
import { extend } from './i18n'

// a line of a note made ready for the receipt: so many (thousandths) of the
// unit at price cents for one; match: remembered (taken in as it before),
// name (a stock item of that name), '' (someone picks)
export interface InvoiceLine {
  name: string; unit_text: string; unit_qty: number; price: number | null; amount: number | null
  stock_item_id: number; unit_id: number | null; match: '' | 'remembered' | 'name' | 'code' | 'barcode'; unit_sure: boolean
}
export interface InvoiceResult {
  photo_id: number
  read: { kind: 'invoice' | 'not_invoice' | 'unreadable'; supplier: string; date: string; no: string; total: string } | null
  lines: InvoiceLine[]; total: number | null; supplier_id: number | null; left: number
  failed?: 'off' | 'limit' | 'service' | 'refused'
}

export interface RecipeSheetRow {
  row: number; code?: string; item: string; spec?: string; stock?: string; stock_code?: string; qty: number; unit?: string; base?: string; only?: string
  result: 'ok' | 'skip' | 'error'; error?: string; error_text?: string
}
export interface RecipeSheet { rows: RecipeSheetRow[]; items: number; counts: Record<string, number>; done: boolean }

extend({
  // reading a delivery note
  'kc.iv.title': ['拍送货单，自动填', 'Fill it in from a photo of the delivery note'],
  'kc.iv.hint': ['拍一张送货单，自动认出品名、数量、单价填进来，核对后再入库', 'Take a photo of the delivery note: the names, quantities and prices are read and filled in for you to check before taking the goods in'],
  'kc.iv.read': ['识别送货单', 'Read the delivery note'],
  'kc.iv.read_last': ['识别最后一张照片', 'Read the last photo'],
  'kc.iv.reading': ['正在识别…', 'Reading…'],
  'kc.iv.done': ['认出 {n} 行，请逐行核对数量、单位和单价', '{n} lines read: check each quantity, unit and price'],
  'kc.iv.left': ['今天还能识别 {n} 次', '{n} readings left today'],
  'kc.iv.f.off': ['送货单识别没有打开', 'Reading delivery notes is not on'],
  'kc.iv.f.limit': ['今天的识别次数用完了，请手动填', 'No readings left today: fill it in by hand'],
  'kc.iv.f.service': ['识别服务暂时连不上，请手动填', 'The reading service cannot be reached now: fill it in by hand'],
  'kc.iv.f.refused': ['这张照片不能识别，请手动填', 'This photo cannot be read: fill it in by hand'],
  'kc.iv.k.not_invoice': ['这张看起来不是送货单', 'This does not look like a delivery note'],
  'kc.iv.k.unreadable': ['看不清，请靠近一点、光线亮一点再拍', 'Too hard to read: take it closer, in better light'],
  'kc.iv.on_note': ['送货单上：{name}', 'On the note: {name}'],
  'kc.iv.pick': ['送货单上是“{name}”，请选库存品', 'The note says “{name}”: choose the stock item'],
  'kc.iv.m.remembered': ['上次这样入的', 'As taken in before'],
  'kc.iv.m.name': ['名称相同', 'Same name'],
  'kc.iv.unit_check': ['送货单上的单位是“{unit}”，请核对', 'The note’s unit is “{unit}”: check it'],
  'kc.iv.total_ok': ['和送货单合计 {amount} 对得上', 'Matches the note’s total of {amount}'],
  'kc.iv.total_off': ['送货单合计 {amount}，按行算 {sum}，请核对', 'The note’s total is {amount}, the lines add up to {sum}: check them'],
  'kc.iv.remember': ['入库后记住送货单上的品名，下次自动对上', 'Once taken in, the names on the note are remembered and matched next time'],
  // the recipes sheet
  'kc.rs.btn': ['配方 Excel', 'Recipes in Excel'],
  'kc.rs.title': ['用 Excel 导出、导入配方', 'Recipes to and from Excel'],
  'kc.rs.how': ['一行一样用料：商品编号或商品名、规格（不填是所有规格）、用料、用量、单位（不填是基本单位）、出成率、只在（外卖 / 堂食，不填都扣）。导出的表就是现在的配方，没有配方的商品也列一行，填好再导入。表里写了用料的商品，配方整张换成表里的；没写用料的商品不动。', 'One ingredient a row: item code or name, spec (blank: every spec), stock item, quantity, unit (blank: the base unit), yield, only (takeout / dine-in, blank: both). The sheet you download is the recipes as they are, with a row for each item that has none yet. Every item with ingredients in the sheet gets the sheet’s recipe in place of its own; items with none are left as they are.'],
  'kc.rs.download': ['下载现在的配方', 'Download the recipes'],
  'kc.rs.pick': ['选择 Excel 文件', 'Choose the Excel file'],
  'kc.rs.counts': ['{items} 件商品的配方会换掉 · {ok} 行 · 跳过 {skip} 行 · 有错 {error} 行', 'Recipes of {items} items replaced · {ok} rows · {skip} skipped · {error} wrong'],
  'kc.rs.fix': ['有错的行改好后重新选择文件；有错时一行都不会导入', 'Fix the rows marked wrong and choose the file again; nothing is taken while a row is wrong'],
  'kc.rs.go': ['确认导入', 'Take the sheet'],
  'kc.rs.done': ['已更新 {n} 件商品的配方', 'Recipes of {n} items updated'],
  'kc.rs.col.item': ['商品', 'Item'],
  'kc.rs.col.stock': ['用料', 'Stock item'],
  'kc.rs.r.ok': ['可导入', 'OK'],
  'kc.rs.r.skip': ['不动', 'Left as it is'],
  'kc.rs.r.error': ['有错', 'Wrong'],
  'kc.rs.only.takeout': ['只在外卖', 'Takeout only'],
  'kc.rs.only.dine_in': ['只在堂食', 'Dine-in only'],
  'kc.rs.e.item': ['没有这个编号或名称的商品', 'No item has this code or name'],
  'kc.rs.e.item_same': ['有几件商品叫这个名字，请写商品编号', 'Several items have this name: write the item code'],
  'kc.rs.e.hq': ['这是总部的商品，配方由总部定', 'A head office good: its recipe is the head office\'s'],
  'kc.rs.e.count': ['这件商品按件扣，先在商品的“用料”里改成按配方', 'This item is counted by the piece: change it to a recipe on the item first'],
  'kc.rs.e.kind': ['只有商品和服务的耗材能扣库存', 'Only goods, and the supplies of a service, take stock'],
  'kc.rs.e.stock': ['没有这个名称的库存品', 'No stock item has this name'],
  'kc.rs.e.spec': ['这件商品没有这个规格', 'The item has no spec of this name'],
  'kc.rs.e.qty': ['用量要是大于 0 的数字', 'The quantity is a number above 0'],
  'kc.rs.e.unit': ['单位要是库存品的基本单位或包装单位', 'The unit is the stock item’s base unit or one of its packing units'],
  'kc.rs.e.yield': ['出成率是 1 到 100', 'The yield is 1 to 100'],
  'kc.rs.e.only': ['“只在”填外卖、堂食或不填', '“Only” is takeout, dine-in or blank'],
  'kc.rs.e.same': ['和上面一行是同一规格的同一样用料', 'The same stock item for the same spec as a row above'],
  'kc.rs.e.many': ['一件商品最多 40 行', 'At most 40 rows for one item'],
})
