// Bulk import of goods (批量导入): the spreadsheet import and the import from
// pictures of a price list (docs/MENU_IMAGE_IMPORT_DESIGN.md).
// Texts are [zh, en]; the other languages are in locales/*.json.
import { extend } from './i18n'

export interface ImportRecord {
  id: number; kind: 'excel' | 'image'; filename: string; images: number; status: string; error: string
  total_rows: number; valid_rows: number; created_count: number; updated_count: number; price_count: number
  uploader: string; created_at: string; applied_at: string | null; can_undo: boolean; reading: number; failed: number
}
export interface VisionStatus { enabled: boolean; limit: number; used: number; max_images: number; max_edge: number; pdf: boolean }
export interface ImgVariant { name: string; price_text: string; price: number | null }
export interface RowMatch { item_id: number; name: string; code: string; category: string; price: number; published: boolean; by: 'name' | 'code' | 'near'; code_differs: boolean; code_free: boolean }
export interface ImgRow {
  id: number; image_id: number; images: number[]; box: number[]; code: string; category: string; name: string; name_alt: string
  description: string; price_text: string; price: number | null; variant_group: string; variants: ImgVariant[]; unsure: string[]
  price_unchecked?: boolean; manual?: boolean; status: 'new' | 'same' | 'price' | 'maybe' | 'fix'; reasons: string[]; match: RowMatch | null
  new_category: boolean; blockers: string[]; changed?: boolean; decision: '' | 'create' | 'update' | 'skip'; set_code: boolean; chosen: boolean
}
export interface ImgPic { id: number; seq: number; filename: string; media_type: string; width: number; height: number; status: 'queued' | 'reading' | 'done' | 'failed'; error: string; item_count: number; cached: boolean; price_checked: boolean }
export interface UndoResult { removed: number; kept_items: number; prices_restored: number; prices_kept: number; categories_removed: number; kept: string[] }
export interface ImgImport {
  id: number; status: 'parsed' | 'applied' | 'undone' | 'cancelled'; created_at: string; applied_at: string | null; undone_at: string | null
  can_undo: boolean; uploader: string; created_count: number; updated_count: number; images: ImgPic[]; rows: ImgRow[]
  notes: { category: { image_id: number; category: string; text: string }[]; other: { image_id: number; text: string }[] }
  plan: { create: number; update_price: number; update_code: number; skip: number; new_categories: number; blocked: number }
  undo_result: UndoResult | null; reading: number
}

const MAX_EDGE = 2576
const MAX_BYTES = 5 * 1024 * 1024

// shrinkPicture makes a photo small enough to send: at most 2576 pixels on
// its long side (more is not read any better) and under 5 MB. A PDF, and a
// picture that already fits, goes as it is.
export async function shrinkPicture(file: File): Promise<Blob> {
  if (file.type === 'application/pdf' || /\.pdf$/i.test(file.name)) return file
  let bmp: ImageBitmap
  try { bmp = await createImageBitmap(file) } catch { return file } // the server says what is wrong with it
  const long = Math.max(bmp.width, bmp.height)
  if (long <= MAX_EDGE && file.size <= MAX_BYTES * 0.9 && (file.type === 'image/jpeg' || file.type === 'image/png')) { bmp.close(); return file }
  const k = Math.min(1, MAX_EDGE / long)
  const c = document.createElement('canvas')
  c.width = Math.round(bmp.width * k); c.height = Math.round(bmp.height * k)
  const g = c.getContext('2d')!
  g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height)
  g.drawImage(bmp, 0, 0, c.width, c.height)
  bmp.close()
  const jpeg = (q: number) => new Promise<Blob>((ok, no) => c.toBlob(b => (b ? ok(b) : no(new Error('cannot convert the picture'))), 'image/jpeg', q))
  let out = await jpeg(0.88)
  if (out.size > MAX_BYTES) out = await jpeg(0.7)
  return out
}

extend({
  'bi.tab': ['批量导入', 'Bulk import'],
  'bi.intro': ['一次录入很多商品：用 Excel 表格，或者直接拍价目表。导入前都会让您先核对。', 'Add many items at once: from a spreadsheet, or from photos of your price list. You check everything before it is imported.'],
  'bi.xl_title': ['Excel 导入', 'Spreadsheet import'],
  'bi.xl_desc': ['下载模板填好再上传，适合已经有电子表格的店。也可以导出现有商品，改完再导回来。', 'Download the template, fill it in and upload it. You can also export your items, change them and import them back.'],
  'bi.xl_btn': ['上传 Excel', 'Upload a spreadsheet'],
  'bi.img_title': ['图片识别导入', 'Import from pictures'],
  'bi.img_desc': ['上传价目表、点单牌、海报的照片，系统认出商品、编号和价格，您核对后一次导入。', 'Upload photos of your price list, order board or poster. The items, codes and prices are read for you to check and import in one go.'],
  'bi.img_b1': ['店里已有的商品会标出来，不会重复添加', 'Items you already have are marked and not added twice'],
  'bi.img_b2': ['新商品默认不上架，价格不会被自动改掉', 'New items start off sale; no price is changed without your say'],
  'bi.img_b3': ['导入后 7 天内可以撤销', 'An import can be taken back within 7 days'],
  'bi.img_btn': ['上传图片', 'Upload pictures'],
  'bi.left': ['今天还可以识别 {n} 张', '{n} more pictures today'],
  'bi.off': ['平台还没有开通图片识别，请联系平台客服。', 'Reading pictures is not set up yet. Please contact the platform.'],
  'bi.history': ['导入记录', 'Import history'],
  'bi.h.time': ['时间', 'Time'], 'bi.h.kind': ['方式', 'Method'], 'bi.h.what': ['内容', 'Content'], 'bi.h.result': ['结果', 'Result'], 'bi.h.who': ['操作人', 'By'],
  'bi.kind.excel': ['Excel', 'Spreadsheet'], 'bi.kind.image': ['图片识别', 'Pictures'],
  'bi.h_images': ['{n} 张图片', '{n} pictures'],
  'bi.h_result': ['新增 {c}，更新 {u}', '{c} added, {u} updated'],
  'bi.st.pending': ['处理中', 'Working'], 'bi.st.parsed': ['待确认', 'To confirm'], 'bi.st.applied': ['已导入', 'Imported'],
  'bi.st.undone': ['已撤销', 'Taken back'], 'bi.st.cancelled': ['已放弃', 'Given up'], 'bi.st.failed': ['失败', 'Failed'],
  'bi.continue': ['继续', 'Continue'], 'bi.view': ['查看', 'View'],
  'bi.no_history': ['还没有导入记录。', 'No imports yet.'],
  'bi.platform': ['平台代导入', 'Platform'],
  'bi.ok': ['确定', 'OK'],

  'bi.step_upload': ['上传图片', 'Upload'], 'bi.step_review': ['核对商品', 'Check'], 'bi.step_confirm': ['确认导入', 'Confirm'],
  'bi.saving': ['保存中…', 'Saving…'],
  'bi.give_up': ['放弃这次导入', 'Give up this import'],
  'bi.cancel_q': ['放弃这次导入？已上传的图片会删除，店里的商品不受影响。', 'Give up this import? The uploaded pictures are deleted; your items are not touched.'],
  'bi.drop': ['点这里选择图片，或把图片拖进来', 'Tap to choose pictures, or drop them here'],
  'bi.drop_hint': ['价目表、点单牌、海报的照片或 PDF，一次最多 {n} 张，单张不超过 5 MB', 'Photos of a price list, order board or poster, or a PDF. Up to {n} at a time, 5 MB each'],
  'bi.uploading': ['上传中…', 'Uploading…'],
  'bi.up.limit': ['今天的识别张数用完了（每天 {n} 张），明天再试。', 'Today\'s pictures are used up ({n} a day). Please try tomorrow.'],
  'bi.up.many': ['一次导入最多 {n} 张图片。', 'An import takes at most {n} pictures.'],
  'bi.up.large': ['文件超过 5 MB。', 'The file is larger than 5 MB.'],
  'bi.up.type': ['只能上传 JPG、PNG 图片或 PDF。', 'Only JPG or PNG pictures or a PDF can be uploaded.'],
  'bi.pic_done': ['{n} 件', '{n} items'], 'bi.pic_failed': ['没认出来', 'Not read'], 'bi.pic_reading': ['识别中', 'Reading'],
  'bi.pic_remove_q': ['移除这张图片？从它上面认出的商品也会一起移除。', 'Remove this picture? The items read from it are removed too.'],
  'bi.e.service': ['识别服务暂时不可用，请稍后重试。', 'The reading service is busy. Please try again later.'],
  'bi.e.unreadable': ['图片太模糊或太暗，看不清字。请重新拍一张。', 'The picture is too blurry or dark to read. Please take another one.'],
  'bi.e.not_price_list': ['这张图片上没有找到商品和价格。', 'No items and prices were found on this picture.'],
  'bi.e.no_items': ['没有认出商品。', 'No items were found.'],
  'bi.e.off': ['平台还没有开通图片识别。', 'Reading pictures is not set up.'],
  'bi.e.refused': ['这张图片无法处理。', 'This picture cannot be processed.'],
  'bi.e.too_many': ['这张图片上的商品太多，请分成几张拍。', 'Too many items on one picture. Please split it into several photos.'],
  'bi.retry': ['重试', 'Try again'], 'bi.remove': ['移除', 'Remove'],
  'bi.tip1': ['拍正、拍全', 'Straight and complete'], 'bi.tip1b': ['正对着拍，四个角都在画面里。', 'Shoot head-on, with all four corners in the frame.'],
  'bi.tip2': ['光线均匀', 'Even light'], 'bi.tip2b': ['避开反光和阴影，字要看得清。', 'Avoid glare and shadows so the text is clear.'],
  'bi.tip3': ['一页一张', 'One page per photo'], 'bi.tip3b': ['内容多就分几张拍，比一张拍全认得更准。', 'Several photos of a long list are read better than one.'],
  'bi.tip4': ['编号也会认', 'Codes are read too'], 'bi.tip4b': ['图片上印的商品编号会一起录入。', 'Item codes printed on the picture are taken along.'],
  'bi.reading': ['正在识别：{done} / {total} 张，每张大约半分钟，可以先离开这个页面。', 'Reading: {done} of {total}. About half a minute each; you may leave this page.'],
  'bi.read_all': ['识别完成：共 {n} 件商品，{bad} 张没认出来。', 'Done: {n} items, {bad} pictures not read.'],
  'bi.none_yet': ['还没有上传图片。', 'No pictures yet.'],
  'bi.next': ['下一步：核对商品', 'Next: check the items'],

  'bi.moved': ['店里的商品刚才有变动，还没有导入。请看一下标了“有变动”的行，再确认一次。', 'Your items changed just now, so nothing was imported. Please look at the rows marked "changed" and confirm again.'],
  'bi.changed': ['有变动', 'Changed'],
  'bi.show_pic': ['看原图', 'Show picture'], 'bi.hide_pic': ['收起原图', 'Hide picture'],
  'bi.more_pics': ['加图片', 'Add pictures'],
  'bi.pdf_no_view': ['PDF 不能在这里预览', 'A PDF cannot be previewed here'],
  'bi.notes': ['图片上的其他信息（不会导入）', 'Other information on the pictures (not imported)'],
  'bi.notes_hint': ['起送金额、电话、整类的说明等，需要的话请到店铺设置或商品里填写。', 'Minimum order, phone numbers, remarks for a whole category: enter them in the store settings or the items if needed.'],
  'bi.all': ['全部', 'All'],
  'bi.s.new': ['新增', 'New'], 'bi.s.same': ['已存在', 'Exists'], 'bi.s.price': ['价格不同', 'Price differs'], 'bi.s.maybe': ['可能重复', 'Maybe a duplicate'], 'bi.s.fix': ['需要补充', 'Needs fixing'],
  'bi.unsure': ['请核对', 'Please check'],
  'bi.unsure_hint': ['这一行有看不太清的地方，请对照原图核对。', 'Part of this row was hard to read. Please compare it with the picture.'],
  'bi.all_create': ['新增的全部导入', 'Import all new'], 'bi.all_skip': ['新增的全部跳过', 'Skip all new'],
  'bi.c.status': ['状态', 'Status'], 'bi.c.code': ['编号', 'Code'], 'bi.c.name': ['商品名称', 'Item name'], 'bi.c.do': ['怎么处理', 'What to do'],
  'bi.no_cat': ['没有分类', 'No category'],
  'bi.no_rows': ['没有符合的商品。', 'No rows.'],
  'bi.add_row': ['手动加一行', 'Add a row'],
  'bi.in_store': ['店里现在', 'In store now'],
  'bi.compare': ['对比', 'Compare'],
  'bi.sizes_add': ['多个价格', 'Several prices'],
  'bi.sizes_group': ['规格名称', 'Group name'], 'bi.sizes_name': ['如 小份', 'e.g. Small'], 'bi.sizes_more': ['加一个', 'Add one'],
  'bi.sizes_note': ['最低的价格作为商品价格，其他规格记为加价。', 'The lowest price becomes the item price; the other sizes are stored as an extra on top.'],
  'bi.split': ['拆成多个商品', 'Split into items'],
  'bi.d.pick': ['请选择', 'Please choose'], 'bi.d.create': ['导入', 'Import'], 'bi.d.skip': ['跳过', 'Skip'],
  'bi.d.update': ['改成图片上的价格', 'Use the price on the picture'], 'bi.d.keep': ['不改价', 'Keep my price'],
  'bi.d.same_item': ['是同一个商品', 'It is the same item'], 'bi.d.create_other': ['不是同一个，另外新增', 'A different item: add it'],
  'bi.r.name_missing': ['缺商品名称', 'The name is missing'], 'bi.r.name_long': ['名称太长', 'The name is too long'],
  'bi.r.category_missing': ['缺分类', 'The category is missing'], 'bi.r.code_long': ['编号最多 12 位', 'A code has at most 12 characters'],
  'bi.r.price_missing': ['缺价格，请填上', 'The price is missing'], 'bi.r.spec_name_missing': ['规格名称缺失或重复', 'A size name is missing or repeated'],
  'bi.r.dup_in_batch': ['这次导入里有同名商品，请改名或移除一个', 'The same name appears twice in this import'],
  'bi.r.code_dup_batch': ['这次导入里有两个商品用了同一个编号', 'Two items of this import share a code'],
  'bi.r.code_conflict': ['这个编号在店里是另一个商品，请改编号或清空', 'This code belongs to another item of your store'],
  'bi.b.need_choice': ['请选择怎么处理', 'Please choose what to do'],
  'bi.b.code_taken': ['编号已被店里别的商品使用，请改编号或清空', 'The code is used by another item. Change or clear it'],
  'bi.plan': ['新增 {c} 件，改价 {p} 件，跳过 {s} 件', '{c} to add, {p} price changes, {s} skipped'],
  'bi.blocked': ['还有 {n} 行要处理', '{n} rows still need attention'],
  'bi.confirm': ['确认导入（{n} 件）', 'Import {n} items'],

  'bi.cmp_title': ['和店里的商品对比', 'Compare with your item'],
  'bi.cmp_pic': ['图片上的', 'On the picture'], 'bi.cmp_store': ['店里现有的', 'In your store'],
  'bi.on_sale': ['在售', 'On sale'], 'bi.draft': ['已下架', 'Off sale'],
  'bi.o.update': ['把店里的价格从 {from} 改成 {to}。以前的订单不受影响。', 'Your price changes from {from} to {to}. Earlier orders are not affected.'],
  'bi.o.same': ['价格一样，不会改动。', 'The price is the same; nothing changes.'],
  'bi.o.create': ['店里会有两个商品。', 'Your store will have both items.'],
  'bi.o.skip': ['这一行不导入，店里的商品不变。', 'This row is not imported; your item stays as it is.'],
  'bi.set_code': ['同时把编号 {code} 写到这个商品上', 'Also give this item the code {code}'],
  'bi.code_used': ['编号 {code} 已被店里别的商品使用，不会写入。', 'The code {code} is used by another item and will not be written.'],

  'bi.confirm_title': ['确认导入', 'Confirm the import'],
  'bi.sum_create': ['新增商品', 'New items'], 'bi.sum_price': ['改价', 'Price changes'], 'bi.sum_cats': ['新分类', 'New categories'], 'bi.sum_skip': ['跳过', 'Skipped'],
  'bi.price_changes': ['这些商品的价格会改：', 'These prices will change:'],
  'bi.price_note': ['只改商品本身的价格，规格加价不变；以前的订单不受影响。', 'Only the item price changes, not the extras of its sizes. Earlier orders are not affected.'],
  'bi.code_changes': ['这些商品会写上编号：', 'These items get a code:'],
  'bi.publish': ['新增的商品直接上架', 'Put the new items on sale right away'],
  'bi.publish_off': ['不勾选：新商品先不上架，顾客看不到，您检查后再上架。', 'Unticked: new items are saved off sale, so customers cannot see them until you put them on sale.'],
  'bi.publish_on': ['勾选后：新商品马上出现在顾客的点单页。', 'Ticked: the new items appear on the ordering page at once.'],
  'bi.confirm_note': ['全部写入成功才算导入；有一件写不进去，就一件都不会导入。', 'Everything is written together: if one item fails, nothing is imported.'],
  'bi.back_review': ['再看看', 'Back'],
  'bi.done': ['导入完成', 'Import finished'],
  'bi.done_counts': ['新增 {c} 件，更新 {u} 件。', '{c} added, {u} updated.'],
  'bi.res_updated': ['已更新', 'Updated'],
  'bi.to_list': ['去商品列表', 'Go to the items'],
  'bi.undo': ['撤销这次导入', 'Take this import back'],
  'bi.undo_hint': ['导入后 7 天内可以撤销。', 'Possible for 7 days after the import.'],
  'bi.undo_title': ['撤销这次导入？', 'Take this import back?'],
  'bi.undo_will': ['会移除这次新增的 {r} 件商品，并把 {p} 件商品的价格改回去。', '{r} items added by this import are removed and {p} prices are put back.'],
  'bi.undo_keep': ['有 {n} 件导入后改过、上架了或已经卖出，会保留不动：', '{n} were changed, put on sale or sold since and stay as they are: '],
  'bi.undo_orders': ['已经下的订单不受影响。', 'Orders already placed are not affected.'],
  'bi.undone': ['这次导入已撤销。', 'This import was taken back.'],
  'bi.undo_counts': ['移除 {r} 件，价格改回 {p} 件，保留 {k} 件。', '{r} removed, {p} prices put back, {k} kept.'],
  'bi.undo_kept': ['保留不动的：', 'Kept: '],
})
