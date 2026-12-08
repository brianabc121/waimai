<script setup lang="ts">
// The platform's "粘贴识别" page (docs/ADDRESS_PASTE_DESIGN.md section 12,
// 05-admin.png): how pastes were read in the last 7 or 30 days, what was
// changed before saving (by language, by country), the model's share and
// cost, the model's switch and limits; the pastes customers said were read
// wrong (their text sealed for 7 days), each to be made into one of the
// platform's cases with its numbers made up; and those cases, read by the
// rules as they are now.
import { computed, onMounted, reactive, ref } from 'vue'
import { blob, del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { parts } from '../../paste'
import { usd } from './aiUsage'
import { FIELDS, asResult, langName, pct, secs, type PasteCase, type PasteReport, type PasteSettings, type PasteStats, type PasteWant } from './pasteAdmin'

const days = ref<7 | 30>(7)
const s = ref<PasteStats | null>(null), reports = ref<PasteReport[]>([]), cases = ref<PasteCase[]>([])
const error = ref(''), done = ref(''), busy = ref(false), by = ref<'lang' | 'country'>('lang')
async function load() {
  error.value = ''
  try {
    const [st, rp, cs] = await Promise.all([get<PasteStats>(`/admin/address-parse?days=${days.value}`),
      get<{ items: PasteReport[] }>('/admin/address-parse/reports'), get<{ items: PasteCase[] }>('/admin/address-parse/cases')])
    s.value = st; reports.value = rp.items; cases.value = cs.items
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
function pick(d: 7 | 30) { days.value = d; void load() }
async function run(fn: () => Promise<unknown>, ok = '') {
  busy.value = true; error.value = ''; done.value = ''
  try { await fn(); done.value = ok; await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// ---- the switch and the limits ----
const editing = ref(false)
const form = reactive<PasteSettings>({ model_on: false, model: '', customer_day: 5, store_day: 200, chat_line: false })
function edit() { if (s.value) Object.assign(form, s.value.settings); editing.value = true }
const saveSettings = (over: Partial<PasteSettings> = {}) => run(async () => {
  await put('/admin/address-parse/settings', { ...(editing.value ? form : s.value!.settings), ...over })
  editing.value = false
}, t('ad.paste.saved_ok'))

// ---- the numbers ----
const rows = computed(() => (s.value ? (by.value === 'lang' ? s.value.langs : s.value.countries) : []))
const rowName = (k: string) => (by.value === 'lang' ? langName(k) : k) || t('ad.paste.other')
const cols = ['name', 'phone', 'unit', 'address', 'note'] as const
const high = (n: number, of: number) => of > 0 && n / of >= 0.05

// ---- the reports ----
const when = (x: string) => {
  const d = new Date(x)
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}
const shown = (r: PasteReport) => parts(r.text, asResult(r), r.kinds ?? [])
function finalLine(r: PasteReport): string {
  const f = r.final
  if (!f) return ''
  return [f.place && t('ad.paste.final_place', { v: f.place }), f.unit && t('ad.paste.final_unit', { v: f.unit }),
    f.name && t('ad.paste.final_name', { v: f.name }), f.note && t('ad.paste.final_note', { v: f.note })].filter(Boolean).join('，')
}
const fieldNames = (fs: string[]) => fs.map(f => t('ad.paste.f.' + f)).join('、')
function removeReport(r: PasteReport) {
  if (confirm(t('ad.paste.delete_q'))) void run(() => del(`/admin/address-parse/reports/${r.id}`))
}

// "加进测试集": the draft (numbers made up) to be checked and changed
const draft = ref<{ from: number; text: string; country: string; want: PasteWant; alt: string } | null>(null)
function toCase(r: PasteReport) {
  draft.value = { from: r.id, text: r.draft.text, country: r.draft.country || r.country, want: { ...r.draft.want }, alt: (r.draft.want.alt ?? []).join(' ') }
}
function addCase() {
  const d = draft.value
  if (!d) return
  const want = { ...d.want, alt: d.alt.split(/\s+/).filter(Boolean) }
  void run(() => post('/admin/address-parse/cases', { from: d.from, text: d.text, country: d.country, want }), t('ad.paste.case_added')).then(() => {
    if (!error.value) draft.value = null
  })
}
const right = computed(() => cases.value.filter(c => !c.wrong).length)
function removeCase(c: PasteCase) {
  if (confirm(t('ad.paste.delete_case_q'))) void run(() => del(`/admin/address-parse/cases/${c.id}`))
}
async function exportCases() {
  try {
    const url = await blob('/admin/address-parse/cases/export')
    const a = document.createElement('a')
    a.href = url; a.download = 'paste-cases.json'; a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <div class="stack" data-testid="paste-admin">
    <div class="row between wrap" style="gap:10px">
      <div class="tabs"><button :class="{ on: days === 7 }" data-testid="paste-d7" @click="pick(7)">{{ t('ad.paste.d7') }}</button>
        <button :class="{ on: days === 30 }" data-testid="paste-d30" @click="pick(30)">{{ t('ad.paste.d30') }}</button></div>
      <div v-if="s && !editing" class="row wrap" style="gap:10px">
        <label class="row" style="gap:6px"><span>{{ t('ad.paste.model') }}</span>
          <input type="checkbox" class="switch" :checked="s.settings.model_on" :disabled="busy" data-testid="paste-model-on"
            @change="saveSettings({ model_on: ($event.target as HTMLInputElement).checked })" /></label>
        <span class="muted">{{ t('ad.paste.limits', { c: s.settings.customer_day, s: s.settings.store_day }) }} · {{ s.settings.model }}</span>
        <button class="btn link small" data-testid="paste-edit" @click="edit">{{ t('ad.paste.edit') }}</button>
      </div>
    </div>
    <form v-if="editing" class="card stack" style="gap:8px" data-testid="paste-settings" @submit.prevent="saveSettings()">
      <label class="row" style="gap:8px"><input v-model="form.model_on" type="checkbox" /> {{ t('ad.paste.model') }}</label>
      <div class="row wrap" style="gap:10px">
        <label class="stack" style="gap:2px"><small>{{ t('ad.paste.model_name') }}</small><input v-model.trim="form.model" data-testid="paste-model" /></label>
        <label class="stack" style="gap:2px"><small>{{ t('ad.paste.c_day') }}</small><input v-model.number="form.customer_day" type="number" min="0" max="100" data-testid="paste-c-day" /></label>
        <label class="stack" style="gap:2px"><small>{{ t('ad.paste.s_day') }}</small><input v-model.number="form.store_day" type="number" min="0" max="10000" data-testid="paste-s-day" /></label>
      </div>
      <small class="muted">{{ t('ad.paste.model_hint') }}</small>
      <div class="row" style="gap:8px"><button class="btn primary" :disabled="busy" data-testid="paste-settings-save">{{ t('ad.paste.save') }}</button>
        <button type="button" class="btn" @click="editing = false">{{ t('ad.paste.cancel') }}</button></div>
    </form>
    <div v-if="s && s.settings.model_on && !s.settings.chat_line" class="banner warn" data-testid="paste-no-line">{{ t('ad.paste.no_line') }}
      <router-link to="/admin/ai-relays">→</router-link></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="done" class="banner ok">{{ done }}</div>

    <template v-if="s">
      <div class="pa-nums">
        <div class="card" data-testid="paste-n-total"><small>{{ t('ad.paste.n_total') }}</small><b>{{ s.total.toLocaleString() }}</b>
          <span>{{ t('ad.paste.n_total_sub', { c: s.customer, d: s.desk }) }}</span></div>
        <div class="card" data-testid="paste-n-unchanged"><small>{{ t('ad.paste.n_unchanged') }}</small><b>{{ pct(s.unchanged, s.saved) }}</b>
          <span>{{ t('ad.paste.n_unchanged_sub', { p: pct(s.saved - s.unchanged, s.saved), n: s.saved }) }}</span></div>
        <div class="card" data-testid="paste-n-model"><small>{{ t('ad.paste.n_model') }}</small><b>{{ s.model }}</b>
          <span>{{ t('ad.paste.n_model_sub', { p: pct(s.model, s.total), c: usd(s.cost_usd) }) }}
            · <router-link to="/admin/ai-usage?feature=address_parse&range=30d">{{ t('ad.paste.usage') }}</router-link></span>
          <span v-if="s.limited" class="muted">{{ t('ad.paste.n_limited', { n: s.limited }) }}</span></div>
        <div class="card"><small>{{ t('ad.paste.n_time') }}</small><b>{{ t('ad.paste.n_time_v', { s: secs(s.millis) }) }}</b>
          <span>{{ t('ad.paste.n_time_sub', { s: secs(s.model_millis) }) }}</span></div>
        <div class="card" data-testid="paste-n-reports"><small>{{ t('ad.paste.n_reports') }}</small><b>{{ s.reported }}</b><span>{{ t('ad.paste.n_reports_sub') }}</span></div>
      </div>
      <div class="card row wrap pa-found" style="gap:14px">
        <b>{{ t('ad.paste.found') }}</b>
        <span v-for="f in FIELDS" :key="f">{{ t('ad.paste.f.' + f).replace(/（.*）|\(.*\)/, '') }} {{ pct(s.found[f], s.total) }}</span>
        <span>{{ t('ad.paste.point') }} {{ pct(s.found.point, s.total) }}</span>
      </div>

      <div class="pa-grid">
        <div class="stack">
          <div class="card stack">
            <div class="row between wrap"><h2 style="margin:0">{{ t('ad.paste.changed') }}</h2>
              <div class="tabs"><button :class="{ on: by === 'lang' }" @click="by = 'lang'">{{ t('ad.paste.by_lang') }}</button>
                <button :class="{ on: by === 'country' }" data-testid="paste-by-country" @click="by = 'country'">{{ t('ad.paste.by_country') }}</button></div></div>
            <small class="muted">{{ t('ad.paste.changed_hint') }}</small>
            <div v-if="!rows.length" class="muted small">{{ t('ad.paste.none') }}</div>
            <table v-else class="pa-table" data-testid="paste-table">
              <thead><tr><th>{{ t(by === 'lang' ? 'ad.paste.c_key_lang' : 'ad.paste.c_key_country') }}</th><th>{{ t('ad.paste.c_n') }}</th><th>{{ t('ad.paste.c_saved') }}</th>
                <th v-for="c in cols" :key="c">{{ t('ad.paste.f.' + c) }}</th></tr></thead>
              <tbody><tr v-for="r in rows" :key="r.key" :data-key="r.key"><td>{{ rowName(r.key) }}</td><td>{{ r.n.toLocaleString() }}</td><td>{{ r.saved.toLocaleString() }}</td>
                <td v-for="c in cols" :key="c" :class="{ hot: high(r.changed[c], r.saved) }">{{ pct(r.changed[c], r.saved) }}</td></tr></tbody>
            </table>
          </div>
          <div class="card stack" data-testid="paste-cases">
            <div class="row between wrap"><h2 style="margin:0">{{ t('ad.paste.cases') }}</h2>
              <button v-if="cases.length" class="btn small" data-testid="paste-export" @click="exportCases">{{ t('ad.paste.export') }}</button></div>
            <div v-if="!cases.length" class="muted small">{{ t('ad.paste.no_cases') }}</div>
            <template v-else>
              <div class="small" data-testid="paste-cases-sum">{{ t('ad.paste.cases_sum', { n: cases.length, ok: right }) }}</div>
              <div v-for="c in cases" :key="c.id" class="pa-case" data-testid="paste-case">
                <div class="pa-text">{{ c.text }}</div>
                <div class="row between" style="gap:8px">
                  <span :class="c.wrong ? 'bad-t' : 'ok-t'" class="small">{{ c.wrong ? t('ad.paste.wrong', { w: c.wrong }) : '✓ ' + t('ad.paste.ok') }}</span>
                  <button class="btn link small" :disabled="busy" data-testid="paste-case-delete" @click="removeCase(c)">{{ t('ad.paste.delete') }}</button></div>
              </div>
            </template>
          </div>
        </div>

        <div class="card stack" data-testid="paste-reports">
          <h2 style="margin:0">{{ t('ad.paste.reports') }}</h2>
          <div v-if="!reports.length" class="muted small">{{ t('ad.paste.no_reports') }}</div>
          <div v-for="r in reports" :key="r.id" class="pa-rep" data-testid="paste-report">
            <div class="small muted">{{ when(r.at) }} · {{ t('ad.paste.customer', { p: r.customer }) }}<template v-if="r.city || r.store"> · {{ r.city || r.store }}</template>
              · {{ t('ad.paste.expires', { d: when(r.expires) }) }}</div>
            <div class="pa-orig"><template v-for="(p, i) in shown(r)" :key="i"><span v-if="!p.kind">{{ p.s }}</span><span v-else class="pa-sg" :class="['k-' + p.kind, { chk: p.unsure }]">{{ p.s }}</span></template></div>
            <div class="small">{{ r.final ? t('ad.paste.final') + finalLine(r) : t('ad.paste.no_final') }}</div>
            <div v-if="r.changed?.length" class="small muted">{{ t('ad.paste.changed_f', { f: fieldNames(r.changed) }) }}</div>
            <div class="row" style="gap:8px">
              <button class="btn small primary-line" :disabled="busy" data-testid="paste-to-case" @click="toCase(r)">{{ t('ad.paste.to_case') }}</button>
              <button class="btn small" :disabled="busy" data-testid="paste-report-delete" @click="removeReport(r)">{{ t('ad.paste.delete') }}</button></div>
            <form v-if="draft && draft.from === r.id" class="stack pa-draft" style="gap:6px" data-testid="paste-draft" @submit.prevent="addCase">
              <b>{{ t('ad.paste.case_title') }}</b>
              <small class="muted">{{ t('ad.paste.case_hint') }}</small>
              <label class="stack" style="gap:2px"><small>{{ t('ad.paste.case_text') }}</small><textarea v-model="draft.text" rows="4" data-testid="paste-draft-text"></textarea></label>
              <div class="pa-want">
                <label><small>{{ t('ad.paste.case_country') }}</small><input v-model.trim="draft.country" maxlength="2" /></label>
                <label><small>{{ t('ad.paste.f.name') }}</small><input v-model="draft.want.name" data-testid="paste-draft-name" /></label>
                <label><small>{{ t('ad.paste.w.phone') }}</small><input v-model.trim="draft.want.phone" /></label>
                <label><small>{{ t('ad.paste.w.alt') }}</small><input v-model="draft.alt" /></label>
                <label class="wide"><small>{{ t('ad.paste.w.address') }}</small><input v-model="draft.want.address" /></label>
                <label><small>{{ t('ad.paste.f.unit') }}</small><input v-model="draft.want.unit" /></label>
                <label><small>{{ t('ad.paste.f.note') }}</small><input v-model="draft.want.note" /></label>
              </div>
              <div class="row" style="gap:8px"><button class="btn primary small" :disabled="busy" data-testid="paste-draft-save">{{ t('ad.paste.to_case') }}</button>
                <button type="button" class="btn small" @click="draft = null">{{ t('ad.paste.cancel') }}</button></div>
            </form>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.pa-nums { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 10px; }
.pa-nums .card { display: grid; gap: 4px; padding: 12px 14px; align-content: start; }
.pa-nums small, .pa-nums span { color: var(--muted); font-size: 12px; }
.pa-nums b { font-size: 24px; }
.pa-found { font-size: 13px; padding: 10px 14px; }
.pa-grid { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); gap: 12px; align-items: start; }
@media (max-width: 1000px) { .pa-grid { grid-template-columns: 1fr; } }
.pa-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.pa-table th { text-align: start; color: var(--muted); font-weight: 500; padding: 6px 8px; border-bottom: 1px solid var(--line); }
.pa-table td { padding: 8px; border-bottom: 1px solid var(--line); }
.pa-table td.hot { color: #b42318; font-weight: 600; }
.pa-rep, .pa-case { border-top: 1px solid var(--line); padding-top: 10px; display: grid; gap: 6px; }
.pa-orig { border: 1px solid #ecdcc2; border-radius: 10px; padding: 8px 10px; line-height: 1.9; white-space: pre-wrap; word-break: break-word; font-size: 14px; }
.pa-text { white-space: pre-wrap; word-break: break-word; font-size: 13px; }
.pa-sg { border-radius: 4px; padding: 1px 2px; }
.pa-sg.k-name { background: #e3ecff; color: #1d4ed8; }
.pa-sg.k-phone, .pa-sg.k-alt { background: #e6f2ea; color: #2f7d4f; }
.pa-sg.k-address, .pa-sg.k-point { background: #fde4df; color: #8f2318; }
.pa-sg.k-unit { background: #fbecc6; color: #8a5a00; font-weight: 600; }
.pa-sg.k-note { background: #efe7dc; color: #6b5b4f; }
.pa-sg.k-unused { color: #8a7b6d; border-bottom: 1.5px dashed #b9a99a; border-radius: 0; }
.pa-sg.k-none { color: #b5aba0; text-decoration: line-through; }
.pa-sg.chk { box-shadow: inset 0 0 0 1.5px #e0a52b; }
label.stack { display: grid; }
label.stack > * + * { margin-top: 0; }
.pa-draft { display: grid; gap: 6px; background: #faf7f2; border-radius: 10px; padding: 10px; }
.pa-draft > * + * { margin-top: 0; }
.pa-want { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 8px; }
.pa-want label { display: grid; gap: 2px; }
.pa-want .wide { grid-column: 1 / -1; }
.bad-t { color: #b42318; } .ok-t { color: #2f7d4f; }
.btn.primary-line { color: #8f2318; border-color: #8f2318; }
</style>
