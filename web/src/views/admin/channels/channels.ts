// The platform's side of the mall's two channels (docs/SECONDHAND_JOBS_DESIGN.md
// §11, §12): the settings page and the page of hiring stores. Texts are [zh, en].
import { del, get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import type { HireCategory, MinWage } from '../../../hiring'
import type { HireIndustry, HireTree } from '../../../jobs'

export interface ChannelLevel { new: number; normal: number; limited: number }
export interface ChannelRules {
  jobs_live: number; jobs_day: number; job_days: number; job_fold_score: number; job_high_pay_x: number; job_new_days: number
  job_new_orders: number; job_new_posts: number; job_sample_pct: number
  // a person's jobs (docs/OPEN_HIRING_DESIGN.md §4.1, §7.2)
  person_jobs_live: number; person_jobs_day: number; person_jobs_held: number; person_sample_pct: number; applies_new: number; applies_normal: number; applies_limited: number
  msgs_minute: number; msgs_minute_limited: number; deal_close_days: number; deal_keep_days: number
  listings_live: ChannelLevel; listings_day: ChannelLevel; deals_day: ChannelLevel; deals_day_no_order: number
  market_fold_score: number; market_high_usd: number; market_low_pct: number; listing_days: number; market_new_held: number
  market_sample_pct: number; market_categories: string[]; market_fill_day: number
}
export interface ChannelCountry {
  code: string; jobs_on: boolean; news_on: boolean; market: string; local_phone: boolean; market_age: number; apply_age: number; perks: string[]; saved: boolean; stores?: number
  // a job under the minimum wage cannot go out; merchants may sign up only to hire (docs/OPEN_HIRING_DESIGN.md §6.3, §4.3)
  min_wage_block: boolean; hire_only_signup: boolean
  // people may post jobs; a person whose phone is of another country has each job looked at first (§4.2)
  hire_person: boolean; hire_foreign_phone_hold: boolean
}
export interface ChannelSettings {
  rules: ChannelRules; countries: ChannelCountry[]; min_wages: MinWage[]; hire_categories: HireCategory[]; industries: HireIndustry[]; perks: string[]; country_perks: string[]
}
export interface HireStore {
  branch_id: number; name: string; merchant: string; country: string; city: string; open: number; total: number; applies: number
  hired: number; reports: number; removed: number; off_until?: string; off_forever?: boolean; last_post_at?: string
  // a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §4.3) and its industry
  hire_only?: boolean; industry?: string; flags?: string[]
}

const A = '/admin/channels'
export const channelSettings = () => get<ChannelSettings>(A)
export const saveChannelRules = (r: ChannelRules) => put<{ rules: ChannelRules }>(A + '/rules', r)
export const saveChannelCountry = (c: ChannelCountry) => put<{ country: ChannelCountry }>(`${A}/countries/${c.code}`, c)
export const saveMinWage = (w: MinWage) => w.id ? put<{ id: number }>(`${A}/min-wages/${w.id}`, w) : post<{ id: number }>(A + '/min-wages', w)
export const deleteMinWage = (id: number) => del(`${A}/min-wages/${id}`)
export const saveHireTree = (tree: HireTree) => put(A + '/hire-tree', tree)
export const hireStores = (q: string, filter: string) => get<{ stores: HireStore[] }>(`/admin/hire/stores?q=${encodeURIComponent(q)}&filter=${filter}`)
export const stopHiring = (id: number, days: number, rule: number, note: string) => post(`/admin/hire/stores/${id}/off`, { days, rule, note })
export const resumeHiring = (id: number) => post(`/admin/hire/stores/${id}/on`)

extend({
  'ad.ch.nav': ['二手和招聘设置', 'Market & jobs settings'], 'ad.hs.nav': ['招聘发布者', 'Who posts jobs'],
  'ad.ch.intro': ['按国家开关求职招聘、调年龄和福利；平台填的当地最低工资是发职位时的提示，勾了“低于最低工资不让发”的国家（如澳洲）低于的发不出去。', 'Turn jobs on by country, set ages and perks. The minimum wages here are hints on the form; where "Block under minimum wage" is ticked (Australia), a job paying less cannot go out.'],
  'ad.ch.wage_block': ['低于最低工资不让发', 'Block under minimum wage'], 'ad.ch.hire_only': ['可注册“只招人”', 'Hiring-only sign-up'],
  'ad.ch.hire_person': ['个人可发职位', 'People may post jobs'], 'ad.ch.foreign_hold': ['个人号码不是本国先审', 'Foreign phone: check first'],
  'ad.ch.r.person_jobs_live': ['个人同时在招最多', 'A person\'s open jobs at most'], 'ad.ch.r.person_jobs_day': ['个人每天新发最多', 'A person\'s new jobs a day at most'],
  'ad.ch.r.person_jobs_held': ['个人前几个职位先审', 'A person\'s first jobs checked first'], 'ad.ch.r.person_sample_pct': ['个人先发后审抽检 %', 'A person\'s jobs sampled after (%)'],
  'ad.ch.r.job_new_posts': ['只招人的商家前几个职位先审', 'A hiring-only merchant\'s first jobs checked first'],
  'ad.ch.w.cat': ['岗位（空 = 所有岗位）', 'Job (empty = every job)'], 'ad.ch.w.all_cats': ['所有岗位', 'Every job'],
  'ad.ch.tree': ['行业和岗位', 'Industries and jobs'],
  'ad.ch.tree_hint': ['调顺序、开关、改叫法（不填用默认名）；岗位勾谁能发（个人发布第二批才开）、要不要每条先审。不能删，不要的关掉。', 'Order, switch, rename (empty keeps the usual name); for each job, who may post it (people come in the second part) and whether every one is checked first. Nothing is deleted: switch off what you no longer want.'],
  'ad.ch.t.ind': ['行业', 'Industry'], 'ad.ch.t.name_zh': ['中文叫法', 'Chinese name'], 'ad.ch.t.name_en': ['英文叫法', 'English name'],
  'ad.ch.t.cats_of': ['{ind} 的岗位', 'Jobs in {ind}'], 'ad.ch.t.who_m': ['商家', 'Business'], 'ad.ch.t.who_p': ['个人', 'Person'],
  'ad.ch.t.prereview': ['每条先审', 'Check each'], 'ad.ch.t.code': ['代码（小写英文）', 'Code (small letters)'],
  'ad.ch.t.add_ind': ['加一个行业', 'Add an industry'], 'ad.ch.t.add_cat': ['加一个岗位', 'Add a job'], 'ad.ch.t.n': ['{n} 个岗位', '{n} jobs'],
  'ad.hs.hire_only': ['只招人', 'Hiring only'], 'ad.hs.who_store': ['门店和商家', 'Stores and businesses'], 'ad.hs.f.hire_only': ['只招人', 'Hiring only'],
  'ad.ch.countries': ['国家', 'Countries'], 'ad.ch.code': ['国家', 'Country'], 'ad.ch.stores': ['门店', 'Stores'],
  'ad.ch.jobs_on': ['求职招聘', 'Jobs'], 'ad.ch.apply_age': ['投递年龄', 'Age to apply'], 'ad.ch.perks': ['本国福利', 'Local perks'],
  'ad.ch.news_on': ['新闻', 'News'], 'ad.ch.market': ['二手闲置', 'Market'], 'ad.ch.m.open': ['开放', 'Open'], 'ad.ch.m.view': ['只看', 'View only'], 'ad.ch.m.off': ['关闭', 'Off'],
  'ad.ch.market_age': ['发闲置年龄', 'Age to sell'], 'ad.ch.local_phone': ['要本地手机号', 'Local phone needed'],
  'ad.ch.default': ['默认（未保存）', 'Default (not saved)'], 'ad.ch.save': ['保存', 'Save'], 'ad.ch.saved': ['已保存', 'Saved'],
  'ad.ch.rules': ['招聘规则', 'Job rules'],
  'ad.ch.mrules': ['二手规则', 'Market rules'],
  'ad.ch.r.listings_live': ['在卖闲置上限（新 / 普通 / 受限）', 'Listings up at once (new / normal / limited)'],
  'ad.ch.r.listings_day': ['每天最多发闲置（新 / 普通 / 受限）', 'Listings a day (new / normal / limited)'],
  'ad.ch.r.deals_day': ['每天最多发起会话（新 / 普通 / 受限）', 'Chats started a day (new / normal / limited)'],
  'ad.ch.r.deals_day_no_order': ['没下过单的号每天最多发起会话', 'Chats a day for those without an order'],
  'ad.ch.r.listing_days': ['闲置有效天数', 'Days a listing stays up'],
  'ad.ch.r.market_new_held': ['新卖家前几件先审', 'A new seller\'s first listings checked first'],
  'ad.ch.r.market_high_usd': ['单价超过多少美元先审', 'Price (US dollars) above which it is checked first'],
  'ad.ch.r.market_low_pct': ['低于同城同类中位数百分之几先审', 'Below this % of the city\'s middle price it is checked first'],
  'ad.ch.r.market_fold_score': ['举报分到多少先隐藏', 'Report score that hides a listing'],
  'ad.ch.r.market_sample_pct': ['先发后审抽检 %', 'Sample checked after (%)'],
  'ad.ch.r.market_fill_day': ['“帮我填”每人每天次数（0 关闭；模型用社区设置里的帮写模型）', '"Fill in for me" per person a day (0 off; uses the writing model of the community settings)'],
  'ad.ch.r.market_cats': ['闲置分类（勾选的显示，按顺序）', 'Kinds of listing (ticked are shown, in order)'],
  'ad.ch.r.jobs_live': ['一家店在招职位上限', 'Jobs a store may have up'], 'ad.ch.r.jobs_day': ['一家店一天最多发', 'Jobs a store may post a day'],
  'ad.ch.r.job_days': ['职位有效天数', 'Days a job stays up'], 'ad.ch.r.job_fold_score': ['举报分到多少先隐藏', 'Report score that hides a job'],
  'ad.ch.r.job_high_pay_x': ['高于同城同类中位数几倍先审', 'Times the city median that holds a job'],
  'ad.ch.r.job_new_days': ['新店期天数（先审后发）', 'New-store days (checked first)'], 'ad.ch.r.job_new_orders': ['完成多少单才不算新店', 'Orders before a store is not new'],
  'ad.ch.r.job_sample_pct': ['先发后审抽检 %', 'Sample checked after (%)'],
  'ad.ch.r.applies': ['每人每天投递上限（新 / 普通 / 受限）', 'Applications a day (new / normal / limited)'],
  'ad.ch.r.msgs': ['会话每分钟消息（普通 / 受限）', 'Messages a minute (normal / limited)'],
  'ad.ch.r.deal_close_days': ['结束后会话保留几天可回复', 'Days a conversation stays open after the end'],
  'ad.ch.r.deal_keep_days': ['会话记录保存天数', 'Days a conversation is kept'],
  'ad.ch.wages': ['当地最低工资参考', 'Local minimum wages'], 'ad.ch.w.region': ['地区（空 = 全国）', 'Region (empty = whole country)'],
  'ad.ch.w.amount': ['金额', 'Amount'], 'ad.ch.w.unit': ['单位', 'Unit'], 'ad.ch.w.since': ['起始日期', 'Since'], 'ad.ch.w.source': ['出处', 'Source'],
  'ad.ch.w.note': ['备注', 'Note'], 'ad.ch.w.add': ['加一条', 'Add'], 'ad.ch.w.edit': ['修改', 'Edit'], 'ad.ch.w.currency': ['币种（空 = 本国）', 'Money (empty = the country\'s)'], 'ad.ch.cancel': ['取消', 'Cancel'], 'ad.ch.w.delete': ['删除', 'Delete'], 'ad.ch.w.none': ['还没有填', 'None yet'],
  'ad.ch.cats': ['岗位类别', 'Kinds of job'], 'ad.ch.c.active': ['启用', 'On'], 'ad.ch.c.role': ['录用时建议身份', 'Suggested role'],
  'ad.ch.c.post': ['录用时建议岗位', 'Suggested post'], 'ad.ch.c.none': ['无', 'None'], 'ad.ch.c.station': ['工位', 'Station'],
  'ad.ch.c.packing': ['打包', 'Packing'], 'ad.ch.c.rider': ['骑手', 'Rider'], 'ad.ch.up': ['上移', 'Up'], 'ad.ch.down': ['下移', 'Down'],
  'ad.hs.intro': ['发过职位的门店和只招人的商家，在招的排前面，带风险标签。停用招聘只影响职位，接单照常。', 'Stores and hiring-only merchants that posted jobs, those hiring first, with their risk tags. Stopping only takes their jobs down; ordering goes on.'],
  'ad.hs.search': ['搜门店或商户', 'Search stores or merchants'], 'ad.hs.f.all': ['全部', 'All'], 'ad.hs.f.open': ['在招', 'Hiring'],
  'ad.hs.f.reported': ['被举报', 'Reported'], 'ad.hs.f.off': ['已停用', 'Stopped'],
  'ad.hs.store': ['发布者', 'Who'], 'ad.hs.place': ['地区', 'Place'], 'ad.hs.jobs': ['在招 / 全部', 'Open / all'], 'ad.hs.applies': ['投递', 'Applied'],
  'ad.hs.hired': ['录用', 'Hired'], 'ad.hs.reports': ['举报', 'Reports'], 'ad.hs.removed': ['被删', 'Removed'], 'ad.hs.last': ['最近发布', 'Last post'],
  'ad.hs.off': ['停用招聘', 'Stop hiring'], 'ad.hs.on': ['恢复招聘', 'Resume'], 'ad.hs.off_until': ['停用到 {day}', 'Stopped until {day}'],
  'ad.hs.off_forever': ['永久停用', 'Stopped for good'], 'ad.hs.days': ['停用多久', 'For how long'], 'ad.hs.d7': ['7 天', '7 days'], 'ad.hs.d30': ['30 天', '30 days'],
  'ad.hs.dforever': ['永久', 'For good'], 'ad.hs.rule': ['违反第几条', 'Rule broken'], 'ad.hs.note': ['备注（门店看不到）', 'Note (the store does not see it)'],
  'ad.hs.go': ['确认停用', 'Stop'], 'ad.hs.on_confirm': ['恢复这家店发职位？', 'Let this store post jobs again?'], 'ad.hs.none': ['没有门店', 'No stores'],
  // the community queue: jobs and messages of conversations (§8, §12)
  'cy.k_job': ['职位', 'Jobs'], 'cy.k_deal': ['会话消息', 'Messages'], 'cy.kind_job': ['职位', 'Job'], 'cy.kind_deal': ['会话消息', 'Message'],
  'cy.flags': ['先审原因', 'Held because'], 'cy.open_job': ['打开职位页', 'Open the job'], 'cy.thread': ['整段会话', 'The conversation'],
  'cy.side.customer': ['求职者', 'Applicant'], 'cy.side.other': ['门店', 'Store'], 'cy.side.system': ['系统', 'System'],
  'cy.rr.fee': ['向我收费', 'Asked for money'], 'cy.rr.place': ['工作地点不符', 'Not at the store'], 'cy.rr.pay': ['工资和写的不一样', 'Pay not as written'],
  'cy.rr.discrim': ['歧视', 'Discrimination'], 'cy.rr.filled': ['已招满还挂着', 'Already filled'],
  'cy.a.hire_off': ['停用招聘', 'Hiring stopped'], 'cy.reported_msg': ['被举报的这条', 'The reported message'],
  'cy.risk.contact': ['站外联系方式', 'Outside contact'], 'cy.risk.fee': ['收费', 'Fee'], 'cy.risk.money': ['要钱', 'Money'],
  'cy.risk.otp': ['验证码', 'Code'], 'cy.risk.papers': ['证件', 'Papers'], 'cy.risk.place': ['换地点', 'Other place'],
})
