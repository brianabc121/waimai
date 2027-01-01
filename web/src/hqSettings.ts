// 设置下发 (docs/CHAIN_DESIGN.md §13, §24.20): the head office keeps one
// template of store settings; each is locked (the store cannot change it),
// suggested (written at the hand-down, the store may change it) or left to
// the stores. Texts ([zh, en]; the other languages are in locales/), what the
// pages read, and how a setting's value reads. The 进阶功能 are settings too,
// f.<feature>: {on} (docs/MERCHANT_FEATURES_DESIGN.md §10).
import { extend, money, t } from './i18n'
import { channelName } from './checkout'
import type { PayChannel, ThemeLook } from './types'
import { schemeName, themeName } from './views/themes/catalog'

export type SettingKey = 'tax' | 'service' | 'packaging' | 'min_order' | 'accept' | 'addon' | 'prep' | 'cook_target' | 'kitchen_slow' | 'hours' | 'pay' | 'assist'
  | 'theme_delivery' | 'theme_qr' | 'theme_ipad' | `f.${string}`
export type SettingMode = '' | 'lock' | 'suggest'
export interface SettingValue {
  rate_bp?: number; inclusive?: boolean; amount?: number; minutes?: number; open?: string; close?: string
  cash?: boolean; card?: boolean; off?: number[]
  // assist (第五批下②): the message assistant on, and when it answers
  on?: boolean; when?: 'instant' | 'idle' | 'closed'
  // theme_delivery, theme_qr, theme_ipad (店铺模板第二批下): the store page's
  // look on the way in, without the stores' own goods, category and pictures
  look?: ThemeLook
}
export const THEME_KEYS = ['theme_delivery', 'theme_qr', 'theme_ipad'] as const
export const themeChannel = (k: SettingKey) => k.startsWith('theme_') ? k.slice(6) as 'delivery' | 'qr' | 'ipad' : null
// the feature of a setting of the 进阶功能, '' for the others
export const settingFeature = (k: SettingKey) => k.startsWith('f.') ? k.slice(2) : ''
// what keeps a feature on at a store a hand-down skipped: what is in use
// (GJ6) and the features on that need it (GJ23)
export interface FeatureBlock { kind: string; count: number; items: string[]; notice?: boolean }
export interface FeatureCheck { needed_by: string[]; blocks: FeatureBlock[] }
export interface HQSettingRow {
  key: SettingKey; mode: SettingMode; value: SettingValue; stores: { value: SettingValue; branches: number[] }[]
  // a feature's group on the 进阶功能 page; the stores the last hand-down skipped
  group?: string; skipped?: HQSettingLine[]
}
export interface HQSettingStore { branch_id: number; name: string; currency: string; in: boolean }
export interface HQSettingPublish { id: number; at: string; by: string; stores: number; changed: number; override: boolean; for_branch: number | null; for_name: string }
export interface HQSettings {
  currency: string; country: string; rows: HQSettingRow[]; stores: HQSettingStore[]; channels: PayChannel[]
  publishes: HQSettingPublish[]; unpublished: boolean; can_edit: boolean
}
export interface HQSettingLine {
  branch_id: number; name: string; key: SettingKey; mode: SettingMode; action: 'set' | 'same' | 'kept' | 'released' | 'skipped'
  why: string; before: SettingValue | null; after: SettingValue | null; check?: FeatureCheck
}
export interface HQSettingsPlan { currency: string; lines: HQSettingLine[]; stores: number; changed: number; kept: number; away: HQSettingStore[] }
export interface HQSettingRecord extends HQSettingPublish { lines: HQSettingLine[] }
export interface StoreHQSettings { locks: Partial<Record<SettingKey, SettingValue>>; suggested: Partial<Record<SettingKey, SettingValue>> }

// the page's groups, in its order
export const SETTING_GROUPS: { id: string; keys: SettingKey[] }[] = [
  { id: 'money', keys: ['tax', 'service', 'packaging', 'min_order'] },
  { id: 'timing', keys: ['accept', 'addon', 'prep', 'cook_target', 'kitchen_slow'] },
  { id: 'hours', keys: ['hours'] },
  { id: 'pay', keys: ['pay'] },
  { id: 'theme', keys: [...THEME_KEYS] },
  { id: 'assist', keys: ['assist'] },
]

// the head office's questions and answers for every store's assistant (§24.21)
export interface HQAssistFAQ { id: number; question: string; answer: string; sort: number }
export interface HQAssistFAQs { faqs: HQAssistFAQ[]; max: number; can_edit: boolean }

// how a value reads: 12%（含税）, ₱15, 20 分钟, 全天, 现金 · GCash
export function fmtSetting(key: SettingKey, v: SettingValue | null | undefined, cur: string, channels: PayChannel[] = []): string {
  if (!v) return '—'
  if (settingFeature(key)) return t(v.on ? 'ls.sf.on' : 'ls.sf.off')
  switch (key) {
    case 'tax': return `${(v.rate_bp ?? 0) / 100}%（${t(v.inclusive ? 'ls.st.v.incl' : 'ls.st.v.excl')}）`
    case 'service': return `${(v.rate_bp ?? 0) / 100}%`
    case 'packaging': case 'min_order': return money(v.amount ?? 0, cur)
    case 'hours': return v.open === v.close ? t('ls.st.v.allday') : `${v.open}–${v.close}`
    case 'pay': {
      const on = [v.cash !== false ? t('ls.st.v.cash') : '', v.card !== false ? t('ls.st.v.card') : '',
        ...channels.filter(c => !(v.off ?? []).includes(c.id)).map(c => channelName(c))].filter(Boolean)
      return on.join(' · ') || '—'
    }
    case 'assist': return v.on === false ? t('ls.st.v.off') : t('ls.st.v.w.' + (v.when || 'instant'))
    case 'theme_delivery': case 'theme_qr': case 'theme_ipad':
      return v.look ? `${themeName(v.look.theme)} · ${schemeName(v.look.theme, v.look.preset, themeChannel(key)!)}` : '—'
    default: return t('ls.st.v.min', { n: v.minutes ?? 0 })
  }
}

extend({
  'ls.nav.hq_settings': ['下发设置', 'Store settings'],
  'ls.st.title': ['下发设置', 'Store settings for every store'],
  'ls.st.sub': ['定一份门店设置，下发到全部 {cur} 门店。每一项选“锁定”（门店改不了）、“建议”（下发时填进去，门店可以改）或“不管”（门店自己定）。保存不动门店，点“下发”才写进去。', 'One set of store settings for every {cur} store. Each is locked (the stores cannot change it), suggested (written in when handed down, the stores may change it) or left to the stores. Saving changes no store; handing down writes it in.'],
  'ls.st.g.money': ['金额', 'Money'],
  'ls.st.g.timing': ['接单和出餐', 'Orders and the kitchen'],
  'ls.st.g.hours': ['营业时间', 'Opening hours'],
  'ls.st.g.pay': ['付款方式', 'Payment'],
  'ls.st.c.setting': ['设置', 'Setting'],
  'ls.st.c.mode': ['怎么下发', 'Handed down as'],
  'ls.st.c.value': ['总部定的', 'The head office\'s'],
  'ls.st.c.now': ['各店现在', 'The stores now'],
  'ls.st.c.store': ['门店', 'Store'],
  'ls.st.c.before': ['原来', 'Before'],
  'ls.st.c.after': ['下发后', 'After'],
  'ls.st.m.none': ['不管', 'Stores\''],
  'ls.st.m.suggest': ['建议', 'Suggest'],
  'ls.st.m.lock': ['锁定', 'Lock'],
  'ls.st.k.tax': ['税率', 'Tax'],
  'ls.st.k.service': ['服务费', 'Service charge'],
  'ls.st.k.packaging': ['包装费', 'Packaging fee'],
  'ls.st.k.min_order': ['起送金额', 'Minimum order'],
  'ls.st.k.accept': ['接单超时', 'Time to accept'],
  'ls.st.k.addon': ['加单等确认', 'Add-on answer time'],
  'ls.st.k.prep': ['备餐提前量', 'Preparation lead time'],
  'ls.st.k.cook_target': ['出餐目标', 'Cooking target'],
  'ls.st.k.kitchen_slow': ['商品算超时', 'An item is slow after'],
  'ls.st.k.hours': ['营业时间', 'Opening hours'],
  'ls.st.k.pay': ['付款方式', 'Payment methods'],
  'ls.st.v.incl': ['含税', 'included'],
  'ls.st.v.excl': ['另加', 'on top'],
  'ls.st.v.min': ['{n} 分钟', '{n} min'],
  'ls.st.v.allday': ['全天', 'All day'],
  'ls.st.v.cash': ['现金', 'Cash'],
  'ls.st.v.card': ['刷卡', 'Card'],
  'ls.st.stores_n': ['{n} 家', '{n}'],
  'ls.st.hours_hint': ['营业时间只能建议，各店可以改', 'Opening hours can only be suggested: each store may change them'],
  'ls.st.online': ['在线付款（{country}）', 'Online ({country})'],
  'ls.st.save': ['保存', 'Save'],
  'ls.st.saved': ['已保存，还没下发', 'Saved, not handed down yet'],
  'ls.st.unpublished': ['改了还没下发：门店还是上次下发的样子', 'Changed since the last hand-down: the stores still have the last one'],
  'ls.st.preview': ['预览下发', 'Preview the hand-down'],
  'ls.st.override': ['门店改过的建议值也改回总部的', 'Also put back suggestions the stores changed'],
  'ls.st.pv.title': ['下发设置', 'Hand the settings down'],
  'ls.st.pv.sum': ['{stores} 家门店改 {changed} 项；门店改过的建议保留 {kept} 项', '{changed} changes at {stores} stores; {kept} suggestions the stores changed kept'],
  'ls.st.pv.nothing': ['没有要改的', 'Nothing changes'],
  'ls.st.a.set': ['改', 'Changes'],
  'ls.st.a.same': ['一样', 'Already so'],
  'ls.st.a.kept': ['门店改过，保留', 'Changed by the store, kept'],
  'ls.st.a.released': ['不再下发', 'No longer handed down'],
  'ls.st.a.skipped': ['跳过', 'Skipped'],
  'ls.st.why.licence': ['执照限定了营业时间', 'its licence limits the hours'],
  'ls.st.away': ['币种不同，不下发：{names}', 'Another currency, not handed down: {names}'],
  'ls.st.publish': ['下发', 'Hand down'],
  'ls.st.done': ['已下发：{stores} 家门店改了 {changed} 项', 'Handed down: {changed} changes at {stores} stores'],
  'ls.st.records': ['下发记录', 'Hand-downs'],
  'ls.st.r.at': ['时间', 'When'],
  'ls.st.r.by': ['谁', 'By'],
  'ls.st.r.to': ['下发到', 'To'],
  'ls.st.r.all': ['全部门店', 'Every store'],
  'ls.st.r.new': ['新店 {name}', 'New store {name}'],
  'ls.st.r.changed': ['改了几项', 'Changes'],
  'ls.st.r.override': ['改回门店改过的', 'Stores\' own put back'],
  'ls.st.r.none': ['还没下发过', 'Nothing handed down yet'],
  'ls.st.r.view': ['查看', 'View'],
  'ls.st.read_only': ['只有管全部门店、有“下发设置”权限的人能改', 'Only someone with “Store settings” over every store changes these'],
  'ls.st.new_store': ['新开的门店直接拿最后一次下发的设置。', 'A store that opens gets the last hand-down.'],
  'ls.e.HQ_SETTING': ['总部锁定了这一项，门店改不了', 'The head office locks this setting: the store cannot change it'],
  'ls.e.THEME_PRESET_GONE': ['平台已经不提供这个配色了，请换一个配色', 'The platform no longer offers this colour scheme. Please pick another'],
  'ls.e.HQ_SETTINGS_EMPTY': ['还没有要下发的设置', 'There is nothing to hand down yet'],
  // the store's pages
  'ls.st.locked': ['总部锁定', 'Head office'],
  'ls.st.locked_hint': ['总部锁定：门店改不了，要改请找总部', 'Locked by the head office: the store cannot change it'],
  'ls.st.suggested': ['总部建议 {v}', 'Head office suggests {v}'],
  // 第五批下②: the message assistant
  'ls.st.g.assist': ['消息助手', 'Message assistant'],
  'ls.st.k.assist': ['消息助手开关', 'The assistant on or off'],
  'ls.st.v.on': ['开启', 'On'],
  'ls.st.v.off': ['关闭', 'Off'],
  'ls.st.v.w.instant': ['开启 · 立即接待', 'On · right away'],
  'ls.st.v.w.idle': ['开启 · 没人回复时接待', 'On · when nobody answers'],
  'ls.st.v.w.closed': ['开启 · 只在打烊时接待', 'On · only while closed'],
  // 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §10): 出发前核对订单号 is one of them
  'ls.sf.title': ['进阶功能', 'Advanced features'],
  'ls.sf.sub': ['每项选“打开 / 关闭 / 各店自己定”，可以加锁。锁了的，门店进阶功能页上这一项变灰，门店改不了。“关闭”遇到门店还有正在用的，那家店跳过，不硬关。', 'For each: turn it on, off, or leave it to the stores; lock it if you like. A locked one is greyed out on the store’s Advanced features page and the store cannot change it. Turning one off skips a store where it is still in use; nothing is forced off.'],
  'ls.sf.c.feature': ['功能', 'Feature'],
  'ls.sf.c.tmpl': ['总部模板', 'Head office'],
  'ls.sf.c.lock': ['锁', 'Lock'],
  'ls.sf.c.now': ['门店现在', 'The stores now'],
  'ls.sf.stores': ['各店自己定', 'Each store decides'],
  'ls.sf.on': ['打开', 'On'],
  'ls.sf.off': ['关闭', 'Off'],
  'ls.sf.lock': ['锁定：门店改不了', 'Locked: the stores cannot change it'],
  'ls.sf.now': ['{n} / {m} 家打开', '{n} of {m} stores on'],
  'ls.sf.skipped': ['{name}上次跳过：{why}', '{name} skipped last time: {why}'],
  'ls.sf.more': ['其余 {n} 项各店自己定', '{n} more left to each store'],
  'ls.sf.show': ['展开', 'Show'],
  'ls.sf.hide': ['收起', 'Hide'],
  'ls.sf.needs': ['“{a}”打开要用到“{b}”，“{b}”不能关闭', '“{a}” needs “{b}”: “{b}” cannot be off'],
  'ls.sf.decor': ['下发了店铺页面模板，“店铺装修”不能关闭：模板要打开它才显示', 'A store page template is handed down: “Store design” cannot be off, the template shows only with it'],
  'ls.sf.new_store': ['新开的分店先是普通版，再按这张模板；照着哪家店开并复制设置的，先和那家店一样。', 'A new store starts with the basics, then this template; one opened like another store with its settings copied starts like that store.'],
  'ls.st.why.in_use': ['还有正在用的', 'still in use'],
  'ls.st.why.needed': ['{names}要用到它', '{names} need it'],
  'ls.st.why.not_ready': ['这家店要先设好才能打开', 'the store has to set it up first'],
  // 店铺模板第二批下 (docs/STORE_THEME_DESIGN.md §17.9)
  'ls.st.g.theme': ['店铺页面模板', 'The store page\'s template'],
  'ls.st.theme_pick': ['“{row}”选了建议或锁定，还要在下拉框里选一个样子', '“{row}” is set to suggest or lock: pick the look to hand down'],
  'ls.st.k.theme_delivery': ['外卖页面', 'Delivery page'],
  'ls.st.k.theme_qr': ['扫码点单页面', 'Table QR menu'],
  'ls.st.k.theme_ipad': ['平板点单页面', 'Table tablet'],
  'ls.st.theme_hint': ['模板、配色和区块统一；各区块放哪些商品、分类和图片还是各店自己挑', 'The template, colours and blocks for every store; the goods, category and pictures in them stay each store\'s'],
  'ls.st.theme_how': ['先在一家店的“店铺装修 → 模板”装修好、发布，再在这里选“照这家店的样子”。', 'Design and publish the look at one store (Store design → Templates), then pick “As this store has it” here.'],
  'ls.st.v.theme_as': ['照 {names} 的样子：{look}', 'As {names}: {look}'],
  'ls.st.v.theme_hq': ['总部定的：{look}', 'The head office\'s: {look}'],
  'ls.st.why.kind': ['这套模板不适合这家店卖的东西', 'the template is not made for what this store sells'],
  'ls.st.why.closed': ['平台没有给这家店开放这套模板', 'the platform has not opened this template to this store'],
  'ls.st.assist_hint': ['店铺自己的问答、名字、开场白还是各店自己写', 'Each store keeps its own questions, name and first sentence'],
  'ls.af.title': ['总部通用问答', 'Questions for every store'],
  'ls.af.sub': ['写一次，各店的消息助手都会用（和店铺自己的问答一起）。保存就生效，不用下发；门店改不了。', 'Written once, every store\'s assistant answers from them as well as from the store\'s own. They work once saved, with no hand-down; the stores cannot change them.'],
  'ls.af.count': ['{n} / {max} 条', '{n} of {max}'],
  'ls.af.add': ['加一条', 'Add one'],
  'ls.af.q': ['顾客会怎么问', 'What customers ask'],
  'ls.af.a': ['助手怎么回答', 'What the assistant answers'],
  'ls.af.none': ['还没有总部通用问答', 'No questions for every store yet'],
  'ls.af.edit': ['修改', 'Edit'],
  'ls.af.del': ['删除', 'Delete'],
  'ls.af.del_confirm': ['删掉这条？各店的消息助手马上不再用它。', 'Delete it? No store\'s assistant will use it from now on.'],
  'ls.af.saved': ['已保存，各店的消息助手马上就用', 'Saved: every store\'s assistant uses it now'],
  'kb.hq.title': ['总部通用问答', 'From the head office'],
  'kb.hq.hint': ['总部写的，各店的消息助手都会用；门店改不了，要改请找总部。', 'Written by the head office for every store\'s assistant; the store cannot change them.'],
  'kb.hq.tag': ['总部', 'Head office'],
})
