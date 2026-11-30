// The platform's words for cards in its support (docs/CARD_MESSAGE_DESIGN.md
// §7.4). The back office speaks Chinese and English only.
import { extend } from '../../i18n'

extend({
  'cm.p_pcoupon': ['平台券', 'Platform coupon'], 'cm.tab_pcoupon': ['平台券', 'Platform coupons'],
  'cm.search_store': ['搜索店铺名字或网址', 'Search stores by name or address'],
  'cm.pick_store_first': ['先在“店铺”里选一家店，再看它的商品和优惠', 'Choose a store under "Stores" first'],
  'cm.change_store': ['换一家', 'Change store'], 'cm.see_items': ['看商品和优惠', 'Products and offers'],
  'cm.give': ['放进账户并发卡片', 'Give and send'],
  'cm.pc_note': ['只列“手工发”的平台券。点发送会先把券放进这位顾客的账户（和“手工发”一样扣预算、每人一张），再发卡片告诉顾客。',
    'Only coupons given by hand are listed. Sending puts the coupon into this customer\'s account first (same budget, one each, as giving by hand), then sends the card.'],
  'cm.why_budget': ['预算已用完', 'Budget used up'], 'cm.pc_had': ['这位顾客已经有这张券了，没有再发', 'This customer already has this coupon'],
  'cm.in_their_account': ['已放入顾客账户', 'In the customer\'s account'],
})
