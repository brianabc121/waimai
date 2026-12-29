<script setup lang="ts">
// The platform's page of the ads themselves (docs/MALL_ADS_DESIGN.md §12,
// §18.2, mockup 07; the second batch): the switch for the whole platform
// and a country's, the floors and the least a day's budget may be (a
// higher one begins 7 days after it is set at the soonest, FLOOR_NOTICE;
// a lower one at once); the merchants' campaigns, which the platform may
// pause with why and resume, never start or change (TG52); and the clicks,
// with who clicked as a hash, to find one person's other clicks and give a
// click back with why (TG38). The third batch: the search words to look at
// (yes, or no with why the owner reads; a word holding another store's
// name or one kept off stays off), the words kept off in a country or
// everywhere, and every change of the floors (TG28). The last part (§18.6):
// today by country, appeals, reports and keeping a merchant off, in
// AdminTgCare. The money itself is on the 推广金 page.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, del, get, post, put } from '../../api'
import { exactMinor } from '../../amountText'
import { extend, money, t } from '../../i18n'
import { numberIn, pager } from '../../pager'
import { latest, stableKey } from '../../retry'
import { type TgBanned, type TgClick, type TgClickList, type TgCountry, type TgKind, type TgPlan, type TgPlanList, type TgRules, type TgSetup, type TgWordList, type TgWordToLook, hundredths, tgScore } from '../../tg'
import { tgChannelName, tgChannelPlace } from '../../tgChannel'
import { clock, dayOf, fromInput } from '../staff/time'
import AdminTgCare from './AdminTgCare.vue'
import AdminTgListing from './AdminTgListing.vue'

// The back office is Chinese and English only.
extend({
  'ad.tga.hint': ['商城“附近的店”、搜索、到店服务里的广告位：平台只管开关、底价、看搜索词、暂停和退回无效点击，不替商家开计划、改出价和预算。钱在“推广金”页。',
    'The places for ads among the stores nearby, in the search and in in-store services: the platform sets the switches and floors, looks at search words, pauses campaigns and gives bad clicks back; it never starts a campaign or changes a bid or budget for a merchant. The money is on the Ads credit page.'],
  'ad.tga.t.setup': ['开关和底价', 'Switches and floors'], 'ad.tga.t.plans': ['推广计划', 'Campaigns'], 'ad.tga.t.clicks': ['点击', 'Clicks'],
  'ad.tga.switch': ['竞价推广总开关', 'Sponsored listings, the whole platform'],
  'ad.tga.on': ['开着', 'On'], 'ad.tga.off': ['关着', 'Off'], 'ad.tga.turn_on': ['打开', 'Turn on'], 'ad.tga.turn_off': ['关掉', 'Turn off'],
  'ad.tga.switch_hint': ['关了哪里都不出广告，推广金不动；国家也要单独打开。', 'Off, no ads show anywhere and the credit stays; each country is turned on too.'],
  'ad.tga.switch_ask_on': ['打开竞价推广？打开的国家里，商城“附近的店”马上开始插广告。', 'Turn sponsored listings on? Ads start at once among the stores nearby in the countries turned on.'],
  'ad.tga.switch_ask_off': ['关掉竞价推广？所有广告马上不出，推广金不动。', 'Turn sponsored listings off? Every ad stops at once; the credit stays.'],
  'ad.tga.c.country': ['国家', 'Country'], 'ad.tga.c.cur': ['币种', 'Currency'], 'ad.tga.c.nearby': ['附近的店', 'Stores nearby'], 'ad.tga.c.search': ['搜索', 'Search'],
  'ad.tga.c.services': ['到店服务', 'In-store services'], 'ad.tga.c.open': ['开通', 'Open'],
  'ad.tga.least': ['每天最少 {m}', 'Least a day {m}'], 'ad.tga.coming_both': ['{d} 起：底价 {f}，每天最少 {m}', 'From {d}: floor {f}, least a day {m}'], 'ad.tga.none_set': ['没定', 'Not set'],
  'ad.tga.add_country': ['加一个国家（两位代码）', 'Add a country (two letters)'], 'ad.tga.add': ['加上并打开', 'Add and turn on'],
  'ad.tga.floor': ['改底价', 'Change a floor'],
  'ad.tga.floor_hint': ['抬底价或最低预算最早 7 天后生效（不填时间就是第 7 天），保存后在投的商家在“概况”里看得到；降价马上生效。', 'A higher floor or least budget begins 7 days after it is set at the soonest (the 7th day when no time is given), and the merchants running see it on their overview; a lower one begins at once.'],
  'ad.tga.f.kind': ['位置', 'Place'], 'ad.tga.f.floor': ['底价', 'Floor'], 'ad.tga.f.min': ['最低每日预算', 'Least a day'], 'ad.tga.f.at': ['什么时候生效（马尼拉时间，可不填）', 'Begins (Manila time, optional)'],
  'ad.tga.f.note': ['为什么改（会写进记录）', 'Why (kept with it)'], 'ad.tga.f.save': ['保存', 'Save'],
  'ad.tga.slots': ['推广位（所有国家一样）：附近的店、到店服务第 2、6、11、17 位，之后每 10 家一个，第 n 个要列表里至少 5n 家店；搜索第 1、2、10 位，之后每 10 位一个，第 n 个要至少 n ÷ 0.3 个结果。',
    'Places (the same everywhere): stores nearby and in-store services at 2, 6, 11, 17, then every 10, the n-th needing 5n stores in the list; the search at 1, 2, 10, then every 10, the n-th needing n ÷ 0.3 results.'],
  'ad.tga.q': ['商户、门店或品牌名', 'Merchant, store or brand'], 'ad.tga.country_q': ['国家', 'Country'], 'ad.tga.merchant_id': ['商户号', 'Merchant no.'], 'ad.tga.go': ['搜索', 'Search'],
  'ad.tga.p.c.who': ['商户 · 门店 · 品牌', 'Merchant · store · brand'], 'ad.tga.p.c.bid': ['出价', 'Bid'], 'ad.tga.p.c.budget': ['每日预算', 'A day'],
  'ad.tga.p.c.today': ['今天', 'Today'], 'ad.tga.p.c.state': ['状态', 'State'],
  'ad.tga.p.today': ['花 {v} · 点击 {c}（收费 {p}）· 曝光 {s}', '{v} · {c} clicks ({p} charged) · {s} views'],
  'ad.tga.p.on': ['投放中', 'Running'], 'ad.tga.p.off': ['商家关了', 'Off'], 'ad.tga.p.paused': ['平台暂停', 'Paused'], 'ad.tga.p.stopped': ['今天预算花完', 'Budget spent today'],
  'ad.tga.p.pause': ['暂停', 'Pause'], 'ad.tga.p.resume': ['恢复', 'Resume'], 'ad.tga.p.clicks': ['点击', 'Clicks'],
  'ad.tga.p.pause_h': ['暂停 {b} 的推广计划', 'Pause the campaign of {b}'], 'ad.tga.p.why': ['原因（必填，商家看得到）', 'Why (needed; the merchant sees it)'],
  'ad.tga.p.resume_ask': ['恢复这个计划？', 'Resume this campaign?'], 'ad.tga.p.none': ['没有这样的计划。', 'No such campaign.'],
  'ad.tga.k.viewer': ['看的人', 'Viewer'], 'ad.tga.k.net': ['网络', 'Network'], 'ad.tga.k.plan': ['计划号', 'Campaign no.'], 'ad.tga.k.clear': ['清掉筛选', 'Clear'],
  'ad.tga.k.c.time': ['时间', 'Time'], 'ad.tga.k.c.who': ['商户 · 品牌', 'Merchant · brand'], 'ad.tga.k.c.where': ['位置', 'Place'], 'ad.tga.k.c.bid': ['出价', 'Bid'],
  'ad.tga.k.c.q': ['质量分', 'Quality'], 'ad.tga.k.c.next': ['下一名', 'Next'], 'ad.tga.k.c.floor': ['底价', 'Floor'], 'ad.tga.k.c.price': ['扣了', 'Charged'],
  'ad.tga.k.at_ch': ['{p} · 第 {n} 位', '{p} · {n}'], 'ad.tga.k.gone': ['（已删除）', '(deleted)'],
  'ad.tga.k.at': ['附近 · 第 {n} 位', 'Nearby · {n}'], 'ad.tga.k.nobody': ['没人', 'Nobody'],
  'ad.tga.k.free': ['不收：{r}', 'Not charged: {r}'], 'ad.tga.k.backed': ['已退回：{s}', 'Given back: {s}'], 'ad.tga.k.unbooked': ['整点记账', 'Booked on the hour'],
  'ad.tga.k.r.again': ['24 小时内第二次', 'Again within 24 h'], 'ad.tga.k.r.staff': ['店里的人', 'The store’s people'], 'ad.tga.k.r.fast': ['一分钟点很多家', 'Many in a minute'],
  'ad.tga.k.r.net': ['同一网络大量点击', 'Many from one network'], 'ad.tga.k.r.day_cap': ['一人一天超过 10 次', 'Over 10 a day'], 'ad.tga.k.r.budget': ['会超预算', 'Over the budget'],
  'ad.tga.k.r.short': ['推广金不够', 'Credit short'], 'ad.tga.k.r.off': ['计划已经停了', 'Campaign stopped'],
  'ad.tga.k.back': ['退回', 'Give back'], 'ad.tga.k.back_h': ['退回这次点击 {v}', 'Give this click back: {v}'],
  'ad.tga.k.back_hint': ['确认是无效点击才退：记了账的记一张“无效点击退回”加回推广金，还没记账的直接不记；不还当天的预算。', 'Only for a click found bad: one booked gets a “click given back” entry that puts it back in the credit, one not booked yet is just not booked; the day’s budget is not given back.'],
  'ad.tga.k.why': ['原因（必填，商家看得到）', 'Why (needed; the merchant sees it)'],
  'ad.tga.k.none': ['没有点击。', 'No clicks.'],
  'ad.tga.more': ['加载更多', 'More'], 'ad.tga.done': ['已记下', 'Recorded'],
  'ad.tga.e.code': ['国家写两位代码，比如 PH', 'Write the country as two letters, like PH'],
  'ad.tga.e.money': ['底价和最低每日预算都要大于 0，最多两位小数', 'The floor and the least budget are above 0 with at most two decimals'],
  'ad.tga.e.note': ['写一下原因（至少 2 个字）', 'Say why (2 characters or more)'],
  'ad.tga.e.FLOOR_NOTICE': ['抬底价最早 7 天后生效：填 {d} 或更晚，或者不填（就是第 7 天）', 'A higher floor begins 7 days on at the soonest: write {d} or later, or nothing (the 7th day)'],
  'ad.tga.e.id': ['商户号、计划号是数字，像 12 或者 #12', 'A merchant’s or campaign’s number is digits, like 12 or #12'],
  'ad.tga.t.overview': ['总览', 'Today'], 'ad.tga.t.appeals': ['申诉', 'Appeals'], 'ad.tga.t.reports': ['举报', 'Reports'], 'ad.tga.t.blocks': ['禁投', 'Kept off'],
  'ad.tga.c.homes': ['房屋', 'Homes'], 'ad.tga.c.yp': ['黄页', 'Directory'], 'ad.tga.c.market': ['二手', 'Second-hand'], 'ad.tga.c.jobs': ['招聘', 'Jobs'],
  'ad.tga.ch_floor': ['底价 {f} · 每天最少 {m}', 'Floor {f} · least a day {m}'],
  'ad.tga.t.cats': ['黄页分类', 'Directory categories'], 'ad.tga.t.reviews': ['推广先审', 'Proof first'],
  'ad.tga.t.words': ['搜索词', 'Search words'], 'ad.tga.t.banned': ['不能买的词', 'Words kept off'], 'ad.tga.t.log': ['规则更新记录', 'Rule changes'],
  'ad.tga.w.hint': ['店里没有这个东西的词等平台看：能用就出广告；不能用写原因，店主看得到。含别家店名、或者是不能买的词的，平台也放不开。',
    'A word nothing of the store holds waits for the platform: yes, and its ads show; no, with why the owner reads. A word holding another store’s name, or one kept off, stays off whatever the platform says.'],
  'ad.tga.w.s.review': ['等看的', 'Waiting'], 'ad.tga.w.s.ok': ['能用的', 'Usable'], 'ad.tga.w.s.refused': ['不能用的', 'Not usable'],
  'ad.tga.w.c.word': ['搜索词', 'Word'], 'ad.tga.w.c.who': ['商户 · 门店 · 品牌', 'Merchant · store · brand'], 'ad.tga.w.c.bid': ['出价', 'Bid'],
  'ad.tga.w.c.alias': ['也命中', 'Also matches'], 'ad.tga.w.c.when': ['时间', 'When'], 'ad.tga.w.c.state': ['怎么定的', 'Decided'],
  'ad.tga.w.ok': ['能用', 'Usable'], 'ad.tga.w.refuse': ['不能用', 'Not usable'], 'ad.tga.w.refuse_h': ['“{w}”不能用', '“{w}” is not usable'],
  'ad.tga.w.why': ['原因（必填，店主看得到）', 'Why (needed; the owner sees it)'],
  'ad.tga.w.by': ['{b} · {d}', '{b} · {d}'], 'ad.tga.w.why_brand': ['含别家店名', 'Another store’s name'], 'ad.tga.w.why_banned': ['不能买的词', 'Kept off'],
  'ad.tga.w.none': ['没有这样的词。', 'No such words.'],
  'ad.tga.b.hint': ['设成不能买以后，所有计划里含这个词的搜索词马上不能用；删掉以后要店主再保存才重新判断。', 'Once kept off, every campaign’s search words holding it stop at once; let go, the owner saves again for them to be judged anew.'],
  'ad.tga.b.country': ['国家（空着是所有国家）', 'Country (empty: everywhere)'], 'ad.tga.b.word': ['词', 'Word'], 'ad.tga.b.note': ['为什么（必填）', 'Why (needed)'],
  'ad.tga.b.add': ['设成不能买', 'Keep it off'], 'ad.tga.b.all': ['所有国家', 'Everywhere'], 'ad.tga.b.remove': ['放开', 'Let go'],
  'ad.tga.b.remove_ask': ['放开“{w}”？已经不能用的词要店主再保存才重新判断。', 'Let “{w}” go? Words already off are judged anew once the owner saves again.'],
  'ad.tga.b.none': ['还没有不能买的词。', 'No words kept off yet.'],
  'ad.tga.l.c.when': ['改的时间', 'Changed'], 'ad.tga.l.c.who': ['谁', 'Who'], 'ad.tga.l.c.what': ['改了什么', 'What'], 'ad.tga.l.c.start': ['哪天生效', 'Takes effect'], 'ad.tga.l.c.note': ['说明', 'Note'],
  'ad.tga.l.what': ['{k}：底价 {f}，最低每日预算 {m}', '{k}: floor {f}, least a day {m}'],
  'ad.tga.l.hint': ['商家在“竞价推广 → 规则”看到同样的记录（不写是谁改的）；抬价的那一刻已经给在投的商家发了平台消息。', 'Merchants see the same record under Sponsored listings → Rules (without who); a raise was sent to the merchants running as a platform message when it was set.'],
  'ad.tga.l.none': ['还没有改过。', 'No changes yet.'],
  'ad.tga.k.at_search': ['搜“{w}” · 第 {n} 位', 'Search “{w}” · {n}'], 'ad.tga.k.at_services': ['到店服务 · 第 {n} 位', 'Services · {n}'],
  'ad.tga.p.words': ['搜索 {n} 个词', '{n} search words'], 'ad.tga.p.services': ['到店 {v}', 'Services {v}'],
  'ad.tga.e.TG_WORD_KEPT_OFF': ['这个词含别家店名或者是不能买的词，放不开', 'The word holds another store’s name or a word kept off, so it stays off'],
  'ad.tga.e.TG_WORD_BANNED': ['这个词已经是不能买的了', 'The word is kept off already'],
  'ad.tga.e.TG_NOT_PAID': ['这次点击没收钱，或者已经退回过了，列表已刷新', 'This click was not charged or was given back already: the list is fresh now'],
})

const TZ = 'Asia/Manila'
const when = (iso: string) => `${dayOf(iso, TZ)} ${clock(iso, TZ)}`
const route = useRoute(), router = useRouter()
type Tab = 'setup' | 'overview' | 'plans' | 'appeals' | 'reports' | 'blocks' | 'words' | 'banned' | 'cats' | 'reviews' | 'clicks' | 'log'
const TABS: Tab[] = ['setup', 'overview', 'plans', 'appeals', 'reports', 'blocks', 'words', 'banned', 'cats', 'reviews', 'clicks', 'log']
// the plaza's channels (docs/LISTING_ADS_DESIGN.md §9.4): the directory's categories and 推广先审
const LISTING: Tab[] = ['cats', 'reviews']
const CARE: Tab[] = ['overview', 'appeals', 'reports', 'blocks']
const tab = computed<Tab>(() => TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'setup')
const setTab = (k: Tab, query: Record<string, string> = {}) => router.replace({ query: k === 'setup' ? {} : { tab: k, ...query } })
const error = ref(''), notice = ref(''), busy = ref(false)
function said(e: unknown): string {
  if (e instanceof ApiError && e.code === 'FLOOR_NOTICE') return t('ad.tga.e.FLOOR_NOTICE', { d: when(soonest(String(e.details?.soonest ?? ''))) })
  if (e instanceof ApiError && ['TG_NOT_PAID', 'TG_WORD_KEPT_OFF', 'TG_WORD_BANNED'].includes(e.code ?? '')) return t('ad.tga.e.' + e.code)
  return (e as Error).message
}

// the soonest a higher floor may begin moves on with the clock: the time to
// write is the next five minutes and five more, so that it still holds once
// typed (review bea0966 F25a-31)
const soonest = (iso: string) => new Date((Math.ceil(Date.parse(iso) / 300000) + 1) * 300000).toISOString()

// ---- switches and floors ----
const KINDS: TgKind[] = ['nearby', 'search', 'services']
// the plaza's channels, each with its own switch by country and its own floor (§7.6, TG73)
type Ch = 'homes' | 'yp' | 'market' | 'jobs'
const CHANNELS: Ch[] = ['homes', 'yp', 'market', 'jobs']
type FloorKind = TgKind | Ch
async function channel(code: string, ch: Ch, on: boolean) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { setup.value = await put<TgSetup>(`/admin/tg/countries/${code}/channels/${ch}`, { enabled: on }) } catch (e) { error.value = said(e) } finally { busy.value = false }
}
const setup = ref<TgSetup | null>(null)
async function loadSetup() {
  error.value = ''
  try { setup.value = await get<TgSetup>('/admin/tg/setup') } catch (e) { error.value = (e as Error).message }
}
const floorOf = (c: TgCountry, k: FloorKind) => c.floors.find(f => f.kind === k) ?? null
const comingOf = (c: TgCountry, k: FloorKind) => c.coming.filter(f => f.kind === k)
async function flip() {
  const s = setup.value
  if (!s || busy.value || !confirm(t(s.enabled ? 'ad.tga.switch_ask_off' : 'ad.tga.switch_ask_on'))) return
  busy.value = true; error.value = ''
  try { setup.value = await put<TgSetup>('/admin/tg/setup', { enabled: !s.enabled }) } catch (e) { error.value = said(e) } finally { busy.value = false }
}
async function country(code: string, on: boolean) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { setup.value = await put<TgSetup>(`/admin/tg/countries/${code}`, { enabled: on }) } catch (e) { error.value = said(e) } finally { busy.value = false }
}
const newCode = ref('')
async function addCountry() {
  const code = newCode.value.trim().toUpperCase()
  if (!/^[A-Z]{2}$/.test(code)) { error.value = t('ad.tga.e.code'); return }
  await country(code, true)
  if (!error.value) newCode.value = ''
}
const ff = reactive({ country: 'PH', kind: 'nearby' as FloorKind, floor: '', min: '', at: '', note: '', error: '' })
async function saveFloor() {
  if (busy.value) return
  ff.error = ''
  const floor = exactMinor(ff.floor), min = exactMinor(ff.min)
  if (!floor || !min) { ff.error = t('ad.tga.e.money'); return }
  const body: Record<string, unknown> = { country_code: ff.country.trim().toUpperCase(), kind: ff.kind, floor, min_daily: min, note: ff.note.trim() }
  // the page's times are Manila's, wherever the computer is (review bea0966 F25a-2)
  if (ff.at) body.starts_at = fromInput(ff.at, TZ)
  busy.value = true
  try {
    setup.value = await post<TgSetup>('/admin/tg/floors', body)
    Object.assign(ff, { floor: '', min: '', at: '', note: '' }); notice.value = t('ad.tga.done')
  } catch (e) { ff.error = said(e) } finally { busy.value = false }
}

// ---- campaigns ----
const pq = reactive({ q: '', country: '', merchant: '' })
const failed = (e: unknown) => { error.value = (e as Error).message }
// a list's address with the filters written; a number that is none is said, not read as "everybody's" (review bea0966 F25a-28)
function filters(words: Record<string, string>, ids: Record<string, string>): Record<string, string> | null {
  const q: Record<string, string> = {}
  for (const [k, v] of Object.entries(words)) if (v.trim()) q[k] = v.trim()
  for (const [k, v] of Object.entries(ids)) {
    const id = numberIn(v)
    if (id === null) { error.value = t('ad.tga.e.id'); return null }
    if (id) q[k] = String(id)
  }
  return q
}
const page = <L>(path: string, q: Record<string, string>, before: string | number) => get<L>(`${path}?` + new URLSearchParams({ ...q, ...(before ? { before: String(before) } : {}) }))
const { list: plans, busy: plansBusy, load: readPlans } = pager<Record<string, string>, TgPlanList>({
  ask: () => filters({ q: pq.q, country: pq.country }, { merchant_id: pq.merchant }), read: (q, before) => page('/admin/tg/plans', q, before),
  last: l => l.plans.slice(-1)[0]?.id, join: (a, b) => ({ ...b, plans: [...a.plans, ...b.plans] }), failed })
function loadPlans(more = false) { error.value = ''; return readPlans(more) }
// a channel's bids by kind: 租房 ₱3.00 · 买房 ₱4.00
const chBids = (p: TgPlan) => Object.entries(p.bids ?? {}).filter(([, v]) => v > 0)
const planState = (p: TgPlan) => !p.active ? 'off' : p.paused ? 'paused' : p.stopped ? 'stopped' : 'on'
const hours = (h: string[][]) => h.length ? h.map(x => x.join('–')).join(' ') : ''
const pa = reactive({ id: 0, note: '', error: '' })
function replace(p: TgPlan) { if (plans.value) plans.value.plans = plans.value.plans.map(x => x.id === p.id ? p : x) }
async function pause(p: TgPlan) {
  if (busy.value) return
  pa.error = ''
  if (pa.note.trim().length < 2) { pa.error = t('ad.tga.e.note'); return }
  busy.value = true
  try {
    const r = await post<{ plan: TgPlan }>(`/admin/tg/plans/${p.id}/pause`, { note: pa.note.trim() })
    replace(r.plan); pa.id = 0; notice.value = t('ad.tga.done')
  } catch (e) { pa.error = said(e) } finally { busy.value = false }
}
async function resume(p: TgPlan) {
  if (busy.value || !confirm(t('ad.tga.p.resume_ask'))) return
  busy.value = true; error.value = ''
  try { replace((await post<{ plan: TgPlan }>(`/admin/tg/plans/${p.id}/resume`)).plan); notice.value = t('ad.tga.done') } catch (e) { error.value = said(e) } finally { busy.value = false }
}

// ---- clicks ----
const kq = reactive({ merchant: '', plan: '', viewer: '', net: '' })
const { list: clicks, busy: clicksBusy, load: readClicks } = pager<Record<string, string>, TgClickList>({
  ask: () => filters({ viewer: kq.viewer, net: kq.net }, { merchant_id: kq.merchant, plan_id: kq.plan }), read: (q, before) => page('/admin/tg/clicks', q, before),
  last: l => l.clicks.slice(-1)[0]?.id, join: (a, b) => ({ ...b, clicks: [...a.clicks, ...b.clicks] }), failed })
function loadClicks(more = false) { error.value = ''; return readClicks(more) }
function only(k: 'viewer' | 'net' | 'plan', v: string) { Object.assign(kq, { merchant: '', plan: '', viewer: '', net: '' }, { [k]: v }); loadClicks() }
function clearClicks() { Object.assign(kq, { merchant: '', plan: '', viewer: '', net: '' }); loadClicks() }
function seePlan(p: TgPlan) { setTab('clicks', { plan: String(p.id) }) }
const short = (h?: string) => h ? h.slice(0, 8) : ''
const ba = reactive({ id: 0, note: '', error: '' })
const baKeys = stableKey()
async function giveBack(c: TgClick) {
  if (busy.value) return
  ba.error = ''
  const note = ba.note.trim()
  if (note.length < 2) { ba.error = t('ad.tga.e.note'); return }
  busy.value = true
  try {
    const r = await post<{ click: TgClick }>(`/admin/tg/clicks/${c.id}/back`, { note }, { 'Idempotency-Key': baKeys.for({ id: c.id, note }) })
    baKeys.done(); ba.id = 0
    if (clicks.value) clicks.value.clicks = clicks.value.clicks.map(x => x.id === c.id ? r.click : x)
    notice.value = t('ad.tga.done')
  } catch (e) {
    ba.error = said(e)
    if (e instanceof ApiError && e.code === 'TG_NOT_PAID') { baKeys.done(); const said = ba.error; void loadClicks().then(() => { error.value = said }) }
  } finally { busy.value = false }
}

// ---- search words: the platform's look (TG19) ----
const wq = reactive({ status: 'review' as 'review' | 'ok' | 'refused', country: '' })
// those looked at come by when they were, so the server says where the next page goes on from
const { list: words, busy: wordsBusy, load: readWords } = pager<Record<string, string>, TgWordList, string>({
  ask: () => filters({ status: wq.status, country: wq.country }, {}), read: (q, before) => page('/admin/tg/words', q, before),
  last: l => l.next, join: (a, b) => ({ ...b, words: [...a.words, ...b.words] }), failed })
function loadWords(more = false) { error.value = ''; return readWords(more) }
const wa = reactive({ id: 0, note: '', error: '' })
const waKeys = stableKey()
async function lookAt(w: TgWordToLook, ok: boolean) {
  if (busy.value) return
  wa.error = ''; error.value = ''
  const note = ok ? '' : wa.note.trim()
  if (!ok && note.length < 2) { wa.error = t('ad.tga.e.note'); return }
  busy.value = true
  try {
    await post<{ word: TgWordToLook }>(`/admin/tg/words/${w.id}/${ok ? 'ok' : 'refuse'}`, { note }, { 'Idempotency-Key': waKeys.for({ id: w.id, ok, note }) })
    waKeys.done(); wa.id = 0; notice.value = t('ad.tga.done')
    if (words.value) words.value.words = words.value.words.filter(x => x.id !== w.id)
  } catch (e) { if (ok) error.value = said(e); else wa.error = said(e) } finally { busy.value = false }
}

// ---- words kept off ----
const banned = ref<TgBanned[] | null>(null)
const bf = reactive({ country: '', word: '', note: '', error: '' })
async function loadBanned() {
  error.value = ''
  try { banned.value = (await get<{ banned: TgBanned[] }>('/admin/tg/banned')).banned } catch (e) { error.value = (e as Error).message }
}
async function ban() {
  if (busy.value) return
  bf.error = ''
  const word = bf.word.trim(), country = bf.country.trim().toUpperCase()
  if (!word) return
  if ([...bf.note.trim()].length < 2) { bf.error = t('ad.tga.e.note'); return }
  if (country && !/^[A-Z]{2}$/.test(country)) { bf.error = t('ad.tga.e.code'); return }
  busy.value = true
  try {
    banned.value = (await post<{ banned: TgBanned[] }>('/admin/tg/banned', { country, word, note: bf.note.trim() })).banned
    Object.assign(bf, { word: '', note: '' }); notice.value = t('ad.tga.done')
  } catch (e) { bf.error = said(e) } finally { busy.value = false }
}
async function unban(b: TgBanned) {
  if (busy.value || !confirm(t('ad.tga.b.remove_ask', { w: b.word }))) return
  busy.value = true; error.value = ''
  try { banned.value = (await del<{ banned: TgBanned[] }>(`/admin/tg/banned/${b.id}`)).banned; notice.value = t('ad.tga.done') } catch (e) { error.value = said(e) } finally { busy.value = false }
}

// ---- the changes of the floors (TG28) ----
const lq = ref('PH')
const rules = ref<TgRules | null>(null)
const logs = latest()
async function loadLog() {
  const fresh = logs.next()
  error.value = ''
  try {
    const r = await get<TgRules>('/admin/tg/rules?country=' + encodeURIComponent(lq.value.trim().toUpperCase()))
    if (fresh()) rules.value = r
  } catch (e) { if (fresh()) failed(e) }
}
const kindName = (k: string) => t('ad.tga.c.' + k)
// a click's place: the mall's, or a channel's of the plaza with the listing below (review bea0966 F25a-6)
const at = (c: TgClick) => !(KINDS as string[]).includes(c.kind) ? t('ad.tga.k.at_ch', { p: tgChannelPlace(c.kind) + (c.term ? ` · “${c.term}”` : ''), n: c.slot }) : c.kind === 'search' ? t('ad.tga.k.at_search', { w: c.term, n: c.slot }) : c.kind === 'services' ? t('ad.tga.k.at_services', { n: c.slot }) : t('ad.tga.k.at', { n: c.slot })

function loadTab() {
  notice.value = ''; error.value = ''
  if (tab.value === 'setup') loadSetup()
  else if (tab.value === 'plans') loadPlans()
  else if (tab.value === 'words') loadWords()
  else if (tab.value === 'banned') loadBanned()
  else if (tab.value === 'log') loadLog()
  else if (CARE.includes(tab.value) || LISTING.includes(tab.value)) return
  else {
    // come here for one plan's or one person's clicks: what was searched for before is not asked for too (review bea0966 F25a-10)
    if (route.query.plan || route.query.viewer) Object.assign(kq, { merchant: '', net: '', plan: String(route.query.plan ?? ''), viewer: String(route.query.viewer ?? '') })
    loadClicks()
  }
}
onMounted(loadTab)
watch(tab, loadTab)
</script>

<template>
  <div class="adm-page stack" data-testid="admin-tg-ads">
    <p class="muted small" style="margin:0">{{ t('ad.tga.hint') }}</p>
    <div class="subtabs" role="tablist">
      <button v-for="k in TABS" :key="k" type="button" role="tab" :class="{ on: tab === k }" :data-testid="'atga-tab-' + k" @click="setTab(k)">{{ t('ad.tga.t.' + k) }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="atga-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="atga-notice" @click="notice = ''">{{ notice }}</div>

    <AdminTgCare v-if="CARE.includes(tab)" :part="tab as 'overview' | 'appeals' | 'reports' | 'blocks'" @go="(k: string) => setTab(k as Tab)" />
    <AdminTgListing v-else-if="LISTING.includes(tab)" :part="tab as 'cats' | 'reviews'" />

    <template v-else-if="tab === 'setup' && setup">
      <div class="card row between wrap" style="gap:10px">
        <div><b>{{ t('ad.tga.switch') }}</b> <span class="tag" :class="setup.enabled ? 'ok' : 'warn'" data-testid="atga-switch-state">{{ setup.enabled ? t('ad.tga.on') : t('ad.tga.off') }}</span>
          <div class="small muted">{{ t('ad.tga.switch_hint') }}</div></div>
        <button class="btn" :class="{ primary: !setup.enabled }" :disabled="busy" data-testid="atga-switch" @click="flip">{{ setup.enabled ? t('ad.tga.turn_off') : t('ad.tga.turn_on') }}</button>
      </div>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atga-countries">
          <thead><tr><th>{{ t('ad.tga.c.country') }}</th><th>{{ t('ad.tga.c.cur') }}</th><th v-for="k in KINDS" :key="k" class="r">{{ t('ad.tga.c.' + k) }}</th>
            <th>{{ t('ad.tga.c.open') }}</th><th v-for="ch in CHANNELS" :key="ch">{{ t('ad.tga.c.' + ch) }}</th></tr></thead>
          <tbody>
            <tr v-for="c in setup.countries" :key="c.country_code" data-testid="atga-country" :data-cc="c.country_code" :data-on="c.enabled ? '1' : undefined">
              <td><b>{{ c.country_code }}</b></td><td>{{ c.currency }}</td>
              <td v-for="k in KINDS" :key="k" class="r">
                <span v-if="floorOf(c, k)">{{ money(floorOf(c, k)!.floor, c.currency) }}</span><span v-else class="muted">{{ t('ad.tga.none_set') }}</span>
                <div v-if="floorOf(c, k)" class="small muted" data-testid="atga-min" :data-kind="k">{{ t('ad.tga.least', { m: money(floorOf(c, k)!.min_daily, c.currency) }) }}</div>
                <div v-for="f in comingOf(c, k)" :key="f.id" class="small coming" data-testid="atga-coming" :data-kind="k">{{ t('ad.tga.coming_both', { d: when(f.starts_at), f: money(f.floor, c.currency), m: money(f.min_daily, c.currency) }) }}</div>
              </td>
              <td><button class="btn small" :class="{ primary: !c.enabled }" :disabled="busy" data-testid="atga-country-flip" @click="country(c.country_code, !c.enabled)">
                {{ c.enabled ? t('ad.tga.turn_off') : t('ad.tga.turn_on') }}</button> <span class="tag" :class="c.enabled ? 'ok' : ''">{{ c.enabled ? t('ad.tga.on') : t('ad.tga.off') }}</span></td>
              <td v-for="ch in CHANNELS" :key="ch" :data-testid="'atga-ch-' + ch" :data-on="c.channels?.[ch] ? '1' : undefined">
                <div class="small">{{ floorOf(c, ch) ? t('ad.tga.ch_floor', { f: money(floorOf(c, ch)!.floor, c.currency), m: money(floorOf(c, ch)!.min_daily, c.currency) }) : t('ad.tga.none_set') }}</div>
                <div v-for="f in comingOf(c, ch)" :key="f.id" class="small coming" data-testid="atga-coming" :data-kind="ch">{{ t('ad.tga.coming_both', { d: when(f.starts_at), f: money(f.floor, c.currency), m: money(f.min_daily, c.currency) }) }}</div>
                <button class="btn small" :class="{ primary: !c.channels?.[ch] }" :disabled="busy || !floorOf(c, ch)" :data-testid="'atga-ch-flip-' + ch" @click="channel(c.country_code, ch, !c.channels?.[ch])">
                  {{ c.channels?.[ch] ? t('ad.tga.turn_off') : t('ad.tga.turn_on') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="addCountry">
        <label class="field">{{ t('ad.tga.add_country') }}<input v-model="newCode" maxlength="2" style="width:90px;text-transform:uppercase" data-testid="atga-new-cc" /></label>
        <button class="btn small" :disabled="busy" data-testid="atga-add-cc">{{ t('ad.tga.add') }}</button>
      </form>
      <form class="card stack" style="gap:8px" data-testid="atga-floor" @submit.prevent="saveFloor">
        <div><b>{{ t('ad.tga.floor') }}</b><div class="small muted">{{ t('ad.tga.floor_hint') }}</div></div>
        <div class="row wrap" style="gap:8px;align-items:flex-end">
          <label class="field">{{ t('ad.tga.c.country') }}<select v-model="ff.country" data-testid="atga-f-cc"><option v-for="c in setup.countries" :key="c.country_code" :value="c.country_code">{{ c.country_code }}</option></select></label>
          <label class="field">{{ t('ad.tga.f.kind') }}<select v-model="ff.kind" data-testid="atga-f-kind"><option v-for="k in [...KINDS, ...CHANNELS]" :key="k" :value="k">{{ t('ad.tga.c.' + k) }}</option></select></label>
          <label class="field">{{ t('ad.tga.f.floor') }}<input v-model="ff.floor" inputmode="decimal" style="width:100px" data-testid="atga-f-floor" /></label>
          <label class="field">{{ t('ad.tga.f.min') }}<input v-model="ff.min" inputmode="decimal" style="width:110px" data-testid="atga-f-min" /></label>
          <label class="field">{{ t('ad.tga.f.at') }}<input v-model="ff.at" type="datetime-local" data-testid="atga-f-at" /></label>
          <label class="field grow">{{ t('ad.tga.f.note') }}<input v-model="ff.note" maxlength="200" data-testid="atga-f-note" /></label>
          <button class="btn primary" :disabled="busy" data-testid="atga-f-save">{{ t('ad.tga.f.save') }}</button>
        </div>
        <div v-if="ff.error" class="banner bad" data-testid="atga-f-error">{{ ff.error }}</div>
      </form>
      <p class="small muted" style="margin:0">{{ t('ad.tga.slots') }}</p>
    </template>

    <template v-else-if="tab === 'plans'">
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadPlans()">
        <input v-model="pq.q" maxlength="60" :placeholder="t('ad.tga.q')" style="width:220px" data-testid="atga-p-q" />
        <label class="field">{{ t('ad.tga.country_q') }}<input v-model="pq.country" maxlength="2" style="width:70px" /></label>
        <label class="field">{{ t('ad.tga.merchant_id') }}<input v-model="pq.merchant" inputmode="numeric" style="width:120px" data-testid="atga-p-merchant" /></label>
        <button class="btn small primary">{{ t('ad.tga.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atga-plans">
          <thead><tr><th>{{ t('ad.tga.p.c.who') }}</th><th class="r">{{ t('ad.tga.p.c.bid') }}</th><th class="r">{{ t('ad.tga.p.c.budget') }}</th><th>{{ t('ad.tga.p.c.today') }}</th>
            <th>{{ t('ad.tga.p.c.state') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="p in plans?.plans ?? []" :key="p.id">
              <tr data-testid="atga-plan" :data-plan="p.id" :data-state="planState(p)">
                <td><b>{{ p.merchant_name }}</b> <span class="muted small">#{{ p.merchant_id }}</span> <span class="tag" data-testid="atga-plan-channel" :data-channel="p.channel || 'mall'">{{ tgChannelName(p.channel) }}</span>
                  <div class="small muted">{{ p.branch_name }} · {{ p.brand_name }} · {{ t('ad.tga.k.plan') }} {{ p.id }}</div></td>
                <td v-if="p.channel && p.channel !== 'mall'" class="r small" data-testid="atga-plan-bids"><div v-for="[k, v] in chBids(p)" :key="k">{{ tgChannelPlace(k) }} {{ money(v, p.currency) }}</div><template v-if="!chBids(p).length">—</template></td>
                <td v-else class="r">{{ p.nearby_bid ? money(p.nearby_bid, p.currency) : '—' }}
                  <div v-if="p.words?.length" class="small muted">{{ t('ad.tga.p.words', { n: p.words.length }) }}</div>
                  <div v-if="p.services_bid" class="small muted">{{ t('ad.tga.p.services', { v: money(p.services_bid, p.currency) }) }}</div></td>
                <td class="r">{{ money(p.daily_budget, p.currency) }}<div v-if="p.hours.length" class="small muted">{{ hours(p.hours) }}</div></td>
                <td class="small">{{ t('ad.tga.p.today', { v: money(p.spent, p.currency), c: p.clicks, p: p.paid, s: p.shows }) }}</td>
                <td><span class="tag" :class="{ ok: planState(p) === 'on', bad: planState(p) === 'paused', warn: planState(p) === 'stopped' }">{{ t('ad.tga.p.' + planState(p)) }}</span>
                  <div v-if="p.paused" class="small muted">{{ p.pause_note }}</div></td>
                <td class="r nowrap">
                  <button class="btn small" @click="seePlan(p)">{{ t('ad.tga.p.clicks') }}</button>
                  <button v-if="!p.paused" class="btn small" data-testid="atga-pause-open" @click="Object.assign(pa, { id: p.id, note: '', error: '' })">{{ t('ad.tga.p.pause') }}</button>
                  <button v-else class="btn small" :disabled="busy" data-testid="atga-resume" @click="resume(p)">{{ t('ad.tga.p.resume') }}</button>
                </td>
              </tr>
              <tr v-if="pa.id === p.id"><td colspan="6">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atga-pause" @submit.prevent="pause(p)">
                  <b style="width:100%">{{ t('ad.tga.p.pause_h', { b: p.brand_name }) }}</b>
                  <label class="field grow">{{ t('ad.tga.p.why') }}<input v-model="pa.note" maxlength="200" data-testid="atga-pause-note" /></label>
                  <button class="btn primary" :disabled="busy" data-testid="atga-pause-save">{{ t('ad.tga.p.pause') }}</button><button type="button" class="btn" @click="pa.id = 0">{{ t('cancel') }}</button>
                  <div v-if="pa.error" class="banner bad" style="width:100%">{{ pa.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="plans && !plans.plans.length"><td colspan="6" class="muted">{{ t('ad.tga.p.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="plans?.more" class="btn small" :disabled="plansBusy" data-testid="atga-p-more" @click="loadPlans(true)">{{ t('ad.tga.more') }}</button>
    </template>

    <template v-else-if="tab === 'words'">
      <p class="small muted" style="margin:0">{{ t('ad.tga.w.hint') }}</p>
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadWords()">
        <div class="subtabs small">
          <button v-for="k in (['review', 'ok', 'refused'] as const)" :key="k" type="button" :class="{ on: wq.status === k }" :data-testid="'atga-w-' + k" @click="wq.status = k; loadWords()">{{ t('ad.tga.w.s.' + k) }}</button>
        </div>
        <label class="field">{{ t('ad.tga.country_q') }}<input v-model="wq.country" maxlength="2" style="width:70px" /></label>
        <button class="btn small primary">{{ t('ad.tga.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atga-words">
          <thead><tr><th>{{ t('ad.tga.w.c.word') }}</th><th>{{ t('ad.tga.w.c.who') }}</th><th class="r">{{ t('ad.tga.w.c.bid') }}</th><th>{{ t('ad.tga.w.c.alias') }}</th>
            <th>{{ t('ad.tga.w.c.when') }}</th><th>{{ t('ad.tga.w.c.state') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="w in words?.words ?? []" :key="w.id">
              <tr data-testid="atga-word" :data-term="w.term">
                <td><b>{{ w.term }}</b></td>
                <td>{{ w.merchant_name }} <span class="muted small">#{{ w.merchant_id }}</span><div class="small muted">{{ w.branch_name }} · {{ w.brand_name }} · {{ w.country }}</div></td>
                <td class="r">{{ money(w.bid, w.currency) }}</td>
                <td class="small">{{ w.alias.join('、') || '—' }}</td>
                <td class="nowrap small">{{ when(w.created_at) }}</td>
                <td class="small"><template v-if="w.why === 'brand'">{{ t('ad.tga.w.why_brand') }}</template><template v-else-if="w.why === 'banned'">{{ t('ad.tga.w.why_banned') }}</template>
                  <template v-else-if="w.reviewed_at">{{ t('ad.tga.w.by', { b: w.reviewed_by || '—', d: when(w.reviewed_at) }) }}<div v-if="w.note" class="muted">{{ w.note }}</div></template><template v-else>—</template></td>
                <td class="r nowrap">
                  <button v-if="w.status !== 'ok' && w.why !== 'brand' && w.why !== 'banned'" class="btn small primary" :disabled="busy" data-testid="atga-w-yes" @click="lookAt(w, true)">{{ t('ad.tga.w.ok') }}</button>
                  <button v-if="w.status !== 'refused'" class="btn small" data-testid="atga-w-no-open" @click="Object.assign(wa, { id: w.id, note: '', error: '' })">{{ t('ad.tga.w.refuse') }}</button>
                </td>
              </tr>
              <tr v-if="wa.id === w.id"><td colspan="7">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atga-w-no" @submit.prevent="lookAt(w, false)">
                  <b style="width:100%">{{ t('ad.tga.w.refuse_h', { w: w.term }) }}</b>
                  <label class="field grow">{{ t('ad.tga.w.why') }}<input v-model="wa.note" maxlength="200" data-testid="atga-w-note" /></label>
                  <button class="btn primary" :disabled="busy" data-testid="atga-w-no-save">{{ t('ad.tga.w.refuse') }}</button><button type="button" class="btn" @click="wa.id = 0">{{ t('cancel') }}</button>
                  <div v-if="wa.error" class="banner bad" style="width:100%">{{ wa.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="words && !words.words.length"><td colspan="7" class="muted">{{ t('ad.tga.w.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="words?.more" class="btn small" :disabled="wordsBusy" data-testid="atga-w-more" @click="loadWords(true)">{{ t('ad.tga.more') }}</button>
    </template>

    <template v-else-if="tab === 'banned'">
      <p class="small muted" style="margin:0">{{ t('ad.tga.b.hint') }}</p>
      <form class="card row wrap" style="gap:8px;align-items:flex-end" data-testid="atga-ban" @submit.prevent="ban">
        <label class="field">{{ t('ad.tga.b.country') }}<input v-model="bf.country" maxlength="2" style="width:120px;text-transform:uppercase" data-testid="atga-ban-cc" /></label>
        <label class="field">{{ t('ad.tga.b.word') }}<input v-model="bf.word" maxlength="40" style="width:160px" data-testid="atga-ban-word" /></label>
        <label class="field grow">{{ t('ad.tga.b.note') }}<input v-model="bf.note" maxlength="200" data-testid="atga-ban-note" /></label>
        <button class="btn primary" :disabled="busy || !bf.word.trim()" data-testid="atga-ban-save">{{ t('ad.tga.b.add') }}</button>
        <div v-if="bf.error" class="banner bad" style="width:100%" data-testid="atga-ban-error">{{ bf.error }}</div>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atga-banned">
          <thead><tr><th>{{ t('ad.tga.b.word') }}</th><th>{{ t('ad.tga.c.country') }}</th><th>{{ t('ad.tga.b.note') }}</th><th>{{ t('ad.tga.l.c.who') }}</th><th>{{ t('ad.tga.w.c.when') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="b in banned ?? []" :key="b.id" data-testid="atga-banned-word" :data-word="b.word">
              <td><b>{{ b.word }}</b></td><td>{{ b.country || t('ad.tga.b.all') }}</td><td class="small">{{ b.note || '—' }}</td><td class="small">{{ b.by || '—' }}</td>
              <td class="nowrap small">{{ when(b.created_at) }}</td>
              <td class="r"><button class="btn small" :disabled="busy" data-testid="atga-unban" @click="unban(b)">{{ t('ad.tga.b.remove') }}</button></td>
            </tr>
            <tr v-if="banned && !banned.length"><td colspan="6" class="muted">{{ t('ad.tga.b.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="tab === 'log'">
      <p class="small muted" style="margin:0">{{ t('ad.tga.l.hint') }}</p>
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadLog">
        <label class="field">{{ t('ad.tga.c.country') }}<input v-model="lq" maxlength="2" style="width:70px;text-transform:uppercase" data-testid="atga-log-cc" /></label>
        <button class="btn small primary">{{ t('ad.tga.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atga-log">
          <thead><tr><th>{{ t('ad.tga.l.c.when') }}</th><th>{{ t('ad.tga.l.c.who') }}</th><th>{{ t('ad.tga.l.c.what') }}</th><th>{{ t('ad.tga.l.c.start') }}</th><th>{{ t('ad.tga.l.c.note') }}</th></tr></thead>
          <tbody>
            <tr v-for="f in rules?.log ?? []" :key="f.id" data-testid="atga-log-row">
              <td class="nowrap">{{ when(f.created_at) }}</td><td>{{ f.by || '—' }}</td>
              <td>{{ t('ad.tga.l.what', { k: kindName(f.kind), f: money(f.floor, f.currency), m: money(f.min_daily, f.currency) }) }}</td>
              <td class="nowrap">{{ when(f.starts_at) }}</td><td class="small">{{ f.note || '—' }}</td>
            </tr>
            <tr v-if="rules && !rules.log.length"><td colspan="5" class="muted">{{ t('ad.tga.l.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="tab === 'clicks'">
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadClicks()">
        <label class="field">{{ t('ad.tga.merchant_id') }}<input v-model="kq.merchant" inputmode="numeric" style="width:110px" data-testid="atga-k-merchant" /></label>
        <label class="field">{{ t('ad.tga.k.plan') }}<input v-model="kq.plan" inputmode="numeric" style="width:100px" data-testid="atga-k-plan" /></label>
        <label class="field">{{ t('ad.tga.k.viewer') }}<input v-model="kq.viewer" style="width:150px" /></label>
        <label class="field">{{ t('ad.tga.k.net') }}<input v-model="kq.net" style="width:150px" /></label>
        <button class="btn small primary">{{ t('ad.tga.go') }}</button>
        <button type="button" class="btn small" @click="clearClicks">{{ t('ad.tga.k.clear') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atga-clicks">
          <thead><tr><th>{{ t('ad.tga.k.c.time') }}</th><th>{{ t('ad.tga.k.c.who') }}</th><th>{{ t('ad.tga.k.c.where') }}</th><th class="r">{{ t('ad.tga.k.c.bid') }}</th>
            <th>{{ t('ad.tga.k.c.q') }}</th><th class="r">{{ t('ad.tga.k.c.next') }}</th><th class="r">{{ t('ad.tga.k.c.floor') }}</th><th class="r">{{ t('ad.tga.k.c.price') }}</th>
            <th>{{ t('ad.tga.k.viewer') }} / {{ t('ad.tga.k.net') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="c in clicks?.clicks ?? []" :key="c.id">
              <tr data-testid="atga-click" :data-click="c.id" :data-reason="c.reason || undefined" :data-charged="c.charged && !c.backed_at ? '1' : undefined">
                <td class="nowrap">{{ when(c.at) }}</td>
                <td><b>{{ c.merchant_name }}</b><div class="small muted">{{ c.brand_name }} · {{ t('ad.tga.k.plan') }} {{ c.plan_id }}</div></td>
                <td class="nowrap">{{ at(c) }}<div v-if="c.target_kind" class="small muted" style="white-space:normal;max-width:220px" data-testid="atga-click-item">{{ c.ref }} {{ c.item || t('ad.tga.k.gone') }}</div></td>
                <td class="r">{{ money(c.bid, c.currency) }}</td>
                <td class="nowrap small">{{ hundredths(c.quality) }} = {{ hundredths(c.e) }} × {{ hundredths(c.c) }} × {{ hundredths(c.r) }}</td>
                <td class="r">{{ c.next_score ? tgScore(c.next_score) : t('ad.tga.k.nobody') }}</td>
                <td class="r">{{ money(c.floor, c.currency) }}</td>
                <td class="r"><template v-if="c.backed_at"><span class="muted">{{ t('ad.tga.k.backed', { s: c.back_note }) }}</span></template>
                  <template v-else-if="c.charged"><b>{{ money(c.price, c.currency) }}</b><div v-if="!c.booked" class="small muted">{{ t('ad.tga.k.unbooked') }}</div></template>
                  <span v-else class="muted small">{{ t('ad.tga.k.free', { r: t('ad.tga.k.r.' + c.reason) }) }}</span></td>
                <td class="small nowrap"><a v-if="c.viewer" href="#" class="hash" @click.prevent="only('viewer', c.viewer!)">{{ short(c.viewer) }}</a>
                  <span v-if="c.viewer && c.net"> · </span><a v-if="c.net" href="#" class="hash" @click.prevent="only('net', c.net!)">{{ short(c.net) }}</a></td>
                <td class="r"><button v-if="c.charged && !c.backed_at" class="btn small" data-testid="atga-back-open" @click="Object.assign(ba, { id: c.id, note: '', error: '' })">{{ t('ad.tga.k.back') }}</button></td>
              </tr>
              <tr v-if="ba.id === c.id"><td colspan="10">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atga-back" @submit.prevent="giveBack(c)">
                  <div style="width:100%"><b>{{ t('ad.tga.k.back_h', { v: money(c.price, c.currency) }) }}</b><div class="small muted">{{ t('ad.tga.k.back_hint') }}</div></div>
                  <label class="field grow">{{ t('ad.tga.k.why') }}<input v-model="ba.note" maxlength="200" data-testid="atga-back-note" /></label>
                  <button class="btn primary" :disabled="busy" data-testid="atga-back-save">{{ t('ad.tga.k.back') }}</button><button type="button" class="btn" @click="ba.id = 0">{{ t('cancel') }}</button>
                  <div v-if="ba.error" class="banner bad" style="width:100%" data-testid="atga-back-error">{{ ba.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="clicks && !clicks.clicks.length"><td colspan="10" class="muted">{{ t('ad.tga.k.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="clicks?.more" class="btn small" :disabled="clicksBusy" data-testid="atga-k-more" @click="loadClicks(true)">{{ t('ad.tga.more') }}</button>
    </template>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; } .nowrap .btn + .btn { margin-inline-start: 6px; }
.field { display: grid; gap: 4px; font-size: 13px; color: var(--muted); margin: 0; }
.grow { flex: 1; min-width: 200px; }
td { vertical-align: top; }
.coming { color: #8a5a00; }
.hash { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
</style>
