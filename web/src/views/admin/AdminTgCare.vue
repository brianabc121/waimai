<script setup lang="ts">
// The platform's side of the ads' last part (docs/MALL_ADS_DESIGN.md §12,
// §18.6): today by country and what waits (总览); the merchants' appeals of
// clicks, let through (the click given back, as the platform's own giving
// back: tg_click_back, an idempotency key) or refused with why (TG38); the
// customers' reports of ads, marked done with what was done, the plan
// paused when needed; keeping a merchant off the ads with why, until a day
// or until lifted (TG52). A tab of AdminTgAds each.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { extend, money, t } from '../../i18n'
import { numberIn, pager } from '../../pager'
import { stableKey } from '../../retry'
import { type TgAppeal, type TgAppealList, type TgBlock, type TgClick, type TgOverviewDay, type TgReport, type TgReportList } from '../../tg'
import { clock, dayOf } from '../staff/time'
import { tgChannelName, tgChannelPlace } from '../../tgChannel'

// The back office is Chinese and English only. (ad.tgc.… are the words of
// AdminTgc.vue, the people's credit: the two pages must not share a key.)
extend({
  'ad.tgk.today': ['今天（各店的今天）', 'Today (each store’s day)'],
  'ad.tgk.switch_on': ['竞价推广开着', 'Sponsored listings are on'], 'ad.tgk.switch_off': ['竞价推广关着', 'Sponsored listings are off'],
  'ad.tgk.w.appeals': ['等处理的申诉', 'Appeals waiting'], 'ad.tgk.w.reports': ['没处理的举报', 'Reports open'],
  'ad.tgk.w.words': ['等看的搜索词', 'Words to look at'], 'ad.tgk.w.blocks': ['禁投中的商户', 'Merchants kept off'],
  'ad.tgk.c.country': ['国家', 'Country'], 'ad.tgk.c.cur': ['币种', 'Currency'], 'ad.tgk.c.on': ['开通', 'Open'], 'ad.tgk.c.plans': ['能出的计划', 'Campaigns that may show'],
  'ad.tgk.c.funded': ['有推广金的商户', 'Merchants with credit'], 'ad.tgk.c.credit': ['推广金合计', 'Credit in all'],
  'ad.tgk.c.clicks': ['点击', 'Clicks'], 'ad.tgk.c.paid': ['收费', 'Charged'], 'ad.tgk.c.spent': ['花费', 'Spent'], 'ad.tgk.c.free': ['不收钱的占比', 'Not charged'],
  'ad.tgk.yes': ['开', 'On'], 'ad.tgk.no': ['关', 'Off'], 'ad.tgk.none': ['还没有国家的数据。', 'No country yet.'],
  'ad.tgk.ap.hint': ['商家觉得不该收钱的点击。看这次点击和同一个人前后 24 小时的其他点击：通过就退回这次点击（记了账的记一张“无效点击退回”，不还当天的预算）；驳回要写原因，商家在点击明细里看得到。',
    'Clicks a merchant thinks should not have been charged. Look at the click and the same person’s other clicks in the 24 hours around it: let it through and the click is given back (a “click given back” entry when it was booked; the day’s budget stays used); decline it with why, which the merchant reads on its clicks.'],
  'ad.tgk.ap.s.asked': ['等处理', 'Waiting'], 'ad.tgk.ap.s.backed': ['已退回', 'Given back'], 'ad.tgk.ap.s.refused': ['已驳回', 'Declined'],
  'ad.tgk.ap.c.when': ['申诉时间', 'Appealed'], 'ad.tgk.ap.c.who': ['商户 · 品牌', 'Merchant · brand'], 'ad.tgk.ap.c.click': ['那次点击', 'The click'],
  'ad.tgk.ap.c.why': ['商家写的', 'The merchant says'], 'ad.tgk.ap.c.others': ['同一个人前后 24 小时', 'Same person, 24 h around'],
  'ad.tgk.ap.others': ['别的点击 {n} 次，这家 {h} 次', '{n} other clicks, {h} on this merchant'], 'ad.tgk.ap.anon': ['没记看的人', 'No viewer kept'],
  'ad.tgk.ap.see': ['看这个人的点击', 'This person’s clicks'],
  'ad.tgk.ap.click': ['{p} · {d}', '{p} · {d}'], 'ad.tgk.ap.by': ['{b} 提交', 'By {b}'],
  'ad.tgk.ap.ok': ['通过并退回', 'Let through and give back'], 'ad.tgk.ap.refuse': ['驳回', 'Decline'],
  'ad.tgk.ap.answer': ['答复（驳回必填，通过可不填，商家看得到）', 'Answer (needed to decline, optional to let through; the merchant reads it)'],
  'ad.tgk.ap.answered': ['{s} · {b} · {d}', '{s} · {b} · {d}'],
  'ad.tgk.ap.none': ['没有这样的申诉。', 'No such appeals.'],
  'ad.tgk.rp.hint': ['顾客举报的广告卡（带着是哪个计划、哪个位置）。看过以后写下做了什么；要停广告就“暂停计划并记下”（商家看得到原因），整个商户都不让投用“禁投”。',
    'Ad cards customers reported (with the campaign and the place). Once looked at, write what was done; to stop the ads use “pause the campaign and record” (the merchant reads why), and to keep the whole merchant off use “keep off”.'],
  'ad.tgk.rp.open': ['没处理的', 'Open'], 'ad.tgk.rp.done': ['处理过的', 'Done'],
  'ad.tgk.rp.c.when': ['时间', 'When'], 'ad.tgk.rp.c.who': ['商户 · 门店 · 品牌', 'Merchant · store · brand'], 'ad.tgk.rp.c.where': ['位置', 'Place'],
  'ad.tgk.rp.c.reason': ['原因', 'Reason'], 'ad.tgk.rp.c.count': ['30 天被举报', 'Reports in 30 days'],
  'ad.tgk.rp.r.wrong': ['店铺和广告不符', 'Not what the ad says'], 'ad.tgk.rp.r.misleading': ['误导', 'Misleading'],
  'ad.tgk.rp.r.offensive': ['让人不舒服', 'Offensive'], 'ad.tgk.rp.r.other': ['其他', 'Other'],
  'ad.tgk.rp.paused': ['计划已暂停', 'Campaign paused'],
  'ad.tgk.rp.note': ['做了什么（必填）', 'What was done (needed)'], 'ad.tgk.rp.mark': ['记下', 'Record'], 'ad.tgk.rp.pause': ['暂停计划并记下', 'Pause the campaign and record'],
  'ad.tgk.rp.handle': ['处理', 'Handle'], 'ad.tgk.rp.answered': ['{b} · {d}：{s}', '{b} · {d}: {s}'],
  'ad.tgk.rp.none': ['没有这样的举报。', 'No such reports.'],
  'ad.tgk.at_ch': ['{p} · 第 {n} 位', '{p} · {n}'],
  'ad.tgk.ch.title': ['按频道（今天）', 'By channel (today)'],
  'ad.tgk.ch.c.channel': ['频道', 'Channel'], 'ad.tgk.ch.c.person': ['其中个人推一推', 'Of it, people’s 推一推'],
  'ad.tgk.ch.c.boosts': ['在推的推一推', '推一推 on'], 'ad.tgk.ch.person': ['{n} 次 · {v}', '{n} · {v}'],
  'ad.tgk.ch.none': ['今天还没有频道的数据。', 'No channel numbers today yet.'],
  'ad.tgk.gone': ['（已删除）', '(deleted)'],
  'ad.tgk.at': ['附近的店 · 第 {n} 位', 'Nearby · {n}'], 'ad.tgk.at_search': ['搜“{w}” · 第 {n} 位', 'Search “{w}” · {n}'], 'ad.tgk.at_services': ['到店服务 · 第 {n} 位', 'Services · {n}'],
  'ad.tgk.k.nearby': ['附近的店', 'Stores nearby'], 'ad.tgk.k.search': ['搜“{w}”', 'Search “{w}”'], 'ad.tgk.k.services': ['到店服务', 'In-store services'],
  'ad.tgk.bk.hint': ['禁投整个商户：计划照店主设的留着、不进竞价，之前展示的卡再点也不收钱，推广金不动；商家看得到原因和到哪天，看不到是谁。到期自动恢复，也可以提前解除（写原因）。',
    'Keep a whole merchant off the ads: its campaigns stay as the owner set them but do not bid, a card shown before is not charged when clicked, and the credit stays; the merchant reads why and until when, never who. It ends by itself on its day, or lift it sooner (with why).'],
  'ad.tgk.bk.merchant': ['商户号', 'Merchant no.'], 'ad.tgk.bk.why': ['原因（必填，商家看得到）', 'Why (needed; the merchant reads it)'],
  'ad.tgk.bk.until': ['到哪天（不填就一直到解除）', 'Until (empty: until lifted)'], 'ad.tgk.bk.add': ['禁投', 'Keep off'],
  'ad.tgk.bk.add_ask': ['禁投商户 {m}？它的广告马上不出。', 'Keep merchant {m} off? Its ads stop at once.'],
  'ad.tgk.bk.c.who': ['商户', 'Merchant'], 'ad.tgk.bk.c.why': ['原因', 'Why'], 'ad.tgk.bk.c.when': ['从 · 到', 'From · until'], 'ad.tgk.bk.c.state': ['状态', 'State'],
  'ad.tgk.bk.forever': ['到解除为止', 'Until lifted'], 'ad.tgk.bk.standing': ['禁投中', 'Kept off'], 'ad.tgk.bk.lifted': ['已解除：{s}', 'Lifted: {s}'],
  'ad.tgk.bk.ran_out': ['已到期', 'Ran out'],
  'ad.tgk.bk.lift': ['解除', 'Lift'], 'ad.tgk.bk.lift_why': ['为什么解除（必填）', 'Why lift it (needed)'],
  'ad.tgk.bk.none': ['没有禁投记录。', 'Nobody kept off.'],
  'ad.tgk.e.note': ['写一下原因（至少 2 个字）', 'Say why (2 characters or more)'],
  'ad.tgk.e.merchant': ['填商户号，像 12 或者 #12', 'Enter the merchant no., like 12 or #12'],
  'ad.tgk.e.TG_DECIDED': ['这条申诉已经处理过了，列表已刷新', 'This appeal was answered already: the list is fresh now'],
  'ad.tgk.e.TG_DONE': ['这条举报已经处理过了，列表已刷新', 'This report was done already: the list is fresh now'],
  'ad.tgk.e.TG_BLOCKED': ['这个商户已经在禁投中，先解除那一条', 'This merchant is kept off already: lift that first'],
  'ad.tgk.e.TG_LIFTED': ['已经解除了，列表已刷新', 'Lifted already: the list is fresh now'],
  'ad.tgk.e.TG_NOT_PAID': ['这次点击没收钱或者已经退回了', 'This click was not charged or was given back already'],
  'ad.tgk.more': ['加载更多', 'More'], 'ad.tgk.done': ['已记下', 'Recorded'],
})

const props = defineProps<{ part: 'overview' | 'appeals' | 'reports' | 'blocks' }>()
const emit = defineEmits<{ (e: 'go', tab: string, query?: Record<string, string>): void }>()
const router = useRouter()
const TZ = 'Asia/Manila'
const when = (iso: string) => `${dayOf(iso, TZ)} ${clock(iso, TZ)}`
const error = ref(''), notice = ref(''), busy = ref(false)
function said(e: unknown): string {
  if (e instanceof ApiError && has(e.code)) return t('ad.tgk.e.' + e.code)
  return (e as Error).message
}
const has = (code?: string) => !!code && ['TG_DECIDED', 'TG_DONE', 'TG_BLOCKED', 'TG_LIFTED', 'TG_NOT_PAID'].includes(code)
// a channel's place of the plaza: 房屋 · 租房 (· 搜“两房”)
const chPlace = (kind: string, term: string) => tgChannelPlace(kind) + (term ? ' · ' + t('ad.tgk.k.search', { w: term }) : '')
const MALL = ['nearby', 'search', 'services']
const at = (c: Pick<TgClick, 'kind' | 'term' | 'slot'>) => !MALL.includes(c.kind) ? t('ad.tgk.at_ch', { p: chPlace(c.kind, c.term), n: c.slot })
  : c.kind === 'search' ? t('ad.tgk.at_search', { w: c.term, n: c.slot })
  : c.kind === 'services' ? t('ad.tgk.at_services', { n: c.slot }) : t('ad.tgk.at', { n: c.slot })
const kind = (r: TgReport) => !MALL.includes(r.kind) ? chPlace(r.kind, r.term)
  : r.kind === 'search' ? t('ad.tgk.k.search', { w: r.term }) : t('ad.tgk.k.' + r.kind)
// the listing an ad was of: its number and title
const item = (x: { ref?: string; item?: string }) => `${x.ref ?? ''} ${x.item || t('ad.tgk.gone')}`

// ---- today ----
const day = ref<TgOverviewDay | null>(null)
async function loadDay() {
  try { day.value = await get<TgOverviewDay>('/admin/tg/overview') } catch (e) { error.value = (e as Error).message }
}
const permille = (v: number | null) => v == null ? '—' : `${(v / 10).toFixed(1)}%`

// ---- appeals ----
const aq = reactive({ status: 'asked' as 'asked' | 'backed' | 'refused', merchant: '' })
const failed = (e: unknown) => { error.value = (e as Error).message }
const page = <L>(path: string, q: Record<string, string>, before: string | number) => get<L>(`${path}?` + new URLSearchParams({ ...q, ...(before ? { before: String(before) } : {}) }))
const { list: appeals, busy: appealsBusy, load: readAppeals } = pager<Record<string, string>, TgAppealList>({
  ask: () => {
    const id = numberIn(aq.merchant)
    if (id === null) error.value = t('ad.tgk.e.merchant')
    return id === null ? null : { status: aq.status, ...(id ? { merchant_id: String(id) } : {}) }
  },
  read: (q, before) => page('/admin/tg/appeals', q, before),
  last: l => l.appeals.slice(-1)[0]?.id, join: (a, b) => ({ ...b, appeals: [...a.appeals, ...b.appeals] }), failed })
function loadAppeals(more = false) { error.value = ''; return readAppeals(more) }
// somebody else was first: the row and its form go with the list read again, so
// what happened is said above the list, not in the form (review bea0966 F25a-22)
async function first(e: unknown, again: () => Promise<unknown>): Promise<boolean> {
  if (!(e instanceof ApiError) || !has(e.code) || e.code === 'TG_BLOCKED') return false
  const why = said(e)
  await again()
  error.value = why
  return true
}
const ad = reactive({ id: 0, note: '', error: '' })
const okKeys = stableKey()
async function decide(a: TgAppeal, ok: boolean) {
  if (busy.value) return
  ad.error = ''
  const note = ad.note.trim()
  if (!ok && [...note].length < 2) { ad.error = t('ad.tgk.e.note'); return }
  busy.value = true
  try {
    const path = `/admin/tg/appeals/${a.id}/${ok ? 'ok' : 'refuse'}`
    const r = await post<{ appeal: TgAppeal }>(path, { note }, { 'Idempotency-Key': okKeys.for({ id: a.id, ok, note }) })
    okKeys.done()
    ad.id = 0
    if (appeals.value) appeals.value.appeals = appeals.value.appeals.filter(x => x.id !== r.appeal.id)
    // the page is dealt with and there are more: bring them (review 1184f67 F25a-3)
    if (appeals.value?.more && !appeals.value.appeals.length) void readAppeals(true)
    notice.value = t('ad.tgk.done')
  } catch (e) {
    if (await first(e, loadAppeals)) { okKeys.done(); ad.id = 0 } else ad.error = said(e)
  } finally { busy.value = false }
}
function theirClicks(c: TgClick) { router.replace({ query: { tab: 'clicks', viewer: c.viewer ?? '' } }) }

// ---- reports ----
const rq = reactive({ done: false })
const { list: reports, busy: reportsBusy, load: readReports } = pager<Record<string, string>, TgReportList>({
  ask: () => (rq.done ? { done: '1' } : {}) as Record<string, string>, read: (q, before) => page('/admin/tg/reports', q, before),
  last: l => l.reports.slice(-1)[0]?.id, join: (a, b) => ({ ...b, reports: [...a.reports, ...b.reports] }), failed })
function loadReports(more = false) { error.value = ''; return readReports(more) }
const rd = reactive({ id: 0, note: '', error: '' })
const rdKeys = stableKey()
async function handle(r: TgReport, pause: boolean) {
  if (busy.value) return
  rd.error = ''
  const note = rd.note.trim()
  if ([...note].length < 2) { rd.error = t('ad.tgk.e.note'); return }
  busy.value = true
  try {
    if (pause && !r.paused) {
      await post(`/admin/tg/plans/${r.plan_id}/pause`, { note })
      // one campaign, all of its reports on the page
      for (const x of reports.value?.reports ?? []) if (x.plan_id === r.plan_id) x.paused = true
    }
    await post(`/admin/tg/reports/${r.id}/done`, { note }, { 'Idempotency-Key': rdKeys.for({ id: r.id, note }) })
    rdKeys.done()
    rd.id = 0
    if (reports.value) reports.value.reports = reports.value.reports.filter(x => x.id !== r.id)
    if (reports.value?.more && !reports.value.reports.length) void readReports(true)
    notice.value = t('ad.tgk.done')
  } catch (e) {
    if (await first(e, loadReports)) { rdKeys.done(); rd.id = 0 } else rd.error = said(e)
  } finally { busy.value = false }
}

// ---- keeping off ----
const bf = reactive({ merchant: '', note: '', until: '', error: '' })
const blocks = ref<TgBlock[] | null>(null)
async function loadBlocks() {
  error.value = ''
  try { blocks.value = (await get<{ blocks: TgBlock[] }>('/admin/tg/blocks')).blocks } catch (e) { error.value = (e as Error).message }
}
async function block() {
  if (busy.value) return
  bf.error = ''
  const mid = numberIn(bf.merchant), note = bf.note.trim()
  if (!mid) { bf.error = t('ad.tgk.e.merchant'); return }
  if ([...note].length < 2) { bf.error = t('ad.tgk.e.note'); return }
  if (!confirm(t('ad.tgk.bk.add_ask', { m: mid }))) return
  busy.value = true
  try {
    // until the end of the day chosen, in Manila (the back office's day)
    const until = bf.until ? new Date(`${bf.until}T23:59:59+08:00`).toISOString() : undefined
    await post(`/admin/tg/merchants/${mid}/block`, { note, until })
    Object.assign(bf, { merchant: '', note: '', until: '' })
    notice.value = t('ad.tgk.done')
    await loadBlocks()
  } catch (e) { bf.error = said(e) } finally { busy.value = false }
}
const lf = reactive({ id: 0, note: '', error: '' })
const lfKeys = stableKey()
async function lift(b: TgBlock) {
  if (busy.value) return
  lf.error = ''
  const note = lf.note.trim()
  if ([...note].length < 2) { lf.error = t('ad.tgk.e.note'); return }
  busy.value = true
  try {
    await post(`/admin/tg/blocks/${b.id}/lift`, { note }, { 'Idempotency-Key': lfKeys.for({ id: b.id, note }) })
    lfKeys.done(); lf.id = 0; notice.value = t('ad.tgk.done')
    await loadBlocks()
  } catch (e) {
    if (await first(e, loadBlocks)) { lfKeys.done(); lf.id = 0 } else lf.error = said(e)
  } finally { busy.value = false }
}
const blockState = (b: TgBlock) => b.standing ? t('ad.tgk.bk.standing') : b.lift_note === 'ran out' || (!b.lifted_at && b.until) ? t('ad.tgk.bk.ran_out') : t('ad.tgk.bk.lifted', { s: b.lift_note ?? '' })

function load() {
  error.value = ''; notice.value = ''
  if (props.part === 'overview') loadDay()
  else if (props.part === 'appeals') loadAppeals()
  else if (props.part === 'reports') loadReports()
  else loadBlocks()
}
onMounted(load)
watch(() => props.part, load)
const countries = computed(() => day.value?.countries ?? [])
</script>

<template>
  <div class="stack" data-testid="admin-tg-care">
    <div v-if="error" class="banner bad" data-testid="atgc-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="atgc-notice" @click="notice = ''">{{ notice }}</div>

    <template v-if="part === 'overview' && day">
      <div class="card row between wrap" style="gap:10px">
        <b :class="day.enabled ? 'on' : 'off'" data-testid="atgc-switch">{{ day.enabled ? t('ad.tgk.switch_on') : t('ad.tgk.switch_off') }}</b>
        <span class="muted small">{{ t('ad.tgk.today') }}</span>
      </div>
      <div class="todo">
        <button class="card" data-testid="atgc-w-appeals" @click="emit('go', 'appeals')"><span>{{ t('ad.tgk.w.appeals') }}</span><b>{{ day.appeals }}</b></button>
        <button class="card" data-testid="atgc-w-reports" @click="emit('go', 'reports')"><span>{{ t('ad.tgk.w.reports') }}</span><b>{{ day.reports }}</b></button>
        <button class="card" data-testid="atgc-w-words" @click="emit('go', 'words')"><span>{{ t('ad.tgk.w.words') }}</span><b>{{ day.words }}</b></button>
        <button class="card" data-testid="atgc-w-blocks" @click="emit('go', 'blocks')"><span>{{ t('ad.tgk.w.blocks') }}</span><b>{{ day.blocks }}</b></button>
      </div>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-countries">
          <thead><tr><th>{{ t('ad.tgk.c.country') }}</th><th>{{ t('ad.tgk.c.cur') }}</th><th>{{ t('ad.tgk.c.on') }}</th><th class="r">{{ t('ad.tgk.c.plans') }}</th>
            <th class="r">{{ t('ad.tgk.c.funded') }}</th><th class="r">{{ t('ad.tgk.c.credit') }}</th><th class="r">{{ t('ad.tgk.c.clicks') }}</th>
            <th class="r">{{ t('ad.tgk.c.paid') }}</th><th class="r">{{ t('ad.tgk.c.spent') }}</th><th class="r">{{ t('ad.tgk.c.free') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in countries" :key="c.country + c.currency" data-testid="atgc-country" :data-country="c.country">
              <td><b>{{ c.country }}</b></td><td>{{ c.currency }}</td><td>{{ c.on ? t('ad.tgk.yes') : t('ad.tgk.no') }}</td>
              <td class="r">{{ c.plans }}</td><td class="r">{{ c.funded }}</td><td class="r">{{ money(c.credit, c.currency) }}</td>
              <td class="r">{{ c.clicks }}</td><td class="r">{{ c.paid }}</td><td class="r">{{ money(c.spent, c.currency) }}</td><td class="r">{{ permille(c.free) }}</td>
            </tr>
            <tr v-if="!countries.length"><td colspan="10" class="muted">{{ t('ad.tgk.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <h3 class="sub">{{ t('ad.tgk.ch.title') }}</h3>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-channels">
          <thead><tr><th>{{ t('ad.tgk.ch.c.channel') }}</th><th>{{ t('ad.tgk.c.cur') }}</th><th class="r">{{ t('ad.tgk.c.clicks') }}</th>
            <th class="r">{{ t('ad.tgk.c.paid') }}</th><th class="r">{{ t('ad.tgk.c.spent') }}</th><th class="r">{{ t('ad.tgk.ch.c.person') }}</th>
            <th class="r">{{ t('ad.tgk.c.plans') }}</th><th class="r">{{ t('ad.tgk.ch.c.boosts') }}</th><th class="r">{{ t('ad.tgk.c.free') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in day.channels ?? []" :key="c.channel + c.currency" data-testid="atgc-channel" :data-channel="c.channel">
              <td><b>{{ tgChannelName(c.channel) }}</b></td><td>{{ c.currency }}</td>
              <td class="r">{{ c.clicks }}</td><td class="r">{{ c.paid }}</td><td class="r">{{ money(c.spent, c.currency) }}</td>
              <td class="r">{{ c.person_clicks ? t('ad.tgk.ch.person', { n: c.person_clicks, v: money(c.person_spent, c.currency) }) : '—' }}</td>
              <td class="r">{{ c.plans }}</td><td class="r">{{ c.boosts }}</td><td class="r">{{ permille(c.free) }}</td>
            </tr>
            <tr v-if="!(day.channels ?? []).length"><td colspan="9" class="muted">{{ t('ad.tgk.ch.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="part === 'appeals'">
      <p class="muted small" style="margin:0">{{ t('ad.tgk.ap.hint') }}</p>
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadAppeals()">
        <span class="row" style="gap:4px">
          <button v-for="s in (['asked', 'backed', 'refused'] as const)" :key="s" type="button" class="btn small" :class="{ primary: aq.status === s }"
            :data-testid="'atgc-ap-' + s" @click="aq.status = s; loadAppeals()">{{ t('ad.tgk.ap.s.' + s) }}</button>
        </span>
        <label class="field">{{ t('ad.tgk.bk.merchant') }}<input v-model="aq.merchant" inputmode="numeric" style="width:110px" /></label>
        <button class="btn small">{{ t('ad.tga.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-appeals">
          <thead><tr><th>{{ t('ad.tgk.ap.c.when') }}</th><th>{{ t('ad.tgk.ap.c.who') }}</th><th>{{ t('ad.tgk.ap.c.click') }}</th><th>{{ t('ad.tgk.ap.c.why') }}</th>
            <th>{{ t('ad.tgk.ap.c.others') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="a in appeals?.appeals ?? []" :key="a.id">
              <tr data-testid="atgc-appeal" :data-appeal="a.id">
                <td class="nowrap">{{ when(a.at) }}<div class="small muted">{{ t('ad.tgk.ap.by', { b: a.asked_by || '—' }) }}</div></td>
                <td><b>{{ a.click.merchant_name }}</b><div class="small muted">{{ a.click.brand_name }}</div></td>
                <td class="nowrap">{{ t('ad.tgk.ap.click', { p: money(a.click.price, a.click.currency), d: when(a.click.at) }) }}<div class="small muted">{{ at(a.click) }}</div>
                  <div v-if="a.click.target_kind" class="small muted wrap-item" data-testid="atgc-ap-item">{{ item(a.click) }}</div></td>
                <td>{{ a.note }}<div v-if="a.status !== 'asked'" class="small muted">{{ t('ad.tgk.ap.answered', { s: a.answer || '—', b: a.decided_by || '—', d: a.decided_at ? when(a.decided_at) : '' }) }}</div></td>
                <td class="small">{{ a.click.viewer ? t('ad.tgk.ap.others', { n: a.others, h: a.others_here }) : t('ad.tgk.ap.anon') }}
                  <div v-if="a.click.viewer"><a href="#" @click.prevent="theirClicks(a.click)">{{ t('ad.tgk.ap.see') }}</a></div></td>
                <td class="r"><button v-if="a.status === 'asked'" class="btn small" data-testid="atgc-ap-open" @click="Object.assign(ad, { id: a.id, note: '', error: '' })">{{ t('ad.tgk.rp.handle') }}</button></td>
              </tr>
              <tr v-if="ad.id === a.id"><td colspan="6">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-ap-form" @submit.prevent>
                  <label class="field grow">{{ t('ad.tgk.ap.answer') }}<input v-model="ad.note" maxlength="200" data-testid="atgc-ap-note" /></label>
                  <button type="button" class="btn primary" :disabled="busy" data-testid="atgc-ap-ok" @click="decide(a, true)">{{ t('ad.tgk.ap.ok') }}</button>
                  <button type="button" class="btn" :disabled="busy" data-testid="atgc-ap-refuse" @click="decide(a, false)">{{ t('ad.tgk.ap.refuse') }}</button>
                  <button type="button" class="btn" @click="ad.id = 0">{{ t('cancel') }}</button>
                  <div v-if="ad.error" class="banner bad" style="width:100%" data-testid="atgc-ap-error">{{ ad.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="appeals && !appeals.appeals.length"><td colspan="6" class="muted">{{ t('ad.tgk.ap.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="appeals?.more" class="btn small" :disabled="appealsBusy" data-testid="atgc-ap-more" @click="loadAppeals(true)">{{ t('ad.tgk.more') }}</button>
    </template>

    <template v-else-if="part === 'reports'">
      <p class="muted small" style="margin:0">{{ t('ad.tgk.rp.hint') }}</p>
      <span class="row" style="gap:4px">
        <button type="button" class="btn small" :class="{ primary: !rq.done }" data-testid="atgc-rp-open" @click="rq.done = false; loadReports()">{{ t('ad.tgk.rp.open') }}</button>
        <button type="button" class="btn small" :class="{ primary: rq.done }" data-testid="atgc-rp-done" @click="rq.done = true; loadReports()">{{ t('ad.tgk.rp.done') }}</button>
      </span>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-reports">
          <thead><tr><th>{{ t('ad.tgk.rp.c.when') }}</th><th>{{ t('ad.tgk.rp.c.who') }}</th><th>{{ t('ad.tgk.rp.c.where') }}</th><th>{{ t('ad.tgk.rp.c.reason') }}</th>
            <th class="r">{{ t('ad.tgk.rp.c.count') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="r in reports?.reports ?? []" :key="r.id">
              <tr data-testid="atgc-report" :data-report="r.id">
                <td class="nowrap">{{ when(r.at) }}</td>
                <td><b>{{ r.merchant_name }}</b><div class="small muted">{{ r.branch_name }} · {{ r.brand_name }}</div></td>
                <td class="nowrap">{{ kind(r) }}<div v-if="r.target_kind" class="small muted wrap-item" data-testid="atgc-rp-item">{{ item(r) }}</div>
                  <div v-if="r.paused" class="small bad">{{ t('ad.tgk.rp.paused') }}</div></td>
                <td>{{ t('ad.tgk.rp.r.' + r.reason) }}<div v-if="r.detail" class="small muted">{{ r.detail }}</div>
                  <div v-if="r.done_at" class="small muted">{{ t('ad.tgk.rp.answered', { b: r.done_by || '—', d: when(r.done_at), s: r.answer }) }}</div></td>
                <td class="r">{{ r.reports }}</td>
                <td class="r"><button v-if="!r.done_at" class="btn small" data-testid="atgc-rp-handle" @click="Object.assign(rd, { id: r.id, note: '', error: '' })">{{ t('ad.tgk.rp.handle') }}</button></td>
              </tr>
              <tr v-if="rd.id === r.id"><td colspan="6">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-rp-form" @submit.prevent>
                  <label class="field grow">{{ t('ad.tgk.rp.note') }}<input v-model="rd.note" maxlength="200" data-testid="atgc-rp-note" /></label>
                  <button type="button" class="btn primary" :disabled="busy" data-testid="atgc-rp-mark" @click="handle(r, false)">{{ t('ad.tgk.rp.mark') }}</button>
                  <button v-if="!r.paused" type="button" class="btn" :disabled="busy" data-testid="atgc-rp-pause" @click="handle(r, true)">{{ t('ad.tgk.rp.pause') }}</button>
                  <button type="button" class="btn" @click="rd.id = 0">{{ t('cancel') }}</button>
                  <div v-if="rd.error" class="banner bad" style="width:100%">{{ rd.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="reports && !reports.reports.length"><td colspan="6" class="muted">{{ t('ad.tgk.rp.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="reports?.more" class="btn small" :disabled="reportsBusy" data-testid="atgc-rp-more" @click="loadReports(true)">{{ t('ad.tgk.more') }}</button>
    </template>

    <template v-else-if="part === 'blocks'">
      <p class="muted small" style="margin:0">{{ t('ad.tgk.bk.hint') }}</p>
      <form class="card row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-bk-form" @submit.prevent="block">
        <label class="field">{{ t('ad.tgk.bk.merchant') }}<input v-model="bf.merchant" inputmode="numeric" style="width:110px" data-testid="atgc-bk-merchant" /></label>
        <label class="field grow">{{ t('ad.tgk.bk.why') }}<input v-model="bf.note" maxlength="200" data-testid="atgc-bk-note" /></label>
        <label class="field">{{ t('ad.tgk.bk.until') }}<input v-model="bf.until" type="date" data-testid="atgc-bk-until" /></label>
        <button class="btn primary" :disabled="busy" data-testid="atgc-bk-add">{{ t('ad.tgk.bk.add') }}</button>
        <div v-if="bf.error" class="banner bad" style="width:100%" data-testid="atgc-bk-error">{{ bf.error }}</div>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-blocks">
          <thead><tr><th>{{ t('ad.tgk.bk.c.who') }}</th><th>{{ t('ad.tgk.bk.c.why') }}</th><th>{{ t('ad.tgk.bk.c.when') }}</th><th>{{ t('ad.tgk.bk.c.state') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="b in blocks ?? []" :key="b.id">
              <tr data-testid="atgc-block" :data-merchant="b.merchant_id" :data-standing="b.standing ? '1' : undefined">
                <td><b>{{ b.merchant_name }}</b><div class="small muted">{{ t('ad.tgk.bk.merchant') }} {{ b.merchant_id }} · {{ b.by }}</div></td>
                <td>{{ b.note }}</td>
                <td class="nowrap small">{{ when(b.at) }}<div>{{ b.until ? when(b.until) : t('ad.tgk.bk.forever') }}</div></td>
                <td :class="{ bad: b.standing }">{{ blockState(b) }}</td>
                <td class="r"><button v-if="b.standing" class="btn small" data-testid="atgc-bk-lift-open" @click="Object.assign(lf, { id: b.id, note: '', error: '' })">{{ t('ad.tgk.bk.lift') }}</button></td>
              </tr>
              <tr v-if="lf.id === b.id"><td colspan="5">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-bk-lift" @submit.prevent="lift(b)">
                  <label class="field grow">{{ t('ad.tgk.bk.lift_why') }}<input v-model="lf.note" maxlength="200" data-testid="atgc-bk-lift-note" /></label>
                  <button class="btn primary" :disabled="busy" data-testid="atgc-bk-lift-save">{{ t('ad.tgk.bk.lift') }}</button>
                  <button type="button" class="btn" @click="lf.id = 0">{{ t('cancel') }}</button>
                  <div v-if="lf.error" class="banner bad" style="width:100%">{{ lf.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="blocks && !blocks.length"><td colspan="5" class="muted">{{ t('ad.tgk.bk.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.wrap-item { white-space: normal; max-width: 260px; }
.sub { margin: 8px 0 0; font-size: 15px; }
.nowrap { white-space: nowrap; }
.field { display: grid; gap: 4px; font-size: 13px; color: var(--muted); margin: 0; }
.grow { flex: 1; min-width: 200px; }
td { vertical-align: top; }
.on { color: #2f6b3a; } .off { color: #8a1f17; } .bad { color: #8a1f17; }
.todo { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; }
.todo .card { display: grid; gap: 4px; text-align: start; cursor: pointer; font: inherit; border: 1px solid var(--line); background: #fff; }
.todo .card span { color: var(--muted); font-size: 13px; }
.todo .card b { font-size: 24px; font-variant-numeric: tabular-nums; }
</style>
