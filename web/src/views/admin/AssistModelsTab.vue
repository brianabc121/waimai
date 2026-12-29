<script setup lang="ts">
// The "models" tab of /admin/assistant (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.1–§5.3):
// the model of every step, chosen freely; every save is a version that can be put back;
// the tier rules; the prices of models that are not Claude.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { t } from '../../i18n'
import { fmtDateTime } from './util'
import { usd } from './aiUsage'
import ModelPick from './ModelPick.vue'
import ModelTrialCard from './ModelTrialCard.vue'
import { comparedOf } from './assistLearning'
import { assistModelHistory, assistModels, readServiceInfo, revertAssistModels, saveAssistModels, saveModelPrices, TIERS,
  type AssistModels, type AssistStep, type ModelPrice, type ModelsView, type ModelVersion } from './assistModels'

// a set of models from the debug page, filled in but not saved (§5.5 step 7)
const props = defineProps<{ preset?: { models: AssistModels; label: string; n: number } | null }>()
const emit = defineEmits<{ (e: 'debug'): void }>()
const view = ref<ModelsView | null>(null), history = ref<ModelVersion[]>([])
const form = ref<AssistModels | null>(null), note = ref('')
const error = ref(''), saved = ref(''), busy = ref(false)

function fill(v: ModelsView) {
  view.value = v
  form.value = JSON.parse(JSON.stringify(v.config)) as AssistModels
  prices.splice(0, prices.length, ...Object.entries(v.prices).map(([model, p]) => ({ model, ...p })))
}
async function load() {
  try {
    const [v, h] = await Promise.all([assistModels(), assistModelHistory()])
    fill(v); history.value = h.versions ?? []
    useFill()
  } catch (e) { error.value = (e as Error).message }
}
function useFill() {
  const f = props.preset
  if (!f || !view.value) return
  form.value = JSON.parse(JSON.stringify(f.models)) as AssistModels
  note.value = f.label; saved.value = ''; filled.value = t('am.filled', { l: f.label })
}
const filled = ref('')
watch(() => props.preset?.n, useFill)
const dirty = computed(() => !!view.value && !!form.value && JSON.stringify(form.value) !== JSON.stringify(view.value.config))
// before saving: was this very set compared on the debug page, and how did it do (Q29)
async function okToSave(m: AssistModels): Promise<boolean> {
  const c = await comparedOf(m)
  const r = c.run
  if (!r) return confirm(t('al.c.never') + (m.tiers > 1 ? '\n' + t('al.c.tiers') : ''))
  const line = (x: { money: number; promise: number; missed: number; per_item_usd: number; priced: boolean }) =>
    ({ m: x.money, p: x.promise, x: x.missed, c: x.priced ? usd(x.per_item_usd) : '—' })
  const b = r.base ? t('al.c.base', { l: r.base_label, ...line(r.base) }) : ''
  return confirm(t('al.c.was', { d: fmtDateTime(r.at), l: r.label, n: r.total.items, ...line(r.total), b }))
}
async function save() {
  if (!form.value) return
  busy.value = true; error.value = ''; saved.value = ''
  try {
    if (!(await okToSave(form.value))) { busy.value = false; return }
    fill(await saveAssistModels(form.value, note.value))
    history.value = (await assistModelHistory()).versions ?? []
    note.value = ''; saved.value = t('am.saved', { v: view.value!.version })
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
async function revert(v: number) {
  if (!confirm(t('am.revert_ask', { v }))) return
  error.value = ''; saved.value = ''
  try {
    fill(await revertAssistModels(v))
    history.value = (await assistModelHistory()).versions ?? []
    saved.value = t('am.saved', { v: view.value!.version })
  } catch (e) { error.value = (e as Error).message }
}
async function readList() {
  try { const keep = dirty.value ? form.value : null; fill(await readServiceInfo()); if (keep) form.value = keep } catch (e) { error.value = (e as Error).message }
}

// the rows of the table
type Row = { key: string; name: string; hint?: string; step: () => AssistStep; when: string; week: string[]; compared?: string; empty?: string }
const rows = computed<Row[]>(() => {
  const f = form.value
  if (!f) return []
  const out: Row[] = [{ key: 'route', name: t('am.s.route'), hint: t('am.s.route_d'), step: () => f.route, when: 'live', week: ['route'], compared: 'route' }]
  const tiers = f.tiers <= 1 ? ['m'] : f.tiers === 2 ? ['m', 'l'] : TIERS
  for (const tr of tiers) {
    const one = f.tiers <= 1
    out.push({ key: 'reply_' + tr, name: t(one ? 'am.s.reply_m1' : 'am.s.reply_' + tr), hint: t(one ? 'am.s.reply_m1_d' : 'am.s.reply_' + tr + '_d'),
      step: () => f.reply[tr as 's' | 'm' | 'l'], when: 'live', week: one ? ['reply_s', 'reply_m', 'reply_l', 'reply'] : ['reply_' + tr], compared: 'reply_' + tr })
  }
  out.push({ key: 'summary', name: t('am.s.summary'), hint: t('am.s.summary_d'), step: () => f.summary, when: 'live', week: ['summary'] })
  out.push({ key: 'learn', name: t('am.s.learn'), step: () => f.learn, when: 'batch', week: ['learn', 'memory'] })
  out.push({ key: 'trial', name: t('am.s.trial'), step: () => f.trial, when: 'batch', week: ['trial'], empty: t('am.s.trial_same') })
  out.push({ key: 'compress', name: t('am.s.compress'), step: () => f.compress, when: 'batch', week: ['compress', 'weekly'] })
  out.push({ key: 'judge', name: t('am.s.judge'), hint: t('am.s.judge_d'), step: () => f.judge, when: 'debug', week: [] })
  // the floating helper's questions (docs/HELPER_DESIGN.md §10)
  out.push({ key: 'helper', name: t('am.s.helper'), hint: t('am.s.helper_d'), step: () => f.helper, when: 'live', week: ['helper'] })
  // and the answers it writes by night (docs/HELPER_GROW_DESIGN.md ZS59, Q8)
  out.push({ key: 'helper_write', name: t('am.s.helper_write'), hint: t('am.s.helper_write_d'), step: () => f.helper_write, when: 'batch', week: ['helper_write'] })
  return out
})
const weekOf = (keys: string[]) => keys.reduce((a, k) => { const w = view.value?.week[k]; return w ? { calls: a.calls + w.calls, cost: a.cost + w.cost_usd } : a }, { calls: 0, cost: 0 })
const weekCalls = computed(() => Object.values(view.value?.week ?? {}).reduce((s, w) => s + w.calls, 0))
const effort = ['', 'low', 'medium', 'high']

// ---- prices ----
const prices = reactive<({ model: string } & ModelPrice)[]>([])
const priceNote = ref('')
const unpricedUsed = computed(() => {
  const f = form.value, v = view.value
  if (!f || !v) return []
  const used = [f.route, f.summary, f.learn, f.trial, f.compress, f.judge, f.helper, f.helper_write, ...TIERS.map(tr => f.reply[tr])].map(s => s.model).filter(Boolean)
  return [...new Set(used)].filter(m => !m.startsWith('stub') && !v.builtin.some(b => b.model === m) && !prices.some(p => p.model === m))
})
function addPrice(model = '') { prices.push({ model, in: 0, out: 0, cache_read: 0 }) }
async function savePrices() {
  error.value = ''; priceNote.value = ''
  const out: Record<string, ModelPrice> = {}
  for (const p of prices) if (p.model.trim()) out[p.model.trim()] = { in: +p.in || 0, out: +p.out || 0, cache_read: +p.cache_read || 0 }
  try { await saveModelPrices(out); priceNote.value = t('am.p.saved'); const v = await assistModels(); view.value = v } catch (e) { error.value = (e as Error).message }
}

onMounted(load)
</script>

<template>
  <div class="am" data-testid="aa-models">
    <p class="muted small" style="margin:0">{{ t('am.sub') }}</p>
    <div v-if="error" class="banner bad" data-testid="am-error">{{ error }}</div>
    <div v-if="saved" class="banner ok" data-testid="am-saved">{{ saved }}</div>
    <div v-else-if="filled && dirty" class="banner warn" data-testid="am-filled">{{ filled }}</div>
    <div v-if="view && !view.service.on" class="banner warn">{{ t('am.service_off') }}</div>
    <div v-else-if="view" class="small muted" data-testid="am-batch">{{ t('am.batch.' + view.service.batch) }}</div>

    <div v-if="view && form" class="am-grid">
      <div class="card flush am-steps">
        <div class="head row wrap" style="gap:10px">
          <h2>{{ t('am.steps') }}</h2><span class="small muted grow">{{ t('am.week', { n: weekCalls.toLocaleString('en-US') }) }}</span>
          <button class="btn small" @click="emit('debug')">{{ t('am.to_debug') }}</button>
          <input v-model="note" class="am-note" maxlength="300" :placeholder="t('am.note_ph')" data-testid="am-note" />
          <button class="btn primary" :disabled="!dirty || busy" data-testid="am-save" @click="save">{{ t('am.save') }}</button>
        </div>
        <div class="am-scroll">
          <table class="data am-table">
            <thead><tr><th>{{ t('am.c.step') }}</th><th>{{ t('am.c.model') }}</th><th>{{ t('am.c.effort') }}</th><th class="right">{{ t('am.c.max') }}</th>
              <th>{{ t('am.c.when') }}</th><th>{{ t('am.c.compared') }}</th><th class="right">{{ t('am.c.calls') }}</th><th class="right">{{ t('am.c.cost') }}</th></tr></thead>
            <tbody>
              <tr class="am-code"><td><b>{{ t('am.s.gate') }}</b><small>{{ t('am.s.gate_d') }}</small></td><td><span class="tag">{{ t('am.code') }}</span></td>
                <td>—</td><td class="right">—</td><td>{{ t('am.live') }}</td><td></td><td></td><td class="right">0</td></tr>
              <template v-for="(r, i) in rows" :key="r.key">
                <tr v-if="i === 1" class="am-code"><td><b>{{ t('am.s.lookup') }}</b><small>{{ t('am.s.lookup_d') }}</small></td><td><span class="tag">{{ t('am.code') }}</span></td>
                  <td>—</td><td class="right">—</td><td>{{ t('am.live') }}</td><td></td><td></td><td class="right">0</td></tr>
                <tr v-if="i === 1" class="am-tiers"><td colspan="8"><b>{{ t('am.s.tiers') }}</b>
                  <span class="am-seg"><button v-for="n in [1, 2, 3]" :key="n" type="button" :class="{ on: form.tiers === n }" :data-testid="'am-tiers-' + n" @click="form.tiers = n">{{ t('am.tiers.' + n) }}</button></span></td></tr>
                <tr :data-step="r.key">
                  <td><b>{{ r.name }}</b><small v-if="r.hint">{{ r.hint }}</small></td>
                  <td><ModelPick v-model="r.step().model" :view="view" :allow-empty="!!r.empty" :empty-label="r.empty" :testid="'am-model-' + r.key" @read="readList" /></td>
                  <td><select v-model="r.step().effort" class="am-effort"><option v-for="e in effort" :key="e" :value="e">{{ t('am.effort.' + e) }}</option></select></td>
                  <td class="right"><input v-model.number="r.step().max_out" class="am-max" inputmode="numeric" /></td>
                  <td><span v-if="r.when === 'batch'" class="tag warn">{{ t('am.night') }}</span><template v-else>{{ t(r.when === 'debug' ? 'am.debug_only' : 'am.live') }}</template></td>
                  <td><template v-if="r.compared"><span v-if="view.compared[r.compared]" class="tag ok">{{ t('am.compared_at', { d: fmtDateTime(view.compared[r.compared]).slice(0, 5) }) }}</span>
                    <span v-else class="tag">{{ t('am.never') }}</span></template></td>
                  <td class="right num">{{ weekOf(r.week).calls.toLocaleString('en-US') }}</td>
                  <td class="right num">{{ usd(weekOf(r.week).cost) }}</td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>

      <div class="am-side">
        <div class="card" data-testid="am-history">
          <div class="row between"><h3>{{ t('am.history') }}</h3>
            <span class="small muted">{{ view.version ? t('am.history_now', { v: view.version }) : t('am.history_default') }}</span></div>
          <div v-for="h in history" :key="h.version" class="am-ver" :data-version="h.version">
            <span class="small muted">{{ fmtDateTime(h.at) }}</span>
            <span><b>{{ t('am.ver', { v: h.version }) }}</b><template v-if="h.note"> · {{ h.note }}</template>
              <small v-if="h.reverted_from" class="muted">{{ t('am.reverted_from', { v: h.reverted_from }) }}</small>
              <small class="muted"> · {{ h.by }}</small></span>
            <span v-if="h.current" class="tag ok">{{ t('am.current') }}</span>
            <button v-else class="btn link small" :data-testid="'am-revert-' + h.version" @click="revert(h.version)">{{ t('am.revert') }}</button>
          </div>
        </div>
        <ModelTrialCard :form="form" @changed="load" />
        <div class="card">
          <div class="row between"><h3>{{ t('am.rules') }}</h3><span class="small muted">{{ t('am.rules_hint') }}</span></div>
          <label v-for="r in view.rules" :key="r" class="am-rule"><span>{{ t('am.rule.' + r) }}</span>
            <input v-model="form.rules[r]" type="checkbox" class="as-switch" :data-testid="'am-rule-' + r" /></label>
        </div>
        <div class="card" data-testid="am-prices">
          <div class="row between"><h3>{{ t('am.prices') }}</h3><span class="small muted">{{ t('am.prices_hint') }}</span></div>
          <table class="data am-prices">
            <thead><tr><th>{{ t('am.c.model') }}</th><th class="right">{{ t('am.p.in') }}</th><th class="right">{{ t('am.p.out') }}</th><th class="right">{{ t('am.p.cache') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="(p, i) in prices" :key="i">
                <td><input v-model.trim="p.model" class="mono" spellcheck="false" data-testid="am-price-model" /></td>
                <td><input v-model.number="p.in" inputmode="decimal" data-testid="am-price-in" /></td>
                <td><input v-model.number="p.out" inputmode="decimal" data-testid="am-price-out" /></td>
                <td><input v-model.number="p.cache_read" inputmode="decimal" /></td>
                <td><button class="btn link small" @click="prices.splice(i, 1)">×</button></td>
              </tr>
              <tr v-for="m in unpricedUsed" :key="'u' + m"><td class="mono">{{ m }}</td>
                <td colspan="4" class="right small"><button class="btn link small" @click="addPrice(m)">{{ t('am.p.missing') }}</button> <span class="muted">{{ t('am.p.missing_hint') }}</span></td></tr>
            </tbody>
          </table>
          <div class="row between"><button class="btn link small" @click="addPrice()">{{ t('am.p.add') }}</button>
            <span class="small ok-text">{{ priceNote }}</span>
            <button class="btn small" data-testid="am-price-save" @click="savePrices">{{ t('save') }}</button></div>
        </div>
      </div>
    </div>
  </div>
</template>

<style>
.am { display: grid; gap: 12px; }
.am-grid { display: grid; grid-template-columns: minmax(0, 1fr) 360px; gap: 16px; align-items: start; }
.am-side { display: grid; gap: 16px; }
.am-steps .head h2 { margin: 0; }
.am-note { width: 200px; }
.am-scroll { overflow-x: auto; }
.am-table td { vertical-align: middle; }
.am-table td b { display: block; font-weight: 600; } .am-table td small { display: block; color: var(--muted); font-size: 12px; }
.am-table .am-code td { background: #fafafa; }
.am-tiers td { background: #f7f4ef; }
.am-seg { display: inline-flex; gap: 6px; margin-inline-start: 12px; vertical-align: middle; }
.am-seg button { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 3px 14px; cursor: pointer; }
.am-seg button.on { border-color: var(--brand); color: var(--brand); background: #fff3ec; font-weight: 600; }
.am-effort { width: auto; min-width: 84px; } .am-max { width: 76px; text-align: end; }
.am-ver { display: grid; grid-template-columns: 76px minmax(0, 1fr) auto; gap: 8px; align-items: center; padding: 8px 0; border-top: 1px solid var(--line); font-size: 14px; }
.am-rule { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 8px 0; border-top: 1px solid var(--line); font-size: 14px; }
.am .as-switch { appearance: none; width: 42px; height: 24px; border-radius: 12px; background: #cfd4da; position: relative; cursor: pointer; margin: 0; flex: none; }
.am .as-switch::after { content: ''; position: absolute; top: 3px; inset-inline-start: 3px; width: 18px; height: 18px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; }
.am .as-switch:checked { background: var(--brand); } .am .as-switch:checked::after { inset-inline-start: 21px; }
.am-prices input { width: 100%; min-width: 0; } .am-prices td:nth-child(n+2):nth-child(-n+4) input { width: 64px; text-align: end; }
.am h3 { margin: 0 0 6px; font-size: 15px; }
@media (max-width: 1100px) { .am-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
