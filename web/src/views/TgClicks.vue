<script setup lang="ts">
// 竞价推广 → 点击明细 (docs/MALL_ADS_DESIGN.md §10, mockup 05; TG29): every
// click on the store's ads, newest first: the place, the bid, the quality's
// three parts, the next one's rank, the floor and what it cost, all as the
// card was shown; a click not charged says why. Who clicked is never here
// (TG59). The price is the server's: the sum beside it only writes out how
// the recorded numbers make it. Appeals come in the third batch.
import { computed, onMounted, ref } from 'vue'
import { get } from '../api'
import { money, t } from '../i18n'
import { latest } from '../retry'
import { session } from '../session'
import { type TgBrandPlan, type TgClick, type TgClickList, type TgPlansPage, hundredths, tgScore, tgSum } from '../tg'
import { clock, dayOf } from './staff/time'

const base = `/merchant/branches/${session.branchId!}/tg`
const brands = ref<TgBrandPlan[]>([])
const tz = ref('Asia/Manila')
const brand = ref(0), day = ref(''), show = ref<'all' | 'paid' | 'free'>('all')
const list = ref<TgClickList | null>(null)
const error = ref('')
const reads = latest()
async function load(more = false) {
  const fresh = reads.next()
  error.value = ''
  const p = new URLSearchParams()
  if (brand.value) p.set('brand', String(brand.value))
  if (day.value) p.set('day', day.value)
  const last = more ? list.value?.clicks[list.value.clicks.length - 1]?.id ?? 0 : 0
  if (last) p.set('before', String(last))
  try {
    const l = await get<TgClickList>(`${base}/clicks?${p}`)
    if (fresh()) list.value = more && list.value ? { ...l, clicks: [...list.value.clicks, ...l.clicks] } : l
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
onMounted(async () => {
  try {
    const p = await get<TgPlansPage>(`${base}/plans`)
    brands.value = p.brands.filter(b => b.plan); tz.value = p.timezone
    day.value = dayOf(new Date().toISOString(), p.timezone)
  } catch { /* the list still loads, for every brand and day */ }
  await load()
})

const clicks = computed(() => list.value?.clicks ?? [])
const paid = computed(() => clicks.value.filter(c => c.charged && !c.backed_at))
const free = computed(() => clicks.value.filter(c => !c.charged || c.backed_at))
const rows = computed(() => show.value === 'paid' ? paid.value : show.value === 'free' ? free.value : clicks.value)
const m = (v: number, c: TgClick) => money(v, c.currency)
const when = (iso: string) => day.value ? clock(iso, tz.value) : `${dayOf(iso, tz.value)} ${clock(iso, tz.value)}`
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
      <button class="chip" :class="{ on: show === 'all' }" @click="show = 'all'">{{ t('tg.cl.all', { n: clicks.length }) }}</button>
      <button class="chip" :class="{ on: show === 'paid' }" data-testid="tg-cl-paid" @click="show = 'paid'">{{ t('tg.cl.paid', { n: paid.length }) }}</button>
      <button class="chip" :class="{ on: show === 'free' }" data-testid="tg-cl-free" @click="show = 'free'">{{ t('tg.cl.free', { n: free.length }) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-panel">
      <div class="ox-scroll">
        <table class="data" data-testid="tg-cl-list">
          <thead><tr><th>{{ t('tg.c.time') }}</th><th>{{ t('tg.cl.c.where') }}</th><th class="r">{{ t('tg.cl.c.bid') }}</th><th>{{ t('tg.cl.c.q') }}</th>
            <th class="r">{{ t('tg.cl.c.next') }}</th><th class="r">{{ t('tg.cl.c.floor') }}</th><th class="r">{{ t('tg.cl.c.price') }}</th><th>{{ t('tg.cl.c.how') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in rows" :key="c.id" data-testid="tg-cl-row" :data-reason="c.reason || undefined" :data-charged="c.charged && !c.backed_at ? '1' : undefined"
              :class="{ free: !c.charged || c.backed_at }">
              <td class="nowrap">{{ when(c.at) }}<div v-if="!brand && brands.length > 1" class="small muted">{{ c.brand_name }}</div></td>
              <td class="nowrap">{{ c.kind === 'search' ? t('tg.cl.at_search', { w: c.term, n: c.slot }) : c.kind === 'services' ? t('tg.cl.at_services', { n: c.slot }) : t('tg.cl.at', { n: c.slot }) }}</td>
              <td class="r">{{ m(c.bid, c) }}</td>
              <td class="nowrap mono">{{ hundredths(c.quality) }} = {{ hundredths(c.e) }} × {{ hundredths(c.c) }} × {{ hundredths(c.r) }}</td>
              <td class="r">{{ c.next_score ? tgScore(c.next_score) : t('tg.cl.nobody') }}</td>
              <td class="r">{{ m(c.floor, c) }}</td>
              <td class="r"><b v-if="c.charged && !c.backed_at" data-testid="tg-cl-price">{{ m(c.price, c) }}</b><span v-else>{{ t('tg.cl.free_word') }}</span></td>
              <td class="how" :class="{ mono: c.charged && !c.backed_at && !!c.next_score }">{{ how(c) }}</td>
            </tr>
            <tr v-if="list && !rows.length"><td colspan="8" class="ox-empty">{{ t('tg.cl.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div class="row between foot">
        <button v-if="list?.more" class="btn small" data-testid="tg-cl-more" @click="load(true)">{{ t('tg.cl.more') }}</button><span v-else></span>
        <span class="s">{{ t('tg.cl.foot') }}</span>
      </div>
    </div>
    <p class="rules">{{ t('tg.cl.rules') }}</p>
  </div>
</template>

<style scoped>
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
.foot { padding: 8px 4px 0; gap: 10px; flex-wrap: wrap; }
.s { color: var(--muted); font-size: 12.5px; }
.rules { margin: 0; font-size: 13px; color: #4a3428; background: #f3ece2; border-radius: 10px; padding: 10px 12px; line-height: 1.6; }
</style>
