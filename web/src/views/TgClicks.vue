<script setup lang="ts">
// 竞价推广 → 点击明细 (docs/MALL_ADS_DESIGN.md §10, mockup 05; TG29): every
// click on the store's ads, newest first: the place, the bid, the quality's
// three parts, the next one's rank, the floor and what it cost, all as the
// card was shown; a click not charged says why. Who clicked is never here
// (TG59). The price is the server's: the sum beside it only writes out how
// the recorded numbers make it. A charged click not given back may be
// appealed within 30 days, once (TG38, §18.6 point 1): the platform's answer
// shows on its row.
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t } from '../i18n'
import { latest } from '../retry'
import { type TgClick, type TgClickList, type TgPlansPage, hundredths, tgError, tgScore, tgSum } from '../tg'
import { clock, dayOf } from './staff/time'
import { tgChannelPlace } from '../tgChannel'
import { useTgWhere } from '../tgWhere'

const tgWhere = useTgWhere()
const base = tgWhere.base
// where the card was: the mall's places, or a channel's of the plaza (房屋 · 租房 · 第 2 位, with the listing below)
function where(c: TgClick): string {
  if (c.kind === 'search') return t('tg.cl.at_search', { w: c.term, n: c.slot })
  if (c.kind === 'services') return t('tg.cl.at_services', { n: c.slot })
  if (c.kind === 'nearby') return t('tg.cl.at', { n: c.slot })
  return t('tg.cl.at_ch', { p: tgChannelPlace(c.kind) + (c.term ? ' · ' + t('tg.d.search', { w: c.term }) : ''), n: c.slot })
}
const brands = ref<TgPlansPage['advertised']>([])
const tz = ref('Asia/Manila')
const brand = ref(0), day = ref(''), show = ref<'all' | 'paid' | 'free'>('all')
const list = ref<TgClickList | null>(null)
const error = ref(''), turning = ref(false)
const reads = latest()
async function load(more = false) {
  if (more && turning.value) return
  const fresh = reads.next()
  error.value = ''
  turning.value = more
  const p = new URLSearchParams()
  if (brand.value) p.set('brand', String(brand.value))
  if (day.value) p.set('day', day.value)
  if (show.value !== 'all') p.set('paid', show.value === 'paid' ? '1' : '0')
  const last = more ? list.value?.clicks[list.value.clicks.length - 1]?.id ?? 0 : 0
  if (last) p.set('before', String(last))
  try {
    const l = await get<TgClickList>(`${base}/clicks?${p}`)
    if (fresh()) list.value = more && list.value ? { ...l, clicks: [...list.value.clicks, ...l.clicks] } : l
  } catch (e) { if (fresh()) error.value = (e as Error).message } finally { if (fresh()) turning.value = false }
}
onMounted(async () => {
  try {
    const p = await get<TgPlansPage>(`${base}/plans`)
    brands.value = p.advertised; tz.value = p.timezone
    day.value = dayOf(new Date().toISOString(), p.timezone)
  } catch { /* the list still loads, for every brand and day */ }
  await load()
})

// how many there are of the brand and day, charged or not, is the server's
// count: the list has only a page of them (review bea0966 F25b-11)
const rows = computed(() => list.value?.clicks ?? [])
const all = computed(() => list.value?.all ?? 0)
const paid = computed(() => list.value?.paid ?? 0)
function pickShow(k: 'all' | 'paid' | 'free') { show.value = k; void load() }
const m = (v: number, c: TgClick) => money(v, c.currency)
const when = (iso: string) => day.value ? clock(iso, tz.value) : `${dayOf(iso, tz.value)} ${clock(iso, tz.value)}`
// appealing a click: the form opens under its row
const ap = reactive({ id: 0, note: '', error: '', busy: false })
const notice = ref('')
function openAppeal(c: TgClick) { Object.assign(ap, { id: c.id, note: '', error: '' }); notice.value = '' }
async function appeal(c: TgClick) {
  if (ap.busy) return
  const note = ap.note.trim()
  if ([...note].length < 2) { ap.error = t('tg.ap.e_why'); return }
  ap.busy = true; ap.error = ''
  try {
    const r = await post<{ click: TgClick }>(`${base}/clicks/${c.id}/appeal`, { note })
    if (list.value) list.value = { ...list.value, clicks: list.value.clicks.map(x => x.id === c.id ? r.click : x) }
    ap.id = 0; notice.value = t('tg.ap.sent')
  } catch (e) {
    // appealed already (an answer that was lost), or given back meanwhile: no
    // more to write, and the row shows how it is now (review 1184f67 F25a-9)
    if (e instanceof ApiError && (e.code === 'TG_APPEALED' || e.code === 'TG_NOT_PAID')) {
      ap.id = 0
      await load()
      error.value = tgError(e)
      return
    }
    // else the form stays under its row with what was written and why it was refused: the list is not read again under it
    ap.error = tgError(e)
  } finally { ap.busy = false }
}
function appealSays(c: TgClick): string {
  const a = c.appeal
  if (!a) return ''
  return a.status === 'asked' ? t('tg.ap.st.asked') : t('tg.ap.st.' + a.status, { s: a.answer })
}
function how(c: TgClick): string {
  if (c.backed_at) return t('tg.cl.backed', { s: c.back_note })
  if (!c.charged) return t('tg.cl.r.' + c.reason)
  const s = tgSum(c)
  if (!s) return t('tg.cl.floor_only')
  const end = c.price === c.bid && c.price !== c.floor ? ` (${t('tg.cl.capped')})` : c.price === c.floor ? ` (${t('tg.cl.at_floor')})` : ''
  return `${s.over} → ${s.up}${end}`
}
</script>

<template>
  <div class="stack" data-testid="tg-clicks">
    <div class="row filters">
      <select v-model.number="brand" data-testid="tg-cl-brand" @change="load()">
        <option :value="0">{{ t('tg.cl.brand_all') }}</option>
        <option v-for="b in brands" :key="b.brand_id" :value="b.brand_id">{{ b.brand_name }}</option>
      </select>
      <label class="day">{{ t('tg.cl.day') }} <input v-model="day" type="date" data-testid="tg-cl-day" @change="load()" /></label>
      <button class="chip" :class="{ on: show === 'all' }" data-testid="tg-cl-all" @click="pickShow('all')">{{ t('tg.cl.all', { n: all }) }}</button>
      <button class="chip" :class="{ on: show === 'paid' }" data-testid="tg-cl-paid" @click="pickShow('paid')">{{ t('tg.cl.paid', { n: paid }) }}</button>
      <button class="chip" :class="{ on: show === 'free' }" data-testid="tg-cl-free" @click="pickShow('free')">{{ t('tg.cl.free', { n: all - paid }) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="tg-ap-notice" @click="notice = ''">{{ notice }}</div>
    <div class="ox-panel">
      <div class="ox-scroll">
        <table class="data" data-testid="tg-cl-list">
          <thead><tr><th>{{ t('tg.c.time') }}</th><th>{{ t('tg.cl.c.where') }}</th><th class="r">{{ t('tg.cl.c.bid') }}</th><th>{{ t('tg.cl.c.q') }}</th>
            <th class="r">{{ t('tg.cl.c.next') }}</th><th class="r">{{ t('tg.cl.c.floor') }}</th><th class="r">{{ t('tg.cl.c.price') }}</th><th>{{ t('tg.cl.c.how') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="c in rows" :key="c.id">
            <tr data-testid="tg-cl-row" :data-reason="c.reason || undefined" :data-charged="c.charged && !c.backed_at ? '1' : undefined"
              :data-appeal="c.appeal?.status" :class="{ free: !c.charged || c.backed_at }">
              <td class="nowrap">{{ when(c.at) }}<div v-if="!brand && brands.length > 1" class="small muted">{{ c.brand_name }}</div>
                <div v-if="tgWhere.hq" class="small muted" data-testid="tg-cl-store">{{ c.store }}</div></td>
              <td class="nowrap">{{ where(c) }}<div v-if="c.target_kind" class="small muted item" data-testid="tg-cl-item">{{ c.ref }} {{ c.item || t('tg.d.gone') }}</div></td>
              <td class="r">{{ m(c.bid, c) }}</td>
              <td class="nowrap mono">{{ hundredths(c.quality) }} = {{ hundredths(c.e) }} × {{ hundredths(c.c) }} × {{ hundredths(c.r) }}</td>
              <td class="r">{{ c.next_score ? tgScore(c.next_score) : t('tg.cl.nobody') }}</td>
              <td class="r">{{ m(c.floor, c) }}</td>
              <td class="r"><b v-if="c.charged && !c.backed_at" data-testid="tg-cl-price">{{ m(c.price, c) }}</b><span v-else>{{ t('tg.cl.free_word') }}</span></td>
              <td class="how"><span :class="{ mono: c.charged && !c.backed_at && !!c.next_score }">{{ how(c) }}</span>
                <div v-if="c.appeal" class="appeal" :class="c.appeal.status" data-testid="tg-ap-state">{{ appealSays(c) }}</div></td>
              <td class="r"><button v-if="c.can_appeal" class="btn small" data-testid="tg-ap-open" @click="openAppeal(c)">{{ t('tg.ap.open') }}</button></td>
            </tr>
            <tr v-if="ap.id === c.id" class="ap-row"><td colspan="9">
              <form class="stack ap" data-testid="tg-ap-form" @submit.prevent="appeal(c)">
                <b>{{ t('tg.ap.title', { v: m(c.price, c) }) }}</b>
                <span class="s">{{ t('tg.ap.hint', { n: 30 }) }}</span>
                <label class="s">{{ t('tg.ap.why') }}<textarea v-model="ap.note" maxlength="200" rows="2" data-testid="tg-ap-note"></textarea></label>
                <div v-if="ap.error" class="banner bad" data-testid="tg-ap-error">{{ ap.error }}</div>
                <div class="row" style="gap:8px"><button class="btn primary small" :disabled="ap.busy" data-testid="tg-ap-send">{{ t('tg.ap.send') }}</button>
                  <button type="button" class="btn small" @click="ap.id = 0">{{ t('cancel') }}</button></div>
              </form></td></tr>
            </template>
            <tr v-if="list && !rows.length"><td colspan="9" class="ox-empty">{{ t('tg.cl.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div class="row between foot">
        <button v-if="list?.more" class="btn small" :disabled="turning" data-testid="tg-cl-more" @click="load(true)">{{ t('tg.cl.more') }}</button><span v-else></span>
        <span class="s">{{ t('tg.cl.foot') }}</span>
      </div>
    </div>
    <p class="rules">{{ t('tg.cl.rules') }}</p>
  </div>
</template>

<style scoped>
.item { white-space: normal; max-width: 240px; }
.filters { gap: 8px; flex-wrap: wrap; align-items: center; }
.filters select, .filters input { height: 34px; }
.filters select { width: auto; min-width: 160px; }
.day { display: inline-flex; gap: 6px; align-items: center; font-size: 13px; color: var(--muted); white-space: nowrap; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 16px; padding: 4px 12px; font: inherit; font-size: 13.5px; cursor: pointer; }
.chip.on { border-color: #c0634a; color: #8a1f17; background: #fdf1ec; font-weight: 600; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; }
.how { font-size: 13px; }
tr.free td { color: #9a8a7c; }
.appeal { margin-top: 3px; font-size: 12.5px; color: #6b4a00; }
.appeal.backed { color: #2f6b3a; } .appeal.refused { color: #8a1f17; }
.ap-row td { background: #fdf8f1; }
.ap { gap: 6px; max-width: 640px; }
.ap textarea { display: block; width: 100%; margin-top: 4px; font: inherit; font-size: 14px; }
.foot { padding: 8px 4px 0; gap: 10px; flex-wrap: wrap; }
.s { color: var(--muted); font-size: 12.5px; }
.rules { margin: 0; font-size: 13px; color: #4a3428; background: #f3ece2; border-radius: 10px; padding: 10px 12px; line-height: 1.6; }
</style>
