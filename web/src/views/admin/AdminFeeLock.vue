<script setup lang="ts">
// One merchant's limits and stops, on the platform's page
// (docs/PLATFORM_FEE_DESIGN.md §4.4, §4.11, §4.12): where each of its books
// stands against its limit, a limit of its own, letting it through for
// some days and ending that, and what happened, with who and why.
import { reactive, ref } from 'vue'
import { amountOr } from '../../amountText'
import { ApiError, api, post, put } from '../../api'
import { type FeeBook, type FeeSummary, feeEventText } from '../../fees'
import { feeTime } from '../../feeLock'
import { has, money, t, toMajor } from '../../i18n'
import { clock, dayOf, fromInput, toInput } from '../staff/time'
import './feeLockStrings'

const props = defineProps<{ summary: FeeSummary }>()
const emit = defineEmits<{ changed: [FeeSummary] }>()
const TZ = 'Asia/Manila', PASS_DAYS = 7
const error = ref(''), busy = ref(false)
const own = ref<FeeBook | null>(null), passing = ref(false), showEvents = ref(false)
const of = reactive({ limit: '', until: '', note: '' })
const pf = reactive({ until: '', note: '' })
const base = () => `/admin/fees/merchants/${props.summary.merchant_id}`
const said = (e: unknown) => e instanceof ApiError && has('ad.fee.k.e.' + e.code) ? t('ad.fee.k.e.' + e.code) : (e as Error).message

// All of the limit it has, its end too: with the end left out, changing the
// amount of a limit for some weeks made it one for good (review d70f746 F18-5).
function openOwn(b: FeeBook) {
  const has = b.own && b.limit != null
  own.value = b; error.value = ''
  of.limit = has ? String(toMajor(b.limit!)) : ''; of.until = has && b.own_until ? toInput(b.own_until, TZ) : ''; of.note = has ? b.own_note ?? '' : ''
}
async function saveOwn() {
  if (busy.value || !own.value) return
  error.value = ''
  const note = of.note.trim()
  if (note.length < 2) { error.value = t('ad.fee.k.need_note'); return }
  // only an empty box takes the merchant's own limit away
  const limit = amountOr(of.limit, 0)
  if (limit === null || (!limit && of.limit.trim() !== '')) { error.value = t('ad.fee.k.bad_amount'); return }
  const body: Record<string, unknown> = { currency: own.value.currency, limit, note }
  if (of.until && limit) body.until = fromInput(of.until, TZ)
  busy.value = true
  try { const s = await put<FeeSummary>(base() + '/limit', body); own.value = null; emit('changed', s) } catch (e) { error.value = said(e) } finally { busy.value = false }
}
// the hours ahead as a value of the time field, on the platform's clock
function ahead(days: number) {
  const d = new Date(Date.now() + days * 86400000)
  const p = new Intl.DateTimeFormat('sv-SE', { timeZone: TZ, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }).format(d)
  pf.until = p.replace(' ', 'T')
}
function openPass() { passing.value = true; pf.note = ''; error.value = ''; ahead(3) }
async function savePass() {
  if (busy.value) return
  error.value = ''
  const note = pf.note.trim()
  if (!pf.until) { error.value = t('ad.fee.k.need_until'); return }
  if (note.length < 2) { error.value = t('ad.fee.k.need_note'); return }
  busy.value = true
  try { const s = await post<FeeSummary>(base() + '/pass', { until: fromInput(pf.until, TZ), note }); passing.value = false; emit('changed', s) } catch (e) { error.value = said(e) } finally { busy.value = false }
}
async function endPass() {
  if (busy.value || !confirm(t('ad.fee.k.m.pass_end_ask'))) return
  error.value = ''; busy.value = true
  try { emit('changed', await api<FeeSummary>('DELETE', base() + '/pass')) } catch (e) { error.value = said(e) } finally { busy.value = false }
}
const day = (iso?: string) => iso ? dayOf(iso, TZ) : ''
// Manila's clock, as the forms say
const until = (iso?: string) => feeTime(iso, TZ)
</script>

<template>
  <div class="lock" data-testid="afee-lock" :data-locked="summary.locked || null" :data-stopped="summary.stopped || null">
    <div class="row wrap" style="gap:10px;align-items:center">
      <b>{{ t('ad.fee.k.m.title') }}</b>
      <span v-if="summary.locked" class="tag bad" data-testid="afee-lock-locked">{{ t('ad.fee.k.tag.locked') }}</span>
      <span v-if="summary.pass_until" class="tag warn" data-testid="afee-lock-pass">{{ t('ad.fee.k.m.pass', { time: until(summary.pass_until), by: summary.pass_by ?? '', note: summary.pass_note ?? '' }) }}</span>
      <span class="grow"></span>
      <button v-if="summary.stopped && !summary.pass_until" type="button" class="btn small" data-testid="afee-pass" @click="openPass">{{ t('ad.fee.k.m.pass_go') }}</button>
      <button v-if="summary.pass_until" type="button" class="btn small" :disabled="busy" data-testid="afee-pass-end" @click="endPass">{{ t('ad.fee.k.m.pass_end') }}</button>
    </div>
    <div v-for="b in summary.books" :key="b.currency" class="row wrap bk" :data-currency="b.currency" data-testid="afee-lock-book">
      <b>{{ b.currency }}</b>
      <span v-if="b.limit == null" class="muted">{{ t('ad.fee.k.no_limit') }}</span>
      <span v-else-if="b.own" data-testid="afee-lock-own">{{ t('ad.fee.k.m.own', { v: money(b.limit, b.currency) }) }}<template v-if="b.own_until"> {{ t('ad.fee.k.m.own_until', { d: day(b.own_until) }) }}</template>
        <span v-if="b.own_note" class="muted small"> · {{ b.own_note }}</span></span>
      <span v-else>{{ t('ad.fee.k.m.default', { v: money(b.limit, b.currency) }) }}</span>
      <span v-if="b.locked" class="tag bad">{{ t('ad.fee.k.m.locked', { why: t('ad.fee.k.why.' + (b.lock_why || 'limit')), d: day(b.locked_at) }) }}</span>
      <span v-else-if="b.grace_until" class="tag warn">{{ t('ad.fee.k.m.grace', { time: until(b.grace_until) }) }}</span>
      <span v-else-if="b.level" class="tag warn">{{ t('ad.fee.k.tag.l' + b.level) }}</span>
      <span v-if="b.due > 0 && b.oldest_at" class="muted small">{{ t('ad.fee.k.oldest', { d: day(b.oldest_at) }) }}</span>
      <span class="grow"></span>
      <button type="button" class="btn small" data-testid="afee-own-open" @click="openOwn(b)">{{ t('ad.fee.k.m.set_own') }}</button>
    </div>
    <div v-if="error && !own && !passing" class="banner bad" data-testid="afee-lock-error">{{ error }}</div>
    <template v-if="summary.events?.length">
      <button type="button" class="btn link small" data-testid="afee-lock-events-open" @click="showEvents = !showEvents">{{ t('ad.fee.k.ev') }} ({{ summary.events.length }}) {{ showEvents ? '▴' : '▾' }}</button>
      <ul v-if="showEvents" class="events" data-testid="afee-lock-events">
        <li v-for="e in summary.events" :key="e.id" :data-kind="e.kind"><span class="muted">{{ day(e.at) }} {{ clock(e.at, TZ) }}</span> {{ feeEventText(e, money, until) }}
          <span v-if="e.by || e.note" class="muted small"> · {{ e.by }}<template v-if="e.note">：{{ e.note }}</template></span></li>
      </ul>
    </template>

    <div v-if="own" class="sheet-mask" data-testid="afee-own" @click.self="own = null">
      <form class="sheet center" @submit.prevent="saveOwn">
        <div class="sheet-head"><h2>{{ t('ad.fee.k.o.title', { m: summary.merchant_name, c: own.currency }) }}</h2></div>
        <div class="sheet-body stack">
          <p class="muted small" style="margin:0">{{ t('ad.fee.k.o.hint') }}</p>
          <div v-if="error" class="banner bad" data-testid="afee-own-error">{{ error }}</div>
          <label>{{ t('ad.fee.k.o.limit') }}<input v-model="of.limit" inputmode="decimal" data-testid="afee-own-limit" /></label>
          <label>{{ t('ad.fee.k.o.until') }}<input v-model="of.until" type="datetime-local" data-testid="afee-own-until" /></label>
          <label>{{ t('ad.fee.k.o.note') }}<input v-model="of.note" maxlength="200" data-testid="afee-own-note" /></label>
        </div>
        <div class="sheet-foot row" style="justify-content:flex-end;gap:8px">
          <button type="button" class="btn" @click="own = null">{{ t('ad.fee.k.cancel') }}</button>
          <button class="btn primary" :disabled="busy" data-testid="afee-own-save">{{ t('ad.fee.k.save') }}</button>
        </div>
      </form>
    </div>
    <div v-if="passing" class="sheet-mask" data-testid="afee-pass-form" @click.self="passing = false">
      <form class="sheet center" @submit.prevent="savePass">
        <div class="sheet-head"><h2>{{ t('ad.fee.k.p.title', { m: summary.merchant_name }) }}</h2></div>
        <div class="sheet-body stack">
          <p class="muted small" style="margin:0">{{ t('ad.fee.k.p.hint', { n: PASS_DAYS }) }}</p>
          <div v-if="error" class="banner bad" data-testid="afee-pass-error">{{ error }}</div>
          <div class="row" style="gap:6px">
            <button v-for="d in [1, 3, 7]" :key="d" type="button" class="btn small" :data-testid="'afee-pass-d' + d" @click="ahead(d === 7 ? 6.99 : d)">{{ t('ad.fee.k.p.d' + d) }}</button>
          </div>
          <label>{{ t('ad.fee.k.p.until') }}<input v-model="pf.until" type="datetime-local" data-testid="afee-pass-until" /></label>
          <label>{{ t('ad.fee.k.p.note') }}<input v-model="pf.note" maxlength="200" data-testid="afee-pass-note" /></label>
        </div>
        <div class="sheet-foot row" style="justify-content:flex-end;gap:8px">
          <button type="button" class="btn" @click="passing = false">{{ t('ad.fee.k.cancel') }}</button>
          <button class="btn primary" :disabled="busy" data-testid="afee-pass-save">{{ t('ad.fee.k.save') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.lock { margin-top: 10px; padding-top: 10px; border-top: 1px dashed var(--line); display: grid; gap: 6px; }
.bk { gap: 10px; align-items: center; }
.tag.bad { background: #b3261e; color: #fff; }
.events { margin: 4px 0 0; padding: 0; list-style: none; display: grid; gap: 4px; font-size: 13.5px; }
.sheet label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
</style>
