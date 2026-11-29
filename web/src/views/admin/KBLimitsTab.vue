<script setup lang="ts">
// The platform's "知识库上限" tab (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §8–9, §10.5):
// the platform's limits, each store's use against its limits, a store's own
// limits, compressing a store now, and the compressions with their undo.
import { computed, onMounted, reactive, ref } from 'vue'
import { t } from '../../i18n'
import { fmtDateTime } from './util'
import { adminKBLimits, adminKBRuns, compressNow, reasonText, saveKBDefaults, saveKBStore, undoAdminRun,
  type AdminKBStore, type KBLimits, type KBRun } from '../assist/kb'

// branch: a store's tidy-ups shown at once (from the token usage page)
const props = defineProps<{ branch?: number }>()
const defaults = ref<KBLimits | null>(null), presets = ref<Record<string, [number, number]>>({})
const stores = ref<AdminKBStore[]>([]), error = ref(''), note = ref(''), busy = ref(false)
const form = reactive<Partial<KBLimits>>({})
async function load() {
  try {
    const r = await adminKBLimits()
    defaults.value = r.defaults; presets.value = r.presets; stores.value = r.stores ?? []
    Object.assign(form, r.defaults)
  } catch (e) { error.value = (e as Error).message }
}
onMounted(() => { void load(); if (props.branch) void showRuns(props.branch) })

const NUMS = ['max_faqs', 'max_tokens', 'max_answer_chars', 'max_rules', 'brief_tokens', 'max_styles', 'daily_learn', 'compress_at', 'compress_to',
  'memory_items', 'max_people'] as const
const PRESETS = ['small', 'normal', 'large', 'custom']
// a preset sets the number of questions and the total; the rest stays
function preset(f: Partial<KBLimits>, p: string) {
  f.preset = p
  const v = presets.value[p]
  if (v) { f.max_faqs = v[0]; f.max_tokens = v[1] }
}
async function saveDefaults() {
  busy.value = true; error.value = ''; note.value = ''
  try { defaults.value = await saveKBDefaults(form as KBLimits); note.value = t('saved'); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}

// one store's limits
const editing = ref<AdminKBStore | null>(null), own = reactive<Partial<KBLimits>>({})
function edit(s: AdminKBStore) { editing.value = s; Object.assign(own, s.usage.limits) }
async function saveOwn(reset = false) {
  if (!editing.value) return
  busy.value = true; error.value = ''
  try { await saveKBStore(editing.value.branch_id, { ...(own as KBLimits), reset }); editing.value = null; await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
async function compress(s: AdminKBStore) {
  busy.value = true; error.value = ''; note.value = ''
  try { await compressNow(s.branch_id); note.value = t('kb.a.started'); await showRuns(s.branch_id) } catch (e) {
    error.value = (e as { code?: string }).code === 'KB_BUSY' ? t('kb.a.busy') : (e as Error).message
  }
  busy.value = false
}

// the compressions
const runs = ref<KBRun[] | null>(null), runsOf = ref(0)
async function showRuns(bid = 0) {
  runsOf.value = bid
  try { runs.value = (await adminKBRuns(bid)).runs ?? [] } catch (e) { error.value = (e as Error).message }
}
async function undo(r: KBRun, group = 0) {
  if (!group && !confirm(t('kb.run.undo_confirm'))) return
  busy.value = true; error.value = ''
  try { await undoAdminRun(r.id, group); await showRuns(runsOf.value); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const pillOf = (s: AdminKBStore) => s.state === 'ok' ? 'ok' : s.state === 'near' ? 'warn' : 'bad'
const runsTitle = computed(() => runsOf.value ? stores.value.find(s => s.branch_id === runsOf.value)?.branch ?? '' : '')
</script>

<template>
  <div class="kbl" data-testid="kb-limits">
    <p class="muted small" style="margin:0">{{ t('kb.a.sub') }}</p>
    <div v-if="error" class="banner bad" data-testid="kbl-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="kbl-note">{{ note }}</div>

    <div v-if="defaults" class="card kbl-form">
      <h3>{{ t('kb.a.defaults') }}</h3>
      <div class="kbl-presets">
        <span class="small muted">{{ t('kb.a.preset') }}</span>
        <label v-for="p in PRESETS" :key="p"><input type="radio" :checked="form.preset === p" :data-testid="'kbl-preset-' + p" @change="preset(form, p)" /> {{ t('kb.a.p.' + p) }}</label>
      </div>
      <div class="kbl-grid">
        <label v-for="k in NUMS" :key="k">{{ t('kb.a.' + k) }}<input v-model.number="form[k]" type="number" min="0" :data-testid="'kbl-' + k" @input="form.preset = 'custom'" /></label>
      </div>
      <label class="kbl-check"><input v-model="form.compress_manual" type="checkbox" data-testid="kbl-compress-manual" /> {{ t('kb.a.compress_manual') }}</label>
      <div class="row"><button class="btn primary" :disabled="busy" data-testid="kbl-save" @click="saveDefaults">{{ t('save') }}</button></div>
    </div>

    <div class="card">
      <div class="row between"><h3>{{ t('kb.a.stores') }}</h3><button class="btn small" data-testid="kbl-all-runs" @click="showRuns()">{{ t('kb.a.runs') }}</button></div>
      <p v-if="!stores.length" class="muted small">{{ t('kb.a.none') }}</p>
      <div v-else class="kbl-scroll">
        <table class="data">
          <thead><tr><th>{{ t('kb.a.store') }}</th><th>{{ t('kb.a.used') }}</th><th>{{ t('kb.a.state') }}</th><th>{{ t('kb.a.last_run') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="s in stores" :key="s.branch_id" data-testid="kbl-store" :data-bid="s.branch_id" :data-state="s.state">
              <td><b>{{ s.branch }}</b><div class="small muted">{{ s.merchant }}</div>
                <span class="small" :class="s.own ? 'kbl-own' : 'muted'">{{ s.own ? t('kb.a.own') : t('kb.a.follow') }}</span></td>
              <td><b>{{ s.usage.pct }}%</b>
                <div class="small muted">{{ t('kb.u_faqs', { n: s.usage.faqs, max: s.usage.limits.max_faqs }) }}</div>
                <div class="small muted">{{ t('kb.u_tokens', { n: s.usage.tokens, max: s.usage.limits.max_tokens }) }}</div>
                <div class="small muted" data-testid="kbl-people">{{ t('kb.a.people', { n: s.usage.people ?? 0, max: s.usage.limits.max_people }) }}<template v-if="s.usage.people_dropped"> · {{ t('kb.a.dropped', { n: s.usage.people_dropped }) }}</template></div></td>
              <td><span class="ox-pill" :class="pillOf(s)">{{ t('kb.state.' + s.state) }}</span>
                <div class="small muted">{{ t('kb.a.today', { n: s.learned_today }) }}<template v-if="s.daily_stopped"> · <b class="kbl-stop">{{ t('kb.a.daily_stopped') }}</b></template></div></td>
              <td class="small">{{ s.last_run ? fmtDateTime(s.last_run) : '—' }}</td>
              <td class="kbl-acts">
                <button class="btn small" :disabled="busy" data-testid="kbl-set" @click="edit(s)">{{ t('kb.a.set') }}</button>
                <button class="btn small" :disabled="busy" data-testid="kbl-compress" @click="compress(s)">{{ t('kb.a.compress') }}</button>
                <button class="btn link small" data-testid="kbl-runs" @click="showRuns(s.branch_id)">{{ t('kb.a.runs') }}</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div v-if="editing" class="card kbl-form" data-testid="kbl-store-form">
      <h3>{{ editing.branch }}</h3>
      <div class="kbl-presets">
        <span class="small muted">{{ t('kb.a.preset') }}</span>
        <label v-for="p in PRESETS" :key="p"><input type="radio" :checked="own.preset === p" @change="preset(own, p)" /> {{ t('kb.a.p.' + p) }}</label>
      </div>
      <div class="kbl-grid">
        <label v-for="k in NUMS" :key="k">{{ t('kb.a.' + k) }}<input v-model.number="own[k]" type="number" min="0" :data-testid="'kbl-own-' + k" @input="own.preset = 'custom'" /></label>
      </div>
      <label class="kbl-check"><input v-model="own.compress_manual" type="checkbox" /> {{ t('kb.a.compress_manual') }}</label>
      <div class="row" style="gap:8px">
        <button class="btn primary" :disabled="busy" data-testid="kbl-own-save" @click="saveOwn()">{{ t('save') }}</button>
        <button v-if="editing.own" class="btn" :disabled="busy" data-testid="kbl-own-reset" @click="saveOwn(true)">{{ t('kb.a.reset') }}</button>
        <button class="btn link" @click="editing = null">{{ t('cancel') }}</button>
      </div>
    </div>

    <div v-if="runs" class="card" data-testid="kbl-runs-list">
      <div class="row between"><h3>{{ t('kb.a.runs') }}<template v-if="runsTitle"> · {{ runsTitle }}</template></h3><button class="btn link small" @click="runs = null">{{ t('close') }}</button></div>
      <p v-if="!runs.length" class="muted small">{{ t('kb.empty.runs') }}</p>
      <div v-for="r in runs" :key="r.id" class="kbl-run" data-testid="kbl-run" :data-status="r.status">
        <div class="row wrap" style="gap:8px">
          <span class="ox-pill" :class="r.status === 'done' ? 'ok' : r.status === 'failed' ? 'bad' : 'info'">{{ t('kb.run.status.' + r.status) }}</span>
          <b>{{ r.branch }}</b><span class="small muted">{{ t('kb.run.' + r.trigger) }} · {{ fmtDateTime(r.started_at) }}</span>
          <button v-if="r.can_undo" class="btn link small" :disabled="busy" data-testid="kbl-run-undo" @click="undo(r)">{{ t('kb.run.undo') }}</button>
        </div>
        <div class="small">{{ t('kb.run.line', { a: r.before.faqs ?? 0, b: r.after.faqs ?? 0, c: r.before.tokens ?? 0, d: r.after.tokens ?? 0 }) }}</div>
        <div class="small muted">{{ t('kb.run.more', { m: r.groups.filter(g => g.merged && !g.undone).length, c: r.cleaned, a: r.archived, s: r.replay.same ?? 0, q: r.replay.asked ?? 0 }) }}</div>
        <div v-if="r.still_full" class="small kbl-stop">{{ t('kb.run.still_full') }}</div>
        <div v-if="r.error" class="small kbl-stop">{{ r.error }}</div>
        <details v-for="g in r.groups" :key="g.n" class="kb-group">
          <summary>{{ g.merged ? g.question : t('kb.run.withdrawn', { why: reasonText(g.why || '') }) }}<i v-if="g.undone" class="ox-tag">{{ t('kb.run.status.undone') }}</i></summary>
          <ul><li v-for="(q, j) in g.questions" :key="j"><b>{{ q }}</b> {{ g.answers[j] }}</li></ul>
          <p v-if="g.merged"><b>{{ g.question }}</b> {{ g.answer }}</p>
          <button v-if="g.merged && r.can_undo && !g.undone" class="btn link small" :disabled="busy" @click="undo(r, g.n)">{{ t('kb.run.undo_group') }}</button>
        </details>
      </div>
    </div>
  </div>
</template>

<style>
.kbl { display: grid; gap: 14px; }
.kbl h3 { margin: 0 0 8px; font-size: 16px; }
.kbl-form { display: grid; gap: 10px; }
.kbl-presets { display: flex; flex-wrap: wrap; gap: 6px 16px; align-items: center; }
.kbl-presets label { display: inline-flex; gap: 4px; align-items: center; cursor: pointer; }
.kbl-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 10px; }
.kbl-grid label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.kbl-check { display: flex; gap: 6px; align-items: center; }
.kbl-scroll { overflow-x: auto; }
.kbl-acts { white-space: nowrap; }
.kbl-acts .btn { margin-inline-end: 4px; }
.kbl-own { color: #2556a8; }
.kbl-stop { color: #b42318; }
.kbl-run { display: grid; gap: 4px; padding: 10px 0; border-top: 1px solid var(--line); }
.kb-group { border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; margin-top: 4px; }
.kb-group summary { cursor: pointer; font-size: 13.5px; }
.kb-group ul { margin: 4px 0; padding-inline-start: 18px; font-size: 13.5px; }
</style>
