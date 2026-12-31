<script setup lang="ts">
// 财务 → 业绩提成 (docs/BOOKING_DESIGN.md §12, docs/SERVICE_DESIGN.md
// §5.12): what each person brought in over a period and the commission it
// earns, a line at a time, with the rates the owner sets. A report only:
// nothing is paid and no balance moves; tips are shown apart and earn none.
import '../bills'
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../retry'
import { locale, money, t } from '../i18n'
import { currentRole, session } from '../session'
import '../officeStrings'
import { addDays, addMonths, dayOf, monthEnd, monthStart } from './staff/time'
import {
  commissionFile, commissionReport, packErr, pct, saveCommissionSettings,
  type CommissionLine, type CommissionReport, type CommissionSettings,
} from '../packs'

const bid = session.branchId!
const tz = ref('Asia/Manila')
const today = computed(() => dayOf(Date.now(), tz.value))
type Preset = 'today' | 'yesterday' | 'week' | 'month' | 'last_month' | 'custom'
const preset = ref<Preset>('month')
const from = ref(''), to = ref('')
const r = ref<CommissionReport | null>(null)
const error = ref(''), notice = ref(''), open = ref<number | null>(null)
const isOwner = computed(() => currentRole()?.role === 'owner')

function choose(p: Preset) {
  const d = today.value
  preset.value = p
  if (p === 'today') { from.value = to.value = d }
  else if (p === 'yesterday') { from.value = to.value = addDays(d, -1) }
  else if (p === 'week') { from.value = addDays(d, -6); to.value = d }
  else if (p === 'month') { from.value = monthStart(d); to.value = d }
  else if (p === 'last_month') { from.value = addMonths(d, -1); to.value = monthEnd(addMonths(d, -1)) }
}
const reads = latest()
async function load() {
  if (!from.value || !to.value || from.value > to.value) return
  const fresh = reads.next(), q = `${from.value}|${to.value}`
  error.value = ''
  try {
    const x = await commissionReport(bid, from.value, to.value)
    if (!fresh()) return
    if (x.timezone && x.timezone !== tz.value) {
      tz.value = x.timezone
      // the store's days: read again only when they are other days
      if (preset.value !== 'custom') { choose(preset.value); if (`${from.value}|${to.value}` !== q) return }
    }
    r.value = x
    if (!rules.value) rules.value = JSON.parse(JSON.stringify(x.settings))
  } catch (e) { if (fresh()) error.value = packErr(e) }
}
onMounted(() => { choose('month') }) // the days set, the watch below reads them
watch([from, to], () => { void load() })

const cur = computed(() => r.value?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const z = (v: number) => v ? m(v) : '—'
const chosenRate = (x: { services: number; chosen: number }) => x.services ? `${Math.round(x.chosen * 100 / x.services)}%` : '—'
const exportHref = computed(() => commissionFile(bid, from.value, to.value, locale.value))
const kindTag = (l: CommissionLine) => l.kind === 'service' ? (l.extend ? t('pc.extend') : t(l.chosen ? 'pc.chosen' : 'pc.any')) : ''

// the rates: two per service category, goods sold, cards and stored value sold
const rules = ref<CommissionSettings | null>(null), editing = ref(false), saving = ref(false)
const pctIn = (bp: number) => String(bp / 100)
const bpOf = (s: string) => Math.max(0, Math.min(10000, Math.round(Number(s || 0) * 100)))
async function saveRules() {
  if (!rules.value) return
  saving.value = true; error.value = ''
  try {
    await saveCommissionSettings(bid, rules.value)
    notice.value = t('pc.r.saved'); editing.value = false; rules.value = null; await load()
  } catch (e) { error.value = packErr(e) } finally { saving.value = false }
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="commission-page">
    <div class="ox-head">
      <div><h1>{{ t('pc.title') }}</h1><p class="ox-sub">{{ t('pc.sub') }}</p></div>
      <div class="ox-acts">
        <button class="btn" data-testid="pc-rules" @click="editing = !editing">{{ t('pc.rules') }}</button>
        <a class="btn" :href="exportHref" data-testid="pc-export">{{ t('pc.export') }}</a>
      </div>
    </div>
    <div class="ox-tools ox-chips periods" style="margin:0">
      <button v-for="p in (['today', 'yesterday', 'week', 'month', 'last_month', 'custom'] as Preset[])" :key="p" :class="{ on: preset === p }"
        :data-preset="p" @click="p === 'custom' ? preset = 'custom' : choose(p)">{{ t('bl.p.' + p) }}</button>
      <span v-if="preset === 'custom'" class="custom"><input v-model="from" type="date" :max="to"> ~ <input v-model="to" type="date" :min="from" :max="today"></span>
    </div>
    <div v-if="error" class="banner bad" data-testid="pc-error" @click="error = ''">{{ error }}</div>
    <div v-if="notice" class="banner ok" @click="notice = ''">{{ notice }}</div>

    <section v-if="editing && rules" class="ox-panel rules" data-testid="pc-rules-panel">
      <div class="ox-panel-h"><h2>{{ t('pc.rules') }}</h2></div>
      <p class="small muted">{{ t('pc.r.hint') }}</p>
      <div v-if="!rules.rules.length" class="ox-empty">{{ t('pc.r.no_cats') }}</div>
      <table v-else class="data">
        <thead><tr><th>{{ t('pc.r.cat') }}</th><th>{{ t('pc.r.set') }}</th><th>{{ t('pc.chosen') }} %</th><th>{{ t('pc.any') }} %</th></tr></thead>
        <tbody>
          <tr v-for="x in rules.rules" :key="x.category_id" data-testid="pc-rule">
            <td>{{ x.name }}</td>
            <td><input v-model="x.set" type="checkbox" :disabled="!isOwner" /></td>
            <td><input :value="pctIn(x.chosen_bp)" inputmode="decimal" class="pcin" :disabled="!isOwner || !x.set" data-testid="pc-chosen"
              @input="x.chosen_bp = bpOf(($event.target as HTMLInputElement).value)" /></td>
            <td><input :value="pctIn(x.any_bp)" inputmode="decimal" class="pcin" :disabled="!isOwner || !x.set" data-testid="pc-any"
              @input="x.any_bp = bpOf(($event.target as HTMLInputElement).value)" /></td>
          </tr>
        </tbody>
      </table>
      <div class="rr">
        <label class="field"><span>{{ t('pc.r.goods') }} %</span><input :value="pctIn(rules.goods_bp)" inputmode="decimal" :disabled="!isOwner"
          @input="rules.goods_bp = bpOf(($event.target as HTMLInputElement).value)" /></label>
        <label class="field"><span>{{ t('pc.r.sales') }} %</span><input :value="pctIn(rules.sales_bp)" inputmode="decimal" :disabled="!isOwner"
          data-testid="pc-sales" @input="rules.sales_bp = bpOf(($event.target as HTMLInputElement).value)" /></label>
        <label class="check"><input v-model="rules.extend_any" type="checkbox" :disabled="!isOwner" /> {{ t('pc.r.extend_any') }}</label>
      </div>
      <div class="row">
        <button v-if="isOwner" class="btn primary" :disabled="saving" data-testid="pc-rules-save" @click="saveRules">{{ t('pc.r.save') }}</button>
        <span v-else class="small muted">{{ t('pc.r.owner') }}</span>
      </div>
    </section>

    <template v-if="r">
      <div class="ox-stats">
        <div class="ox-stat"><span class="l">{{ t('pc.c.total') }}</span><b class="v" data-testid="pc-total">{{ m(r.total.commission) }}</b>
          <small class="s">{{ r.from }} ~ {{ r.to }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('pc.c.service') }}</span><b class="v">{{ m(r.total.service) }}</b>
          <small class="s">{{ t('pc.c.guests') }} {{ r.total.guests }} · {{ t('pc.c.chosen') }} {{ chosenRate(r.total) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('pc.c.tips') }}</span><b class="v">{{ m(r.total.tips) }}</b></div>
      </div>
      <section class="ox-panel">
        <div v-if="!r.rows.length" class="ox-empty">{{ t('pc.none') }}</div>
        <div v-else class="scroll">
        <table class="data">
          <thead><tr><th>{{ t('pc.c.person') }}</th><th class="num">{{ t('pc.c.guests') }}</th><th class="num">{{ t('pc.c.chosen') }}</th>
            <th class="num">{{ t('pc.c.service') }}</th><th class="num">{{ t('pc.c.goods') }}</th><th class="num">{{ t('pc.c.sales') }}</th>
            <th class="num">{{ t('pc.c.back') }}</th><th class="num">{{ t('pc.c.tips') }}</th><th class="num">{{ t('pc.c.total') }}</th></tr></thead>
          <tbody>
            <template v-for="x in r.rows" :key="x.staff_id">
              <tr class="clk" data-testid="pc-row" @click="open = open === x.staff_id ? null : x.staff_id">
                <td><b>{{ x.name }}</b><span v-if="x.level" class="muted small"> · {{ x.level }}</span></td>
                <td class="num">{{ x.guests }}</td><td class="num">{{ chosenRate(x) }}</td>
                <td class="num">{{ z(x.service) }}</td><td class="num">{{ z(x.goods) }}</td><td class="num">{{ z(x.sales) }}</td>
                <td class="num">{{ z(x.back) }}</td><td class="num muted">{{ z(x.tips) }}</td>
                <td class="num"><b class="ox-money" data-testid="pc-amount">{{ m(x.commission) }}</b></td>
              </tr>
              <tr v-if="open === x.staff_id" class="lines"><td colspan="9">
                <div v-for="(l, i) in x.lines" :key="i" class="ln" data-testid="pc-line">
                  <span class="ox-tag">{{ t('pc.k.' + l.kind) }}</span>
                  <span class="grow"><b>{{ l.name }}</b><span v-if="l.category" class="muted"> · {{ l.category }}</span>
                    <span v-if="kindTag(l)" class="muted"> · {{ kindTag(l) }}</span> · {{ l.public_no }}
                    <span class="small muted how">{{ t('pc.how', { net: m(l.net), tax: m(l.tax), round: m(l.round_share), base: m(l.base) }) }}
                      {{ t('pc.rate', { pct: pct(l.rate_bp), amt: m(l.amount) }) }}</span></span>
                  <b>{{ m(l.amount) }}</b>
                </div>
              </td></tr>
            </template>
            <tr class="sum"><td>{{ t('pc.total') }}</td><td class="num">{{ r.total.guests }}</td><td class="num">{{ chosenRate(r.total) }}</td>
              <td class="num">{{ z(r.total.service) }}</td><td class="num">{{ z(r.total.goods) }}</td><td class="num">{{ z(r.total.sales) }}</td>
              <td class="num">{{ z(r.total.back) }}</td><td class="num">{{ z(r.total.tips) }}</td><td class="num"><b>{{ m(r.total.commission) }}</b></td></tr>
          </tbody>
        </table>
        </div>
      </section>
    </template>
  </div>
  </div>
</template>

<style scoped>
.custom input { width: auto; }
.scroll { overflow-x: auto; }
.clk { cursor: pointer; }
tr.lines td { background: #fbf7ef; }
tr.sum td { font-weight: 700; border-top: 2px solid var(--line); }
.ln { display: flex; gap: 8px; align-items: baseline; padding: 4px 0; border-bottom: 1px dashed var(--line); }
.ln:last-child { border-bottom: 0; }
.ln .grow { flex: 1; min-width: 0; }
.how { display: block; }
.rules .rr { display: flex; flex-wrap: wrap; gap: 0 14px; align-items: flex-end; }
.rules .rr .field { flex: 0 1 200px; }
.rules .check { display: inline-flex; gap: 6px; align-items: center; margin-bottom: 12px; }
.pcin { width: 80px; }
.row { display: flex; gap: 8px; align-items: center; }
</style>
