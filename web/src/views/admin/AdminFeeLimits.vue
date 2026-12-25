<script setup lang="ts">
// The platform's limits on unpaid fees, one a currency
// (docs/PLATFORM_FEE_DESIGN.md §4.4): what a merchant may owe before it can
// only look, the two reminders, how long the oldest unpaid fee may stand.
// A currency without a limit stops nobody; those in use are listed with
// what the design suggests to begin with.
import { onMounted, reactive, ref } from 'vue'
import { amountOr } from '../../amountText'
import { get, put } from '../../api'
import { money, t, toMajor } from '../../i18n'
import { clock, dayOf } from '../staff/time'
import './feeLockStrings'

interface FeeLimit {
  currency: string; limit: number; warn1_pct: number; warn2_pct: number; overdue_days: number; small: number
  updated_at?: string; updated_by?: string; books: number; owing: number; locked: number
}
const TZ = 'Asia/Manila'
const limits = ref<FeeLimit[]>([]), missing = ref<FeeLimit[]>([])
const error = ref(''), notice = ref(''), busy = ref(false)
const f = reactive({ currency: '', limit: '', warn1: '70', warn2: '90', days: '60', small: '' })
const open = ref(false)

function show(b: { limits: FeeLimit[]; missing: FeeLimit[] }) { limits.value = b.limits; missing.value = b.missing }
async function load() {
  error.value = ''
  try { show(await get('/admin/fees/limits')) } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

// the form, filled with a currency's limit or with what is suggested for one that has none
function edit(l: FeeLimit) {
  f.currency = l.currency; f.limit = l.limit ? String(toMajor(l.limit)) : ''; f.warn1 = String(l.warn1_pct); f.warn2 = String(l.warn2_pct)
  f.days = String(l.overdue_days); f.small = l.small ? String(toMajor(l.small)) : ''
  open.value = true; notice.value = ''; error.value = ''
}
async function save() {
  if (busy.value) return
  error.value = ''; notice.value = ''
  const cur = f.currency.trim().toUpperCase()
  // an empty box is none; what cannot be read is not taken for it: that
  // turned the rule for old fees off (review d70f746 F18-2)
  const limit = amountOr(f.limit, 0), small = amountOr(f.small, 0), days = f.days.trim()
  if (limit === null) { error.value = t('ad.fee.k.bad_amount'); return }
  if (small === null || !/^\d*$/.test(days)) { error.value = t('ad.fee.k.f.bad_num'); return }
  const body = { limit, warn1_pct: Math.round(Number(f.warn1)), warn2_pct: Math.round(Number(f.warn2)), overdue_days: Number(days), small }
  if (cur.length !== 3 || !(body.limit > 0) || !(body.warn1_pct >= 1) || !(body.warn2_pct <= 99) || !(body.warn1_pct < body.warn2_pct)) { error.value = t('ad.fee.k.f.bad'); return }
  const was = limits.value.find(l => l.currency === cur)
  if (was && body.limit < was.limit && !confirm(t('ad.fee.k.f.lower_ask', { a: money(was.limit, cur), b: money(body.limit, cur) }))) return
  busy.value = true
  try {
    show(await put(`/admin/fees/limits/${cur}`, body))
    open.value = false; notice.value = t('ad.fee.k.f.saved')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const when = (iso?: string) => iso ? `${dayOf(iso, TZ)} ${clock(iso, TZ)}` : ''
</script>

<template>
  <div class="card stack" data-testid="afee-limits">
    <h2>{{ t('ad.fee.k.title') }}</h2>
    <p class="muted small" style="margin:0">{{ t('ad.fee.k.hint') }}</p>
    <div v-if="error" class="banner bad" data-testid="afee-limit-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="afee-limit-notice" @click="notice = ''">{{ notice }}</div>
    <div style="overflow:auto">
      <table class="data" data-testid="afee-limit-table">
        <thead><tr><th>{{ t('ad.fee.k.c.currency') }}</th><th class="r">{{ t('ad.fee.k.c.limit') }}</th><th class="r">{{ t('ad.fee.k.c.warn') }}</th>
          <th class="r">{{ t('ad.fee.k.c.days') }}</th><th class="r">{{ t('ad.fee.k.c.small') }}</th><th>{{ t('ad.fee.k.c.books') }}</th><th>{{ t('ad.fee.k.c.by') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="l in limits" :key="l.currency" data-testid="afee-limit" :data-currency="l.currency">
            <td><b>{{ l.currency }}</b></td><td class="r"><b>{{ money(l.limit, l.currency) }}</b></td><td class="r">{{ l.warn1_pct }}% · {{ l.warn2_pct }}%</td>
            <td class="r">{{ l.overdue_days ? t('ad.fee.k.days', { n: l.overdue_days }) : t('ad.fee.k.days_off') }}</td>
            <td class="r">{{ l.overdue_days ? money(l.small, l.currency) : '—' }}</td>
            <td class="small">{{ t('ad.fee.k.books', { n: l.books, o: l.owing, l: l.locked }) }}</td>
            <td class="small muted">{{ l.updated_by }} {{ when(l.updated_at) }}</td>
            <td class="r"><button type="button" class="btn small" data-testid="afee-limit-edit" @click="edit(l)">{{ t('ad.fee.k.edit') }}</button></td>
          </tr>
          <tr v-if="!limits.length"><td colspan="8" class="muted" style="text-align:center;padding:16px">{{ t('ad.fee.k.no_limit') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div v-if="missing.length" data-testid="afee-limit-missing">
      <div class="small muted">{{ t('ad.fee.k.missing') }}</div>
      <div class="row wrap" style="gap:8px;margin-top:6px">
        <span v-for="l in missing" :key="l.currency" class="miss" :data-currency="l.currency">
          <b>{{ l.currency }}</b> <span class="small muted">{{ t('ad.fee.k.books', { n: l.books, o: l.owing, l: l.locked }) }}</span>
          <span v-if="l.limit" class="small"> · {{ t('ad.fee.k.suggest', { v: money(l.limit, l.currency) }) }}</span>
          <button type="button" class="btn small" data-testid="afee-limit-use" @click="edit(l)">{{ t('ad.fee.k.use') }}</button>
        </span>
      </div>
    </div>
    <form v-if="open" class="stack" data-testid="afee-limit-form" @submit.prevent="save">
      <h2>{{ t('ad.fee.k.f.title', { c: f.currency.toUpperCase() }) }}</h2>
      <div class="grid">
        <label>{{ t('ad.fee.k.f.currency') }}<input v-model="f.currency" maxlength="3" data-testid="afee-limit-currency" /></label>
        <label>{{ t('ad.fee.k.f.limit') }}<input v-model="f.limit" inputmode="decimal" data-testid="afee-limit-amount" /></label>
        <label>{{ t('ad.fee.k.f.warn1') }}<input v-model="f.warn1" inputmode="numeric" data-testid="afee-limit-warn1" /></label>
        <label>{{ t('ad.fee.k.f.warn2') }}<input v-model="f.warn2" inputmode="numeric" data-testid="afee-limit-warn2" /></label>
        <label>{{ t('ad.fee.k.f.days') }}<input v-model="f.days" inputmode="numeric" data-testid="afee-limit-days" /></label>
        <label>{{ t('ad.fee.k.f.small') }}<input v-model="f.small" inputmode="decimal" data-testid="afee-limit-small" /></label>
      </div>
      <div class="row" style="gap:8px"><button class="btn primary" :disabled="busy" data-testid="afee-limit-save">{{ t('ad.fee.k.f.save') }}</button>
        <button type="button" class="btn" @click="open = false">{{ t('ad.fee.k.cancel') }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
h2 { margin: 0; font-size: 17px; }
.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 10px 14px; align-items: end; }
.grid label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.miss { border: 1px dashed var(--line); border-radius: 8px; padding: 6px 10px; display: inline-flex; gap: 6px; align-items: center; flex-wrap: wrap; }
</style>
