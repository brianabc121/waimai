<script setup lang="ts">
// 设置下发 (docs/CHAIN_DESIGN.md §13, §24.20, §24.21): the head office's template of
// store settings, each locked, suggested or left to the stores, with what
// the stores have now; the preview of a hand-down (what changes at each
// store, the suggestions a store changed kept unless put back), the hand-down
// and its records. The 进阶功能 are settings too (f.<feature>: on or off,
// docs/MERCHANT_FEATURES_DESIGN.md §10): a panel of their own, as the
// store's page groups them.
import { computed, onMounted, ref, watch } from 'vue'
import { ApiError, del, get, post, put } from '../../api'
import { t, toMajor, toMinor } from '../../i18n'
import { currentHQ } from '../../session'
import { hqErr } from '../../hqMenu'
import { mark, markColor } from '../../hq'
import { channelName } from '../../checkout'
import { SETTING_GROUPS, THEME_KEYS, fmtSetting, settingFeature, themeChannel } from '../../hqSettings'
import { FEATURE_GROUPS } from '../../features'
import { blockText, featureName } from '../features/featureStrings'
import { themeShot } from '../themes/catalog'
import type { ThemeLook } from '../../types'
import type { HQAssistFAQ, HQAssistFAQs, HQSettingLine, HQSettingRecord, HQSettings, HQSettingsPlan, SettingKey, SettingMode, SettingValue } from '../../hqSettings'
import '../../hqSettings'
import '../../assist' // the assistant's 立即接待 / 没人回复时接待 / 只在打烊时接待

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const data = ref<HQSettings | null>(null)
const error = ref(''), notice = ref('')
const busy = ref(false)

// the form: a row a setting, its value as the inputs hold it
interface FormRow {
  key: SettingKey; mode: SettingMode
  pct: number; inclusive: boolean; amount: number; minutes: number; open: string; close: string
  cash: boolean; card: boolean; off: number[]; on: boolean; when: 'instant' | 'idle' | 'closed'
  look: ThemeLook | null
}
const form = ref<FormRow[]>([])
function toForm(key: SettingKey, mode: SettingMode, v: SettingValue): FormRow {
  return { key, mode, pct: (v.rate_bp ?? 0) / 100, inclusive: !!v.inclusive, amount: toMajor(v.amount ?? 0), minutes: v.minutes ?? 0,
    open: v.open ?? '00:00', close: v.close ?? '00:00', cash: v.cash !== false, card: v.card !== false, off: [...(v.off ?? [])],
    on: v.on !== false, when: v.when ?? 'instant', look: v.look ?? null }
}
function toValue(r: FormRow): SettingValue {
  if (settingFeature(r.key)) return { on: r.on }
  switch (r.key) {
    case 'tax': return { rate_bp: Math.round(r.pct * 100), inclusive: r.inclusive }
    case 'service': return { rate_bp: Math.round(r.pct * 100) }
    case 'packaging': case 'min_order': return { amount: toMinor(r.amount) }
    case 'hours': return { open: r.open, close: r.close }
    case 'pay': return { cash: r.cash, card: r.card, off: r.off }
    case 'assist': return { on: r.on, when: r.when }
    case 'theme_delivery': case 'theme_qr': case 'theme_ipad': return r.look ? { look: r.look } : {}
    default: return { minutes: r.minutes }
  }
}
async function load() {
  error.value = ''
  try {
    const d = await get<HQSettings>(`${base.value}/settings`)
    data.value = d
    form.value = d.rows.map(r => toForm(r.key, r.mode, r.value))
    stored.value = JSON.stringify(rows())
  } catch (e) { error.value = hqErr(e) }
}
// the template as the form has it, and as it was read: unsaved when they differ
const rows = () => form.value.map(r => ({ key: r.key, mode: r.mode, value: r.mode ? toValue(r) : {} }))
const stored = ref('')
onMounted(load)

const cur = computed(() => data.value?.currency ?? 'PHP')
const row = (k: SettingKey) => form.value.find(r => r.key === k)!
const spread = (k: SettingKey) => data.value?.rows.find(r => r.key === k)?.stores ?? []
const nameOf = (id: number) => data.value?.stores.find(s => s.branch_id === id)?.name ?? `#${id}`
const fmt = (k: SettingKey, v: SettingValue | null | undefined) => fmtSetting(k, v, cur.value, data.value?.channels ?? [])
// a setting's name, a feature's as on the 进阶功能 page
const nameOfKey = (k: SettingKey) => settingFeature(k) ? featureName(settingFeature(k)) : t('ls.st.k.' + k)
// why a hand-down skipped a store: what is in use there, the features that need it
function whyOf(l: HQSettingLine): string {
  const c = l.check
  const b = c?.blocks.find(x => !x.notice)
  if (l.why === 'in_use' && b) return blockText(b)
  if (l.why === 'needed' && c?.needed_by.length) return t('ls.st.why.needed', { names: c.needed_by.map(featureName).join('、') })
  return l.why ? t('ls.st.why.' + l.why) : ''
}

// ---- 进阶功能 ----
// the features some store of the head office has, or the template hands
// down, by the groups of the store's page; those left to the stores folded
const featureRows = computed(() => form.value.filter(r => settingFeature(r.key) && (r.mode || spread(r.key).length)))
const groupOf = (k: SettingKey) => data.value?.rows.find(r => r.key === k)?.group ?? ''
const featuresOpen = ref(false)
const featureGroups = computed(() => FEATURE_GROUPS.map(g => ({ id: g,
  rows: featureRows.value.filter(r => groupOf(r.key) === g && (featuresOpen.value || r.mode)) })).filter(g => g.rows.length))
const featuresLeft = computed(() => featureRows.value.filter(r => !r.mode).length)
// 打开 / 关闭 / 各店自己定, and the lock of one turned on or off
const tmplOf = (r: FormRow) => r.mode ? (r.on ? 'on' : 'off') : ''
function setTmpl(r: FormRow, v: string) {
  if (!v) { r.mode = ''; return }
  r.on = v === 'on'
  if (!r.mode) r.mode = 'suggest'
}
const onAt = (k: SettingKey) => spread(k).filter(s => s.value.on).reduce((n, s) => n + s.branches.length, 0)
const hasAt = (k: SettingKey) => spread(k).reduce((n, s) => n + s.branches.length, 0)
const skippedOf = (k: SettingKey) => data.value?.rows.find(r => r.key === k)?.skipped ?? []
// a template the server refuses for its features, said by their names
function featureErr(e: unknown): string {
  if (e instanceof ApiError && e.code === 'VALIDATION' && e.details?.needs) {
    const needs = String(e.details.needs)
    if (themeChannel(needs as SettingKey)) return t('ls.sf.decor')
    return t('ls.sf.needs', { a: nameOfKey(String(e.details.key) as SettingKey), b: nameOfKey(needs as SettingKey) })
  }
  return hqErr(e, cur.value)
}
// the minutes each may take (as the store's settings page)
const MIN_RANGE: Partial<Record<SettingKey, [number, number]>> = { accept: [1, 120], addon: [1, 60], prep: [5, 240], cook_target: [5, 90], kitchen_slow: [1, 120] }
const WHEN = ['instant', 'idle', 'closed'] as const
const modes = (k: SettingKey): SettingMode[] => k === 'hours' ? ['', 'suggest'] : ['', 'suggest', 'lock']
function toggleOff(r: FormRow, id: number) { r.off = r.off.includes(id) ? r.off.filter(x => x !== id) : [...r.off, id] }
// a look to hand down: the head office's (as saved), or one a store has now
// (its picks left out by the server), "as this store has it"
const lookKey = (l: ThemeLook | null | undefined) => l ? JSON.stringify(l) : ''
function lookChoices(k: SettingKey) {
  const out: { look: ThemeLook; label: string }[] = []
  const saved = data.value?.rows.find(r => r.key === k)
  const stores = spread(k).filter(s => s.value.look)
  if (saved?.mode && saved.value.look && !stores.some(s => lookKey(s.value.look) === lookKey(saved.value.look)))
    out.push({ look: saved.value.look, label: t('ls.st.v.theme_hq', { look: fmt(k, saved.value) }) })
  for (const s of stores) out.push({ look: s.value.look!, label: t('ls.st.v.theme_as', { names: s.branches.map(nameOf).join('、'), look: fmt(k, s.value) }) })
  return out
}
const lookAt = (k: SettingKey) => lookChoices(k).findIndex(c => lookKey(c.look) === lookKey(row(k).look))
function pickLook(k: SettingKey, i: number) { row(k).look = lookChoices(k)[i]?.look ?? null }

// A page's look set to 建议 or 锁定 with no look picked: said here, by the
// row's name. Sent, the server refused it in its own English ("pick the look
// to hand down") without saying which of the three rows (review 21f1e0c
// F06+F07a+F07b-21).
function lookMissing(): string {
  const r = form.value.find(x => (THEME_KEYS as readonly string[]).includes(x.key) && x.mode && !x.look)
  return r ? t('ls.st.theme_pick', { row: t('ls.st.k.' + r.key) }) : ''
}
async function save() {
  const miss = lookMissing()
  if (miss) { error.value = miss; notice.value = ''; return }
  busy.value = true; error.value = ''; notice.value = ''
  try {
    await put(`${base.value}/settings`, { rows: rows() })
    notice.value = t('ls.st.saved')
    await load()
  } catch (e) { error.value = featureErr(e) } finally { busy.value = false }
}

// the preview, then the hand-down
const plan = ref<HQSettingsPlan | null>(null)
const override = ref(false)
// The preview, and the hand-down after it, are of the template as saved: what
// is on screen and not saved yet is saved first, as the brand catalogue's
// preview does (review 5b80f72 F06-3: a tax changed to 10% and not saved was
// previewed and handed down as the old 12%, and the change was lost).
async function preview() {
  error.value = ''; notice.value = ''
  const miss = JSON.stringify(rows()) !== stored.value ? lookMissing() : ''
  if (miss) { plan.value = null; error.value = miss; return }
  try {
    if (JSON.stringify(rows()) !== stored.value) {
      await put(`${base.value}/settings`, { rows: rows() })
      // read again: the page says "changed and not handed down yet" from here on
      await load()
    }
    plan.value = await get<HQSettingsPlan>(`${base.value}/settings/preview${override.value ? '?override=1' : ''}`)
  } catch (e) { plan.value = null; error.value = featureErr(e) }
}
// changed after a preview: that preview was of the template before, and is put away
watch(form, () => { if (plan.value && JSON.stringify(rows()) !== stored.value) plan.value = null }, { deep: true })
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
// the head office's questions for every store's assistant: live once saved (§24.21)
const faqs = ref<HQAssistFAQs | null>(null)
const faqForm = ref<HQAssistFAQ | null>(null)
const faqError = ref(''), faqNote = ref('')
async function loadFAQs() {
  try { faqs.value = await get<HQAssistFAQs>(`${base.value}/assist-faqs`) } catch (e) { faqError.value = hqErr(e) }
}
onMounted(loadFAQs)
async function saveFAQ() {
  const f = faqForm.value
  if (!f) return
  busy.value = true; faqError.value = ''; faqNote.value = ''
  try {
    const body = { question: f.question, answer: f.answer }
    if (f.id) await put(`${base.value}/assist-faqs/${f.id}`, body)
    else await post(`${base.value}/assist-faqs`, body)
    faqForm.value = null
    faqNote.value = t('ls.af.saved')
    await loadFAQs()
  } catch (e) { faqError.value = hqErr(e) } finally { busy.value = false }
}
async function delFAQ(id: number) {
  if (!confirm(t('ls.af.del_confirm'))) return
  busy.value = true; faqError.value = ''; faqNote.value = ''
  try { await del(`${base.value}/assist-faqs/${id}`); await loadFAQs() } catch (e) { faqError.value = hqErr(e) } finally { busy.value = false }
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
        <p v-if="g.id === 'theme'" class="muted small st-pad">{{ t('ls.st.theme_how') }}</p>
        <div class="ox-scroll">
          <table class="data st-table">
            <thead><tr><th>{{ t('ls.st.c.setting') }}</th><th>{{ t('ls.st.c.mode') }}</th><th>{{ t('ls.st.c.value') }}</th><th>{{ t('ls.st.c.now') }}</th></tr></thead>
            <tbody>
              <tr v-for="k in g.keys" :key="k" :data-key="k" data-testid="hq-st-row">
                <td :data-label="t('ls.st.c.setting')"><b>{{ t('ls.st.k.' + k) }}</b>
                  <div v-if="k === 'hours'" class="muted small">{{ t('ls.st.hours_hint') }}</div>
                  <div v-if="k === 'assist'" class="muted small">{{ t('ls.st.assist_hint') }}</div>
                  <div v-if="themeChannel(k)" class="muted small">{{ t('ls.st.theme_hint') }}</div></td>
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
                    <div v-else-if="k === 'assist'" class="st-pay">
                      <label class="check"><input v-model="row(k).on" type="checkbox" data-f="on" />{{ t('ls.st.v.on') }}</label>
                      <select v-model="row(k).when" :disabled="!row(k).on" data-f="when">
                        <option v-for="w in WHEN" :key="w" :value="w">{{ t('ast.s.mode_' + w) }}</option>
                      </select>
                    </div>
                    <div v-else-if="themeChannel(k)" class="st-look">
                      <img v-if="row(k).look && themeShot(row(k).look!.theme)" :src="themeShot(row(k).look!.theme)" alt="" class="st-shot" :class="themeChannel(k)" />
                      <select :value="lookAt(k)" data-f="look" @change="pickLook(k, Number(($event.target as HTMLSelectElement).value))">
                        <option v-if="lookAt(k) < 0" :value="-1" disabled>—</option>
                        <option v-for="(c, i) in lookChoices(k)" :key="i" :value="i">{{ c.label }}</option>
                      </select>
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

      <section v-if="featureRows.length" class="ox-panel flush" data-group="features" data-testid="hq-sf">
        <h2 class="st-h">{{ t('ls.sf.title') }}</h2>
        <p class="muted small st-pad">{{ t('ls.sf.sub') }}</p>
        <div class="ox-scroll">
          <table class="data st-table sf-table">
            <thead><tr><th>{{ t('ls.sf.c.feature') }}</th><th>{{ t('ls.sf.c.tmpl') }}</th><th>{{ t('ls.sf.c.lock') }}</th><th>{{ t('ls.sf.c.now') }}</th></tr></thead>
            <tbody v-for="g in featureGroups" :key="g.id">
              <tr class="sf-g"><td colspan="4">{{ t('gj.g.' + g.id) }}</td></tr>
              <tr v-for="r in g.rows" :key="r.key" :data-key="r.key" :data-mode="r.mode || 'none'" data-testid="hq-sf-row">
                <td :data-label="t('ls.sf.c.feature')"><b>{{ nameOfKey(r.key) }}</b></td>
                <td :data-label="t('ls.sf.c.tmpl')">
                  <select :value="tmplOf(r)" :disabled="!data.can_edit" data-f="tmpl" @change="setTmpl(r, ($event.target as HTMLSelectElement).value)">
                    <option value="">{{ t('ls.sf.stores') }}</option>
                    <option value="on">{{ t('ls.sf.on') }}</option>
                    <option value="off">{{ t('ls.sf.off') }}</option>
                  </select>
                </td>
                <td :data-label="t('ls.sf.c.lock')">
                  <label class="check sf-lock" :class="{ on: r.mode === 'lock' }" :title="t('ls.sf.lock')">
                    <input type="checkbox" :checked="r.mode === 'lock'" :disabled="!data.can_edit || !r.mode" data-f="lock"
                      @change="r.mode = ($event.target as HTMLInputElement).checked ? 'lock' : 'suggest'" />🔒</label>
                </td>
                <td :data-label="t('ls.sf.c.now')" class="small" data-testid="hq-sf-now">
                  <span>{{ t('ls.sf.now', { n: onAt(r.key), m: hasAt(r.key) }) }}</span>
                  <span v-for="l in skippedOf(r.key)" :key="l.branch_id" class="ox-tag warn sf-skip" data-testid="hq-sf-skipped"
                    :data-store="l.branch_id">{{ t('ls.sf.skipped', { name: l.name, why: whyOf(l) }) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="row between st-pad sf-foot">
          <span class="muted small">{{ t('ls.sf.new_store') }}</span>
          <button v-if="featuresLeft || featuresOpen" type="button" class="btn link small" data-testid="hq-sf-more" @click="featuresOpen = !featuresOpen">
            {{ featuresOpen ? t('ls.sf.hide') : t('ls.sf.more', { n: featuresLeft }) + ' · ' + t('ls.sf.show') }}</button>
        </div>
      </section>

      <section class="ox-panel flush" data-testid="hq-af">
        <div class="row between st-h"><h2 class="st-h0">{{ t('ls.af.title') }}</h2>
          <span v-if="faqs" class="muted small" data-testid="hq-af-count">{{ t('ls.af.count', { n: faqs.faqs.length, max: faqs.max }) }}</span></div>
        <p class="muted small st-pad">{{ t('ls.af.sub') }}</p>
        <div v-if="faqError" class="banner bad st-pad" data-testid="hq-af-error">{{ faqError }}</div>
        <div v-if="faqNote" class="banner ok st-pad" data-testid="hq-af-note">{{ faqNote }}</div>
        <div class="st-faqs">
          <p v-if="faqs && !faqs.faqs.length && !faqForm" class="ox-empty">{{ t('ls.af.none') }}</p>
          <div v-for="f in faqs?.faqs ?? []" :key="f.id" class="st-faq" data-testid="hq-af-item" :data-id="f.id">
            <template v-if="faqForm?.id === f.id">
              <form class="st-faq-form" data-testid="hq-af-form" @submit.prevent="saveFAQ">
                <input v-model="faqForm.question" maxlength="200" :placeholder="t('ls.af.q')" data-testid="hq-af-q" />
                <textarea v-model="faqForm.answer" rows="2" maxlength="1000" :placeholder="t('ls.af.a')" data-testid="hq-af-a"></textarea>
                <div class="row" style="gap:8px"><button class="btn primary small" :disabled="busy || !faqForm.question.trim() || !faqForm.answer.trim()" data-testid="hq-af-save">{{ t('save') }}</button>
                  <button type="button" class="btn small" @click="faqForm = null">{{ t('cancel') }}</button></div>
              </form>
            </template>
            <template v-else>
              <div class="st-faq-q">{{ f.question }}</div>
              <div class="st-faq-a">{{ f.answer }}</div>
              <div v-if="faqs?.can_edit" class="row" style="gap:4px">
                <button class="btn link small" data-testid="hq-af-edit" @click="faqForm = { ...f }">{{ t('ls.af.edit') }}</button>
                <button class="btn link small danger" data-testid="hq-af-del" @click="delFAQ(f.id)">{{ t('ls.af.del') }}</button>
              </div>
            </template>
          </div>
          <form v-if="faqForm && !faqForm.id" class="st-faq-form" data-testid="hq-af-form" @submit.prevent="saveFAQ">
            <input v-model="faqForm.question" maxlength="200" :placeholder="t('ls.af.q')" data-testid="hq-af-q" />
            <textarea v-model="faqForm.answer" rows="2" maxlength="1000" :placeholder="t('ls.af.a')" data-testid="hq-af-a"></textarea>
            <div class="row" style="gap:8px"><button class="btn primary small" :disabled="busy || !faqForm.question.trim() || !faqForm.answer.trim()" data-testid="hq-af-save">{{ t('save') }}</button>
              <button type="button" class="btn small" @click="faqForm = null">{{ t('cancel') }}</button></div>
          </form>
          <button v-else-if="faqs?.can_edit && !faqForm && faqs.faqs.length < faqs.max" class="btn small" data-testid="hq-af-add"
            @click="faqForm = { id: 0, question: '', answer: '', sort: 0 }">+ {{ t('ls.af.add') }}</button>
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
                  <td>{{ nameOfKey(l.key) }} <span v-if="l.mode === 'lock'" class="ox-tag">{{ t('ls.st.m.lock') }}</span></td>
                  <td>{{ fmt(l.key, l.before) }}</td>
                  <td>{{ fmt(l.key, l.after) }}</td>
                  <td><span class="ox-tag" :class="{ ok: l.action === 'set', warn: l.action === 'kept' || l.action === 'skipped' }">{{ t('ls.st.a.' + l.action) }}</span>
                    <small v-if="l.why" class="muted" data-testid="hq-st-why"> {{ whyOf(l) }}</small></td>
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
.banner.st-pad { margin: 0 16px 10px; padding: 8px 12px; }
.st-h0 { margin: 0; font-size: 16px; }
.st-faqs { display: grid; gap: 10px; padding: 0 16px 16px; }
.st-faq { border: 1px solid #eee3d3; border-radius: 10px; padding: 10px 12px; display: grid; gap: 4px; }
.st-faq-q { font-weight: 600; }
.st-faq-a { color: #4a3a2e; white-space: pre-wrap; }
.st-faq-form { display: grid; gap: 8px; }
.st-faq-form textarea { resize: vertical; }
.st-table td { vertical-align: top; }
.st-table td.off .st-val { opacity: .45; }
.st-val { border: 0; margin: 0; padding: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 6px 12px; min-width: 0; }
.st-val input[type=number] { width: 90px; }
.st-val .inl { display: inline-flex; align-items: center; gap: 6px; }
.st-look { display: flex; align-items: center; gap: 10px; min-width: 0; }
.st-look select { max-width: 100%; min-width: 0; }
.st-shot { width: 36px; height: 72px; object-fit: cover; object-position: top; border-radius: 6px; border: 2px solid #1f2328; flex: none; }
.st-shot.ipad { width: 72px; height: 48px; }
.st-pay { display: flex; flex-wrap: wrap; gap: 6px 14px; align-items: center; }
.seg { display: inline-flex; border: 1px solid #e3d6c4; border-radius: 8px; overflow: hidden; }
.seg button { border: 0; background: #fff; padding: 5px 10px; font-size: 13px; cursor: pointer; color: #6b5444; white-space: nowrap; }
.seg button + button { border-left: 1px solid #e3d6c4; }
.seg button.on { background: #f6ead6; color: #2f1810; font-weight: 600; }
.seg button.on.lock { background: #8b1e1e; color: #fff; }
.seg button:disabled { cursor: default; }
.st-drawer { width: min(720px, 100vw); }
.sf-g td { background: #fbf6ee; color: #6b5444; font-size: 12px; font-weight: 600; padding: 6px 16px; }
.sf-lock { display: inline-flex; align-items: center; gap: 4px; opacity: .55; }
.sf-lock.on { opacity: 1; }
.sf-skip { margin-inline-start: 6px; white-space: normal; }
.sf-foot { align-items: center; gap: 8px; padding-top: 8px; padding-bottom: 12px; }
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
