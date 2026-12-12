// Texts of a merchant's chain block on the platform's merchant page
// (docs/CHAIN_DESIGN.md §15, Q3), [zh, en]: the platform back office speaks
// Chinese and English only.
import { extend } from '../../i18n'
import type { HQGroup } from '../../hq'

export interface AdminChain {
  self_open: boolean; max_stores: number | null; stores: number; groups: HQGroup[]
  people: { user_id: number; name: string; username: string; role: string }[]
  closed: { id: number; name: string; city: string; closed_at: string }[]
}

extend({
  'ad.ch.title': ['连锁', 'Chain'],
  'ad.ch.hint': ['两家及以上门店的商户有总部；老板可以自己开分店', 'A merchant with two or more stores has a head office; its boss may open stores'],
  'ad.ch.self': ['自己开分店', 'Opens stores itself'],
  'ad.ch.self_on': ['允许', 'Allowed'],
  'ad.ch.self_off': ['不允许（只能平台开）', 'No (the platform opens them)'],
  'ad.ch.max': ['最多几家门店', 'At most'],
  'ad.ch.max_n': ['{n} 家（已开 {m} 家）', '{n} ({m} open)'],
  'ad.ch.nolimit_n': ['不限（已开 {m} 家）', 'No limit ({m} open)'],
  'ad.ch.edit': ['改开店规则', 'Change the rules'],
  'ad.ch.max_ph': ['留空 = 不限', 'Empty = no limit'],
  'ad.ch.groups': ['门店组', 'Store groups'],
  'ad.ch.people': ['总部角色', 'HQ roles'],
  'ad.ch.closed': ['已关的店', 'Closed stores'],
  'ad.ch.view': ['只读进入总部', 'View the head office'],
  'ad.ch.role.boss': ['老板', 'Boss'],
  'ad.ch.role.admin': ['总部管理员', 'HQ admin'],
  'ad.ch.role.area': ['区域经理', 'Area manager'],
  'ad.ch.role.finance': ['财务', 'Finance'],
})
