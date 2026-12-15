<script setup lang="ts">
// The back office's "月结单" (docs/STAFF_REQUEST_DESIGN.md §7.6): a month's
// sheet of each person — days and hours worked, overtime, leave and the
// rota's marks for reference; their account at the month's end and now;
// what the borrowings agreed to come off this month's pay. The app pays no
// wages: the owner writes down what came off the pay or went with it, and
// that settles the person's account (staff_payroll). Undone with a
// reversal, written again. Excel for the bookkeeper.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { currencySymbol, locale, money, t, whenText } from '../../i18n'
import { rqError, type PayrollLine, type PayrollSheet } from '../../requests'
import { latest, stableKey } from '../../retry'
import './moneyStrings'
import '../rota/strings'
import MoneyBox from './MoneyBox.vue'

const props = defineProps<{ base: string; today: string }>()
const month = ref((props.today || new Date().toISOString()).slice(0, 7))
const sheet = ref<PayrollSheet | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
const m = (v: number) => money(v, sheet.value?.currency)
const signed = (v: number) => (v > 0 ? '+' : v < 0 ? '−' : '') + m(Math.abs(v))
const trim = (n: number) => String(Math.round(n * 10) / 10)

// The month whose sheet is on the page. It is not always the month in the
// box: the box changes first and its sheet comes after, and two months asked
// for in a row may answer the other way round. What is settled is settled
// for the month shown (review 5b80f72 F09b-3: October's sheet under a box
// saying November was settled as November's).
const shown = ref('')
const turn = latest()
async function load() {
  const asked = month.value, mine = turn.next()
  // another month: the line being settled and the sheet are the old month's
  if (asked !== shown.value) { editing.value = null; sheet.value = null }
  try {
    const s = await get<PayrollSheet>(`${props.base}/payroll?month=${asked}`)
    if (!mine()) return
    sheet.value = s; shown.value = asked; error.value = ''
  } catch (e) { if (mine()) error.value = rqError(e) }
}
onMounted(load)
const exportHref = computed(() => `/api/v1${props.base}/payroll?month=${month.value}&format=xlsx&lang=${locale.value}`)

// settling one person: what came off the pay and what went with it
const editing = ref<PayrollLine | null>(null)
const deduct = ref(0), withPay = ref(0), note = ref('')
const key = stableKey()
function start(l: PayrollLine) {
  editing.value = l; deduct.value = l.deduct; withPay.value = l.with_pay; note.value = ''
  error.value = ''; notice.value = ''
}
// what the person's account would be after it
const after = computed(() => editing.value ? editing.value.due + deduct.value - withPay.value : 0)
const settleOk = computed(() => !!editing.value && (deduct.value > 0 || withPay.value > 0) && !(deduct.value > 0 && withPay.value > 0))
async function settle() {
  const l = editing.value, of = shown.value
  if (!l || !of) return
  const body = { user_id: l.user_id, deduct: deduct.value, with_pay: withPay.value, note: note.value.trim() }
  busy.value = true; error.value = ''
  try {
    await post(`${props.base}/payroll/${of}/settle`, body, { 'Idempotency-Key': key.for({ month: of, ...body }) })
    key.done()
    notice.value = t('jc.m.done', { name: l.name }); editing.value = null
    await load()
  } catch (e) { error.value = rqError(e, sheet.value?.currency) }
  busy.value = false
}
async function undo(l: PayrollLine) {
  if (!l.settled || !confirm(t('jc.m.undo_confirm', { name: l.name }))) return
  busy.value = true; error.value = ''
  try {
    await post(`${props.base}/payroll/lines/${l.settled.id}/undo`, {}, { 'Idempotency-Key': key.for({ undo: l.settled.id }) }); key.done()
    notice.value = t('jc.m.undone', { name: l.name }); await load()
  }
  catch (e) { error.value = rqError(e) }
  busy.value = false
}
</script>

<template>
  <section class="ox-stack" data-testid="rq-payroll">
    <div class="row pr-tools">
      <input v-model="month" type="month" :max="today.slice(0, 7)" data-testid="payroll-month" @change="load" />
      <a class="btn" :href="exportHref" data-testid="payroll-xlsx">⬇ {{ t('jc.m.excel') }}</a>
    </div>
    <div v-if="error" class="banner bad" data-testid="payroll-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="payroll-notice">{{ notice }}</div>
    <div v-if="sheet" class="ox-kpis">
      <div class="ox-kpi"><span>{{ t('jc.m.deducted') }}</span><b data-testid="payroll-deducted">{{ m(sheet.deducted) }}</b></div>
      <div class="ox-kpi"><span>{{ t('jc.m.paid_with') }}</span><b data-testid="payroll-paid-with">{{ m(sheet.paid_with) }}</b></div>
      <div class="ox-kpi"><span>{{ t('jc.m.settled') }}</span><b>{{ sheet.settled }} / {{ sheet.lines.length }}</b></div>
    </div>
    <div v-if="sheet" class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data">
          <thead><tr>
            <th>{{ t('jc.l.person') }}</th><th class="num">{{ t('jc.m.worked') }}</th><th class="num">{{ t('jc.m.overtime') }}</th><th class="num">{{ t('jc.m.leave') }}</th>
            <th class="num">{{ t('jc.m.marks') }}</th><th class="num">{{ t('jc.m.month_end') }}</th><th class="num">{{ t('jc.m.due_now') }}</th>
            <th class="num">{{ t('jc.m.fines_bonuses') }}</th><th class="num">{{ t('jc.m.suggest') }}</th><th>{{ t('jc.m.state') }}</th>
          </tr></thead>
          <tbody>
            <tr v-for="l in sheet.lines" :key="l.user_id" :data-person="l.name" :class="{ picked: editing?.user_id === l.user_id }">
              <td><b>{{ l.name }}</b><div class="small muted">{{ l.gone ? t('jc.l.gone') : t('role.' + l.role) }}</div></td>
              <td class="num">{{ t('jc.m.days', { n: l.days }) }}<div class="small muted">{{ t('ro.n_hours', { n: trim(l.hours) }) }}</div></td>
              <td class="num">{{ l.overtime ? t('ro.n_hours', { n: trim(l.overtime) }) : '—' }}</td>
              <td class="num">{{ l.leave_days ? t('rq.n_days', { n: trim(l.leave_days) }) : '—' }}</td>
              <td class="num small">{{ l.late || l.early || l.absent ? `${l.late}/${l.early}/${l.absent}` : '—' }}</td>
              <td class="num" :class="{ bad: l.month_end < 0, ok: l.month_end > 0 }">{{ signed(l.month_end) }}</td>
              <td class="num" :class="{ bad: l.due < 0, ok: l.due > 0 }" data-testid="payroll-due">{{ signed(l.due) }}</td>
              <td class="num small" data-testid="payroll-money"><span v-if="l.fines" class="bad">−{{ m(l.fines) }}</span><br v-if="l.fines && l.bonuses" />
                <span v-if="l.bonuses" class="ok">+{{ m(l.bonuses) }}</span><span v-if="!l.fines && !l.bonuses">—</span></td>
              <td class="num" data-testid="payroll-deduct" :data-with="l.with_pay">{{ l.deduct ? t('jc.m.took_s', { n: m(l.deduct) }) : l.with_pay ? t('jc.m.gave_s', { n: m(l.with_pay) }) : '—' }}</td>
              <td>
                <template v-if="l.settled">
                  <span class="ox-pill ok" data-testid="payroll-settled">{{ l.settled.deduct ? t('jc.m.took', { n: m(l.settled.deduct) }) : t('jc.m.gave', { n: m(l.settled.with_pay) }) }}</span>
                  <div class="small muted">{{ l.settled.by }} · {{ whenText(l.settled.at) }}</div>
                  <button v-if="sheet.can_settle" class="btn link small" :disabled="busy" data-testid="payroll-undo" @click="undo(l)">{{ t('jc.m.undo') }}</button>
                </template>
                <button v-else-if="sheet.can_settle && (l.deduct > 0 || l.with_pay > 0 || l.due !== 0)" class="btn small" data-testid="payroll-settle" @click="start(l)">{{ t('jc.m.settle') }}</button>
                <span v-else class="small muted">—</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="!sheet.lines.length" class="ox-empty">{{ t('jc.m.none') }}</p>
      <p class="small muted pr-foot">{{ t('jc.m.hint') }}</p>
    </div>

    <div v-if="editing && sheet" class="sheet-mask" @click.self="editing = null">
      <div class="sheet ox-sheet" data-testid="payroll-sheet">
        <div class="sheet-head row between"><h2 data-testid="payroll-sheet-month">{{ editing.name }} · {{ shown }}</h2>
          <button class="btn link" :aria-label="t('close')" @click="editing = null">×</button></div>
        <div class="sheet-body stack">
          <div v-if="error" class="banner bad small">{{ error }}</div>
          <p class="small">{{ t('jc.b.account') }} <b :class="{ bad: editing.due < 0, ok: editing.due > 0 }">{{ signed(editing.due) }}</b></p>
          <label class="pr-l">{{ t('jc.m.deduct_in') }}
            <span class="pr-amt"><span>{{ currencySymbol(sheet.currency) }}</span>
              <MoneyBox v-model="deduct" data-testid="payroll-deduct-in" /></span>
            <span v-if="editing.deduct" class="small muted">{{ t('jc.m.suggested', { n: m(editing.deduct) }) }}</span></label>
          <p v-if="editing.fines || editing.bonuses" class="small muted" data-testid="payroll-fb">{{ [editing.fines ? t('jc.m.fines_n', { n: m(editing.fines) }) : '',
            editing.bonuses ? t('jc.m.bonuses_n', { n: m(editing.bonuses) }) : ''].filter(Boolean).join(' · ') }}</p>
          <label class="pr-l">{{ t('jc.m.with_in') }}
            <span class="pr-amt"><span>{{ currencySymbol(sheet.currency) }}</span>
              <MoneyBox v-model="withPay" data-testid="payroll-with-in" /></span>
            <span v-if="editing.with_pay" class="small muted">{{ t('jc.m.suggested_with', { n: m(editing.with_pay) }) }}</span></label>
          <label class="pr-l">{{ t('jc.p.note') }}<input v-model="note" maxlength="200" data-testid="payroll-note" /></label>
          <p class="small" :class="{ bad: after < 0 }">{{ t('jc.m.after', { n: signed(after) }) }}</p>
          <p class="small muted">{{ t('jc.m.settle_hint') }}</p>
          <button class="btn primary block" :disabled="busy || !settleOk" data-testid="payroll-go" @click="settle">{{ t('jc.m.settle_go') }}</button>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.ox-kpis { display: flex; gap: 12px; flex-wrap: wrap; }
.ox-kpi { display: grid; gap: 2px; border: 1px solid var(--line); border-radius: 12px; padding: 10px 14px; background: #fff; min-width: 160px; }
.ox-kpi span { font-size: 12.5px; color: var(--muted); }
.ox-kpi b { font-size: 20px; }
.pr-foot { padding: 10px 14px; margin: 0; }
.pr-tools { gap: 8px; align-items: center; flex-wrap: wrap; }
.pr-tools input { width: auto; }
.pr-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.pr-l input { color: var(--ink); }
.pr-amt { display: flex; align-items: center; gap: 6px; color: var(--ink); font-size: 18px; font-weight: 700; }
.pr-amt input { flex: 1; min-width: 0; font-size: 18px; }
.bad { color: var(--bad); } .ok { color: var(--ok); }
</style>
