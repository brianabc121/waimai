// The head office's goods (docs/CHAIN_DESIGN.md §7, mockups 04, 05, 06):
// texts ([zh, en]; the other languages are in locales/) and what the pages
// read. The store's side is in hqMenu.ts.
import { extend, money, t } from './i18n'
import './hqMenu'
import { qtyNum, toMilli, type Channel, type OptionStockRow } from './stock'

extend({
  'ls.nav.catalog': ['商品库', 'Goods'],
  'ls.nav.items': ['总部商品', 'HQ goods'],
  'ls.nav.plans': ['价格方案', 'Price plans'],
  'ls.nav.publishes': ['下发记录', 'Hand-downs'],
  'ls.nav.templates': ['选项模板', 'Option templates'],
  'ls.ot.sub': ['规格、加料、口味写一次，套在总部商品上，随商品一起下发', 'Specs, add-ons and flavours written once, put on goods and handed down with them'],
  'ls.ot.intro': ['总部的选项模板套在总部商品上，下发商品时一起到门店；门店里锁定，只能点售罄。选项价不跟价格方案走；某件商品单独改选项价或不卖某个选项，在商品编辑页设。',
    'The head office’s option templates go on its goods and reach the stores when the goods are handed down; a store cannot change them but can mark a choice sold out. Price plans do not change a choice’s price; a good’s own price of a choice, or a choice left off it, is set on the good.'],
  'ls.ot.name_hint': ['只有总部和门店后台看得到', 'Only the head office and the stores’ back offices see it'],
  'ls.ot.sync_hint': ['改了模板，用它的商品下次下发时一起改到门店', 'The goods using it take the change to the stores at their next hand-down'],
  'ls.ot.hq': ['总部', 'HQ'],
  'ls.ot.locked': ['这个模板来自总部，只有总部能改；本店只能点某个选项售罄', 'This template comes from the head office and only it changes it; the store can mark a choice sold out'],
  // the goods page (mockup 04)
  'ls.i.title': ['总部商品', 'HQ goods'],
  'ls.i.sub': ['{n} 件 · 适用门店、各店价格、门店能改什么都在这里定；改完点“下发”', '{n} goods · their stores, each store’s price and what a store may change are set here; then “Hand down”'],
  'ls.i.new': ['新建商品', 'New good'],
  'ls.i.new_cat': ['新建分类', 'New category'],
  'ls.i.cat_name': ['分类名', 'Category name'],
  'ls.i.rename': ['改名', 'Rename'],
  'ls.i.del_cat': ['删除分类', 'Delete category'],
  'ls.i.publish': ['下发…', 'Hand down…'],
  'ls.i.publish_n': ['下发选中的 {n} 件…', 'Hand down {n} chosen…'],
  'ls.i.pending': ['{n} 件商品改了还没下发到门店', '{n} goods changed and not yet handed down'],
  'ls.i.all': ['全部', 'All'],
  'ls.i.f.diff': ['各店不同', 'Prices differ'],
  'ls.i.f.local': ['门店改过', 'Store prices'],
  'ls.i.f.pending': ['没下发完', 'Not handed down'],
  'ls.i.search': ['名称或编号', 'Name or code'],
  'ls.i.c.item': ['商品', 'Good'],
  'ls.i.c.price': ['总部价', 'HQ price'],
  'ls.i.c.stores_price': ['各店价格', 'Store prices'],
  'ls.i.c.scope': ['适用门店', 'Stores'],
  'ls.i.c.rule': ['门店能改', 'Stores may'],
  'ls.i.c.local': ['门店改过的价', 'Stores’ own prices'],
  'ls.i.c.status': ['状态', 'Status'],
  'ls.i.same': ['各店一样', 'Same everywhere'],
  'ls.i.diff': ['各店不同', 'Prices differ'],
  'ls.i.pop': ['{name} · 各店价格', '{name} · store prices'],
  'ls.i.pop_hq': ['总部价', 'HQ price'],
  'ls.i.pop_local': ['门店改过', 'Store price'],
  'ls.i.pop_out': ['不适用', 'Not for this store'],
  'ls.i.pop_cur': ['币种不同，不下发', 'Other money: not handed down'],
  'ls.i.pop_next': ['下次下发', 'Next hand-down'],
  'ls.i.scope_all': ['全部 {n} 家', 'All {n} stores'],
  'ls.i.scope_n': ['{names} · {n} 家', '{names} · {n} stores'],
  'ls.i.scope_none': ['没有门店', 'No store'],
  'ls.i.rule.locked': ['价格 不能改', 'Price fixed'],
  'ls.i.rule.range': ['价格 ±{n}%', 'Price ±{n}%'],
  'ls.i.rule.free': ['随便改', 'Any price'],
  'ls.i.rule.must': ['必卖', 'must sell'],
  'ls.i.rule.no_plan': ['不参加价格方案', 'no price plans'],
  'ls.i.local_tag': ['门店改过 · {store} {p}', 'Store price · {store} {p}'],
  'ls.i.st.done': ['已下发', 'Handed down'],
  'ls.i.st.pending': ['{n} 家没下发', '{n} stores not yet'],
  'ls.i.st.never': ['没下发过', 'Never handed down'],
  'ls.i.st.at': ['{at} 定时下发', 'Set for {at}'],
  'ls.i.scheduled': ['{at} 定时下发 {n} 件商品，到点以前门店照旧', '{n} goods are set to go down {at}; the stores stay as they are until then'],
  'ls.i.empty': ['还没有总部商品', 'No HQ goods yet'],
  'ls.i.none': ['没有符合的商品', 'No goods match'],
  'ls.i.link_note': ['开连锁前各店自己建的商品，下发时会按编号（没有编号按名字）关联到总部商品，关联以后由总部管，订单记录不变。', 'Goods the stores made themselves are taken over at the hand-down by the same code (or the same name when there is none); HQ runs them from then on and their orders stay as they are.'],
  'ls.i.local_items': ['门店可以加本地商品', 'Stores may add goods of their own'],
  'ls.i.local_items_on': ['开：门店除了总部商品还能卖自己的', 'On: stores sell their own goods besides HQ’s'],
  'ls.i.local_items_off': ['关：门店只卖总部的商品', 'Off: stores sell only HQ’s goods'],
  'ls.i.local_yes': ['可以', 'Yes'],
  'ls.i.local_no': ['只卖总部的', 'HQ’s only'],
  'ls.i.no_stores': ['总部和门店币种都不一样时，总部商品只下发到和总部同币种的门店（总部币种 {cur}）。', 'HQ goods go only to stores with HQ’s money ({cur}).'],
  // the editor (mockup 05)
  'ls.ie.new': ['新建总部商品', 'New HQ good'],
  'ls.ie.edit': ['编辑总部商品', 'Edit HQ good'],
  'ls.ie.sub': ['改完点“保存并下发”或“保存草稿”', 'Then “Save and hand down” or “Save as draft”'],
  'ls.ie.draft': ['保存草稿', 'Save as draft'],
  'ls.ie.save_pub': ['保存并下发…', 'Save and hand down…'],
  'ls.ie.saved': ['已保存，还没下发到门店', 'Saved; not yet handed down'],
  'ls.ie.archive': ['停用这件商品', 'Stop this good'],
  'ls.ie.archive_q': ['停用“{name}”？下次下发时各店会删掉这件商品（订单记录还在）。只是想先不卖，请在总部商品页用“在门店下架”。', 'Stop “{name}”? The stores delete it at the next hand-down (its orders stay). To stop selling it for a while, use “Take off sale at stores” on the head office’s goods page.'],
  'ls.ie.basic': ['商品', 'The good'],
  'ls.ie.name': ['名称', 'Name'],
  'ls.ie.code': ['编号', 'Code'],
  'ls.ie.code_hint': ['各店按编号关联自己已有的同一件商品', 'Stores’ own goods with the same code are taken over'],
  'ls.ie.cat': ['分类', 'Category'],
  'ls.ie.desc': ['一句话介绍', 'Short description'],
  'ls.ie.details': ['详情', 'Details'],
  'ls.ie.pic': ['商品图', 'Picture'],
  'ls.ie.supply': ['供应方式', 'Sold for'],
  'ls.ie.prep': ['要后厨做', 'Made in the kitchen'],
  'ls.ie.groups': ['规格和选项', 'Sizes and options'],
  'ls.ie.groups_hint': ['这件商品自己的选项，下发时一起到门店', 'This good’s own options, handed down with it'],
  'ls.ie.add_group': ['+ 加一组', '+ A group'],
  'ls.ie.tpls': ['选项模板', 'Option templates'],
  'ls.ie.tpls_hint': ['总部的规格、加料、口味模板，随商品一起下发，门店不能改', 'The head office’s templates of specs, add-ons and flavours; they go down with the good and the stores cannot change them'],
  'ls.ie.ov_hint': ['只对这件商品：单独定价（空着 = 模板价）或不卖。价格方案不改选项价；门店能不能改选项价，和这件商品的价格一样',
    'This good only: its own price of a choice (empty: the template’s) or left off. Price plans do not change it; a store may change it as it may the good’s price'],
  'ls.ie.add_opt': ['+ 加选项', '+ An option'],
  'ls.ie.group_name': ['组名，比如 辣度', 'Group, say Spiciness'],
  'ls.ie.opt_name': ['选项', 'Option'],
  'ls.ie.min': ['至少选', 'At least'],
  'ls.ie.max': ['最多选', 'At most'],
  'ls.ie.extra': ['加价', 'Extra'],
  'ls.ie.scope': ['适用门店', 'Stores'],
  'ls.ie.scope_all': ['全部门店', 'Every store'],
  'ls.ie.scope_pick': ['选几家店…', 'Some stores…'],
  'ls.ie.scope_hint': ['从某家店去掉 → 下次下发时那家店的这件商品下架（不删，旧订单还指着它）。', 'A store taken off → it takes the good off sale at the next hand-down (kept for its old orders).'],
  'ls.ie.price': ['价格', 'Price'],
  'ls.ie.price_hint': ['一件商品在一家店卖多少钱，按顺序算', 'What a store sells it for, step by step'],
  'ls.ie.p1': ['总部价', 'HQ price'],
  'ls.ie.p1_d': ['所有门店的起点', 'Where every store starts'],
  'ls.ie.p2': ['价格方案', 'Price plans'],
  'ls.ie.p2_v': ['按门店组', 'By store group'],
  'ls.ie.p2_none': ['不参加', 'Not used'],
  'ls.ie.p3': ['门店改价', 'Store price'],
  'ls.ie.p3_range': ['在方案价上下 {n}% 以内', 'Within {n}% of the plan price'],
  'ls.ie.p3_locked': ['门店不能改', 'Stores may not change it'],
  'ls.ie.p3_free': ['门店随便改', 'Stores set any price'],
  'ls.ie.c.store': ['门店', 'Store'],
  'ls.ie.c.plan': ['用的方案', 'Plan'],
  'ls.ie.c.rule': ['方案规则', 'Plan rule'],
  'ls.ie.c.plan_price': ['方案价', 'Plan price'],
  'ls.ie.c.local': ['门店改价', 'Store price'],
  'ls.ie.c.sell': ['卖价', 'Sells for'],
  'ls.ie.no_plan': ['没有方案，用总部价', 'No plan: HQ price'],
  'ls.ie.plan_rule': ['{pct}，向上到 {round}', '{pct}, up to {round}'],
  'ls.ie.plan_rule1': ['{pct}，不取整', '{pct}, not rounded'],
  'ls.ie.fixed': ['这件写死 {p}', 'Set to {p} for this good'],
  'ls.ie.local_kept': ['门店改过', 'Store price'],
  'ls.ie.out': ['不适用', 'Not for this store'],
  'ls.ie.cur': ['币种不同，不下发', 'Other money: not handed down'],
  'ls.ie.range_note': ['{store} {local} 在允许范围 {low}–{high} 里，下发时保留。', '{store}’s {local} is within {low}–{high} and stays at the hand-down.'],
  'ls.ie.range_out': ['{store} {local} 超出新范围 {low}–{high}，下发时改回方案价。', '{store}’s {local} is outside {low}–{high} now and goes back to the plan price at the hand-down.'],
  'ls.ie.may': ['门店能改什么', 'What the stores may change'],
  'ls.ie.lock1': ['名称、图片、详情、分类', 'Name, picture, details, category'],
  'ls.ie.lock2': ['规格和选项', 'Sizes and options'],
  'ls.ie.lock3': ['配方和用料', 'Recipe and stock it takes'],
  // what it takes from stock (§7.7)
  'ls.ie.stock_hint': ['随商品下发，门店不能改；有几份、进货、盘点还是各店自己的', 'Handed down with the good and locked at the stores; how much each has, takes in and counts stays its own'],
  'ls.ie.stock_item': ['按哪个库存品卖', 'Sold as'],
  'ls.ie.stock_own': ['这件商品自己的（各店各自的数量）', 'Its own (each store its own quantity)'],
  'ls.ie.stock_count': ['卖一份扣一份。各店先填有几份，没填的店显示售罄', 'Each sale takes one. Each store fills in how many it has; until then it shows sold out'],
  'ls.ie.stock_none': ['门店要限量，可以自己设仅剩几份', 'A store may still sell only so many'],
  'ls.ie.stock_off': ['没开库存的门店先不扣，可以自己限量；打开库存后按这个配方扣', 'A store not managing stock does not take it yet and may limit the good itself; once it does, this is taken'],
  'ls.ie.stock_tpl': ['模板里每个选项扣什么，在“选项模板”页写', 'What each template choice takes is written on the option templates page'],
  'ls.ie.locked': ['锁定', 'Locked'],
  'ls.ie.r.price': ['价格', 'Price'],
  'ls.ie.r.locked': ['不能改', 'Fixed'],
  'ls.ie.r.range': ['±{n}% 以内', 'Within ±{n}%'],
  'ls.ie.r.free': ['随便改', 'Any price'],
  'ls.ie.r.range_n': ['上下多少（%）', 'How far (%)'],
  'ls.ie.r.sell': ['这家店卖不卖（上下架）', 'On sale at each store'],
  'ls.ie.r.may_off': ['门店可以下架', 'Stores may take it off'],
  'ls.ie.r.must': ['必卖', 'Must sell'],
  'ls.ie.r.soldout': ['售罄、仅剩 N 份', 'Sold out, N left'],
  'ls.ie.r.always': ['门店永远能点', 'Always the store’s'],
  'ls.ie.r.sort': ['排序', 'Order'],
  'ls.ie.r.sort_v': ['门店可以调', 'The store’s'],
  'ls.ie.r.no_plan': ['不参加价格方案', 'No price plans'],
  'ls.ie.r.no_plan_d': ['勾上以后各店都用总部价（米饭、外卖袋这种）', 'Every store sells at the HQ price (rice, bags)'],
  'ls.ie.plans': ['价格方案', 'Price plans'],
  'ls.ie.plans_none': ['还没有价格方案，各店都用总部价', 'No price plans: every store sells at the HQ price'],
  'ls.ie.plans_hint': ['一家店在两个有方案的组里时，用排在前面的方案（在“价格方案”页调顺序）。这件商品可以在某个方案里写死价。', 'A store in two groups with plans takes the first (order them on “Price plans”). A plan can have its own price for this good.'],
  'ls.ie.fixed_ph': ['按百分比', 'By the %'],
  'ls.ie.e.name': ['写上名称', 'Enter the name'],
  'ls.ie.e.cat': ['先建一个分类', 'Make a category first'],
  'ls.ie.e.scope': ['至少选一家店或一个门店组', 'Choose at least one store or group'],
  'ls.ie.e.price': ['写上总部价（数字，不能是负数）', 'Enter the head office price (a number, not negative)'],
  'ls.ie.price_zero_q': ['“{name}”的总部价是 0，下发后各店按 0 元卖。确定吗？', '"{name}" has a head office price of 0: once handed down every store sells it for nothing. Go on?'],
  // the hand-down (mockup 06)
  'ls.pb.title': ['下发预览', 'Hand-down preview'],
  'ls.pb.sub': ['{items} 件商品 · {stores} 家门店', '{items} goods · {stores} stores'],
  'ls.pb.k.change': ['改动', 'Changes'],
  'ls.pb.k.change_d': ['{n} 家店', '{n} stores'],
  'ls.pb.k.add': ['新加', 'New'],
  'ls.pb.k.kept': ['门店改过', 'Store prices'],
  'ls.pb.k.kept_d': ['默认保留门店价', 'Kept unless overridden'],
  'ls.pb.k.reset': ['改回方案价', 'Back to plan'],
  'ls.pb.k.reset_d': ['锁了价或超出新范围', 'Locked or out of the new range'],
  'ls.pb.opt_kept': ['门店选项价保留 {n} 个', '{n} store prices of choices kept'],
  'ls.pb.opt_reset': ['门店选项价改回 {n} 个', '{n} store prices of choices go back'],
  'ls.pb.n_changes': ['{n} 处改动', '{n} changes'],
  'ls.pb.a.add': ['新加', 'New'],
  'ls.pb.a.link': ['关联本店的“{name}”', 'Takes over the store’s “{name}”'],
  'ls.pb.a.update': ['改', 'Changes'],
  'ls.pb.a.off': ['从门店删除', 'Deleted from the store'],
  'ls.pb.a.currency': ['币种不同，不下发', 'Other money: not handed down'],
  'ls.pb.f.name': ['名称', 'Name'],
  'ls.pb.f.name_en': ['英文名', 'English name'],
  'ls.pb.f.code': ['编号', 'Code'],
  'ls.pb.f.category': ['分类', 'Category'],
  'ls.pb.f.details': ['介绍和详情', 'Description and details'],
  'ls.pb.f.image': ['图片', 'Pictures'],
  'ls.pb.f.supply': ['供应方式', 'Sold for'],
  'ls.pb.f.options': ['选项', 'Options'],
  'ls.pb.f.stock': ['用料', 'Stock it takes'],
  'ls.pb.f.price': ['价格', 'Price'],
  'ls.pb.f.plan_price': ['方案价', 'Plan price'],
  'ls.pb.f.rules': ['门店能改什么', 'What the store may change'],
  'ls.pb.f.back': ['重新上架', 'Back on sale'],
  'ls.pb.keep': ['门店改过 · 保留', 'Store price · kept'],
  'ls.pb.next.override': ['这次覆盖', 'Overridden'],
  'ls.pb.next.locked': ['价格锁了，改回方案价', 'Price fixed now: back to plan'],
  'ls.pb.next.range': ['超出新范围，改回方案价', 'Outside the new range: back to plan'],
  'ls.pb.plan_note': ['方案价 {from} → {to}', 'plan price {from} → {to}'],
  'ls.pb.override': ['这家店覆盖', 'Override here'],
  'ls.pb.override_all': ['这次覆盖门店改过的价', 'Override the stores’ own prices this time'],
  'ls.pb.override_hint': ['不勾：门店改过的价在允许范围里就保留', 'Unticked: a store’s own price stays while it is allowed'],
  'ls.pb.orders_note': ['已经下了的单不受影响（订单存的是下单时的价）。', 'Orders already placed stay as they are (they keep the price of their time).'],
  'ls.pb.go': ['立即下发', 'Hand down now'],
  'ls.pb.done': ['下发好了：{lines} 处改动，{stores} 家门店', 'Handed down: {lines} changes at {stores} stores'],
  'ls.pb.nothing': ['门店已经是最新的，没有要下发的', 'The stores have every change already'],
  'ls.pb.footer': ['下发后留一条记录，在“下发记录”看', 'Each hand-down is kept in “Hand-downs”'],
  // at a set time (§7.5)
  'ls.pb.when': ['什么时候到门店', 'When the stores get it'],
  'ls.pb.when_now': ['立即', 'Now'],
  'ls.pb.when_at': ['定个时间', 'At a time'],
  'ls.pb.at_hint': ['到点自动下发。到点以前门店照旧卖，门店的商品页会看到“几点起改价”；之后再改这些商品不影响这次，这次按现在的样子下发。', 'It goes down by itself at that time. Until then the stores sell as they do and see “from … the price is …” on their goods page; later edits to these goods do not change this one.'],
  'ls.pb.go_at': ['定时下发', 'Hand down at that time'],
  'ls.pb.scheduled': ['定好了：{at} 下发到 {stores} 家门店', 'Set: handed down to {stores} stores {at}'],
  'ls.pb.e.at': ['选一个至少 1 分钟以后、90 天以内的时间', 'Pick a time from a minute to 90 days from now'],
  // going back to the version before (§7.5)
  'ls.rb.title': ['退回上一版', 'Back to the version before'],
  'ls.rb.sub': ['把这次下发的商品改回上一次下发时的样子，再立即下发到门店', 'This hand-down’s goods go back to how the one before gave them, and down to the stores now'],
  'ls.rb.c.back': ['退回到', 'Goes back to'],
  'ls.rb.why.new': ['这次是第一次下发，没有上一版，不动', 'First handed down here: no version before, stays'],
  'ls.rb.why.stopped': ['上一版是停用的，不动', 'It was stopped before: stays'],
  'ls.rb.note': ['只退商品本身（名称、价格、选项、门店能改什么）；价格方案的百分比不退。门店改过的价在允许范围里照样保留。', 'Only the goods go back (name, price, options, what stores may change); price plans stay. A store’s own price stays while it is allowed.'],
  'ls.rb.go': ['退回并下发', 'Go back and hand down'],
  'ls.rb.done': ['退回好了：{lines} 处改动，{stores} 家门店', 'Gone back: {lines} changes at {stores} stores'],
  'ls.rb.nothing': ['没有能退回的商品', 'Nothing can go back'],
  // price plans
  'ls.pl.sub': ['价格方案按门店组：总部价加减百分比再取整，比如机场店 +15%、向上取整到 ₱5。改了方案要到“总部商品”点下发才到门店。', 'A plan is a store group’s: the HQ price moved by a percentage and rounded up, airport stores +15% up to ₱5, say. Changes reach the stores at the next hand-down.'],
  'ls.pl.new': ['新建价格方案', 'New price plan'],
  'ls.pl.edit': ['改价格方案', 'Edit price plan'],
  'ls.pl.c.order': ['顺序', 'Order'],
  'ls.pl.c.group': ['门店组', 'Store group'],
  'ls.pl.c.pct': ['加减', 'Up or down'],
  'ls.pl.c.round': ['取整', 'Rounded'],
  'ls.pl.c.stores': ['门店', 'Stores'],
  'ls.pl.group': ['用在哪个门店组', 'For the group'],
  'ls.pl.pct': ['加减百分比（减价写负数，比如 -5）', 'Percentage (negative to lower, -5 say)'],
  'ls.pl.round': ['向上取整到', 'Rounded up to'],
  'ls.pl.round1': ['不取整', 'Not rounded'],
  'ls.pl.example': ['例子：总部价 {hq} → {plan}', 'Say: HQ price {hq} → {plan}'],
  'ls.pl.order_hint': ['一家店在两个有方案的组里时，用排在前面的方案。', 'A store in two groups with plans takes the one higher up.'],
  'ls.pl.empty': ['还没有价格方案，各店都用总部价', 'No price plans: every store sells at the HQ price'],
  'ls.pl.no_groups': ['先在“门店”页建门店组', 'Make a store group on “Stores” first'],
  'ls.pl.del_q': ['删除“{name}”的价格方案？下次下发时这些店回到总部价（门店改过的价在范围里照样保留）。', 'Delete “{name}”’s plan? Its stores go back to the HQ price at the next hand-down.'],
  'ls.pl.up': ['上移', 'Up'],
  'ls.pl.down': ['下移', 'Down'],
  // hand-downs
  'ls.pr.sub': ['每次下发谁、什么时候、几件商品、几家店', 'Each hand-down: who, when, how many goods and stores'],
  'ls.pr.row': ['{items} 件商品 · {stores} 家门店 · {lines} 处改动', '{items} goods · {stores} stores · {lines} changes'],
  'ls.pr.now': ['立即', 'Now'],
  'ls.pr.at': ['定时 {at}', 'Set for {at}'],
  'ls.pr.st.scheduled': ['等着下发', 'Waiting'],
  'ls.pr.st.done': ['已下发', 'Handed down'],
  'ls.pr.st.cancelled': ['已取消', 'Called off'],
  'ls.pr.st.failed': ['没下发成功', 'Failed'],
  'ls.pr.will': ['到点会下发 {items} 件商品到 {stores} 家门店（{lines} 处改动，按现在门店的样子算）', 'At that time: {items} goods to {stores} stores ({lines} changes, as the stores are now)'],
  'ls.pr.cancel': ['取消定时', 'Call off'],
  'ls.pr.cancel_q': ['取消 {at} 的定时下发？门店照旧，不会改。', 'Call off the hand-down set for {at}? The stores stay as they are.'],
  'ls.pr.cancelled': ['取消了', 'Called off'],
  'ls.pr.back': ['退回上一版…', 'Back to the version before…'],
  'ls.pr.back_of': ['退回 #{id} 那次的上一版', 'Went back on #{id}'],
  'ls.pr.skipped': ['没下发：{names}', 'Not handed down: {names}'],
  'ls.pr.skip_ahead': ['到点不会下发：{names}', 'Will not go down: {names}'],
  'ls.pr.why.stopped': ['到点时已停用', 'stopped by then'],
  'ls.pr.why.newer': ['之后已经下发过更新的', 'handed down again since'],
  'ls.pr.retry': ['上次没下发成功，{at} 再试：{note}', 'It failed; trying again {at}: {note}'],
  'ls.pr.new_store': ['开店时下发到 {store}', 'To {store} as it opened'],
  'ls.pr.goods': ['商品：{names}', 'Goods: {names}'],
  'ls.pr.detail': ['明细', 'Details'],
  'ls.pr.link': ['关联本店已有的', 'Took over the store’s own'],
  'ls.pr.empty': ['还没有下发过', 'Nothing handed down yet'],
  'ls.pr.c.store': ['门店', 'Store'],
  'ls.pr.c.item': ['商品', 'Good'],
  'ls.pr.c.action': ['做了什么', 'Done'],
  'ls.pr.c.price': ['价格', 'Price'],
  // bulk on and off sale (docs/BULK_OFFSALE_DESIGN.md)
  'ls.i.picked': ['已选 {n} 件', '{n} picked'],
  'ls.i.store_off': ['在门店下架…', 'Take off sale at stores…'],
  'ls.i.store_on': ['在门店上架…', 'Put on sale at stores…'],
  'ls.i.stop': ['停用…', 'Stop…'],
  'ls.i.sale.on': ['{n} 家在售', '{n} on sale'],
  'ls.i.sale.hq_off': ['{n} 家总部下架', '{n} off sale by HQ'],
  'ls.i.sale.store_off': ['{n} 家门店下架', '{n} off sale by the store'],
  'ls.i.sale.sold': ['{n} 家售罄', '{n} sold out'],
  'ls.i.stop_q': ['停用这 {n} 件商品：{names}？\n停用后会打开下发预览，下发后各店删掉这几件（订单记录还在）。只是想先不卖，请用“在门店下架”。', 'Stop these {n} goods: {names}?\nThe hand-down preview opens next; once handed down the stores delete them (their orders stay). To stop selling for a while, use “Take off sale at stores”.'],
  'ls.so.title_off': ['在门店下架 {n} 件商品', 'Take {n} goods off sale at stores'],
  'ls.so.title_on': ['在门店上架 {n} 件商品', 'Put {n} goods back on sale at stores'],
  'ls.so.goods': ['商品', 'Goods'],
  'ls.so.where_off': ['在哪些店下架', 'At which stores'],
  'ls.so.where_on': ['在哪些店上架', 'At which stores'],
  'ls.so.all': ['全部门店（{n} 家）', 'Every store ({n})'],
  'ls.so.pick': ['选门店或门店组', 'Pick stores or store groups'],
  'ls.so.groups': ['门店组', 'Store groups'],
  'ls.so.st.on': ['{n} 件在售', '{n} on sale'],
  'ls.so.st.sold': ['{n} 件售罄', '{n} sold out'],
  'ls.so.st.store_off': ['{n} 件门店下架', '{n} off sale by the store'],
  'ls.so.st.hq_off': ['{n} 件总部下架', '{n} off sale by HQ'],
  'ls.so.st.none': ['没有这几件', 'none of these'],
  'ls.so.off1': ['马上生效，不用再下发；顾客马上看不到，已下的订单不受影响。', 'At once, no hand-down needed: customers stop seeing them now; orders already placed stay as they are.'],
  'ls.so.off2': ['门店那边显示“🔒 总部下架”，门店不能自己上架，等总部点“在门店上架”。', 'The stores see “🔒 Off sale by HQ” and cannot put them back on sale themselves; HQ uses “Put on sale at stores”.'],
  'ls.so.off3': ['总部定了“必卖”的商品也能在这里下架。', 'Goods HQ says every store sells can be taken off sale here too.'],
  'ls.so.off4': ['以后点“在门店上架”，回到总部下架前的样子（门店自己本来就下架的，还是下架）。', '“Put on sale at stores” later puts each store back as it was (what the store had off sale itself stays off sale).'],
  'ls.so.on1': ['马上生效，不用再下发：回到总部下架前的样子，门店本来在卖的回到在售，门店自己本来就下架的还是下架，必卖的回到在售。', 'At once, no hand-down needed: each store goes back to how it was before HQ took them off sale; what the store had off sale itself stays off sale, must-sell goods go on sale.'],
  'ls.so.count': ['会改 {s} 家店的 {n} 件商品，记在“下发记录”里。', 'Changes {n} goods at {s} stores, kept in “Hand-downs”.'],
  'ls.so.count_none': ['选的门店里没有要改的。', 'Nothing to change at the stores picked.'],
  'ls.so.go_off': ['马上下架', 'Take off sale now'],
  'ls.so.go_on': ['马上上架', 'Put on sale now'],
  'ls.so.done_off': ['在 {s} 家店下架了 {n} 件商品', 'Took {n} goods off sale at {s} stores'],
  'ls.so.done_on': ['在 {s} 家店上架了 {n} 件商品', 'Put {n} goods back at {s} stores'],
  'ls.so.done_same': ['选的门店都已经是这样了，没有改', 'The stores picked are that way already: nothing changed'],
  'ls.so.e.stores': ['先选门店', 'Pick the stores first'],
  'ls.pb.stopped': ['刚停用 {n} 件：{names}。下发后各店删掉这 {n} 件（订单记录还在）；只是想先不卖，请关掉这里，改用“在门店下架”。', 'Just stopped {n}: {names}. Once handed down the stores delete them (their orders stay). To stop selling for a while, close this and use “Take off sale at stores”.'],
  'ls.pb.a.store_off': ['总部下架', 'Off sale by HQ'],
  'ls.pb.a.store_on': ['总部上架', 'Back on sale by HQ'],
  'ls.pr.kind.store_off': ['在门店下架', 'Off sale at stores'],
  'ls.pr.kind.store_on': ['在门店上架', 'Back on sale at stores'],
  'ls.pr.row_sale': ['{items} 件商品 · {stores} 家门店 · {lines} 处', '{items} goods · {stores} stores · {lines} in all'],
  'ls.pr.sale.on': ['在售', 'On sale'],
  'ls.pr.sale.off': ['已下架', 'Off sale'],
  'ls.pr.c.sale': ['在售情况', 'On sale'],
})

export interface HQCategory { id: number; name: string; name_en: string; sort: number; items: number }
export interface HQItemScope { all: boolean; groups: number[]; stores: number[] }
export interface HQOption { name: string; name_en: string; price_delta: number; sold_out?: boolean }
export interface HQGroupIn { name: string; name_en: string; min_select: number; max_select: number; options: HQOption[] }
export interface HQStoreCopy { item_id: number; price: number; plan_price: number; local_price: number | null; published: boolean; sold_out: boolean; archived: boolean; hq_off: boolean }
export interface HQItemStore {
  branch_id: number; name: string; in: boolean; currency: string; plan_id: number; plan_name: string; pct_bp: number; round_to: number
  fixed: number | null; plan_price: number; price: number; now: HQStoreCopy | null; action: string
}
export interface HQItem {
  id: number; category_id: number; code: string; name: string; name_en: string; description: string; image_url: string; photos: string[]; details: string
  needs_prep: boolean; dine_in_available: boolean; delivery_available: boolean; pickup_available: boolean; groups: HQGroupIn[]
  price: number; no_plan: boolean; price_rule: 'locked' | 'range' | 'free'; range_bp: number; must_sell: boolean; scope: HQItemScope
  plan_prices: Record<string, number>; sort: number; currency: string; changed_at: string; published_at: string | null
  stores: HQItemStore[]; pending: number; local: number
  // the head office's option templates it uses and what it changes of their choices (§7.6)
  template_ids?: number[]; template_overrides?: import('./types').OptionOverride[]
  // what it takes from stock (§7.7): not at all, by the piece (0: its own stock item), by recipe
  stock?: HQStock
}
export interface HQStock {
  mode: '' | 'count' | 'recipe'; stock_item_id: number; lines: import('./stock').RecipeRow[]
  choices: { id: number; lines: import('./stock').OptionStockRow[] }[]
}
export interface HQPlan { id: number; group_id: number; group_name: string; pct_bp: number; round_to: number; sort: number; stores: number[] }
export interface HQItemsStore { id: number; name: string; currency: string; groups: number[] }
export interface HQItemsView {
  currency: string; local_items: boolean; published_at: string | null; categories: HQCategory[]; items: HQItem[]; plans: HQPlan[]
  stores: HQItemsStore[]; groups: { id: number; name: string }[]; pending: number; scheduled: HQScheduledRef[]
}
// a hand-down set for a time that has not come
export interface HQScheduledRef { id: number; run_at: string; created_at: string; item_ids: number[] }
export interface HQChange { field: string; from: unknown; to: unknown }
export interface HQPublishLine {
  branch_id: number; store: string; item_id: number; item: string; action: 'add' | 'link' | 'update' | 'off' | 'currency'; menu_item_id: number
  link_name?: string; changes: HQChange[]; plan_name: string; plan_price: number; price: number; old_price: number | null
  local: number | null; local_next?: '' | 'keep' | 'override' | 'locked' | 'range'
  // the store's own prices of choices that stay and go (§7.6)
  opt_kept?: number; opt_reset?: number
}
export interface HQPublishPlan { lines: HQPublishLine[]; items: number; stores: number; kept: number; reset: number }
export interface HQPublished { id: number; status: 'scheduled' | 'done'; run_at?: string; items: number; stores: number; lines: number }
export interface HQBackItem { item_id: number; name: string; price: number; back: number; why?: 'new' | 'stopped' | 'newer' }
export interface HQRollbackPlan extends HQPublishPlan { back: HQBackItem[]; skipped: HQBackItem[] }
export interface HQRecordLine { branch_id: number; store: string; item_id: number; item: string; action: string; before: Record<string, unknown> | null; after: Record<string, unknown> | null }
export interface HQPublishRecord {
  id: number; kind: 'publish' | 'store_off' | 'store_on'; by: string; created_at: string; status: 'scheduled' | 'done' | 'cancelled' | 'failed'; run_at: string | null; done_at: string | null
  rollback_of: number | null; for_store: string; note: string; skipped: HQBackItem[]; names: string[]; items: number; stores: number; lines: number
  can_go_back: boolean
  detail?: HQRecordLine[]; plan?: HQPublishPlan
}

// "+15%" / "−5%"
export function pctText(bp: number): string {
  const v = bp / 100
  return (v > 0 ? '+' : v < 0 ? '−' : '±') + Math.abs(v) + '%'
}
// "+15%，向上到 ₱5"
export function planRule(pctBP: number, roundTo: number, cur: string): string {
  return roundTo > 1 ? t('ls.ie.plan_rule', { pct: pctText(pctBP), round: money(roundTo, cur) }) : t('ls.ie.plan_rule1', { pct: pctText(pctBP) })
}
// "价格 ±10% · 必卖 · 不参加价格方案"
export function itemRule(it: Pick<HQItem, 'price_rule' | 'range_bp' | 'must_sell' | 'no_plan'>): string {
  const out = [it.price_rule === 'range' ? t('ls.i.rule.range', { n: it.range_bp / 100 }) : t('ls.i.rule.' + it.price_rule)]
  if (it.must_sell) out.push(t('ls.i.rule.must'))
  if (it.no_plan) out.push(t('ls.i.rule.no_plan'))
  return out.join(' · ')
}

// The head office's 用料 of a good as the edit page holds it (§7.7): the
// recipe's quantities as typed, and its own rows for template choices (a
// choice there has its own, maybe none; not there follows the template).
export interface HQStockRow { stock_item_id: number; spec_id: number | null; qty: string; only: Channel }
export interface HQOptRow { stock_item_id: number; mode: 'add' | 'adjust'; qty: string; pct: string; only: Channel }
export interface HQStockForm { mode: '' | 'count' | 'recipe'; stock_item_id: number; rows: HQStockRow[]; own: Record<number, HQOptRow[]> }

export const optForm = (lines: OptionStockRow[]): HQOptRow[] => lines.map(l => ({ stock_item_id: l.stock_item_id, mode: l.mode,
  qty: l.qty ? qtyNum(l.qty) : '', pct: l.pct ? String(l.pct) : '', only: l.only }))

export function stockForm(s?: HQStock): HQStockForm {
  return {
    mode: s?.mode ?? '', stock_item_id: s?.stock_item_id ?? 0,
    rows: (s?.lines ?? []).map(l => ({ stock_item_id: l.stock_item_id, spec_id: l.spec_id ?? null, qty: qtyNum(l.qty), only: l.only })),
    own: Object.fromEntries((s?.choices ?? []).map(c => [c.id, optForm(c.lines)])),
  }
}

const keepOpt = (r: HQOptRow) => !!r.stock_item_id && (r.mode === 'add' ? Number(r.qty) > 0 : Number(r.pct) !== 0)

// stockBody is what is sent: specs and choices only of the templates it uses
export function stockBody(f: HQStockForm, specs: Set<number>, choices: Set<number>): HQStock {
  if (f.mode !== 'recipe') return { mode: f.mode, stock_item_id: f.mode === 'count' ? f.stock_item_id : 0, lines: [], choices: [] }
  return {
    mode: 'recipe', stock_item_id: 0,
    lines: f.rows.filter(r => r.stock_item_id && Number(r.qty) > 0 && (r.spec_id == null || specs.has(r.spec_id)))
      .map(r => ({ stock_item_id: r.stock_item_id, spec_id: r.spec_id, qty: toMilli(r.qty), yield_pct: null, only: r.only })),
    choices: Object.entries(f.own).filter(([id]) => choices.has(Number(id))).map(([id, rows]) => ({ id: Number(id),
      lines: rows.filter(keepOpt).map(r => ({ stock_item_id: r.stock_item_id, mode: r.mode, qty: r.mode === 'add' ? toMilli(r.qty) : 0,
        pct: r.mode === 'adjust' ? Math.round(Number(r.pct)) : 0, only: r.only })) })),
  }
}
