// The store's side of 求职招聘 (docs/SECONDHAND_JOBS_DESIGN.md §7.2, §7.5):
// "员工 → 招聘" with its jobs and applications, and the texts of those pages.
import { ApiError, del, get, newKey, post, put } from './api'
import { extend, money, t } from './i18n'
import { jobError, type DealSide, type DealView, type GigDate, type HireCategory, type HireIndustry, type JobDetail, type JobLang, type JobShift, type SeekerCard } from './jobs'
import type { ModAction, PostAction, PostFace, PostMedia } from './posts'
import type { Presence } from './presence'

export type { HireCategory } from './jobs'
// category: '' every kind of job, else the minimum of that kind (docs/OPEN_HIRING_DESIGN.md §6.3)
export interface MinWage { id: number; country: string; region: string; category?: string; amount: number; unit: string; currency: string; since: string; source: string; note: string }
export interface JobForm {
  // the kinds of job a merchant may post, of the industries; industry: the
  // one the form opens on (the last job's, else the store's own, §5.4)
  categories: HireCategory[]; industries: HireIndustry[]; industry: string; hire_only?: boolean; min_wage_block?: boolean
  perks: string[]; langs: string[]; shifts: JobShift[]; currency: string; address: string; located: boolean
  min_wage?: MinWage; brands: PostFace[]; brand_ids: number[]; job_days: number; jobs_on: boolean; off_until?: string; off_forever?: boolean
  write?: boolean // "帮我写描述" is on
}
export interface JobIn {
  brand_id: number; category: string; title: string; kind: string; headcount: number; pay_min: number; pay_max: number; pay_unit: string
  pay_note: string; shifts: JobShift[]; hours_note: string; days_week: number; hours_week: number; perks: string[]; langs: JobLang[]
  experience: string; permit: string; body: string; lang: string; photos: PostMedia[]
  // a one-off job (§6.2): its days and about how many hours
  gig_dates: GigDate[]; gig_hours: number
}
export interface JobCheck {
  checks: Record<string, boolean>; found: Record<string, string[]>; flags: string[]; held: boolean; min_wage?: MinWage; median_hour?: number
  // rule: the rule of the channel the job breaks; min_wage_block: the country blocks a pay under the minimum
  rule?: number; min_wage_block?: boolean
}
export interface StoreJob extends JobDetail {
  held: boolean; flags: string[]; views: number; applies: number; waiting: number; created_at: string; action?: PostAction; brand_id: number; reminded?: boolean
}
export interface StoreApplication {
  id: number; job_id: number; job_title: string; job_category: string; status: string; reject_reason?: string; card: SeekerCard | null
  phone?: string; permit_ok: boolean; permit: string; note?: string; interview?: Record<string, any>; at: string; seen_at?: string
  thread_id: number; unread: number; last_text: string; last_at?: string; hired_user_id?: number; deal?: DealView | null
  marked?: { at: string; by: string } // someone at the store marked it unread (docs/READ_RECEIPT_DESIGN.md §6.3)
  presence?: Presence // on the list: the applicant online, or when they were (docs/IM_UX_DESIGN.md §6.18)
}
export interface StaffPost { kind: 'station' | 'packing' | 'rider'; station_id?: number | null }
export interface HireDraft { display_name: string; phone: string; role: string; post_kind: string; posts: StaffPost[]; category: string }
export interface NewStaff { username: string; password: string; display_name: string; phone: string; role: string; posts: StaffPost[] }

export const CHECKS = ['pay', 'place', 'fee', 'discrim', 'contact', 'abroad', 'banned'] as const
// asking: those who only asked (先问一句), a tab when there are any
export const APP_TABS = ['new', 'asking', 'talking', 'interview', 'hired', 'rejected', 'ended'] as const
export const appTabs = (counts: Record<string, number>, on: string) => APP_TABS.filter(s => s !== 'asking' || on === s || !!counts[s])
// who it is: one who only asked may go by no name here
export const appName = (a: StoreApplication) => a.card?.name || (a.status === 'asking' ? t('hr.a.asker') : '—')
export const appAbout = (a: StoreApplication) => t(a.status === 'asking' ? 'hr.a.asked_about' : 'hr.a.applied_to', { title: a.job_title })
export const REJECT_REASONS = ['experience', 'hours', 'language', 'distance', 'filled', 'other'] as const

const hb = (bid: number) => `/merchant/branches/${bid}/hire`
export const hireForm = (bid: number) => get<JobForm>(hb(bid) + '/form')
export const hireCheck = (bid: number, job: JobIn, id = 0) => post<JobCheck>(hb(bid) + '/check' + (id ? `?id=${id}` : ''), job)
export const storeJobList = (bid: number) => get<{ jobs: StoreJob[] }>(hb(bid) + '/posts')
// writeJob: the description written from the form and a few words (§7.2), into the box, not posted
export const writeJob = (bid: number, job: JobIn, hint: string) => post<{ text: string }>(hb(bid) + '/write', { ...job, hint })
export const createJob = (bid: number, job: JobIn, key = newKey()) => post<{ id: number; status: string; flags: string[] }>(hb(bid) + '/posts', job, { 'Idempotency-Key': key })
export const storeJob = (bid: number, id: number) => get<StoreJob>(hb(bid) + `/posts/${id}`)
export const editJob = (bid: number, id: number, job: JobIn) => put<{ id: number; status: string; flags: string[] }>(hb(bid) + `/posts/${id}`, job)
export const deleteJob = (bid: number, id: number) => del(hb(bid) + `/posts/${id}`)
export const jobPhase = (bid: number, id: number, phase: 'open' | 'full' | 'closed') => post(hb(bid) + `/posts/${id}/phase`, { phase })
export const renewJob = (bid: number, id: number) => post(hb(bid) + `/posts/${id}/renew`)
export const storeApps = (bid: number, status: string, job = 0) =>
  get<{ applications: StoreApplication[]; counts: Record<string, number> }>(hb(bid) + `/applications?status=${status}${job ? '&job=' + job : ''}`)
export const storeApp = (bid: number, id: number) => get<StoreApplication>(hb(bid) + `/applications/${id}`)
export const storeDeal = (bid: number, id: number): DealSide => ({ base: hb(bid) + `/applications/${id}` })
// 标为未读 for the whole store, and 全部标为已读 (docs/READ_RECEIPT_DESIGN.md §6.3)
export const markApp = (bid: number, id: number, unread: boolean) => put(hb(bid) + `/applications/${id}/mark`, { unread })
export const readAllApps = (bid: number) => post<{ read: number }>(hb(bid) + '/applications/read-all')
export const setInterview = (bid: number, id: number, at: string, who: string, bring: string) => post(hb(bid) + `/applications/${id}/interview`, { at, who, bring })
export const rejectApp = (bid: number, id: number, reason: string) => post(hb(bid) + `/applications/${id}/reject`, { reason })
export const askPhone = (bid: number, id: number) => post(hb(bid) + `/applications/${id}/phone-ask`)
export const hireDraft = (bid: number, id: number) => get<HireDraft>(hb(bid) + `/applications/${id}/hire-draft`)
export const hireApplicant = (bid: number, id: number, addStaff: boolean, staff: NewStaff | null) =>
  post<{ user_id?: number }>(hb(bid) + `/applications/${id}/hire`, { add_staff: addStaff, staff: staff ?? undefined })
export const hireSeen = (bid: number) => post(hb(bid) + '/seen')
export const hireActions = (bid: number) => get<{ actions: ModAction[] }>(hb(bid) + '/actions')
export const hireAppeal = (bid: number, id: number, text: string) => post(hb(bid) + `/actions/${id}/appeal`, { text })

export const blankJob = (f: JobForm): JobIn => ({
  brand_id: f.brand_ids[0] ?? 0, category: (f.categories.find(c => c.industry === f.industry) ?? f.categories[0])?.code ?? 'waiter', title: '', kind: 'full', headcount: 1, pay_min: 0, pay_max: 0,
  pay_unit: 'day', pay_note: '', shifts: [], hours_note: '', days_week: 0, hours_week: 0, perks: [], langs: [], experience: 'any', permit: '',
  body: '', lang: '', photos: [], gig_dates: [], gig_hours: 0,
})
export const jobInOf = (j: StoreJob): JobIn => ({
  brand_id: j.brand_id, category: j.category, title: j.title, kind: j.kind, headcount: j.headcount, pay_min: j.pay_min, pay_max: j.pay_max,
  pay_unit: j.pay_unit, pay_note: j.pay_note ?? '', shifts: j.shifts.map(s => ({ ...s })), hours_note: j.hours_note ?? '', days_week: j.days_week ?? 0,
  hours_week: j.hours_week ?? 0, perks: [...j.perks], langs: j.langs.map(l => ({ ...l })), experience: j.experience, permit: j.permit,
  body: j.body, lang: j.lang, photos: [...j.photos], gig_dates: (j.gig_dates ?? []).map(d => ({ ...d })), gig_hours: j.gig_hours ?? 0,
})
export const minWageText = (w: MinWage) => money(w.amount, w.currency) + t('jb.per.' + w.unit)

// hireError: the store's words for what stopped it
export function hireError(e: unknown): string {
  if (!(e instanceof ApiError)) return jobError(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'JOB_CHECK':
      // work the channel does not take: which rule (docs/OPEN_HIRING_DESIGN.md §7.1)
      if (((d.failed ?? []) as string[]).includes('banned') && d.rule) return t('hr.e.banned', { rule: t('hr.rule.' + d.rule) })
      return t('hr.e.check', { items: ((d.failed ?? []) as string[]).map(c => t('hr.ck.' + c)).join('、') })
    case 'CATEGORY_NOT_MERCHANT': return t('jb.e.cat_person')
    case 'GIG_DATES': return t('jb.e.gig_dates')
    case 'PAY_RANGE': return t('hr.e.pay')
    case 'PERMIT_NEEDED': return t('hr.e.permit')
    case 'NEED_ADDRESS': return t('hr.need_addr')
    case 'JOB_REPEAT': return t('hr.e.repeat')
    case 'DAILY_LIMIT': return t(d.what === 'jobs_live' ? 'hr.e.live' : 'hr.e.day', { n: d.limit ?? 0 })
    case 'JOB_FOLDED': return t('hr.e.folded')
    case 'HIRE_OFF': return t('hr.e.off')
    case 'HIRED': return t('hr.e.hired')
    case 'PHONE_ASKED': return t('hr.e.phone_asked')
    case 'BRAND_UNKNOWN': return t('hr.e.brand')
    case 'AI_WRITE_OFF': return t('hr.w.e_off')
    case 'AI_WRITE_LIMIT': return t('hr.w.e_limit')
    case 'AI_WRITE_FAILED': return t('hr.w.e_failed')
    case 'APPEALED': return t('fd.e_appealed')
    case 'APPEAL_LATE': return t('fd.e_appeal_late')
  }
  return jobError(e)
}

extend({
  'hr.intro': ['给本店招人：发职位，附近找工作的人在商城“求职招聘”里看到；看投递、约面试，录用后直接加为员工。', 'Hire for this store: jobs show in the mall\'s Jobs channel; read applications, set interviews, and add who you hire as staff.'],
  'hr.tab.jobs': ['职位', 'Jobs'], 'hr.tab.apps': ['应聘', 'Applications'], 'hr.new': ['发职位', 'Post a job'],
  'hr.off_until': ['平台暂停了本店发职位，到 {day}。点单不受影响。', 'The platform stopped this store posting jobs until {day}. Ordering goes on.'],
  'hr.off_forever': ['平台已停用本店的招聘。点单不受影响。', 'The platform stopped this store posting jobs. Ordering goes on.'],
  'hr.jobs_off': ['本店所在国家暂时没有开放求职招聘', 'Jobs are not open in this store\'s country yet'],
  'hr.need_addr': ['先在“设置”里填好门店地址和地图定位：职位的工作地点就是门店地址', 'Set the store\'s address and map pin in Settings first: a job is at the store'],
  'hr.empty': ['还没有发过职位。发一个，附近找工作的人在商城“求职招聘”就能看到。', 'No jobs yet. Post one and people near you see it in the mall\'s Jobs channel.'],
  // the store's jobs
  'hr.st.published': ['招聘中', 'Hiring'], 'hr.st.pending': ['审核中', 'Being checked'], 'hr.st.folded': ['被举报，暂时隐藏', 'Reported; hidden for now'],
  'hr.st.removed': ['已被平台删除', 'Taken down by the platform'],
  'hr.ph.full': ['已招满', 'Filled'], 'hr.ph.closed': ['已关闭', 'Closed'], 'hr.ph.expired': ['已过期', 'Expired'],
  'hr.views': ['{n} 人看过', '{n} views'], 'hr.applies': ['{n} 人投递', '{n} applied'], 'hr.waiting': ['{n} 份新投递', '{n} new'],
  'hr.expires': ['{day} 到期', 'Until {day}'], 'hr.reminded': ['快到期了，记得续期', 'Ends soon; renew it'],
  'hr.edit': ['编辑', 'Edit'], 'hr.mark_full': ['已招满', 'Filled'], 'hr.close': ['关闭', 'Close'], 'hr.reopen': ['重新开放', 'Reopen'],
  'hr.renew': ['续期', 'Renew'], 'hr.delete': ['删除', 'Delete'], 'hr.see_apps': ['看投递', 'Applications'],
  'hr.delete_confirm': ['删除后顾客看不到了，还在进行的投递会收到“职位已关闭”。确定删除？', 'Customers will no longer see it and open applications are told it closed. Delete?'],
  'hr.full_confirm': ['标记已招满后，还在进行的投递会收到“职位已关闭”。确定？', 'Open applications will be told the job closed. Mark it filled?'],
  'hr.close_confirm': ['关闭后不再收新的投递，还在进行的投递会收到“职位已关闭”。确定关闭？', 'No new applications once closed, and open ones will be told the job closed. Close it?'],
  'hr.removed_why': ['违反规范第 {rule} 条', 'Breaks rule {rule}'],
  'hr.held_note': ['新店或 30 天内被处理过的门店，职位要平台先看一眼才上线，一般 1 小时内。', 'For a new store, or one dealt with in the last 30 days, the platform looks at each job before it goes out; usually within an hour.'],
  'hr.flag.low_pay': ['可能低于当地最低工资', 'May be under the local minimum wage'],
  'hr.flag.high_pay': ['远高于本城同类职位，平台先审', 'Far above similar jobs in the city: the platform looks first'],
  'hr.flag.new_store': ['新店期，平台先审', 'New store: the platform looks first'],
  'hr.flag.struck': ['30 天内被处理过，平台先审', 'Dealt with in the last 30 days: the platform looks first'],
  'hr.flag.words': ['有需要平台看一眼的词', 'Some words need a look from the platform'],
  // open to every industry (docs/OPEN_HIRING_DESIGN.md §7)
  'hr.flag.risky': ['有常被骗子用的词（如日结、中介），平台先审', 'Words scams often use (daily pay, agency): the platform looks first'],
  'hr.flag.role': ['这个岗位每条都由平台先审', 'The platform looks at every job of this kind first'],
  'hr.flag.brand': ['店名疑似冒用品牌，平台先审', 'The name may borrow a brand: the platform looks first'],
  'hr.flag.same_ip': ['和别的商家在同一个网络注册，平台先审', 'Signed up from the same network as another business: the platform looks first'],
  'hr.flag.mixed': ['一周内发了 3 个以上行业的职位，平台先审', 'Jobs in 3 or more industries this week: the platform looks first'],
  'hr.ck.banned': ['不是平台不收的工作', 'Work the channel takes'], 'hr.ck.min_wage_ok': ['不低于当地最低工资', 'At least the local minimum wage'],
  'hr.ck.words': ['没有不允许的词', 'No words that are not allowed'],
  'hr.ck.min_wage_block': ['这里法律规定招聘不能低于最低工资，低于的发不出去', 'The law here does not allow a job paying under the minimum wage'],
  'hr.e.banned': ['这类工作平台不收（招聘规范：{rule}），请改一下', 'The channel does not take this work ({rule}); please change it'],
  'hr.rule.1': ['刷单、点赞、做任务', 'fake orders, likes or tasks'], 'hr.rule.2': ['远程、在家兼职', 'work from home or online'],
  'hr.rule.3': ['代收代付、借卡、转寄', 'passing on money or parcels, lending a bank card'], 'hr.rule.4': ['博彩、电诈', 'gambling or online scams'],
  'hr.rule.5': ['陪酒、色情、擦边', 'hostess or sexual work'], 'hr.rule.6': ['传销、加盟', 'pyramid schemes or paying to join'],
  'hr.rule.7': ['放贷、带单', 'lending or trading calls'], 'hr.rule.8': ['违法和身体', 'illegal work or selling the body'],
  'hr.rule.10': ['中介、代招', 'agencies or hiring for others'],
  'hr.f.industry': ['行业', 'Industry'], 'hr.f.gig': ['哪几天（最多 14 天）', 'Which days (up to 14)'], 'hr.f.gig_add': ['加一天', 'Add a day'],
  'hr.f.gig_hours': ['大约几个小时', 'About how many hours'], 'hr.f.gig_hint': ['临时工到最后一天就自动结束', 'A one-off job ends by itself after its last day'],
  'hr.f.prereview': ['这个岗位发了以后平台先看一眼再上线', 'The platform looks at a job of this kind before it goes out'],
  // the form (§7.2)
  'hr.f.new': ['发职位', 'Post a job'], 'hr.f.edit': ['编辑职位', 'Edit the job'],
  'hr.f.brand': ['用哪个品牌发', 'Post as'], 'hr.f.category': ['岗位类别', 'Kind of job'],
  'hr.f.title': ['职位名称', 'Title'], 'hr.f.title_ph': ['例如“中餐炒锅师傅”“周末兼职服务员”', 'For example "Wok cook" or "Weekend waiter"'],
  'hr.f.kind': ['类型', 'Type'], 'hr.f.headcount': ['招几人', 'How many'],
  'hr.f.pay': ['工资（必填范围）', 'Pay (a range)'], 'hr.f.pay_min': ['最低', 'From'], 'hr.f.pay_max': ['最高', 'To'],
  'hr.f.pay_note_ph': ['另有（选填），例如“另有小费和提成”', 'Also (optional), for example "plus tips"'],
  'hr.f.hours': ['工作时间', 'Hours'], 'hr.f.shifts_hint': ['从本店班次里勾，或者自己写', 'Tick the store\'s shifts or write them'],
  'hr.f.hours_note_ph': ['例如“周末全天，平日晚市”', 'For example "weekends, weekday evenings"'],
  'hr.f.days_week': ['每周几天', 'Days a week'], 'hr.f.hours_week': ['每周约几小时', 'Hours a week'],
  'hr.f.perks': ['福利', 'Perks'], 'hr.f.langs': ['语言', 'Languages'], 'hr.f.lang_hint': ['语言能力可以要求，民族不可以（“会说普通话”可以，“限华人”不行）', 'You may ask for a language, never a people ("speaks Mandarin" is fine, "Chinese only" is not)'],
  'hr.f.experience': ['经验', 'Experience'], 'hr.f.permit': ['工作身份（必选一项）', 'Right to work (pick one)'],
  'hr.f.body': ['描述', 'Description'],
  'hr.w.go': ['帮我写描述', 'Write it for me'], 'hr.w.busy': ['正在写…', 'Writing…'],
  'hr.w.hint_ph': ['补充几句（选填）：比如“周末忙，要能搬货”', 'A few words (optional), e.g. "busy weekends, some lifting"'],
  'hr.w.note': ['先选好职位类型、名称和工资，AI 按表单写一段，你改好再发布；不会编造待遇', 'Choose the kind, name and pay first. AI writes from the form for you to change before posting; it makes nothing up'],
  'hr.w.replace': ['用 AI 写的描述替换现在的内容？', 'Replace the description with what AI wrote?'],
  'hr.w.e_off': ['平台还没有开通帮写', 'Writing help is not set up yet'],
  'hr.w.e_limit': ['今天的帮写次数用完了，明天再来', 'Today\'s writing help is used up; try again tomorrow'],
  'hr.w.e_failed': ['这次没写出来，补充几句再试试', 'Nothing came out this time; add a few words and try again'],
  'hr.f.body_ph': ['工作内容、要求、怎么来上班等，最多 1000 字。不能写联系方式和链接，不能写年龄、性别、相貌、婚育、籍贯、民族、宗教的要求，不能向求职者收任何费用。',
    'What the work is and what it asks, up to 1000 characters. No contacts or links; nothing about age, sex, looks, marriage, birthplace, people or religion; never ask an applicant for money.'],
  'hr.f.photos': ['照片（店内、后厨、宿舍，最多 6 张，可不传）', 'Pictures (the store, the kitchen, housing; up to 6, optional)'],
  'hr.f.add_photo': ['加照片', 'Add pictures'], 'hr.f.place': ['工作地点', 'Where'], 'hr.f.place_hint': ['就是门店地址，不能填别的地方', 'The store\'s address; nowhere else'],
  'hr.f.days': ['有效期 {n} 天，到期前 3 天提醒续期；招满了点“已招满”', 'Open {n} days, with a reminder 3 days before; mark it filled when it is'],
  'hr.f.publish': ['发布', 'Post'], 'hr.f.save': ['保存', 'Save'], 'hr.f.cancel': ['取消', 'Cancel'], 'hr.f.uploading': ['正在上传…', 'Uploading…'],
  'hr.f.shift_ph': ['班次名', 'Shift'], 'hr.f.add_shift': ['加一个时间段', 'Add hours'],
  'hr.preview': ['顾客看到的样子', 'What applicants see'],
  'hr.saved_published': ['已发布，附近找工作的人现在就能看到', 'Posted: people near you can see it now'],
  'hr.saved_pending': ['已提交，平台看过后上线', 'Sent: it goes out once the platform has looked at it'],
  'hr.saved': ['已保存', 'Saved'],
  // the checks beside the form
  'hr.ck.title': ['发前检查', 'Before it goes out'],
  'hr.ck.pay': ['工资已填', 'Pay given'], 'hr.ck.place': ['工作地点是本店地址', 'The work is at this store'], 'hr.ck.fee': ['没有收费', 'No fee asked'],
  'hr.ck.discrim': ['没有歧视条件', 'No discrimination'], 'hr.ck.contact': ['没有站外联系方式', 'No outside contacts'], 'hr.ck.abroad': ['没有别处的工作地点', 'No work somewhere else'],
  'hr.ck.found': ['要删掉：{words}', 'Take out: {words}'],
  'hr.ck.held': ['这个职位会先由平台看一眼再上线', 'The platform will look at this job before it goes out'],
  'hr.ck.min_wage': ['当地最低工资参考：{pay}', 'Local minimum wage: {pay}'],
  'hr.ck.median': ['本城同类职位约 {pay}/时', 'Similar jobs here pay about {pay}/hr'],
  // applications (§7.5)
  'hr.a.new': ['新投递', 'New'], 'hr.a.talking': ['沟通中', 'Talking'], 'hr.a.interview': ['约面试', 'Interview'], 'hr.a.hired': ['已录用', 'Hired'],
  'hr.a.rejected': ['不合适', 'Not a match'], 'hr.a.ended': ['已撤回 / 关闭', 'Withdrawn / closed'], 'hr.a.all_jobs': ['全部职位', 'All jobs'],
  'hr.a.tip': ['只看得到投给本店的名片；投递 24 小时没处理，每天早上汇总提醒一次。', 'You only see cards sent to this store. Applications left a day are listed in a morning reminder.'],
  'hr.a.none': ['这里还没有投递', 'Nothing here yet'], 'hr.a.pick': ['点左边的投递查看', 'Pick an application on the left'],
  'hr.a.applied_to': ['投：{title}', 'For: {title}'], 'hr.a.new_mark': ['新', 'New'],
  'hr.a.note': ['留言', 'Note'],
  'hr.a.asking': ['先问一句', 'Questions'], 'hr.a.asked_about': ['问：{title}', 'About: {title}'], 'hr.a.asker': ['求职者', 'Job seeker'],
  'hr.a.only_asked': ['对方只是先问一句，还没投递，所以没有名片和手机号。你回了，对方才能接着写。', 'They only asked and have not applied, so there is no card or phone. Once you answer, they can write on.'],
  'hr.a.phone': ['手机号', 'Phone'], 'hr.a.no_phone': ['对方没给手机号', 'No phone given'], 'hr.a.permit_ok': ['已确认符合工作身份要求', 'Says they have the right to work'],
  'hr.a.do_interview': ['约面试', 'Interview'], 'hr.a.do_reject': ['不合适', 'Not a match'], 'hr.a.do_hire': ['录用', 'Hire'],
  'hr.a.ask_phone': ['请对方给手机号', 'Ask for their phone'], 'hr.a.reason': ['原因：{reason}', 'Reason: {reason}'],
  'hr.a.hired_staff': ['已加为员工', 'Added as staff'], 'hr.a.reply_as': ['以 {name} 回复', 'Reply as {name}'],
  'hr.iv.title': ['约面试', 'Set an interview'], 'hr.iv.at': ['时间', 'When'], 'hr.iv.who': ['找谁', 'Ask for'], 'hr.iv.who_ph': ['例如“到店说找王经理”', 'For example "Ask for Mr Wang"'],
  'hr.iv.bring': ['带什么', 'Bring'], 'hr.iv.bring_ph': ['例如“健康证（有的话）”', 'For example "a health card, if you have one"'],
  'hr.iv.where': ['地点：本店（{address}）', 'Where: this store ({address})'], 'hr.iv.send': ['发面试卡', 'Send the card'],
  'hr.rj.title': ['标记不合适', 'Not a match'], 'hr.rj.hint': ['系统会用客气的固定话术通知对方；原因只给你自己统计，不发给对方。', 'A polite note goes to them; the reason is for your own records only.'],
  'hr.rj.experience': ['经验不够', 'Experience'], 'hr.rj.hours': ['时间对不上', 'Hours'], 'hr.rj.language': ['语言', 'Language'],
  'hr.rj.distance': ['离得远', 'Too far'], 'hr.rj.filled': ['已招到人', 'Filled'], 'hr.rj.other': ['其他', 'Other'], 'hr.rj.send': ['确认', 'Confirm'],
  'hr.h.title': ['录用{name}，加为员工', 'Hire {name} as staff'],
  'hr.h.hint': ['预填员工页“新建员工”，确认后照常建员工，记录来自这次投递', 'The staff form filled in from the application; the new staff member remembers where they came from'],
  'hr.h.add': ['同时加为员工', 'Add as staff'], 'hr.h.only': ['只标记录用（账号以后再建）', 'Only mark hired (add the account later)'],
  'hr.h.name': ['显示名', 'Display name'], 'hr.h.phone': ['手机号', 'Phone'], 'hr.h.phone_given': ['对方投递时给了', 'They gave it'],
  'hr.h.role': ['后台身份', 'Role'], 'hr.h.role_hint': ['按“{cat}”建议', 'Suggested for "{cat}"'], 'hr.h.posts': ['岗位', 'Posts'],
  'hr.h.posts_hint': ['员工工作台里能看到哪些任务', 'What they see in the workbench'], 'hr.h.packing': ['打包', 'Packing'],
  'hr.h.username': ['登录名', 'Username'], 'hr.h.password': ['初始密码（至少 8 位）', 'First password (8+ characters)'],
  'hr.h.note': ['{name}会收到录用通知（不含密码，请当面给账号）', '{name} is told they are hired (no password: give the account in person)'],
  'hr.h.go': ['录用并新建员工', 'Hire and add'], 'hr.h.go_only': ['录用', 'Hire'], 'hr.h.done': ['已录用', 'Hired'],
  'hr.h.no_staff_perm': ['你没有“管理员工”的权限，只能标记录用，账号请店主或经理建', 'You cannot manage staff: mark them hired and ask the owner or a manager to add the account'],
  'hr.h.owner_only': ['经理身份只有店主能给', 'Only the owner can make a manager'],
  // errors
  'hr.e.check': ['发前检查没通过：{items}', 'The checks did not pass: {items}'],
  'hr.e.pay': ['工资要写范围：最低和最高，按小时、天或月；最高不超过最低的 5 倍', 'Give the pay from and to, by the hour, day or month; the top at most five times the bottom'],
  'hr.e.permit': ['选一项工作身份要求', 'Pick the right-to-work option'], 'hr.e.repeat': ['同样的职位已经在招了', 'The same job is already up'],
  'hr.e.live': ['在招的职位最多 {n} 个', 'At most {n} jobs at a time'], 'hr.e.day': ['一天最多发 {n} 个职位', 'At most {n} jobs a day'],
  'hr.e.folded': ['这个职位被举报暂时隐藏，等平台处理后再改', 'The job was reported and is hidden; wait for the platform'],
  'hr.e.off': ['平台暂停了本店发职位', 'The platform stopped this store posting jobs'], 'hr.e.hired': ['已经录用了', 'Hired already'],
  'hr.e.phone_asked': ['已经请过对方给手机号了', 'You asked already'], 'hr.e.brand': ['这个品牌不在本店', 'That brand is not this store\'s'],
})
