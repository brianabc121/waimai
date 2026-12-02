// Option templates in the back office (docs/OPTION_TEMPLATE_DESIGN.md §4.5):
// the texts of the "选项模板" page and of the item form's template block.
// Texts are [zh, en]; the other languages are in locales/*.json.
import { extend, t } from './i18n'
import type { OptionTemplate, OrderNoteMode, TemplatePurpose } from './types'

extend({
  'ot.tab': ['选项模板', 'Option templates'],
  'ot.intro': ['规格、加料、口味写一次，再套用到商品。模板名只有店里看得到，标题是顾客看到的；改了以后用它的商品马上跟着变，已下的订单不变。',
    'Write sizes, extras and flavours once, then apply them to items. Only your store sees a template\'s name; customers see its title. Items using it follow at once; past orders stay as they were.'],
  'ot.note_pinned': ['所有商品自带', 'On every item'],
  'ot.p.spec': ['选规格', 'Choose a size'], 'ot.p.addon': ['加东西', 'Add extras'], 'ot.p.flavor': ['选口味', 'Choose a flavour'],
  'ot.p.spec_hint': ['杯型、份量、时长：一般必选一个，可以加价', 'Cup size, portion, length: usually pick one, may cost extra'],
  'ot.p.addon_hint': ['加料、加项：可以不选，每样加价，可以选几份', 'Toppings, add-ons: optional, each may cost extra, more than one portion'],
  'ot.p.flavor_hint': ['甜度、辣度、冰量：不加钱，点一下就选上', 'Sweetness, spice, ice: free, one tap to pick'],
  'ot.p.order_note': ['整单备注', 'Order notes'],
  'ot.p.order_note_hint': ['不要吸管、餐具、到店备注：整张单一次，不加钱', 'No straw, cutlery, visit notes: once per order, free'],
  'ot.modes': ['用在哪里', 'Offered in'],
  'ot.modes_hint': ['顾客在这些地方下单时能点选；没勾的地方不出现。顾客自己打的字写在订单备注里。', 'Customers can pick them when ordering in these places. What they type goes into the order note.'],
  'ot.m.delivery': ['外卖结算', 'Delivery checkout'], 'ot.m.pickup': ['自取结算', 'Pickup checkout'], 'ot.m.dine_in': ['堂食扫码', 'Ordering at the table'],
  'ot.m.manual': ['代客下单', 'Orders staff take'], 'ot.m.booking': ['预约确认', 'Booking'],
  'ot.no_modes': ['没勾用在哪里，顾客看不到', 'Not offered anywhere yet'],
  'ot.timed': ['选项会加时间（服务）', 'Choices add time (services)'],
  'ot.timed_hint': ['如 90 分钟比 60 分钟多 30 分钟、加项多 15 分钟；只排时间，不加钱。', 'E.g. 90 minutes is 30 more than 60, an add-on 15 more; for the schedule only, never money.'],
  'ot.col_min': ['加几分钟', 'Extra min'], 'ot.col_preset': ['默认选中', 'Picked'],
  'ot.mins': ['+{n} 分钟', '+{n} min'],
  'ot.presets_over': ['默认选中的比最多能选的还多', 'More choices are picked to start with than customers may pick'],
  'ot.too_few': ['“{title}”要选的比这件商品留下的还多', 'Customers must pick more of "{title}" than this item keeps'],
  'ot.order_hint': ['顾客在结算页“订单备注”下面点选，不加钱。', 'Customers pick them under the order note at checkout. They never cost anything.'],
  'ot.industry': ['行业示例', 'By industry'],
  'ot.industry_hint': ['选你的行业，常用的模板一键勾上；商品备注的常用标签也一起加。', 'Pick your industry to tick its usual templates; the item note\'s common tags come too.'],
  'ot.industry_note': ['商品备注：{title}', 'Item note: {title}'],
  'ot.industry_all': ['全部模板', 'All templates'],
  'ot.ov': ['只改这件商品', 'Only for this item'],
  'ot.ov_hint': ['某个选项在这件商品上单独改价钱或不卖；改过的以后不跟模板变。', 'Change a choice\'s price on this item or leave it off; a changed one no longer follows the template.'],
  'ot.ov_custom': ['已单独改价', 'Own price'], 'ot.ov_reset': ['恢复跟模板', 'Follow the template'],
  'ot.ov_hidden': ['这件不卖', 'Not on this item'], 'ot.ov_tpl': ['模板 {p}', 'Template {p}'],
  'ot.new': ['＋ 新建模板', '+ New template'],
  'ot.start': ['从哪种开始', 'Start from'],
  'ot.edit': ['编辑模板', 'Edit template'], 'ot.new_title': ['新建模板', 'New template'],
  'ot.name': ['模板名称', 'Template name'], 'ot.title': ['顾客看到的标题', 'Title customers see'],
  'ot.priced': ['选项会加钱', 'Choices may cost extra'],
  'ot.priced_hint': ['不勾就是 0 元的标签，不进金额。', 'Unticked, the choices are free tags and never change the price.'],
  'ot.min': ['至少选', 'At least'], 'ot.max': ['最多选', 'At most'], 'ot.min_0': ['可以不选', 'Optional'],
  'ot.allow_qty': ['同一样可以选几份（如珍珠 ×2）', 'One choice may be taken more than once (pearls ×2)'],
  'ot.placeholder': ['输入框提示语', 'Hint in the box'], 'ot.max_chars': ['最多几个字', 'Most characters'],
  'ot.rows': ['选项', 'Choices'], 'ot.tags': ['常用标签', 'Common tags'],
  'ot.tags_hint': ['顾客点一下就选上，也可以自己打字。可以不设。', 'Customers tap to pick them, or type their own. You may leave them out.'],
  'ot.col_off': ['停用', 'Paused'], 'ot.add_row': ['添加选项', 'Add a choice'],
  'ot.note_fixed': ['每个商品都有，排在最后，拿不掉；不加钱。', 'Every item has it, last. It cannot be taken off and never costs anything.'],
  'ot.apply_title': ['哪些商品用“{name}”', 'Items using "{name}"'],
  'ot.apply_hint': ['勾选的商品点单时会出现这个模板。每件商品最多 10 个模板。', 'Ticked items offer this template. An item uses at most 10 templates.'],
  'ot.delete_confirm': ['删除“{name}”？用它的 {n} 件商品会去掉它，已下的订单不受影响。', 'Delete "{name}"? {n} items lose it; past orders keep theirs.'],
  'ot.choice_twice': ['选项“{name}”重复了', '"{name}" is listed twice'],
  'ot.full': ['这些商品已经有 10 个模板：{names}', 'These items already use 10 templates: {names}'],
  'ot.need_rows': ['至少写一个选项', 'Write at least one choice'],
  'ot.free_price': ['不加钱的模板，加价都要是 0', 'The choices of a free template cost nothing'],
  'ot.form_hint': ['按顺序显示给顾客，最多 10 个。商品备注所有商品自带，排在最后。', 'Shown to customers in this order, up to 10. The item note is on every item, last.'],
  'ot.add_tpl': ['＋ 加模板', '+ Add a template'], 'ot.on': ['模板：{names}', 'Templates: {names}'],
  'ot.manage': ['管理选项模板', 'Manage option templates'],
  'ot.why_title': ['模板和商品自己的规格', 'Templates or an item\'s own options'],
  'ot.why': ['很多商品都用的（杯型、加料、甜度）做成模板，改一次全部跟着变；只有一件商品用的，也可以在编辑商品里写它自己的规格。',
    'Make what many items share (sizes, toppings, sweetness) a template and change it once for all; an option only one item has can be written on the item itself.'],
  // kept from the flavour and topping pages
  'nt.starters': ['从常用模板添加', 'Add common templates'],
  'nt.starters_hint': ['勾上的模板加进店里，加进来以后可以随便改。', 'Ticked templates are added to your store; you can change them afterwards.'],
  'nt.add_n': ['添加 {n} 个模板', 'Add {n} templates'], 'nt.added': ['已添加', 'Added'],
  'nt.taken': ['已经有同名的模板', 'A template with this name exists'],
  'tp.col_code': ['编号', 'Code'], 'tp.col_name': ['名称', 'Name'], 'tp.col_price': ['加价', 'Price'], 'tp.col_sold': ['售罄', 'Sold out'],
  'tp.max_any': ['不限', 'Any'], 'tp.max_n': ['{n} 样', '{n}'],
  'tp.used_by': ['{n} 件商品在用', 'Used by {n} items'], 'tp.unused': ['还没有商品使用', 'No item uses it yet'],
  'tp.save': ['保存', 'Save'], 'tp.saved': ['已保存，用它的商品已经跟着变了', 'Saved. Items using it follow at once.'],
  'tp.delete': ['删除模板', 'Delete template'], 'tp.unsaved': ['有修改还没保存，要放弃吗？', 'Discard the changes you have not saved?'],
  'tp.code_twice': ['编号 {code} 重复了', 'Code {code} is used twice'],
})

export const PURPOSES: TemplatePurpose[] = ['spec', 'addon', 'flavor', 'order_note']

// Where a note for the whole order may be offered, in order.
export const NOTE_MODES: OrderNoteMode[] = ['delivery', 'pickup', 'dine_in', 'manual', 'booking']

// The rules a new template starts with, by where it starts (§4.2).
export function startRules(p: TemplatePurpose) {
  if (p === 'spec') return { min_select: 1, max_select: 1, priced: true, allow_qty: false }
  if (p === 'addon') return { min_select: 0, max_select: 0, priced: true, allow_qty: true }
  if (p === 'order_note') return { min_select: 0, max_select: 0, priced: false, allow_qty: false }
  return { min_select: 0, max_select: 1, priced: false, allow_qty: false }
}

// minsText is what a choice adds to the time, "+15 min", or ''.
export const minsText = (n?: number) => n ? t('ot.mins', { n }) : ''

// lineOf is a template's one-line summary in lists: its choices.
export const lineOf = (x: OptionTemplate) => x.items.filter(i => i.active).map(i => i.name).join('、')

// modesOf says where a note for the whole order is offered.
export const modesOf = (x: { modes?: OrderNoteMode[] }) => x.modes?.length ? x.modes.map(m => t('ot.m.' + m)).join('、') : t('ot.no_modes')
