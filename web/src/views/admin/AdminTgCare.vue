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
import { stableKey } from '../../retry'
import { type TgAppeal, type TgAppealList, type TgBlock, type TgClick, type TgOverviewDay, type TgReport, type TgReportList } from '../../tg'
import { clock, dayOf } from '../staff/time'
import { tgChannelName, tgChannelPlace } from '../../tgChannel'

// The back office is Chinese and English only.
extend({
  'ad.tgc.today': ['今天（各店的今天）', 'Today (each store’s day)'],
  'ad.tgc.switch_on': ['竞价推广开着', 'Sponsored listings are on'], 'ad.tgc.switch_off': ['竞价推广关着', 'Sponsored listings are off'],
  'ad.tgc.w.appeals': ['等处理的申诉', 'Appeals waiting'], 'ad.tgc.w.reports': ['没处理的举报', 'Reports open'],
  'ad.tgc.w.words': ['等看的搜索词', 'Words to look at'], 'ad.tgc.w.blocks': ['禁投中的商户', 'Merchants kept off'],
  'ad.tgc.c.country': ['国家', 'Country'], 'ad.tgc.c.cur': ['币种', 'Currency'], 'ad.tgc.c.on': ['开通', 'Open'], 'ad.tgc.c.plans': ['能出的计划', 'Campaigns that may show'],
  'ad.tgc.c.funded': ['有推广金的商户', 'Merchants with credit'], 'ad.tgc.c.credit': ['推广金合计', 'Credit in all'],
  'ad.tgc.c.clicks': ['点击', 'Clicks'], 'ad.tgc.c.paid': ['收费', 'Charged'], 'ad.tgc.c.spent': ['花费', 'Spent'], 'ad.tgc.c.free': ['不收钱的占比', 'Not charged'],
  'ad.tgc.yes': ['开', 'On'], 'ad.tgc.no': ['关', 'Off'], 'ad.tgc.none': ['还没有国家的数据。', 'No country yet.'],
  'ad.tgc.ap.hint': ['商家觉得不该收钱的点击。看这次点击和同一个人前后 24 小时的其他点击：通过就退回这次点击（记了账的记一张“无效点击退回”，不还当天的预算）；驳回要写原因，商家在点击明细里看得到。',
    'Clicks a merchant thinks should not have been charged. Look at the click and the same person’s other clicks in the 24 hours around it: let it through and the click is given back (a “click given back” entry when it was booked; the day’s budget stays used); decline it with why, which the merchant reads on its clicks.'],
  'ad.tgc.ap.s.asked': ['等处理', 'Waiting'], 'ad.tgc.ap.s.backed': ['已退回', 'Given back'], 'ad.tgc.ap.s.refused': ['已驳回', 'Declined'],
  'ad.tgc.ap.c.when': ['申诉时间', 'Appealed'], 'ad.tgc.ap.c.who': ['商户 · 品牌', 'Merchant · brand'], 'ad.tgc.ap.c.click': ['那次点击', 'The click'],
  'ad.tgc.ap.c.why': ['商家写的', 'The merchant says'], 'ad.tgc.ap.c.others': ['同一个人前后 24 小时', 'Same person, 24 h around'],
  'ad.tgc.ap.others': ['别的点击 {n} 次，这家 {h} 次', '{n} other clicks, {h} on this merchant'], 'ad.tgc.ap.anon': ['没记看的人', 'No viewer kept'],
  'ad.tgc.ap.see': ['看这个人的点击', 'This person’s clicks'],
  'ad.tgc.ap.click': ['{p} · {d}', '{p} · {d}'], 'ad.tgc.ap.by': ['{b} 提交', 'By {b}'],
  'ad.tgc.ap.ok': ['通过并退回', 'Let through and give back'], 'ad.tgc.ap.refuse': ['驳回', 'Decline'],
  'ad.tgc.ap.answer': ['答复（驳回必填，通过可不填，商家看得到）', 'Answer (needed to decline, optional to let through; the merchant reads it)'],
  'ad.tgc.ap.answered': ['{s} · {b} · {d}', '{s} · {b} · {d}'],
  'ad.tgc.ap.none': ['没有这样的申诉。', 'No such appeals.'],
  'ad.tgc.rp.hint': ['顾客举报的广告卡（带着是哪个计划、哪个位置）。看过以后写下做了什么；要停广告就“暂停计划并记下”（商家看得到原因），整个商户都不让投用“禁投”。',
    'Ad cards customers reported (with the campaign and the place). Once looked at, write what was done; to stop the ads use “pause the campaign and record” (the merchant reads why), and to keep the whole merchant off use “keep off”.'],
  'ad.tgc.rp.open': ['没处理的', 'Open'], 'ad.tgc.rp.done': ['处理过的', 'Done'],
  'ad.tgc.rp.c.when': ['时间', 'When'], 'ad.tgc.rp.c.who': ['商户 · 门店 · 品牌', 'Merchant · store · brand'], 'ad.tgc.rp.c.where': ['位置', 'Place'],
  'ad.tgc.rp.c.reason': ['原因', 'Reason'], 'ad.tgc.rp.c.count': ['30 天被举报', 'Reports in 30 days'],
  'ad.tgc.rp.r.wrong': ['店铺和广告不符', 'Not what the ad says'], 'ad.tgc.rp.r.misleading': ['误导', 'Misleading'],
  'ad.tgc.rp.r.offensive': ['让人不舒服', 'Offensive'], 'ad.tgc.rp.r.other': ['其他', 'Other'],
  'ad.tgc.rp.paused': ['计划已暂停', 'Campaign paused'],
  'ad.tgc.rp.note': ['做了什么（必填）', 'What was done (needed)'], 'ad.tgc.rp.mark': ['记下', 'Record'], 'ad.tgc.rp.pause': ['暂停计划并记下', 'Pause the campaign and record'],
  'ad.tgc.rp.handle': ['处理', 'Handle'], 'ad.tgc.rp.answered': ['{b} · {d}：{s}', '{b} · {d}: {s}'],
  'ad.tgc.rp.none': ['没有这样的举报。', 'No such reports.'],
  'ad.tgc.at_ch': ['{p} · 第 {n} 位', '{p} · {n}'],
  'ad.tgc.ch.title': ['按频道（今天）', 'By channel (today)'],
  'ad.tgc.ch.c.channel': ['频道', 'Channel'], 'ad.tgc.ch.c.person': ['其中个人推一推', 'Of it, people’s 推一推'],
  'ad.tgc.ch.c.boosts': ['在推的推一推', '推一推 on'], 'ad.tgc.ch.person': ['{n} 次 · {v}', '{n} · {v}'],
  'ad.tgc.ch.none': ['今天还没有频道的数据。', 'No channel numbers today yet.'],
  'ad.tgc.gone': ['（已删除）', '(deleted)'],
  'ad.tgc.at': ['附近的店 · 第 {n} 位', 'Nearby · {n}'], 'ad.tgc.at_search': ['搜“{w}” · 第 {n} 位', 'Search “{w}” · {n}'], 'ad.tgc.at_services': ['到店服务 · 第 {n} 位', 'Services · {n}'],
  'ad.tgc.k.nearby': ['附近的店', 'Stores nearby'], 'ad.tgc.k.search': ['搜“{w}”', 'Search “{w}”'], 'ad.tgc.k.services': ['到店服务', 'In-store services'],
  'ad.tgc.bk.hint': ['禁投整个商户：计划照店主设的留着、不进竞价，之前展示的卡再点也不收钱，推广金不动；商家看得到原因和到哪天，看不到是谁。到期自动恢复，也可以提前解除（写原因）。',
    'Keep a whole merchant off the ads: its campaigns stay as the owner set them but do not bid, a card shown before is not charged when clicked, and the credit stays; the merchant reads why and until when, never who. It ends by itself on its day, or lift it sooner (with why).'],
  'ad.tgc.bk.merchant': ['商户号', 'Merchant no.'], 'ad.tgc.bk.why': ['原因（必填，商家看得到）', 'Why (needed; the merchant reads it)'],
  'ad.tgc.bk.until': ['到哪天（不填就一直到解除）', 'Until (empty: until lifted)'], 'ad.tgc.bk.add': ['禁投', 'Keep off'],
  'ad.tgc.bk.add_ask': ['禁投商户 {m}？它的广告马上不出。', 'Keep merchant {m} off? Its ads stop at once.'],
  'ad.tgc.bk.c.who': ['商户', 'Merchant'], 'ad.tgc.bk.c.why': ['原因', 'Why'], 'ad.tgc.bk.c.when': ['从 · 到', 'From · until'], 'ad.tgc.bk.c.state': ['状态', 'State'],
  'ad.tgc.bk.forever': ['到解除为止', 'Until lifted'], 'ad.tgc.bk.standing': ['禁投中', 'Kept off'], 'ad.tgc.bk.lifted': ['已解除：{s}', 'Lifted: {s}'],
  'ad.tgc.bk.ran_out': ['已到期', 'Ran out'],
  'ad.tgc.bk.lift': ['解除', 'Lift'], 'ad.tgc.bk.lift_why': ['为什么解除（必填）', 'Why lift it (needed)'],
  'ad.tgc.bk.none': ['没有禁投记录。', 'Nobody kept off.'],
  'ad.tgc.e.note': ['写一下原因（至少 2 个字）', 'Say why (2 characters or more)'],
  'ad.tgc.e.merchant': ['填商户号', 'Enter the merchant no.'],
  'ad.tgc.e.TG_DECIDED': ['这条申诉已经处理过了，列表已刷新', 'This appeal was answered already: the list is fresh now'],
  'ad.tgc.e.TG_DONE': ['这条举报已经处理过了，列表已刷新', 'This report was done already: the list is fresh now'],
  'ad.tgc.e.TG_BLOCKED': ['这个商户已经在禁投中，先解除那一条', 'This merchant is kept off already: lift that first'],
  'ad.tgc.e.TG_LIFTED': ['已经解除了，列表已刷新', 'Lifted already: the list is fresh now'],
  'ad.tgc.e.TG_NOT_PAID': ['这次点击没收钱或者已经退回了', 'This click was not charged or was given back already'],
  'ad.tgc.more': ['加载更多', 'More'], 'ad.tgc.done': ['已记下', 'Recorded'],
})

const props = defineProps<{ part: 'overview' | 'appeals' | 'reports' | 'blocks' }>()
const emit = defineEmits<{ (e: 'go', tab: string, query?: Record<string, string>): void }>()
const router = useRouter()
const TZ = 'Asia/Manila'
const when = (iso: string) => `${dayOf(iso, TZ)} ${clock(iso, TZ)}`
const error = ref(''), notice = ref(''), busy = ref(false)
function said(e: unknown): string {
  if (e instanceof ApiError && has(e.code)) return t('ad.tgc.e.' + e.code)
  return (e as Error).message
}
const has = (code?: string) => !!code && ['TG_DECIDED', 'TG_DONE', 'TG_BLOCKED', 'TG_LIFTED', 'TG_NOT_PAID'].includes(code)
// a channel's place of the plaza: 房屋 · 租房 (· 搜“两房”)
const chPlace = (kind: string, term: string) => tgChannelPlace(kind) + (term ? ' · ' + t('ad.tgc.k.search', { w: term }) : '')
const MALL = ['nearby', 'search', 'services']
const at = (c: Pick<TgClick, 'kind' | 'term' | 'slot'>) => !MALL.includes(c.kind) ? t('ad.tgc.at_ch', { p: chPlace(c.kind, c.term), n: c.slot })
  : c.kind === 'search' ? t('ad.tgc.at_search', { w: c.term, n: c.slot })
  : c.kind === 'services' ? t('ad.tgc.at_services', { n: c.slot }) : t('ad.tgc.at', { n: c.slot })
const kind = (r: TgReport) => !MALL.includes(r.kind) ? chPlace(r.kind, r.term)
  : r.kind === 'search' ? t('ad.tgc.k.search', { w: r.term }) : t('ad.tgc.k.' + r.kind)
// the listing an ad was of: its number and title
const item = (x: { ref?: string; item?: string }) => `${x.ref ?? ''} ${x.item || t('ad.tgc.gone')}`

// ---- today ----
const day = ref<TgOverviewDay | null>(null)
async function loadDay() {
  try { day.value = await get<TgOverviewDay>('/admin/tg/overview') } catch (e) { error.value = (e as Error).message }
}
const permille = (v: number | null) => v == null ? '—' : `${(v / 10).toFixed(1)}%`

// ---- appeals ----
const aq = reactive({ status: 'asked' as 'asked' | 'backed' | 'refused', merchant: '' })
const appeals = ref<TgAppealList | null>(null)
async function loadAppeals(more = false) {
  const p = new URLSearchParams({ status: aq.status })
  if (aq.merchant.trim()) p.set('merchant_id', aq.merchant.trim())
  const lastID = more ? appeals.value?.appeals[appeals.value.appeals.length - 1]?.id : 0
  if (lastID) p.set('before', String(lastID))
  try {
    const l = await get<TgAppealList>(`/admin/tg/appeals?${p}`)
    appeals.value = more && appeals.value ? { ...l, appeals: [...appeals.value.appeals, ...l.appeals] } : l
  } catch (e) { error.value = (e as Error).message }
}
const ad = reactive({ id: 0, note: '', error: '' })
const okKeys = stableKey()
async function decide(a: TgAppeal, ok: boolean) {
  if (busy.value) return
  ad.error = ''
  const note = ad.note.trim()
  if (!ok && [...note].length < 2) { ad.error = t('ad.tgc.e.note'); return }
  busy.value = true
  try {
    const path = `/admin/tg/appeals/${a.id}/${ok ? 'ok' : 'refuse'}`
    const r = ok ? await post<{ appeal: TgAppeal }>(path, { note }, { 'Idempotency-Key': okKeys.for({ id: a.id, note }) }) : await post<{ appeal: TgAppeal }>(path, { note })
    if (ok) okKeys.done()
    ad.id = 0
    if (appeals.value) appeals.value.appeals = appeals.value.appeals.filter(x => x.id !== r.appeal.id)
    notice.value = t('ad.tgc.done')
  } catch (e) {
    ad.error = said(e)
    if (e instanceof ApiError && has(e.code)) { okKeys.done(); loadAppeals() }
  } finally { busy.value = false }
}
function theirClicks(c: TgClick) { router.replace({ query: { tab: 'clicks', viewer: c.viewer ?? '' } }) }

// ---- reports ----
const rq = reactive({ done: false })
const reports = ref<TgReportList | null>(null)
async function loadReports(more = false) {
  const p = new URLSearchParams()
  if (rq.done) p.set('done', '1')
  const lastID = more ? reports.value?.reports[reports.value.reports.length - 1]?.id : 0
  if (lastID) p.set('before', String(lastID))
  try {
    const l = await get<TgReportList>(`/admin/tg/reports?${p}`)
    reports.value = more && reports.value ? { ...l, reports: [...reports.value.reports, ...l.reports] } : l
  } catch (e) { error.value = (e as Error).message }
}
const rd = reactive({ id: 0, note: '', error: '' })
async function handle(r: TgReport, pause: boolean) {
  if (busy.value) return
  rd.error = ''
  const note = rd.note.trim()
  if ([...note].length < 2) { rd.error = t('ad.tgc.e.note'); return }
  busy.value = true
  try {
    if (pause && !r.paused) await post(`/admin/tg/plans/${r.plan_id}/pause`, { note })
    await post(`/admin/tg/reports/${r.id}/done`, { note })
    rd.id = 0
    if (reports.value) reports.value.reports = reports.value.reports.filter(x => x.id !== r.id)
    notice.value = t('ad.tgc.done')
  } catch (e) {
    rd.error = said(e)
    if (e instanceof ApiError && has(e.code)) loadReports()
  } finally { busy.value = false }
}

// ---- keeping off ----
const bf = reactive({ merchant: '', note: '', until: '', error: '' })
const blocks = ref<TgBlock[] | null>(null)
async function loadBlocks() {
  try { blocks.value = (await get<{ blocks: TgBlock[] }>('/admin/tg/blocks')).blocks } catch (e) { error.value = (e as Error).message }
}
async function block() {
  if (busy.value) return
  bf.error = ''
  const mid = Number(bf.merchant.trim()), note = bf.note.trim()
  if (!mid) { bf.error = t('ad.tgc.e.merchant'); return }
  if ([...note].length < 2) { bf.error = t('ad.tgc.e.note'); return }
  if (!confirm(t('ad.tgc.bk.add_ask', { m: mid }))) return
  busy.value = true
  try {
    // until the end of the day chosen, in Manila (the back office's day)
    const until = bf.until ? new Date(`${bf.until}T23:59:59+08:00`).toISOString() : undefined
    await post(`/admin/tg/merchants/${mid}/block`, { note, until })
    Object.assign(bf, { merchant: '', note: '', until: '' })
    notice.value = t('ad.tgc.done')
    await loadBlocks()
  } catch (e) { bf.error = said(e) } finally { busy.value = false }
}
const lf = reactive({ id: 0, note: '', error: '' })
async function lift(b: TgBlock) {
  if (busy.value) return
  lf.error = ''
  const note = lf.note.trim()
  if ([...note].length < 2) { lf.error = t('ad.tgc.e.note'); return }
  busy.value = true
  try {
    await post(`/admin/tg/blocks/${b.id}/lift`, { note })
    lf.id = 0; notice.value = t('ad.tgc.done')
    await loadBlocks()
  } catch (e) { lf.error = said(e); if (e instanceof ApiError && has(e.code)) loadBlocks() } finally { busy.value = false }
}
const blockState = (b: TgBlock) => b.standing ? t('ad.tgc.bk.standing') : b.lift_note === 'ran out' || (!b.lifted_at && b.until) ? t('ad.tgc.bk.ran_out') : t('ad.tgc.bk.lifted', { s: b.lift_note ?? '' })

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
        <b :class="day.enabled ? 'on' : 'off'" data-testid="atgc-switch">{{ day.enabled ? t('ad.tgc.switch_on') : t('ad.tgc.switch_off') }}</b>
        <span class="muted small">{{ t('ad.tgc.today') }}</span>
      </div>
      <div class="todo">
        <button class="card" data-testid="atgc-w-appeals" @click="emit('go', 'appeals')"><span>{{ t('ad.tgc.w.appeals') }}</span><b>{{ day.appeals }}</b></button>
        <button class="card" data-testid="atgc-w-reports" @click="emit('go', 'reports')"><span>{{ t('ad.tgc.w.reports') }}</span><b>{{ day.reports }}</b></button>
        <button class="card" data-testid="atgc-w-words" @click="emit('go', 'words')"><span>{{ t('ad.tgc.w.words') }}</span><b>{{ day.words }}</b></button>
        <button class="card" data-testid="atgc-w-blocks" @click="emit('go', 'blocks')"><span>{{ t('ad.tgc.w.blocks') }}</span><b>{{ day.blocks }}</b></button>
      </div>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-countries">
          <thead><tr><th>{{ t('ad.tgc.c.country') }}</th><th>{{ t('ad.tgc.c.cur') }}</th><th>{{ t('ad.tgc.c.on') }}</th><th class="r">{{ t('ad.tgc.c.plans') }}</th>
            <th class="r">{{ t('ad.tgc.c.funded') }}</th><th class="r">{{ t('ad.tgc.c.credit') }}</th><th class="r">{{ t('ad.tgc.c.clicks') }}</th>
            <th class="r">{{ t('ad.tgc.c.paid') }}</th><th class="r">{{ t('ad.tgc.c.spent') }}</th><th class="r">{{ t('ad.tgc.c.free') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in countries" :key="c.country + c.currency" data-testid="atgc-country" :data-country="c.country">
              <td><b>{{ c.country }}</b></td><td>{{ c.currency }}</td><td>{{ c.on ? t('ad.tgc.yes') : t('ad.tgc.no') }}</td>
              <td class="r">{{ c.plans }}</td><td class="r">{{ c.funded }}</td><td class="r">{{ money(c.credit, c.currency) }}</td>
              <td class="r">{{ c.clicks }}</td><td class="r">{{ c.paid }}</td><td class="r">{{ money(c.spent, c.currency) }}</td><td class="r">{{ permille(c.free) }}</td>
            </tr>
            <tr v-if="!countries.length"><td colspan="10" class="muted">{{ t('ad.tgc.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <h3 class="sub">{{ t('ad.tgc.ch.title') }}</h3>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-channels">
          <thead><tr><th>{{ t('ad.tgc.ch.c.channel') }}</th><th>{{ t('ad.tgc.c.cur') }}</th><th class="r">{{ t('ad.tgc.c.clicks') }}</th>
            <th class="r">{{ t('ad.tgc.c.paid') }}</th><th class="r">{{ t('ad.tgc.c.spent') }}</th><th class="r">{{ t('ad.tgc.ch.c.person') }}</th>
            <th class="r">{{ t('ad.tgc.c.plans') }}</th><th class="r">{{ t('ad.tgc.ch.c.boosts') }}</th><th class="r">{{ t('ad.tgc.c.free') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in day.channels ?? []" :key="c.channel + c.currency" data-testid="atgc-channel" :data-channel="c.channel">
              <td><b>{{ tgChannelName(c.channel) }}</b></td><td>{{ c.currency }}</td>
              <td class="r">{{ c.clicks }}</td><td class="r">{{ c.paid }}</td><td class="r">{{ money(c.spent, c.currency) }}</td>
              <td class="r">{{ c.person_clicks ? t('ad.tgc.ch.person', { n: c.person_clicks, v: money(c.person_spent, c.currency) }) : '—' }}</td>
              <td class="r">{{ c.plans }}</td><td class="r">{{ c.boosts }}</td><td class="r">{{ permille(c.free) }}</td>
            </tr>
            <tr v-if="!(day.channels ?? []).length"><td colspan="9" class="muted">{{ t('ad.tgc.ch.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="part === 'appeals'">
      <p class="muted small" style="margin:0">{{ t('ad.tgc.ap.hint') }}</p>
      <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="loadAppeals()">
        <span class="row" style="gap:4px">
          <button v-for="s in (['asked', 'backed', 'refused'] as const)" :key="s" type="button" class="btn small" :class="{ primary: aq.status === s }"
            :data-testid="'atgc-ap-' + s" @click="aq.status = s; loadAppeals()">{{ t('ad.tgc.ap.s.' + s) }}</button>
        </span>
        <label class="field">{{ t('ad.tgc.bk.merchant') }}<input v-model="aq.merchant" inputmode="numeric" style="width:110px" /></label>
        <button class="btn small">{{ t('ad.tga.go') }}</button>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-appeals">
          <thead><tr><th>{{ t('ad.tgc.ap.c.when') }}</th><th>{{ t('ad.tgc.ap.c.who') }}</th><th>{{ t('ad.tgc.ap.c.click') }}</th><th>{{ t('ad.tgc.ap.c.why') }}</th>
            <th>{{ t('ad.tgc.ap.c.others') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="a in appeals?.appeals ?? []" :key="a.id">
              <tr data-testid="atgc-appeal" :data-appeal="a.id">
                <td class="nowrap">{{ when(a.at) }}<div class="small muted">{{ t('ad.tgc.ap.by', { b: a.asked_by || '—' }) }}</div></td>
                <td><b>{{ a.click.merchant_name }}</b><div class="small muted">{{ a.click.brand_name }}</div></td>
                <td class="nowrap">{{ t('ad.tgc.ap.click', { p: money(a.click.price, a.click.currency), d: when(a.click.at) }) }}<div class="small muted">{{ at(a.click) }}</div>
                  <div v-if="a.click.target_kind" class="small muted wrap-item" data-testid="atgc-ap-item">{{ item(a.click) }}</div></td>
                <td>{{ a.note }}<div v-if="a.status !== 'asked'" class="small muted">{{ t('ad.tgc.ap.answered', { s: a.answer || '—', b: a.decided_by || '—', d: a.decided_at ? when(a.decided_at) : '' }) }}</div></td>
                <td class="small">{{ a.click.viewer ? t('ad.tgc.ap.others', { n: a.others, h: a.others_here }) : t('ad.tgc.ap.anon') }}
                  <div v-if="a.click.viewer"><a href="#" @click.prevent="theirClicks(a.click)">{{ t('ad.tgc.ap.see') }}</a></div></td>
                <td class="r"><button v-if="a.status === 'asked'" class="btn small" data-testid="atgc-ap-open" @click="Object.assign(ad, { id: a.id, note: '', error: '' })">{{ t('ad.tgc.rp.handle') }}</button></td>
              </tr>
              <tr v-if="ad.id === a.id"><td colspan="6">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-ap-form" @submit.prevent>
                  <label class="field grow">{{ t('ad.tgc.ap.answer') }}<input v-model="ad.note" maxlength="200" data-testid="atgc-ap-note" /></label>
                  <button type="button" class="btn primary" :disabled="busy" data-testid="atgc-ap-ok" @click="decide(a, true)">{{ t('ad.tgc.ap.ok') }}</button>
                  <button type="button" class="btn" :disabled="busy" data-testid="atgc-ap-refuse" @click="decide(a, false)">{{ t('ad.tgc.ap.refuse') }}</button>
                  <button type="button" class="btn" @click="ad.id = 0">{{ t('cancel') }}</button>
                  <div v-if="ad.error" class="banner bad" style="width:100%" data-testid="atgc-ap-error">{{ ad.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="appeals && !appeals.appeals.length"><td colspan="6" class="muted">{{ t('ad.tgc.ap.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="appeals?.more" class="btn small" @click="loadAppeals(true)">{{ t('ad.tgc.more') }}</button>
    </template>

    <template v-else-if="part === 'reports'">
      <p class="muted small" style="margin:0">{{ t('ad.tgc.rp.hint') }}</p>
      <span class="row" style="gap:4px">
        <button type="button" class="btn small" :class="{ primary: !rq.done }" data-testid="atgc-rp-open" @click="rq.done = false; loadReports()">{{ t('ad.tgc.rp.open') }}</button>
        <button type="button" class="btn small" :class="{ primary: rq.done }" data-testid="atgc-rp-done" @click="rq.done = true; loadReports()">{{ t('ad.tgc.rp.done') }}</button>
      </span>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-reports">
          <thead><tr><th>{{ t('ad.tgc.rp.c.when') }}</th><th>{{ t('ad.tgc.rp.c.who') }}</th><th>{{ t('ad.tgc.rp.c.where') }}</th><th>{{ t('ad.tgc.rp.c.reason') }}</th>
            <th class="r">{{ t('ad.tgc.rp.c.count') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="r in reports?.reports ?? []" :key="r.id">
              <tr data-testid="atgc-report" :data-report="r.id">
                <td class="nowrap">{{ when(r.at) }}</td>
                <td><b>{{ r.merchant_name }}</b><div class="small muted">{{ r.branch_name }} · {{ r.brand_name }}</div></td>
                <td class="nowrap">{{ kind(r) }}<div v-if="r.target_kind" class="small muted wrap-item" data-testid="atgc-rp-item">{{ item(r) }}</div>
                  <div v-if="r.paused" class="small bad">{{ t('ad.tgc.rp.paused') }}</div></td>
                <td>{{ t('ad.tgc.rp.r.' + r.reason) }}<div v-if="r.detail" class="small muted">{{ r.detail }}</div>
                  <div v-if="r.done_at" class="small muted">{{ t('ad.tgc.rp.answered', { b: r.done_by || '—', d: when(r.done_at), s: r.answer }) }}</div></td>
                <td class="r">{{ r.reports }}</td>
                <td class="r"><button v-if="!r.done_at" class="btn small" data-testid="atgc-rp-handle" @click="Object.assign(rd, { id: r.id, note: '', error: '' })">{{ t('ad.tgc.rp.handle') }}</button></td>
              </tr>
              <tr v-if="rd.id === r.id"><td colspan="6">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-rp-form" @submit.prevent>
                  <label class="field grow">{{ t('ad.tgc.rp.note') }}<input v-model="rd.note" maxlength="200" data-testid="atgc-rp-note" /></label>
                  <button type="button" class="btn primary" :disabled="busy" data-testid="atgc-rp-mark" @click="handle(r, false)">{{ t('ad.tgc.rp.mark') }}</button>
                  <button v-if="!r.paused" type="button" class="btn" :disabled="busy" data-testid="atgc-rp-pause" @click="handle(r, true)">{{ t('ad.tgc.rp.pause') }}</button>
                  <button type="button" class="btn" @click="rd.id = 0">{{ t('cancel') }}</button>
                  <div v-if="rd.error" class="banner bad" style="width:100%">{{ rd.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="reports && !reports.reports.length"><td colspan="6" class="muted">{{ t('ad.tgc.rp.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <button v-if="reports?.more" class="btn small" @click="loadReports(true)">{{ t('ad.tgc.more') }}</button>
    </template>

    <template v-else-if="part === 'blocks'">
      <p class="muted small" style="margin:0">{{ t('ad.tgc.bk.hint') }}</p>
      <form class="card row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-bk-form" @submit.prevent="block">
        <label class="field">{{ t('ad.tgc.bk.merchant') }}<input v-model="bf.merchant" inputmode="numeric" style="width:110px" data-testid="atgc-bk-merchant" /></label>
        <label class="field grow">{{ t('ad.tgc.bk.why') }}<input v-model="bf.note" maxlength="200" data-testid="atgc-bk-note" /></label>
        <label class="field">{{ t('ad.tgc.bk.until') }}<input v-model="bf.until" type="date" data-testid="atgc-bk-until" /></label>
        <button class="btn primary" :disabled="busy" data-testid="atgc-bk-add">{{ t('ad.tgc.bk.add') }}</button>
        <div v-if="bf.error" class="banner bad" style="width:100%" data-testid="atgc-bk-error">{{ bf.error }}</div>
      </form>
      <div class="card" style="padding:0;overflow:auto">
        <table class="data" data-testid="atgc-blocks">
          <thead><tr><th>{{ t('ad.tgc.bk.c.who') }}</th><th>{{ t('ad.tgc.bk.c.why') }}</th><th>{{ t('ad.tgc.bk.c.when') }}</th><th>{{ t('ad.tgc.bk.c.state') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="b in blocks ?? []" :key="b.id">
              <tr data-testid="atgc-block" :data-merchant="b.merchant_id" :data-standing="b.standing ? '1' : undefined">
                <td><b>{{ b.merchant_name }}</b><div class="small muted">{{ t('ad.tgc.bk.merchant') }} {{ b.merchant_id }} · {{ b.by }}</div></td>
                <td>{{ b.note }}</td>
                <td class="nowrap small">{{ when(b.at) }}<div>{{ b.until ? when(b.until) : t('ad.tgc.bk.forever') }}</div></td>
                <td :class="{ bad: b.standing }">{{ blockState(b) }}</td>
                <td class="r"><button v-if="b.standing" class="btn small" data-testid="atgc-bk-lift-open" @click="Object.assign(lf, { id: b.id, note: '', error: '' })">{{ t('ad.tgc.bk.lift') }}</button></td>
              </tr>
              <tr v-if="lf.id === b.id"><td colspan="5">
                <form class="row wrap" style="gap:8px;align-items:flex-end" data-testid="atgc-bk-lift" @submit.prevent="lift(b)">
                  <label class="field grow">{{ t('ad.tgc.bk.lift_why') }}<input v-model="lf.note" maxlength="200" data-testid="atgc-bk-lift-note" /></label>
                  <button class="btn primary" :disabled="busy" data-testid="atgc-bk-lift-save">{{ t('ad.tgc.bk.lift') }}</button>
                  <button type="button" class="btn" @click="lf.id = 0">{{ t('cancel') }}</button>
                  <div v-if="lf.error" class="banner bad" style="width:100%">{{ lf.error }}</div>
                </form></td></tr>
            </template>
            <tr v-if="blocks && !blocks.length"><td colspan="5" class="muted">{{ t('ad.tgc.bk.none') }}</td></tr>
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
