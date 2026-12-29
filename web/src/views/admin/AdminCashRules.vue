<script setup lang="ts">
// 付款方式 → 现金和零钱 (docs/CASH_CHANGE_DESIGN.md §5.1, §6, mockup 06): each
// country's cash table. A country's table counts once the platform checked it
// (Q9): until then its stores get quick amounts from the currency and no
// rounding.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, put } from '../../api'
import { extend, money, t, whenText } from '../../i18n'
import { cashKeys, type CashRule } from '../../cash'
import type { ChangeRider } from '../../types'

extend({
  'ad.cash.hint': ['每个国家一张现金表：店里和骑手收现金时的整钞快捷键、顾客“用多少钱付”的几档、现金凑整（下一批）、建议骑手零钱都从这里取。表里是第一版数据，平台逐国核对后勾“已核对”才生效；没核对的国家快捷键按币种推算、不凑整。',
    "One cash table a country: the quick amounts of every cash box, the customer's \"what will you pay with\", cash rounding (next batch) and the rider's change come from it. The first version is filled in; it counts once the platform checks a country and ticks Checked. Countries not checked get quick amounts from the currency and no rounding."],
  'ad.cash.country': ['国家', 'Country'],
  'ad.cash.stores': ['{n} 家店', '{n} stores'],
  'ad.cash.verified': ['已核对', 'Checked'],
  'ad.cash.unverified': ['未核对', 'Not checked'],
  'ad.cash.currency': ['币种', 'Currency'],
  'ad.cash.notes': ['常用纸币（用逗号分开）', 'Notes in use (comma-separated)'],
  'ad.cash.coins': ['常用硬币（用逗号分开）', 'Coins in use (comma-separated)'],
  'ad.cash.min_unit': ['最小现金单位', 'Smallest cash unit'],
  'ad.cash.rounding': ['凑整方式', 'Rounding'],
  'ad.cash.r.down': ['向下（顾客不多付）', 'Down (the customer never pays more)'],
  'ad.cash.r.nearest': ['按当地规则四舍五入', 'To the nearest, as local rules say'],
  'ad.cash.r.none': ['不凑整', 'None'],
  'ad.cash.big': ['顾客常拿的大钞（最常见的在前；顾客没说用多少钱付时，按它给骑手备零钱）', 'Notes customers usually hold (most common first; the change a rider is given for a customer who said nothing is worked out to them)'],
  'ad.cash.habit': ['当地习惯', 'Local habit'],
  'ad.cash.check': ['已核对，这张表对这个国家的店生效', 'Checked: it counts for the stores of this country'],
  'ad.cash.by': ['{who} 核对于 {at}', 'Checked by {who} on {at}'],
  'ad.cash.keys': ['快捷键示例', 'Quick amounts'],
  'ad.cash.save': ['保存', 'Save'],
  'ad.cash.saved': ['已保存', 'Saved'],
  // change kept as the customer's balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.11)
  'ad.cash.zl': ['免找零：找零存进余额', 'Change kept as balance'],
  'ad.cash.zl_on': ['这个国家的店可以把货到付款的找零存进顾客在本店的余额', 'Stores of this country may keep the change of a delivery paid at the door as the customer\'s balance'],
  'ad.cash.zl_hint': ['要先在“店铺储值”里对这个国家开储值才会生效；“找纸币、零头存余额”还要这张现金表已核对。存进去的是顾客的钱，不送赠送金，随时能退现金。', 'It counts once stored value is on for the country; "notes back, the rest kept" also needs this table checked. What is kept is the customer\'s money: no bonus on it, paid back in cash whenever they ask.'],
  'ad.cash.zl_no_stored': ['这个国家还没开储值，不能开', 'Stored value is not on for this country yet'],
  'ad.cash.zl_max': ['每单最多存（留空 = 最大纸币 − 最小现金单位）', 'Most one order keeps (empty: the biggest note less the smallest unit)'],
  'ad.cash.zl_cap': ['现在每单最多存 {s}', 'Now at most {s} an order'],
  'ad.cash.zl_cap_stored': ['，储值上限 {s}', ', stored value capped at {s}'],
  'ad.cash.zl_notes': ['提供“找纸币、零头存余额”（没有硬币的国家不用开）', 'Offer "notes back, the rest kept" (not needed where there are no coins)'],
  'ad.cash.zl_state_on': ['已生效', 'On'],
  'ad.cash.zl_state_off': ['未生效', 'Off'],
  'ad.cash.e.CHANGE_NEEDS_STORED': ['找零是存进储值的：请先对这个国家开储值', 'Change is kept as stored value: turn stored value on for the country first'],
  'ad.cash.e.CHANGE_MAX_OVER': ['每单最多存不能超过储值上限 {s}', 'One order keeps no more than a customer may hold: {s}'],
  'ad.cash.zr': ['把找零存进余额的骑手', 'Riders who kept change as balance'],
  'ad.cash.zr_hint': ['“门口同意”是顾客下单时没选、骑手在门口说顾客当面同意才存的单：只有骑手和顾客两个人知道，排在前面的骑手值得多看一眼（比如总说“没带零钱”）。顾客点了“不是我同意的”算异议，店铺核款前改过算更正。',
    '"Agreed at the door" are orders whose customer had not chosen it: the rider says they agreed there, and nobody else heard. Riders at the top deserve a look (one who never "has change", say). Disputed: the customer said they did not agree. Corrected: the store changed it before counting the cash.'],
  'ad.cash.zr_days': ['近 {n} 天', 'Last {n} days'],
  'ad.cash.zr_none': ['这段时间没有骑手把找零存进余额', 'No rider kept change as balance in this period'],
  'ad.cash.zr_rider': ['骑手', 'Rider'],
  'ad.cash.zr_store': ['店铺', 'Store'],
  'ad.cash.zr_orders': ['存余额的单', 'Orders'],
  'ad.cash.zr_stored': ['存入', 'Kept'],
  'ad.cash.zr_agreed': ['门口同意', 'Agreed at the door'],
  'ad.cash.zr_disputed': ['顾客异议', 'Disputed'],
  'ad.cash.zr_fixed': ['店铺更正', 'Corrected'],
  'ad.cash.none': ['这个国家还没有现金表，填好保存就有了', 'No cash table for this country yet: fill it in and save'],
})

const rules = ref<CashRule[]>([])
const cc = ref('')
const error = ref('')
const notice = ref('')
const rule = computed(() => rules.value.find(r => r.country === cc.value) ?? null)
const f = reactive({ notes: '', coins: '', min_unit: '', rounding: 'down' as CashRule['rounding'], big: '', habit: '', verified: false,
  change: false, changeMax: '', changeNotes: true })

// amounts in whole units of money, the way people write them; cents kept
const major = (v: number[]) => v.map(x => String(x / 100)).join(', ')
const minor = (s: string) => s.split(/[,，、\s]+/).map(x => x.trim()).filter(Boolean).map(x => Math.round(Number(x) * 100))
const bad = (v: number[]) => v.some(x => !Number.isFinite(x) || x <= 0)

async function load() {
  rules.value = (await get<{ rules: CashRule[] }>('/admin/cash-rules')).rules
  if (!cc.value && rules.value.length) choose(rules.value[0].country)
}
function choose(c: string) {
  cc.value = c; notice.value = ''; error.value = ''
  const r = rule.value
  Object.assign(f, { notes: major(r?.notes ?? []), coins: major(r?.coins ?? []), min_unit: r ? String(r.min_unit / 100) : '',
    rounding: r?.rounding ?? 'down', big: major(r?.big_notes ?? []), habit: r?.habit ?? '',
    verified: !!r?.verified, change: !!r?.change_credit, changeMax: r?.change_max ? String(r.change_max / 100) : '', changeNotes: r?.change_notes ?? true })
}
onMounted(() => load().catch(e => { error.value = (e as Error).message }))

// The riders of the country who put change into balances (docs/CHANGE_TO_BALANCE_DESIGN.md §4.11, Q6): those who
// did so on a yes at the door most first, with what customers disputed and stores corrected.
const riders = ref<ChangeRider[] | null>(null)
const riderDays = ref(30)
// not read is not "none did" (review d70f746 F14-4)
const ridersFailed = ref(false)
async function loadRiders() {
  const c = cc.value, d = riderDays.value
  riders.value = null; ridersFailed.value = false
  if (!c) return
  const items = await get<{ items: ChangeRider[] | null }>(`/admin/cash-rules/${c}/change-riders?days=${d}`).then(r => r.items ?? []).catch(() => null)
  if (cc.value !== c || riderDays.value !== d) return
  riders.value = items; ridersFailed.value = !items
}
watch([cc, riderDays], loadRiders)

const notes = computed(() => minor(f.notes))
const changeMax = computed(() => f.changeMax.trim() === '' ? 0 : Math.round(Number(f.changeMax) * 100))
const ok = computed(() => notes.value.length > 0 && !bad(notes.value) && !bad(minor(f.coins)) && !bad(minor(f.big)) && Number(f.min_unit) > 0 &&
  Number.isFinite(changeMax.value) && changeMax.value >= 0)
// what a cash box would offer for a few amounts, as it is typed
const sample = computed(() => {
  if (!ok.value || !rule.value) return []
  const r = { ...rule.value, notes: [...notes.value].sort((a, b) => a - b), verified: true }
  const top = r.notes[r.notes.length - 1]
  return [top * 0.364, top * 0.0364, top * 1.5].map(x => Math.round(x / 100) * 100).filter(x => x > 0)
    .map(d => ({ due: d, keys: cashKeys(d, r) }))
})

async function save() {
  error.value = ''; notice.value = ''
  // the change's switch and most go only when they were touched: they are
  // checked against the stored value's settings of now, and refused the notes
  // of a country where that was turned off since (review d70f746 F14-10);
  // each for itself: with only the most changed, the switch went too as this
  // page had read it, and turned back what someone else had turned since
  // (review bea0966 F14-8)
  const r = rule.value
  const zlOn = f.change !== !!r?.change_credit, zlMax = changeMax.value !== (r?.change_max ?? 0)
  try {
    await put(`/admin/cash-rules/${cc.value}`, { notes: notes.value, coins: minor(f.coins), min_unit: Math.round(Number(f.min_unit) * 100),
      rounding: f.rounding, big_notes: minor(f.big), habit: f.habit, verified: f.verified,
      ...(zlOn ? { change_credit: f.change } : {}), ...(zlMax ? { change_max: changeMax.value } : {}),
      ...(f.changeNotes !== (r?.change_notes ?? true) ? { change_notes: f.changeNotes } : {}) })
    const c = cc.value
    await load()
    choose(c)
    notice.value = t('ad.cash.saved')
  } catch (e) {
    const cap = e instanceof ApiError ? (e.details as { cap?: number } | undefined)?.cap ?? 0 : 0
    error.value = e instanceof ApiError && (e.code === 'CHANGE_NEEDS_STORED' || e.code === 'CHANGE_MAX_OVER')
      ? t('ad.cash.e.' + e.code, { s: money(cap, rule.value?.currency ?? '') }) : (e as Error).message
  }
}
</script>

<template>
  <div class="stack">
    <p class="muted small" style="margin:0">{{ t('ad.cash.hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="cr">
      <div class="card flush cr-side" data-testid="cash-countries">
        <div class="cr-h">{{ t('ad.cash.country') }}</div>
        <button v-for="r in rules" :key="r.country" class="cr-cc" :class="{ on: r.country === cc }" :data-cc="r.country" @click="choose(r.country)">
          <span class="row between" style="width:100%"><b>{{ r.country }} · {{ r.currency }}</b>
            <span class="tag small" :class="r.verified ? 'ok' : 'warn'">{{ r.verified ? t('ad.cash.verified') : t('ad.cash.unverified') }}</span></span>
          <span class="muted small">{{ t('ad.cash.stores', { n: r.stores ?? 0 }) }}</span></button>
      </div>
      <form v-if="rule" class="card stack" style="flex:1;min-width:0" data-testid="cash-form" @submit.prevent="save">
        <h2 style="margin:0">{{ rule.country }} · {{ rule.currency }}</h2>
        <div v-if="!rule.notes.length" class="muted small">{{ t('ad.cash.none') }}</div>
        <label class="field"><span>{{ t('ad.cash.notes') }}</span><input v-model="f.notes" data-testid="cash-notes" /></label>
        <label class="field"><span>{{ t('ad.cash.coins') }}</span><input v-model="f.coins" data-testid="cash-coins" /></label>
        <div class="cr-two">
          <label class="field"><span>{{ t('ad.cash.min_unit') }}</span><input v-model="f.min_unit" inputmode="decimal" data-testid="cash-min" /></label>
          <label class="field"><span>{{ t('ad.cash.rounding') }}</span>
            <select v-model="f.rounding" data-testid="cash-rounding"><option v-for="r in ['down', 'nearest', 'none']" :key="r" :value="r">{{ t('ad.cash.r.' + r) }}</option></select></label>
        </div>
        <div class="cr-two">
          <label class="field"><span>{{ t('ad.cash.big') }}</span><input v-model="f.big" data-testid="cash-big" /></label>
        </div>
        <label class="field"><span>{{ t('ad.cash.habit') }}</span><input v-model="f.habit" maxlength="200" /></label>
        <div v-if="sample.length" class="small muted" data-testid="cash-sample">{{ t('ad.cash.keys') }}:
          <span v-for="x in sample" :key="x.due" class="cr-sample">{{ money(x.due, rule.currency) }} → {{ x.keys.map(k => money(k, rule!.currency)).join(' / ') }}</span></div>
        <fieldset class="cr-zl" data-testid="cash-change">
          <legend>{{ t('ad.cash.zl') }} <span class="tag small" :class="rule.change_on ? 'ok' : 'warn'" data-testid="cash-change-state">{{ rule.change_on ? t('ad.cash.zl_state_on') : t('ad.cash.zl_state_off') }}</span></legend>
          <label class="check"><input v-model="f.change" type="checkbox" :disabled="!rule.stored && !f.change" data-testid="cash-change-on" />{{ t('ad.cash.zl_on') }}</label>
          <div class="muted small">{{ rule.stored ? t('ad.cash.zl_hint') : t('ad.cash.zl_no_stored') }}</div>
          <div class="cr-two">
            <label class="field"><span>{{ t('ad.cash.zl_max') }}</span><input v-model="f.changeMax" inputmode="decimal" data-testid="cash-change-max" /></label>
          </div>
          <div class="muted small" data-testid="cash-change-cap">{{ t('ad.cash.zl_cap', { s: money(rule.change_cap ?? 0, rule.currency) }) }}<template v-if="rule.stored_cap">{{ t('ad.cash.zl_cap_stored', { s: money(rule.stored_cap, rule.currency) }) }}</template></div>
          <label class="check"><input v-model="f.changeNotes" type="checkbox" data-testid="cash-change-notes" />{{ t('ad.cash.zl_notes') }}</label>
        </fieldset>
        <label class="check"><input v-model="f.verified" type="checkbox" data-testid="cash-verified" />{{ t('ad.cash.check') }}</label>
        <div v-if="rule.verified && rule.verified_at" class="muted small">{{ t('ad.cash.by', { who: rule.verified_by || '—', at: whenText(rule.verified_at) }) }}</div>
        <div class="row" style="justify-content:flex-end;gap:8px">
          <span v-if="notice" class="small" style="color:var(--ok)" data-testid="cash-saved">{{ notice }}</span>
          <button class="btn primary" :disabled="!ok" data-testid="cash-save">{{ t('ad.cash.save') }}</button>
        </div>
      </form>
    </div>
    <div v-if="rule" class="card stack" data-testid="change-riders">
      <div class="row between" style="flex-wrap:wrap;gap:8px"><b>{{ t('ad.cash.zr') }} · {{ rule.country }}</b>
        <select v-model.number="riderDays" style="width:auto" data-testid="change-riders-days">
          <option v-for="n in [7, 30, 90]" :key="n" :value="n">{{ t('ad.cash.zr_days', { n }) }}</option>
        </select></div>
      <p class="muted small" style="margin:0">{{ t('ad.cash.zr_hint') }}</p>
      <div v-if="ridersFailed" class="small" data-testid="change-riders-failed">{{ t('load_failed') }} <button type="button" class="btn small" @click="loadRiders">{{ t('retry') }}</button></div>
      <div v-else-if="riders && !riders.length" class="muted small" data-testid="change-riders-none">{{ t('ad.cash.zr_none') }}</div>
      <div v-else-if="riders" style="overflow-x:auto">
        <table class="data">
          <thead><tr><th>{{ t('ad.cash.zr_rider') }}</th><th>{{ t('ad.cash.zr_store') }}</th><th class="num">{{ t('ad.cash.zr_orders') }}</th><th class="num">{{ t('ad.cash.zr_stored') }}</th>
            <th class="num">{{ t('ad.cash.zr_agreed') }}</th><th class="num">{{ t('ad.cash.zr_disputed') }}</th><th class="num">{{ t('ad.cash.zr_fixed') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in riders" :key="x.rider_id + ':' + x.branch_id" data-testid="change-rider-row" :data-rider="x.rider" :data-agreed="x.agreed" :data-disputed="x.disputed" :data-fixed="x.fixed">
              <td><b>{{ x.rider }}</b></td><td>{{ x.store }}</td><td class="num">{{ x.orders }}</td><td class="num">{{ money(x.stored, x.currency) }}</td>
              <td class="num"><b v-if="x.agreed">{{ x.agreed }}</b><template v-else>0</template></td>
              <td class="num" :style="{ color: x.disputed ? 'var(--bad)' : '' }">{{ x.disputed }}</td><td class="num">{{ x.fixed }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cr { display: flex; gap: 14px; align-items: flex-start; }
.cr-side { width: 220px; flex: none; max-height: 70vh; overflow: auto; }
.cr-h { padding: 10px 12px; font-weight: 600; border-bottom: 1px solid var(--line); }
.cr-cc { display: flex; flex-direction: column; align-items: flex-start; width: 100%; padding: 8px 12px; border: 0; border-bottom: 1px solid var(--line); background: none; cursor: pointer; text-align: start; font: inherit; }
.cr-cc.on { background: var(--brand-soft, #fdecea); }
.cr-two { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.cr-sample { margin-inline-start: 10px; white-space: nowrap; }
.cr-zl { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; margin: 0; display: grid; gap: 8px; min-width: 0; }
.cr-zl legend { font-weight: 600; padding: 0 4px; }
@media (max-width: 700px) { .cr { flex-direction: column; } .cr-side { width: 100%; max-height: none; } .cr-two { grid-template-columns: 1fr; } }
</style>
