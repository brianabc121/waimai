<script setup lang="ts">
// The payments merchants sent in for their platform fees, and deciding
// them (docs/PLATFORM_FEE_DESIGN.md §4.7): confirm what arrived (W65 books
// it then, not before), send one back with the reason, or take back a
// confirmation made by mistake. Every amount is the server's.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, blob, get, post } from '../../api'
import { type FeePayment, type FeePaymentList } from '../../fees'
import { has, locale, money, t, toMinor } from '../../i18n'
import { latest, stableKey } from '../../retry'
import { clock, dayOf } from '../staff/time'
import './feePayStrings'
import { loadFeePayWaiting } from './monitor'

const emit = defineEmits<{ changed: [] }>()
const TZ = 'Asia/Manila'
const when = (iso: string) => `${dayOf(iso, TZ)} ${clock(iso, TZ)}`
const signed = (v: number, cur: string) => (v < 0 ? '−' : '') + money(Math.abs(v), cur)
const STATUSES = ['submitted', 'confirmed', 'rejected', 'withdrawn', 'revoked'] as const
const status = ref<string>('submitted'), merchant = ref('')
const list = ref<FeePayment[]>([]), more = ref(false), waiting = ref(0)
const error = ref(''), notice = ref(''), busy = ref(false)

// asked: what the list on the page was read with. "More" and the file go by
// it, not by what is typed and not looked for yet (review d70f746 F18-12).
const asked = ref({ status: 'submitted', merchant: 0 })
const query = (before = 0) => {
  const p = new URLSearchParams()
  if (asked.value.status) p.set('status', asked.value.status)
  if (asked.value.merchant) p.set('merchant_id', String(asked.value.merchant))
  if (before) p.set('before', String(before))
  const s = p.toString()
  return '/admin/fees/payments' + (s ? '?' + s : '')
}
// the payments listed, as a file
const file = computed(() => { const u = query(); return `/api/v1${u}${u.includes('?') ? '&' : '?'}format=xlsx&lang=${locale.value}` })
// the newest pick wins, whichever answer comes last (review d70f746 F18-19)
const reads = latest()
async function load() {
  const mine = reads.next()
  error.value = ''
  asked.value = { status: status.value, merchant: Number(merchant.value) > 0 ? Number(merchant.value) : 0 }
  try {
    const l = await get<FeePaymentList>(query())
    if (!mine()) return
    list.value = l.payments; more.value = l.more; waiting.value = l.waiting
    loadFeePayWaiting().catch(() => {})
  } catch (e) { if (mine()) { list.value = []; more.value = false; error.value = (e as Error).message } }
}
async function loadMore() {
  if (busy.value || !list.value.length) return
  busy.value = true
  const of = asked.value
  try {
    const l = await get<FeePaymentList>(query(list.value[list.value.length - 1].id))
    if (of !== asked.value) return // another list by now
    list.value = [...list.value, ...l.payments]; more.value = l.more
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
onMounted(load)
watch(status, load)

async function photo(p: FeePayment) {
  error.value = ''
  const tab = window.open('', '_blank')
  try {
    const u = await blob(`/admin/fees/payments/${p.id}/proof`)
    if (tab) tab.location.href = u; else window.location.href = u
  } catch (e) { tab?.close(); error.value = (e as Error).message }
}

// ---- deciding one ----
type Act = 'confirm' | 'reject' | 'revoke'
const act = reactive({ open: false, what: 'confirm' as Act, p: null as FeePayment | null, amount: '', note: '', error: '' })
const keys = stableKey()
function open(what: Act, p: FeePayment) {
  Object.assign(act, { open: true, what, p, amount: (p.amount / 100).toFixed(2), note: '', error: '' })
}
// a refusal that carries a number says it in the page's language
function said(e: unknown, cur: string): string {
  if (e instanceof ApiError && has('ad.fee.e.' + e.code)) return t('ad.fee.e.' + e.code, { v: money(Number(e.details?.most ?? 0), cur) })
  return (e as Error).message
}
async function decide() {
  const p = act.p
  if (!p || busy.value) return
  act.error = ''
  const note = act.note.trim()
  let body: Record<string, unknown> = { note }
  if (act.what === 'confirm') {
    const amount = toMinor(act.amount)
    if (!(amount > 0)) { act.error = t('ad.fee.p.bad_amount'); return }
    if (amount !== p.amount && note.length < 2) { act.error = t('ad.fee.p.need_note'); return }
    body = { amount, note }
  } else if (note.length < 2) { act.error = t('ad.fee.p.need_note'); return }
  busy.value = true
  try {
    await post(`/admin/fees/payments/${p.id}/${act.what}`, body, { 'Idempotency-Key': keys.for({ id: p.id, what: act.what, ...body }) })
    keys.done()
    act.open = false; notice.value = t('ad.fee.p.done')
    await load()
    emit('changed')
  } catch (e) {
    act.error = said(e, p.currency)
    // somebody else decided it meanwhile: the list says what became of it
    if (e instanceof ApiError && e.code === 'FEE_PAY_DECIDED') load()
  } finally { busy.value = false }
}
</script>

<template>
  <div class="stack" data-testid="afee-payments-tab">
    <p class="muted small" style="margin:0">{{ t('ad.fee.p.hint') }}</p>
    <form class="row wrap" style="gap:8px;align-items:flex-end" @submit.prevent="load">
      <label>{{ t('ad.fee.p.status') }}
        <select v-model="status" data-testid="afee-p-status"><option value="">{{ t('ad.fee.p.all') }}</option>
          <option v-for="s in STATUSES" :key="s" :value="s">{{ t('ad.fee.p.st.' + s) }}{{ s === 'submitted' && waiting ? ` (${waiting})` : '' }}</option></select></label>
      <label>{{ t('ad.fee.l.merchant') }}<input v-model="merchant" inputmode="numeric" style="width:150px" data-testid="afee-p-merchant" /></label>
      <button class="btn small primary" data-testid="afee-p-go">{{ t('ad.fee.go') }}</button>
      <a class="btn small" :href="file" download data-testid="afee-p-file">{{ t('ad.fee.export') }}</a>
    </form>
    <div v-if="error" class="banner bad" data-testid="afee-p-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="afee-p-notice" @click="notice = ''">{{ notice }}</div>
    <div class="card" style="padding:0;overflow:auto">
      <table class="data" data-testid="afee-payments">
        <thead><tr><th>{{ t('ad.fee.p.c.sent') }}</th><th>{{ t('ad.fee.c.merchant') }}</th><th class="r">{{ t('ad.fee.p.c.amount') }}</th><th>{{ t('ad.fee.p.c.how') }}</th>
          <th class="r">{{ t('ad.fee.p.c.due_then') }}</th><th>{{ t('ad.fee.p.c.status') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="p in list" :key="p.id" data-testid="afee-payment" :data-status="p.status" :data-merchant="p.merchant_id">
            <td>{{ when(p.created_at) }}<div class="small muted">{{ p.by }}</div></td>
            <td><b>{{ p.merchant_name }}</b> <span class="muted small">#{{ p.merchant_id }}</span><div class="small muted">{{ p.branch_name }}</div></td>
            <td class="r"><b>{{ money(p.amount, p.currency) }}</b></td>
            <td>{{ p.source === 'platform' ? t('ad.fee.p.by_platform') + ' · ' : '' }}{{ p.method }}
              <div v-if="p.paid_at" class="small muted">{{ t('ad.fee.p.paid_at', { d: when(p.paid_at) }) }}</div>
              <div v-if="p.ref_tail" class="small muted">{{ t('ad.fee.p.ref', { s: p.ref_tail }) }}</div>
              <div v-if="p.note" class="small">{{ p.note }}</div></td>
            <td class="r">{{ signed(p.due_then, p.currency) }}</td>
            <td><span class="tag" :class="{ ok: p.status === 'confirmed', warn: p.status === 'submitted', bad: p.status === 'rejected' || p.status === 'revoked' }">{{ t('ad.fee.p.st.' + p.status) }}</span>
              <div v-if="p.confirmed != null && p.confirmed !== p.amount" class="small" data-testid="afee-p-arrived">{{ t('ad.fee.p.arrived', { v: money(p.confirmed, p.currency) }) }}</div>
              <div v-if="p.decided_at" class="small muted">{{ t('ad.fee.p.by', { who: p.decided_by ?? '', d: when(p.decided_at) }) }}</div>
              <div v-if="p.decide_note" class="small muted">{{ p.decide_note }}</div>
              <div v-if="p.revoke_note" class="small muted">{{ p.revoke_note }}</div></td>
            <td class="r acts">
              <button v-if="p.proof" class="btn small" data-testid="afee-p-photo" @click="photo(p)">{{ t('ad.fee.p.photo') }}</button>
              <template v-if="p.status === 'submitted'">
                <button class="btn small primary" data-testid="afee-p-confirm" @click="open('confirm', p)">{{ t('ad.fee.p.confirm') }}</button>
                <button class="btn small" data-testid="afee-p-reject" @click="open('reject', p)">{{ t('ad.fee.p.reject') }}</button>
              </template>
              <button v-if="p.status === 'confirmed'" class="btn small" data-testid="afee-p-revoke" @click="open('revoke', p)">{{ t('ad.fee.p.revoke') }}</button>
            </td>
          </tr>
          <tr v-if="!list.length"><td colspan="7" class="muted" style="text-align:center;padding:24px">{{ t('ad.fee.p.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div v-if="more" class="row" style="justify-content:center"><button class="btn" :disabled="busy" @click="loadMore">{{ t('ad.fee.l.more') }}</button></div>

    <div v-if="act.open && act.p" class="sheet-mask" data-testid="afee-p-sheet" @click.self="act.open = false">
      <div class="sheet center">
        <div class="sheet-head"><h2>{{ t(`ad.fee.p.${act.what}_h`, { m: act.p.merchant_name }) }}</h2></div>
        <div class="sheet-body stack">
          <p style="margin:0">{{ t('ad.fee.p.said', { v: money(act.p.amount, act.p.currency) }) }}
            <span v-if="act.p.ref_tail" class="muted small"> · {{ t('ad.fee.p.ref', { s: act.p.ref_tail }) }}</span></p>
          <p v-if="act.what === 'revoke'" class="banner warn" style="margin:0">{{ t('ad.fee.p.revoke_warn') }}</p>
          <label v-if="act.what === 'confirm'" class="f">{{ t('ad.fee.p.amount') }} ({{ act.p.currency }})<input v-model="act.amount" inputmode="decimal" data-testid="afee-p-amount" /></label>
          <label class="f">{{ act.what === 'confirm' ? t('ad.fee.p.note_diff') : t('ad.fee.p.note') }}<textarea v-model="act.note" rows="2" maxlength="200" data-testid="afee-p-note"></textarea></label>
          <div v-if="act.error" class="banner bad" data-testid="afee-p-sheet-error">{{ act.error }}</div>
        </div>
        <div class="sheet-foot row" style="gap:8px">
          <button class="btn grow" @click="act.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="afee-p-do" @click="decide">{{ t('ad.fee.p.' + act.what) }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
form label, .f { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
td { vertical-align: top; }
.acts .btn { margin-inline-start: 6px; margin-bottom: 4px; }
</style>
