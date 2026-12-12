<script setup lang="ts">
// 设置下发 (docs/CHAIN_DESIGN.md §13, §24.20): the head office's template of
// store settings, each locked, suggested or left to the stores, with what
// the stores have now; the preview of a hand-down (what changes at each
// store, the suggestions a store changed kept unless put back), the hand-down
// and its records.
import { computed, onMounted, ref } from 'vue'
import { get, post, put } from '../../api'
import { t, toMajor, toMinor } from '../../i18n'
import { currentHQ } from '../../session'
import { hqErr } from '../../hqMenu'
import { mark, markColor } from '../../hq'
import { channelName } from '../../checkout'
import { SETTING_GROUPS, fmtSetting } from '../../hqSettings'
import type { HQSettingLine, HQSettingRecord, HQSettings, HQSettingsPlan, SettingKey, SettingMode, SettingValue } from '../../hqSettings'
import '../../hqSettings'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const data = ref<HQSettings | null>(null)
const error = ref(''), notice = ref('')
const busy = ref(false)

// the form: a row a setting, its value as the inputs hold it
interface FormRow {
  key: SettingKey; mode: SettingMode
  pct: number; inclusive: boolean; amount: number; minutes: number; open: string; close: string
  cash: boolean; card: boolean; off: number[]
}
const form = ref<FormRow[]>([])
function toForm(key: SettingKey, mode: SettingMode, v: SettingValue): FormRow {
  return { key, mode, pct: (v.rate_bp ?? 0) / 100, inclusive: !!v.inclusive, amount: toMajor(v.amount ?? 0), minutes: v.minutes ?? 0,
    open: v.open ?? '00:00', close: v.close ?? '00:00', cash: v.cash !== false, card: v.card !== false, off: [...(v.off ?? [])] }
}
function toValue(r: FormRow): SettingValue {
  switch (r.key) {
    case 'tax': return { rate_bp: Math.round(r.pct * 100), inclusive: r.inclusive }
    case 'service': return { rate_bp: Math.round(r.pct * 100) }
    case 'packaging': case 'min_order': return { amount: toMinor(r.amount) }
    case 'hours': return { open: r.open, close: r.close }
    case 'pay': return { cash: r.cash, card: r.card, off: r.off }
    default: return { minutes: r.minutes }
  }
}
async function load() {
  error.value = ''
  try {
    const d = await get<HQSettings>(`${base.value}/settings`)
    data.value = d
    form.value = d.rows.map(r => toForm(r.key, r.mode, r.value))
  } catch (e) { error.value = hqErr(e) }
}
onMounted(load)

const cur = computed(() => data.value?.currency ?? 'PHP')
const row = (k: SettingKey) => form.value.find(r => r.key === k)!
const spread = (k: SettingKey) => data.value?.rows.find(r => r.key === k)?.stores ?? []
const nameOf = (id: number) => data.value?.stores.find(s => s.branch_id === id)?.name ?? `#${id}`
const fmt = (k: SettingKey, v: SettingValue | null | undefined) => fmtSetting(k, v, cur.value, data.value?.channels ?? [])
// the minutes each may take (as the store's settings page)
const MIN_RANGE: Partial<Record<SettingKey, [number, number]>> = { accept: [1, 120], addon: [1, 60], prep: [5, 240], cook_target: [5, 90], kitchen_slow: [1, 120] }
const modes = (k: SettingKey): SettingMode[] => k === 'hours' ? ['', 'suggest'] : ['', 'suggest', 'lock']
function toggleOff(r: FormRow, id: number) { r.off = r.off.includes(id) ? r.off.filter(x => x !== id) : [...r.off, id] }

async function save() {
  busy.value = true; error.value = ''; notice.value = ''
  try {
    await put(`${base.value}/settings`, { rows: form.value.map(r => ({ key: r.key, mode: r.mode, value: r.mode ? toValue(r) : {} })) })
    notice.value = t('ls.st.saved')
    await load()
  } catch (e) { error.value = hqErr(e, cur.value) } finally { busy.value = false }
}

// the preview, then the hand-down
const plan = ref<HQSettingsPlan | null>(null)
const override = ref(false)
async function preview() {
  error.value = ''; notice.value = ''
  try { plan.value = await get<HQSettingsPlan>(`${base.value}/settings/preview${override.value ? '?override=1' : ''}`) } catch (e) { error.value = hqErr(e) }
}
async function publish() {
  busy.value = true; error.value = ''
  try {
    const p = await post<HQSettingsPlan>(`${base.value}/settings/publish`, { override: override.value })
    notice.value = t('ls.st.done', { stores: p.stores, changed: p.changed })
    plan.value = null
    await load()
  } catch (e) { error.value = hqErr(e) } finally { busy.value = false }
}
// a plan's lines store by store
function byStore(lines: HQSettingLine[]) {
  const out: { id: number; name: string; lines: HQSettingLine[] }[] = []
  for (const l of lines) {
    let s = out.find(x => x.id === l.branch_id)
    if (!s) out.push(s = { id: l.branch_id, name: l.name, lines: [] })
    s.lines.push(l)
  }
  return out
}
const record = ref<HQSettingRecord | null>(null)
async function view(id: number) {
  try { record.value = await get<HQSettingRecord>(`${base.value}/settings/publishes/${id}`) } catch (e) { error.value = hqErr(e) }
}
const dateTime = (iso: string) => new Date(iso).toLocaleString(undefined, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
const away = computed(() => (data.value?.stores ?? []).filter(s => !s.in))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-settings">
    <div class="ox-head">
      <div><h1>{{ t('ls.st.title') }}</h1><p class="ox-sub">{{ t('ls.st.sub', { cur }) }}</p></div>
      <div v-if="data?.can_edit" class="ox-acts">
        <button class="btn" data-testid="hq-st-preview" :disabled="busy" @click="preview">{{ t('ls.st.preview') }}</button>
        <button class="btn primary" data-testid="hq-st-save" :disabled="busy" @click="save">{{ t('ls.st.save') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="hq-st-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-st-notice">{{ notice }}</div>
    <div v-if="data?.unpublished" class="banner warn" data-testid="hq-st-unpublished">{{ t('ls.st.unpublished') }}</div>
    <p v-if="data && !data.can_edit" class="muted small">{{ t('ls.st.read_only') }}</p>
    <p v-if="away.length" class="muted small" data-testid="hq-st-away">{{ t('ls.st.away', { names: away.map(s => s.name).join('、') }) }}</p>

    <template v-if="data && form.length">
      <section v-for="g in SETTING_GROUPS" :key="g.id" class="ox-panel flush" :data-group="g.id">
        <h2 class="st-h">{{ t('ls.st.g.' + g.id) }}</h2>
        <div class="ox-scroll">
          <table class="data st-table">
            <thead><tr><th>{{ t('ls.st.c.setting') }}</th><th>{{ t('ls.st.c.mode') }}</th><th>{{ t('ls.st.c.value') }}</th><th>{{ t('ls.st.c.now') }}</th></tr></thead>
            <tbody>
              <tr v-for="k in g.keys" :key="k" :data-key="k" data-testid="hq-st-row">
                <td :data-label="t('ls.st.c.setting')"><b>{{ t('ls.st.k.' + k) }}</b>
                  <div v-if="k === 'hours'" class="muted small">{{ t('ls.st.hours_hint') }}</div></td>
                <td :data-label="t('ls.st.c.mode')">
                  <div class="seg" role="radiogroup">
                    <button v-for="m in modes(k)" :key="m" type="button" :class="{ on: row(k).mode === m, lock: m === 'lock' }" :data-mode="m || 'none'"
                      :disabled="!data.can_edit" @click="row(k).mode = m">{{ t('ls.st.m.' + (m || 'none')) }}</button>
                  </div>
                </td>
                <td :data-label="t('ls.st.c.value')" :class="{ off: !row(k).mode }">
                  <fieldset :disabled="!data.can_edit || !row(k).mode" class="st-val">
                    <template v-if="k === 'tax'">
                      <label class="inl"><input v-model.number="row(k).pct" type="number" min="0" max="50" step="0.01" data-f="pct" />%</label>
                      <label class="check"><input v-model="row(k).inclusive" type="checkbox" data-f="inclusive" />{{ t('ls.st.v.incl') }}</label>
                    </template>
                    <label v-else-if="k === 'service'" class="inl"><input v-model.number="row(k).pct" type="number" min="0" max="50" step="0.01" data-f="pct" />%</label>
                    <label v-else-if="k === 'packaging' || k === 'min_order'" class="inl">{{ cur }}
                      <input v-model.number="row(k).amount" type="number" min="0" step="0.01" data-f="amount" /></label>
                    <template v-else-if="k === 'hours'">
                      <input v-model="row(k).open" type="time" data-f="open" /> – <input v-model="row(k).close" type="time" data-f="close" />
                    </template>
                    <div v-else-if="k === 'pay'" class="st-pay">
                      <label class="check"><input v-model="row(k).cash" type="checkbox" data-f="cash" />{{ t('ls.st.v.cash') }}</label>
                      <label class="check"><input v-model="row(k).card" type="checkbox" data-f="card" />{{ t('ls.st.v.card') }}</label>
                      <span v-if="data.channels.length" class="muted small">{{ t('ls.st.online', { country: data.country }) }}</span>
                      <label v-for="c in data.channels" :key="c.id" class="check"><input type="checkbox" :checked="!row(k).off.includes(c.id)"
                        :data-channel="c.id" @change="toggleOff(row(k), c.id)" />{{ channelName(c) }}</label>
                    </div>
                    <label v-else class="inl"><input v-model.number="row(k).minutes" type="number" :min="MIN_RANGE[k]?.[0]" :max="MIN_RANGE[k]?.[1]" data-f="minutes" />{{ t('ls.st.v.min', { n: '' }).trim() }}</label>
                  </fieldset>
                </td>
                <td :data-label="t('ls.st.c.now')" class="small" data-testid="hq-st-now">
                  <div v-for="(s, i) in spread(k)" :key="i" :title="s.branches.map(nameOf).join('、')">
                    {{ fmt(k, s.value) }} <span class="muted">· {{ t('ls.st.stores_n', { n: s.branches.length }) }}</span></div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="ox-panel flush">
        <h2 class="st-h">{{ t('ls.st.records') }}</h2>
        <p class="muted small st-pad">{{ t('ls.st.new_store') }}</p>
        <div class="ox-scroll">
          <table class="data" data-testid="hq-st-records">
            <thead><tr><th>{{ t('ls.st.r.at') }}</th><th>{{ t('ls.st.r.to') }}</th><th class="num">{{ t('ls.st.r.changed') }}</th><th>{{ t('ls.st.r.by') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-if="!data.publishes.length"><td colspan="5" class="ox-empty">{{ t('ls.st.r.none') }}</td></tr>
              <tr v-for="p in data.publishes" :key="p.id" data-testid="hq-st-record">
                <td :data-label="t('ls.st.r.at')" class="nowrap small">{{ dateTime(p.at) }}</td>
                <td :data-label="t('ls.st.r.to')">{{ p.for_branch ? t('ls.st.r.new', { name: p.for_name }) : t('ls.st.r.all') }}
                  <span v-if="p.override" class="ox-tag">{{ t('ls.st.r.override') }}</span></td>
                <td :data-label="t('ls.st.r.changed')" class="num">{{ p.changed }}</td>
                <td :data-label="t('ls.st.r.by')">{{ p.by || '—' }}</td>
                <td><button class="btn link small" data-testid="hq-st-view" @click="view(p.id)">{{ t('ls.st.r.view') }}</button></td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>

    <!-- the preview, or a record: what each store's settings were and become -->
    <div v-if="plan || record" class="ckdesk-mask" data-testid="hq-st-drawer" @click.self="plan = null; record = null">
      <aside class="ckdesk hq-drawer st-drawer">
        <div class="row between ckdesk-h"><b>{{ plan ? t('ls.st.pv.title') : dateTime(record!.at) }}</b>
          <button class="btn link" :aria-label="t('close')" @click="plan = null; record = null">×</button></div>
        <div class="stack hq-form">
          <template v-if="plan">
            <label class="check"><input v-model="override" type="checkbox" data-testid="hq-st-override" @change="preview" />{{ t('ls.st.override') }}</label>
            <p class="small" data-testid="hq-st-sum">{{ plan.changed || plan.kept ? t('ls.st.pv.sum', { stores: plan.stores, changed: plan.changed, kept: plan.kept }) : t('ls.st.pv.nothing') }}</p>
          </template>
          <div v-for="s in byStore(plan ? plan.lines : record!.lines)" :key="s.id" class="st-store" :data-store="s.id" data-testid="hq-st-store">
            <div class="st-store-h"><span class="mk tiny" :style="{ background: markColor(s.id) }">{{ mark(s.name) }}</span> <b>{{ s.name }}</b></div>
            <table class="data small">
              <thead><tr><th>{{ t('ls.st.c.setting') }}</th><th>{{ t('ls.st.c.before') }}</th><th>{{ t('ls.st.c.after') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="l in s.lines" :key="l.key" :data-key="l.key" :data-action="l.action" data-testid="hq-st-line">
                  <td>{{ t('ls.st.k.' + l.key) }} <span v-if="l.mode === 'lock'" class="ox-tag">{{ t('ls.st.m.lock') }}</span></td>
                  <td>{{ fmt(l.key, l.before) }}</td>
                  <td>{{ fmt(l.key, l.after) }}</td>
                  <td><span class="ox-tag" :class="{ ok: l.action === 'set', warn: l.action === 'kept' || l.action === 'skipped' }">{{ t('ls.st.a.' + l.action) }}</span>
                    <small v-if="l.why" class="muted"> {{ t('ls.st.why.' + l.why) }}</small></td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-if="plan?.away.length" class="muted small">{{ t('ls.st.away', { names: plan.away.map(s => s.name).join('、') }) }}</p>
          <div v-if="plan" class="row between">
            <button class="btn" @click="plan = null">{{ t('cancel') }}</button>
            <button class="btn primary" data-testid="hq-st-publish" :disabled="busy" @click="publish">{{ t('ls.st.publish') }}</button>
          </div>
        </div>
      </aside>
    </div>
  </div>
  </div>
</template>

<style scoped>
.st-h { margin: 0; padding: 14px 16px 6px; font-size: 16px; }
.st-pad { margin: 0; padding: 0 16px 8px; }
.st-table td { vertical-align: top; }
.st-table td.off .st-val { opacity: .45; }
.st-val { border: 0; margin: 0; padding: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 6px 12px; min-width: 0; }
.st-val input[type=number] { width: 90px; }
.st-val .inl { display: inline-flex; align-items: center; gap: 6px; }
.st-pay { display: flex; flex-wrap: wrap; gap: 6px 14px; align-items: center; }
.seg { display: inline-flex; border: 1px solid #e3d6c4; border-radius: 8px; overflow: hidden; }
.seg button { border: 0; background: #fff; padding: 5px 10px; font-size: 13px; cursor: pointer; color: #6b5444; }
.seg button + button { border-left: 1px solid #e3d6c4; }
.seg button.on { background: #f6ead6; color: #2f1810; font-weight: 600; }
.seg button.on.lock { background: #8b1e1e; color: #fff; }
.seg button:disabled { cursor: default; }
.st-drawer { width: min(720px, 100vw); }
.st-store { display: grid; gap: 6px; }
.st-store-h { display: flex; align-items: center; gap: 6px; }
.mk.tiny { display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: 6px; color: #fff; font-size: 11px; vertical-align: middle; }
@media (max-width: 720px) {
  .st-table thead { display: none; }
  .st-table tr { display: grid; gap: 6px; padding: 10px 12px; border-bottom: 1px solid #eee3d3; }
  .st-table td { display: grid; gap: 2px; border: 0; padding: 0; }
  .st-table td::before { content: attr(data-label); color: var(--muted); font-size: 12px; }
}
</style>
