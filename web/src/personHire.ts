// A person posting jobs (docs/OPEN_HIRING_DESIGN.md §6, §9): the form, the
// jobs and the applications in "我的 → 我的招聘", the platform's list of the
// people who post. The store's side is hiring.ts; the applicant's jobs.ts.
import { ref } from 'vue'
import { ApiError, del, get, newKey, post, put } from './api'
import { extend, intlTag, t } from './i18n'
import { hireError, type JobCheck, type JobIn, type MinWage, type StoreApplication, type StoreJob } from './hiring'
import { jobError, type DealSide, type HireCategory, type HireIndustry } from './jobs'
import type { MeetSpot } from './market'
import type { ModAction } from './posts'

export interface PersonHireForm {
  // need: what to do first ('rules': 18 or more and the rules of posting)
  need: string[]; name: string; merchant: boolean
  // on: people post jobs where the place of work is
  on: boolean; country: string; city: string; currency: string
  categories: HireCategory[]; industries: HireIndustry[]; perks: string[]; langs: string[]
  min_wage?: MinWage; min_wage_block: boolean; job_days: number
  live: number; live_max: number; today: number; today_max: number
  // held: the next job is looked at first; foreign: the phone is not of the country, each job is
  held: boolean; foreign: boolean
  off_until?: string; off_forever?: boolean; paused?: boolean; muted_until?: string
  waiting: number; posted: boolean
}
export interface PersonJobIn extends JobIn {
  poster_name: string; lat: number; lng: number; addr: string; area: string; live_in: boolean
}
export interface PersonPlace { lat: number; lng: number; addr: string; area: string; poster_name: string; live_in: boolean }
export interface MyHiringJob extends StoreJob { place?: PersonPlace; poster?: string; live_in?: boolean }
export interface HiringConv {
  id: number; status: string; job_id: number; job_title: string; name: string; thread_id: number; unread: number
  last_text: string; last_sender: 'me' | 'them' | 'system' | ''; last_at: string; open: boolean
}
// the platform's list (§13.3)
export interface HirePerson {
  customer_id: number; nickname: string; phone: string; country: string; city: string
  open: number; total: number; applies: number; hired: number; reports: number; blocks: number; removed: number
  off_until?: string; off_forever?: boolean; last_post_at?: string; flags: string[]
}
// a person's interview: at the place of work, a place to meet near it, or a public place
export interface PersonInterviewIn { at: string; who: string; bring: string; place: 'work' | 'meet' | 'public'; spot?: number; place_name?: string }

const h = '/customer/hire'
export const personHireForm = (lat?: number, lng?: number) => get<PersonHireForm>(h + '/form' + (lat != null && lng != null ? `?lat=${lat}&lng=${lng}` : ''))
export const takeHireRules = () => post(h + '/rules')
export const personHireCheck = (job: PersonJobIn, id = 0) => post<JobCheck>(h + '/check' + (id ? `?id=${id}` : ''), job)
export const myHiringJobs = () => get<{ posts: MyHiringJob[] }>(h + '/posts')
export const createPersonJob = (job: PersonJobIn, key = newKey()) => post<{ id: number; status: string; flags: string[] }>(h + '/posts', job, { 'Idempotency-Key': key })
export const myHiringJob = (id: number) => get<MyHiringJob>(h + `/posts/${id}`)
export const editPersonJob = (id: number, job: PersonJobIn) => put<{ id: number; status: string; flags: string[] }>(h + `/posts/${id}`, job)
export const deleteMyJob = (id: number) => del(h + `/posts/${id}`)
export const myJobPhase = (id: number, phase: 'open' | 'full' | 'closed') => post(h + `/posts/${id}/phase`, { phase })
export const renewMyJob = (id: number) => post(h + `/posts/${id}/renew`)
export const myHiringApps = (status: string, job = 0) =>
  get<{ applications: StoreApplication[]; counts: Record<string, number> }>(h + `/applications?status=${status}${job ? '&job=' + job : ''}`)
export const myHiringApp = (id: number) => get<StoreApplication>(h + `/applications/${id}`)
export const hiringDeal = (id: number): DealSide => ({ base: h + `/applications/${id}` })
export const myHiringInterview = (id: number, iv: PersonInterviewIn) => post(h + `/applications/${id}/interview`, iv)
export const myHiringMeetSpots = (id: number) => get<{ spots: MeetSpot[] }>(h + `/applications/${id}/meet-spots`)
export const myHiringReject = (id: number, reason: string) => post(h + `/applications/${id}/reject`, { reason })
export const myHiringAskPhone = (id: number) => post(h + `/applications/${id}/phone-ask`)
export const myHiringHire = (id: number) => post(h + `/applications/${id}/hire`)
export const myHiringSeen = () => post(h + '/seen')
export const myHiringActions = () => get<{ actions: ModAction[] }>(h + '/actions')

export const hirePersons = (q = '', filter = '') => get<{ persons: HirePerson[] }>(`/admin/hire/persons?q=${encodeURIComponent(q)}&filter=${filter}`)
export const stopPersonHiring = (id: number, days: number, rule: number, note: string) => post(`/admin/hire/persons/${id}/off`, { days, rule, note })
export const resumePersonHiring = (id: number) => post(`/admin/hire/persons/${id}/on`)

// the job just written, for its page "已提交" (kept while the page changes)
export const lastPosted = ref<{ id: number; status: string } | null>(null)

export const blankPersonJob = (f: PersonHireForm): PersonJobIn => ({
  brand_id: 0, category: f.categories[0]?.code ?? '', title: '', kind: 'full', headcount: 1, pay_min: 0, pay_max: 0, pay_unit: 'month', pay_note: '',
  shifts: [], hours_note: '', days_week: 0, hours_week: 0, perks: [], langs: [], experience: 'any', permit: '', body: '', lang: '', photos: [],
  gig_dates: [], gig_hours: 0, poster_name: f.name, lat: 0, lng: 0, addr: '', area: '', live_in: false,
})

// personHireError: what stopped the person, in their words
export function personHireError(e: unknown): string {
  if (!(e instanceof ApiError)) return jobError(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'HIRE_MERCHANT': return t('hp.e.merchant')
    case 'HIRE_NO_PLACE': return t('hp.e.no_place')
    case 'HIRE_PERSON_OFF': return t('hp.e.off_here')
    case 'HIRE_PAUSED': return t('hp.e.paused')
    case 'HIRE_OFF': return d.forever ? t('hp.off_forever') : t('hp.off_until', { day: d.until ? new Date(d.until).toLocaleDateString(intlTag()) : '' })
    case 'POSTER_NAME': return t('hp.e.name')
    case 'NEED_PLACE': return t('hp.e.place')
    case 'NEED_PLACE_NAME': return t('hp.e.place_name')
    case 'NO_SPOT': return t('hp.e.spot')
    case 'CATEGORY_NOT_PERSON': return t('hp.e.cat')
    case 'COMMUNITY_GATE': return t('hp.e.rules')
    case 'COMMUNITY_OFF': return t('hp.e.comm_off')
    case 'MUTED': return t('hp.e.muted')
    case 'DAILY_LIMIT': return t(d.what === 'jobs_live' ? 'hp.e.live' : 'hp.e.day', { n: d.limit ?? 0 })
  }
  return hireError(e)
}

extend({
  // 'hp.nav' (我的招聘) is in plaza.ts: the plaza's "我的" menu shows it before this file loads
  'hp.intro': ['家里或个人请人：发职位、看投递、约面试，都在这里。', 'Hiring for your home or a one-off job: post, read applications and set interviews here.'],
  // the gate (效果图 03)
  'hp.gate': ['发职位前确认几件事', 'Before you post'],
  'hp.gate_sub': ['个人只能给自己招人：家里请人、一次性找帮手。不要求下过单，不上传证件。', 'Only for yourself: help at home or a hand for a day. No order needed, no papers to upload.'],
  'hp.g.login': ['已登录，手机号已验证', 'Signed in, phone verified'], 'hp.g.age': ['我年满 18 岁', 'I am 18 or older'],
  'hp.g.rules': ['我同意招聘规范', 'I take the rules of posting jobs'],
  'hp.g.rules_list': ['不向求职者收任何钱 · 不写年龄、性别、民族这类条件 · 准确地址约面试时才给 · 只给自己招人，不能替别人招 · 生意上的岗位（店员、厨师等）请注册商家发',
    'Never ask applicants for money · No conditions of age, sex or people · The exact address comes with the interview · Only for yourself, never for others · Jobs of a business (shop staff, cooks) are posted by signing up as a business'],
  'hp.g.go': ['同意，开始写', 'Agree and start'],
  'hp.merchant': ['你是平台上的商家，请去商家后台发，职位上会显示你的店名。', 'You are a merchant here: post it in your back office, under your store name.'],
  'hp.merchant_go': ['去商家后台', 'Go to the back office'],
  'hp.off_until': ['平台暂停了你发职位，到 {day}。点单不受影响。', 'The platform stopped you posting jobs until {day}. Ordering goes on.'],
  'hp.off_forever': ['平台已停用你的招聘。点单不受影响。', 'The platform stopped you posting jobs. Ordering goes on.'],
  'hp.paused': ['有求职者拉黑或举报了你的职位，平台看过之后才能发新职位；已有的会话不受影响。', 'Applicants blocked or reported your jobs: you can post again once the platform has looked. Your conversations go on.'],
  'hp.muted': ['你在社区被禁言，禁言期间不能发职位', 'You are muted in the community and cannot post jobs until it ends'],
  'hp.off_here': ['工作地点所在国家暂时没有开放个人发职位', 'People cannot post jobs in this country yet'],
  // picking the kind (效果图 03)
  'hp.pick': ['请人做什么？', 'What is the job?'], 'hp.pick_sub': ['个人可以发这些岗位；店里、公司里的岗位请注册商家发（免费）。', 'People can post these; a shop\'s or company\'s jobs are posted by signing up as a business (free).'],
  'hp.pick_biz': ['店里或公司招人？免费注册商家', 'Hiring for a shop or company? Sign up free'],
  // the form (效果图 04)
  'hp.new': ['发职位', 'Post a job'], 'hp.edit': ['改职位', 'Edit the job'],
  'hp.f.kind_of': ['岗位', 'Kind of job'], 'hp.f.change': ['换一个', 'Change'],
  'hp.f.name': ['职位上显示的名字', 'Name on the job'], 'hp.f.name_hint': ['称呼就行，例如“陈太太”“Mr. Tan”，不要真名和电话', 'What you go by, e.g. "Mrs Chan"; no full name or phone'],
  'hp.f.title_ph': ['例如“住家保姆”“周末钟点工”“小学数学家教”', 'For example "Live-in helper", "Weekend cleaner", "Maths tutor"'],
  'hp.f.place': ['工作地点', 'Place of work'], 'hp.f.place_pick': ['在地图上选', 'Pick on the map'], 'hp.f.place_change': ['改地点', 'Change'],
  'hp.f.area': ['对外显示的区名', 'Area shown'], 'hp.f.area_ph': ['例如“Makati · San Lorenzo”', 'For example "Makati, San Lorenzo"'],
  'hp.f.door': ['详细地址（门牌、楼层）', 'Exact address (house, floor)'], 'hp.f.door_ph': ['只存不公开，约面试时才给对方', 'Kept, never shown: it goes with the interview'],
  'hp.f.place_note': ['对外只显示 {area} 一带，约面试时才把准确地址给对方', 'Only "around {area}" shows; the exact address goes with the interview'],
  'hp.f.live_in': ['住在雇主家里（住家）', 'Lives in (in your home)'],
  'hp.f.live_in_note': ['住家岗位每次都由平台先看一眼；按当地法律要签书面合同', 'The platform looks at every live-in job first; local law asks for a written contract'],
  'hp.f.photos': ['照片（最多 3 张，可不传）', 'Pictures (up to 3, optional)'], 'hp.f.photos_hint': ['不用拍家里，可以不传', 'No need to show your home; you may leave this'],
  'hp.f.held': ['这个职位会先由平台看一眼再上线（工作时间通常 2 小时内）', 'The platform looks at this job before it goes out (usually within 2 hours in the day)'],
  'hp.f.level': ['在招 {live}/{live_max} · 今天还能发 {n} 个', '{live}/{live_max} open · {n} more today'],
  'hr.flag.person_new': ['前 3 个职位平台先审', 'Your first 3 jobs: the platform looks first'],
  'hr.flag.live_in': ['住家岗位每次平台先审', 'Live-in jobs: the platform looks first'],
  'hr.flag.foreign_phone': ['手机号不是工作所在国家的，平台先审', 'Phone of another country: the platform looks first'],
  'hr.flag.same_text': ['和别人发的描述一样，平台先审', 'Same text as another poster: the platform looks first'],
  'hp.ck.person_cat': ['是个人可发的岗位', 'A kind of job people may post'], 'hp.ck.place': ['工作地点已选', 'Place of work chosen'],
  // submitted
  'hp.sent': ['已提交', 'Sent'],
  'hp.sent_pending': ['平台看过就上线（工作时间通常 2 小时内，晚上可能要到第二天早上）。在“我的招聘”里能看到进度。', 'It goes out once the platform has looked (usually within 2 hours; at night, the next morning). Follow it in My hiring.'],
  'hp.sent_published': ['已上线，附近找工作的人现在就能看到。', 'It is up: people near the job can see it now.'],
  'hp.see_mine': ['去我的招聘', 'Go to My hiring'], 'hp.see_job': ['看职位', 'See the job'],
  // 我的招聘 (效果图 06)
  'hp.me': ['个人发布', 'Posted by you'], 'hp.me_line': ['在招 {live} 个 · 今天还能发 {n} 个', '{live} open · {n} more today'],
  'hp.post_new': ['发新职位', 'New job'], 'hp.tab.jobs': ['职位', 'Jobs'], 'hp.tab.apps': ['应聘', 'Applications'],
  'hp.empty': ['还没有发过职位', 'No jobs yet'], 'hp.no_apps': ['这里还没有投递', 'Nothing here yet'],
  'hp.pick_app': ['点左边的一位查看', 'Pick someone on the left'],
  'hp.actions': ['平台的处理', 'The platform\'s decisions'],
  'hp.a.back': ['返回应聘', 'Back to applications'],
  'hp.iv.where': ['地点', 'Where'],
  'hp.iv.work': ['工作地点', 'The place of work'], 'hp.iv.work_sub': ['会把准确地址给这位求职者', 'The exact address goes to this applicant'],
  'hp.iv.meet': ['附近的见面点', 'A meeting point nearby'], 'hp.iv.meet_sub': ['平台上做见面点的门店，工作地点 5 公里内', 'Stores here that are meeting points, within 5 km'],
  'hp.iv.public': ['其他公共场所', 'Another public place'], 'hp.iv.public_ph': ['例如“SM Makati 一楼星巴克”', 'For example "the café on the ground floor of the mall"'],
  'hp.iv.no_spots': ['工作地点 5 公里内暂时没有见面点', 'No meeting point within 5 km yet'],
  'hp.iv.who_ph': ['例如“到了打电话给陈太太”', 'For example "Ask for Mrs Chan"'], 'hp.iv.bring_ph': ['例如“以前的推荐信（有的话）”', 'For example "a reference, if you have one"'],
  'hp.h.title': ['录用{name}', 'Hire {name}'],
  'hp.h.note': ['{name}会收到录用通知；上班的时间和细节在会话里确认。', '{name} is told they are hired; settle the start and the details in the conversation.'],
  'hp.h.live_in': ['住家岗位按当地法律要签书面合同，介绍费不能向对方收。', 'A live-in job needs a written contract under local law; never charge a placement fee.'],
  // errors
  'hp.e.merchant': ['你是平台上的商家，请去商家后台发，职位上会显示你的店名', 'You are a merchant here: post it in your back office, under your store name'],
  'hp.e.no_place': ['工作地点不在平台开放的城市', 'The place of work is not in a city of the platform'],
  'hp.e.off_here': ['工作地点所在国家暂时没有开放个人发职位', 'People cannot post jobs in this country yet'],
  'hp.e.paused': ['有求职者拉黑或举报了你的职位，平台看过之后才能发新职位', 'Applicants blocked or reported your jobs: you can post again once the platform has looked'],
  'hp.e.name': ['写一个称呼（1 到 20 个字）', 'Give a name of 1 to 20 characters'], 'hp.e.place': ['在地图上选工作地点', 'Pick the place of work on the map'],
  'hp.e.place_name': ['写一下在哪个公共场所', 'Say which public place'], 'hp.e.spot': ['选一个工作地点附近的见面点', 'Pick a meeting point near the job'],
  'hp.e.cat': ['这个岗位要注册商家才能发（免费）', 'This kind of job is posted by a business (sign up free)'],
  'hp.e.rules': ['先确认年满 18 岁并同意招聘规范', 'Say you are 18 or older and take the rules first'],
  'hp.e.comm_off': ['你的账号关闭了社区功能，不能发职位', 'Community features are off for your account'],
  'hp.e.muted': ['你在社区被禁言，禁言期间不能发职位', 'You are muted in the community and cannot post jobs for now'],
  'hp.e.live': ['个人同时在招最多 {n} 个职位', 'At most {n} open jobs at a time'], 'hp.e.day': ['个人一天最多发 {n} 个职位', 'At most {n} new jobs a day'],
  // the platform
  'hp.ad.tab': ['个人发布者', 'People posting'], 'hp.ad.none': ['还没有个人发过职位', 'No one has posted a job yet'],
  'hp.ad.open': ['在招 {n}', '{n} open'], 'hp.ad.total': ['共 {n} 个', '{n} in all'], 'hp.ad.applies': ['投递 {n}', '{n} applications'],
  'hp.ad.hired': ['录用 {n}', '{n} hired'], 'hp.ad.reports': ['被举报 {n}', '{n} reports'], 'hp.ad.blocks': ['被拉黑 {n}', '{n} blocks'],
  'hp.ad.removed': ['被下线 {n}', '{n} taken down'], 'hp.ad.blocks_col': ['被拉黑', 'Blocked'],
  'hp.ad.f.all': ['全部', 'All'], 'hp.ad.f.open': ['在招', 'Hiring'], 'hp.ad.f.reported': ['被举报', 'Reported'], 'hp.ad.f.off': ['已停用', 'Stopped'],
  'hp.ad.flag.live_in': ['发过住家', 'Live-in jobs'], 'hp.ad.flag.foreign_phone': ['号码不是本国', 'Phone of another country'],
  'hp.ad.flag.paused': ['被拉黑或举报，暂停发新职位', 'Blocked or reported: paused'],
  'hp.ad.stop': ['停用招聘', 'Stop hiring'], 'hp.ad.resume': ['恢复招聘', 'Let them hire again'],
  'hp.ad.stop_confirm': ['停用后这个人在招的职位全部下线，点单照常。', 'Their open jobs all come down; ordering goes on.'],
  'hp.ad.off_until': ['停用到 {day}', 'Stopped until {day}'], 'hp.ad.off_forever': ['永久停用', 'Stopped for good'],
})
