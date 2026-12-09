<script setup lang="ts">
// The platform's training page (docs/TRAINING_DESIGN.md §15, 效果图 11): the
// templates merchants copy into their libraries, the space merchants' files
// take (and more space for one), videos and documents waiting to be turned,
// and the switch of the writing help (§14). The platform never reads what a
// merchant's manuals say.
import { computed, onMounted, reactive, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { countryName } from '../../coupons'
import { sizeText } from '../../training'
import { fmtDate } from './util'
import type { AdminTemplate, AdminTemplateStep, Space, SpaceRow, TrainingAISettings } from './trainingAdminStrings'
import './trainingAdminStrings'

const templates = ref<AdminTemplate[]>([])
const space = ref<Space | null>(null)
const ai = ref<TrainingAISettings | null>(null)
const error = ref(''), done = ref(''), busy = ref(false)
async function load() {
  try {
    const [tp, sp, st] = await Promise.all([get<{ templates: AdminTemplate[] }>('/admin/training/templates'), get<Space>('/admin/training/space'),
      get<TrainingAISettings>('/admin/training/settings')])
    templates.value = tp.templates; space.value = sp; ai.value = st
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
async function run(fn: () => Promise<unknown>, ok = '') {
  busy.value = true; error.value = ''; done.value = ''
  try { await fn(); done.value = ok; await load(); return true } catch (e) { error.value = (e as Error).message; return false } finally { busy.value = false }
}
const countries = (cs: string[]) => cs.length ? cs.map(c => countryName(c, c)).join(' · ') : t('ad.trn.all_countries')

// ---- a template: words only, written in Chinese
interface Form { id: number; title: string; icon: string; summary: string; countries: string; status: 'draft' | 'published'; sort: number
  steps: { title: string; body: string; points: string; timer: number }[] }
const form = ref<Form | null>(null)
const blankStep = () => ({ title: '', body: '', points: '', timer: 0 })
function open(x: AdminTemplate | null) {
  form.value = x ? { id: x.id, title: x.title, icon: x.icon, summary: x.summary, countries: x.countries.join(', '), status: x.status, sort: x.sort,
    steps: x.steps.map((s: AdminTemplateStep) => ({ title: s.title, body: s.body ?? '', points: (s.points ?? []).join('\n'), timer: s.timer ?? 0 })) }
    : { id: 0, title: '', icon: '', summary: '', countries: '', status: 'draft', sort: (templates.value[templates.value.length - 1]?.sort ?? 0) + 1, steps: [blankStep()] }
  error.value = ''; done.value = ''
}
function moveStep(i: number, to: number) {
  const s = form.value!.steps
  if (to < 0 || to >= s.length) return
  const [x] = s.splice(i, 1); s.splice(to, 0, x)
}
async function save() {
  const f = form.value!
  const body = { title: f.title, icon: f.icon, summary: f.summary, status: f.status, sort: f.sort,
    countries: f.countries.split(/[,，\s]+/).map(c => c.trim()).filter(Boolean),
    steps: f.steps.map(s => ({ title: s.title, body: s.body, points: s.points.split('\n').map(p => p.trim()).filter(Boolean), timer: s.timer || 0 })) }
  if (await run(() => f.id ? put(`/admin/training/templates/${f.id}`, body) : post('/admin/training/templates', body), t('ad.trn.saved'))) form.value = null
}
async function remove() {
  const f = form.value!
  if (!confirm(t('ad.trn.delete_ask', { name: f.title }))) return
  if (await run(() => del(`/admin/training/templates/${f.id}`))) form.value = null
}

// ---- space: more for a merchant is a number, not a sale
const quota = reactive({ merchant: 0, gb: 20 })
function editQuota(r: SpaceRow) { quota.merchant = r.merchant_id; quota.gb = Math.max(1, Math.round(r.quota / (1 << 30)) * 2) }
const saveQuota = (gb: number | null) => run(async () => { await put(`/admin/training/quota/${quota.merchant}`, { gb }); quota.merchant = 0 })
const pct = (r: SpaceRow) => r.quota ? Math.min(100, Math.round(r.used * 100 / r.quota)) : 0
const mins = computed(() => space.value ? Math.max(1, Math.round(space.value.queue.avg_seconds / 60)) : 0)

// ---- the writing help's switch
const editing = ref(false)
const aiForm = reactive({ ai_on: false, ai_model: '', ai_day: 20 })
function editAI() { if (ai.value) Object.assign(aiForm, ai.value); editing.value = true }
const saveAI = (over: Partial<TrainingAISettings> = {}) => run(async () => {
  await put('/admin/training/settings', { ...(editing.value ? aiForm : ai.value), ...over })
  editing.value = false
}, t('ad.trn.saved'))
</script>

<template>
  <div class="stack" data-testid="training-admin">
    <div class="row between wrap" style="gap:10px">
      <p class="muted small" style="margin:0;max-width:760px">{{ t('ad.trn.intro') }}</p>
      <button class="btn primary" data-testid="trn-tpl-new" @click="open(null)">＋ {{ t('ad.trn.new') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="trn-admin-error">{{ error }}</div>
    <div v-else-if="done" class="banner ok" data-testid="trn-admin-done">{{ done }}</div>

    <div class="ta-grid">
      <div class="stack">
        <div class="card flush">
          <table class="data" data-testid="trn-templates">
            <thead><tr><th>{{ t('ad.trn.c_tpl') }}</th><th class="right">{{ t('ad.trn.c_steps') }}</th><th>{{ t('ad.trn.c_countries') }}</th>
              <th class="right">{{ t('ad.trn.c_copies') }}</th><th>{{ t('ad.trn.c_updated') }}</th><th>{{ t('ad.trn.c_status') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="x in templates" :key="x.id" :data-tpl="x.title">
                <td><span class="ta-ic">{{ x.icon || '📘' }}</span><b>{{ x.title }}</b><div v-if="x.summary" class="small muted ta-sum">{{ x.summary }}</div></td>
                <td class="right num">{{ x.steps.length }}</td>
                <td class="small">{{ countries(x.countries) }}</td>
                <td class="right num" data-f="copies">{{ x.copies }}</td>
                <td class="num small">{{ fmtDate(x.updated_at) }}</td>
                <td><span class="tag" :class="{ ok: x.status === 'published' }">{{ t('ad.trn.st.' + x.status) }}</span></td>
                <td><button class="btn small" data-act="edit-tpl" @click="open(x)">{{ t('ad.trn.edit') }}</button></td>
              </tr>
              <tr v-if="!templates.length"><td colspan="7" class="muted">{{ t('ad.trn.empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="banner info small">🌐 {{ t('ad.trn.lang_note') }}</div>
      </div>

      <div class="stack">
        <div v-if="space" class="card stack" data-testid="trn-space">
          <div class="row between"><h2 style="margin:0">{{ t('ad.trn.space') }}</h2><span class="small muted">{{ t('ad.trn.space_default', { size: sizeText(space.default) }) }}</span></div>
          <div class="ta-nums">
            <div class="ta-num"><small>{{ t('ad.trn.used_all') }}</small><b>{{ sizeText(space.used) }}</b><span>{{ t('ad.trn.used_all_s', { n: space.merchants }) }}</span></div>
            <div class="ta-num" data-testid="trn-queue"><small>{{ t('ad.trn.queue') }}</small><b>{{ space.queue.waiting + space.queue.running }}</b>
              <span>{{ t('ad.trn.queue_s', { r: space.queue.running, m: mins }) }}</span>
              <span v-if="space.queue.failed" class="ta-bad">{{ t('ad.trn.queue_failed', { n: space.queue.failed }) }}</span></div>
          </div>
          <div v-if="!space.rows.length" class="muted small">{{ t('ad.trn.no_space') }}</div>
          <div v-for="r in space.rows" :key="r.merchant_id" class="ta-row" :data-merchant="r.merchant_id">
            <div class="row between" style="gap:8px">
              <router-link class="bold" :to="`/admin/merchants/${r.merchant_id}`">{{ r.name }}</router-link>
              <span class="num small" :class="{ 'ta-warn': pct(r) >= 80 }">{{ sizeText(r.used) }} / {{ sizeText(r.quota) }}
                <span v-if="r.custom" class="tag info">{{ t('ad.trn.custom') }}</span></span>
              <button class="btn small" data-act="more-space" @click="editQuota(r)">{{ t('ad.trn.more_space') }}</button>
            </div>
            <div class="ta-bar"><i :style="{ width: pct(r) + '%' }" :class="{ warn: pct(r) >= 80 }"></i></div>
            <div class="small muted">{{ t('ad.trn.files', { v: r.videos, d: r.docs }) }}</div>
            <form v-if="quota.merchant === r.merchant_id" class="row wrap" style="gap:8px" data-testid="trn-quota" @submit.prevent="saveQuota(quota.gb)">
              <label class="row" style="gap:6px">{{ t('ad.trn.quota_gb') }}<input v-model.number="quota.gb" type="number" min="1" max="1000" step="1" style="width:90px" /></label>
              <button class="btn small primary" :disabled="busy">{{ t('ad.trn.save') }}</button>
              <button v-if="r.custom" type="button" class="btn small" :disabled="busy" @click="saveQuota(null)">{{ t('ad.trn.quota_default') }}</button>
              <button type="button" class="btn small link" @click="quota.merchant = 0">{{ t('ad.trn.cancel') }}</button>
            </form>
          </div>
          <div class="banner warn small">ⓘ {{ t('ad.trn.quota_note') }}</div>
        </div>

        <div v-if="ai" class="card stack" data-testid="trn-ai">
          <div class="row between"><h2 style="margin:0">{{ t('ad.trn.ai') }}</h2>
            <router-link class="small" to="/admin/ai-usage?feature=training_write&range=30d">{{ t('ad.trn.ai_usage') }} →</router-link></div>
          <p class="small muted" style="margin:0">{{ t('ad.trn.ai_intro') }}</p>
          <template v-if="!editing">
            <div class="row between wrap" style="gap:8px">
              <label class="row" style="gap:6px">{{ t('ad.trn.ai_on') }}
                <input type="checkbox" class="switch" :checked="ai.ai_on" :disabled="busy" data-testid="trn-ai-on" @change="saveAI({ ai_on: ($event.target as HTMLInputElement).checked })" /></label>
              <button class="btn link small" data-testid="trn-ai-edit" @click="editAI">{{ t('ad.trn.edit_settings') }}</button>
            </div>
            <span class="small muted" data-testid="trn-ai-state">{{ t('ad.trn.ai_state', { model: ai.ai_model, n: ai.ai_day }) }}</span>
          </template>
          <form v-else class="stack" style="gap:8px" data-testid="trn-ai-form" @submit.prevent="saveAI()">
            <label class="row" style="gap:8px"><input v-model="aiForm.ai_on" type="checkbox" /> {{ t('ad.trn.ai_on') }}</label>
            <label class="stack" style="gap:2px"><small>{{ t('ad.trn.ai_model') }}</small><input v-model.trim="aiForm.ai_model" data-testid="trn-ai-model" /></label>
            <label class="stack" style="gap:2px"><small>{{ t('ad.trn.ai_day') }}</small><input v-model.number="aiForm.ai_day" type="number" min="0" max="500" data-testid="trn-ai-day" /></label>
            <div class="row" style="gap:8px"><button class="btn primary" :disabled="busy" data-testid="trn-ai-save">{{ t('ad.trn.save') }}</button>
              <button type="button" class="btn" @click="editing = false">{{ t('ad.trn.cancel') }}</button></div>
          </form>
          <div v-if="ai.ai_on && !ai.line" class="banner warn small" data-testid="trn-ai-no-line">{{ t('ad.trn.ai_no_line') }} <router-link to="/admin/ai-relays">→</router-link></div>
          <div v-else-if="ai.ai_on && !ai.pdf" class="banner info small">{{ t('ad.trn.ai_no_pdf') }}</div>
        </div>
      </div>
    </div>

    <div v-if="form" class="sheet-mask side" @click.self="!busy && (form = null)">
      <form class="sheet side ta-sheet" role="dialog" data-testid="trn-tpl-form" @submit.prevent="save">
        <div class="sheet-head row"><b class="grow">{{ form.id ? form.title : t('ad.trn.new') }}</b>
          <button type="button" class="btn small" @click="form = null">{{ t('ad.trn.close') }}</button></div>
        <div class="sheet-body stack">
          <div class="row" style="gap:8px">
            <label class="stack grow" style="gap:2px"><small>{{ t('ad.trn.f_title') }}</small><input v-model="form.title" maxlength="60" required data-f="title" /></label>
            <label class="stack" style="gap:2px;width:110px"><small>{{ t('ad.trn.f_icon') }}</small><input v-model="form.icon" maxlength="8" data-f="icon" /></label>
          </div>
          <label class="stack" style="gap:2px"><small>{{ t('ad.trn.f_summary') }}</small><input v-model="form.summary" maxlength="200" data-f="summary" /></label>
          <label class="stack" style="gap:2px"><small>{{ t('ad.trn.f_countries') }}</small><input v-model="form.countries" placeholder="PH, TH" data-f="countries" /></label>
          <div class="row" style="gap:8px">
            <label class="stack grow" style="gap:2px"><small>{{ t('ad.trn.f_status') }}</small>
              <select v-model="form.status" data-f="status"><option value="draft">{{ t('ad.trn.st.draft') }}</option><option value="published">{{ t('ad.trn.st.published') }}</option></select></label>
            <label class="stack" style="gap:2px;width:140px"><small>{{ t('ad.trn.f_sort') }}</small><input v-model.number="form.sort" type="number" min="0" max="10000" /></label>
          </div>
          <b>{{ t('ad.trn.f_steps') }}</b>
          <p class="small muted" style="margin:0">{{ t('ad.trn.words_only') }}</p>
          <div v-for="(s, i) in form.steps" :key="i" class="ta-step stack" :data-step="i + 1">
            <div class="row between"><b class="small">{{ t('ad.trn.f_step', { n: i + 1 }) }}</b>
              <span class="row" style="gap:4px">
                <button type="button" class="btn small" :disabled="i === 0" @click="moveStep(i, i - 1)">{{ t('ad.trn.up') }}</button>
                <button type="button" class="btn small" :disabled="i === form.steps.length - 1" @click="moveStep(i, i + 1)">{{ t('ad.trn.down') }}</button>
                <button type="button" class="btn small danger" @click="form.steps.splice(i, 1)">{{ t('ad.trn.remove') }}</button></span></div>
            <label class="stack" style="gap:2px"><small>{{ t('ad.trn.f_step_title') }}</small><input v-model="s.title" maxlength="60" data-f="step-title" /></label>
            <label class="stack" style="gap:2px"><small>{{ t('ad.trn.f_step_body') }}</small><textarea v-model="s.body" rows="3" maxlength="1000" data-f="step-body"></textarea></label>
            <label class="stack" style="gap:2px"><small>{{ t('ad.trn.f_points') }}</small><textarea v-model="s.points" rows="3" data-f="step-points"></textarea></label>
            <label class="row" style="gap:6px"><small>{{ t('ad.trn.f_timer') }}</small><input v-model.number="s.timer" type="number" min="0" max="14400" style="width:100px" /></label>
          </div>
          <button v-if="form.steps.length < 50" type="button" class="btn small" data-act="add-step" @click="form.steps.push(blankStep())">＋ {{ t('ad.trn.add_step') }}</button>
          <div v-if="error" class="banner bad small">{{ error }}</div>
        </div>
        <div class="sheet-foot row" style="gap:8px">
          <button v-if="form.id" type="button" class="btn danger" :disabled="busy" data-act="delete-tpl" @click="remove">{{ t('ad.trn.delete') }}</button>
          <span class="grow"></span>
          <button class="btn primary" :disabled="busy || !form.title.trim()" data-testid="trn-tpl-save">{{ t('ad.trn.save') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.ta-grid { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(300px, 1fr); gap: 16px; align-items: start; }
.ta-ic { display: inline-block; width: 28px; font-size: 18px; }
.ta-sum { margin-inline-start: 28px; max-width: 360px; }
.ta-nums { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.ta-num { display: grid; gap: 2px; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; }
.ta-num b { font-size: 24px; } .ta-num span { font-size: 12px; color: var(--muted); }
.ta-bad { color: var(--bad) !important; }
.ta-row { display: grid; gap: 4px; padding: 8px 0; border-bottom: 1px solid var(--line); }
.ta-bar { height: 6px; border-radius: 3px; background: #eee; overflow: hidden; }
.ta-bar i { display: block; height: 100%; background: #a8322a; } .ta-bar i.warn { background: #c98a1b; }
.ta-warn { color: #b8650c; font-weight: 700; }
.ta-sheet { width: min(560px, 100vw); }
.ta-step { gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 10px; }
@media (max-width: 1100px) { .ta-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
