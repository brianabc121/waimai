// Texts of the store's message pages, new look (deskpage.css .dk-*,
// docs/mockups/customer-messages-screens).
import { extend } from '../../i18n'

extend({
  'cmx.sub': ['全店共用一个收件箱，顾客只看到店名', 'One inbox for the whole store; customers see only the store name'],
  'cmx.need_n': ['{n} 个需求待处理', '{n} requests to handle'],
  'cmx.setup': ['快捷回复和自动回复', 'Quick and automatic replies'],
  'cmx.push': ['新消息提醒', 'New message alerts'],
  'cmx.on': ['已开', 'On'], 'cmx.off': ['未开', 'Off'],
  'cmx.f_need': ['待处理', 'To handle'], 'cmx.f_bot': ['助手接待', 'Assistant'], 'cmx.f_active': ['有订单', 'With orders'],
  'cmx.going': ['进行中', 'Open'],
  'cmx.placed': ['{time} 下单', 'Ordered {time}'],
  'cmx.in_store': ['本店订单', 'Orders here'],
  'cmx.pick': ['选一位顾客开始回复', 'Pick a customer to reply to'],
  'cmx.pick_hint': ['全店共用一个收件箱。顾客只看到店名“{store}”，看不到是哪位店员在回。', 'The whole store shares this inbox. Customers see only “{store}”, not which of you is answering.'],
  'cmx.none_hint': ['顾客在店铺页点“联系商家”，就能给你发消息。', 'Customers write to you with “Contact store” on your store page.'],
  'cmx.t_unread': ['条未读消息', 'unread messages'],
  'cmx.t_need': ['个需求待处理', 'requests to handle'],
  'cmx.t_bot': ['位顾客正由助手接待', 'customers with the assistant'],
  'cmx.go': ['去看看 ›', 'Show ›'],
  'cmx.all_done': ['消息都回复完了', 'All caught up'],
  'cmx.s_quick': ['快捷回复 {n} 句', '{n} quick replies'],
})
