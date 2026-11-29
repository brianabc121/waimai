<script setup lang="ts">
// "先给几家店试用" on the models tab (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.3, Q31): the set
// being edited answers in the stores chosen, every other store keeps the one in use; the two
// sides since it began; adopt it for everyone (a new version) or stop it.
import { computed, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { ApiError, get } from '../../api'
import { fmtDateTime } from './util'
import { usd } from './aiUsage'
import type { AdminBranch } from './types'
import { modelName, tiersOf, type AssistModels } from './assistModels'
import { endTrial, modelTrial, startTrial, type Trial } from './assistLearning'

const props = defineProps<{ form: AssistModels | null }>()
const emit = defineEmits<{ (e: 'changed'): void }>()
const trial = ref<Trial | null>(null), branches = ref<AdminBranch[]>([])
const picked = ref<number[]>([]), pick = ref(0), note = ref(''), error = ref(''), busy = ref(false)
async function load() {
  try { trial.value = (await modelTrial()).trial } catch (e) { error.value = (e as Error).message }
}
onMounted(() => {
  void load()
  get<{ branches: AdminBranch[] }>('/admin/branches').then(r => { branches.value = r.branches ?? [] }, () => {})
})
const running = computed(() => trial.value?.status === 'running' ? trial.value : null)
function add() {
  if (pick.value && !picked.value.includes(pick.value) && picked.value.length < 20) picked.value.push(pick.value)
  pick.value = 0
}
const nameOf = (id: number) => branches.value.find(b => b.id === id)?.name ?? '#' + id
async function start() {
  if (!props.form || !picked.value.length) return
  busy.value = true; error.value = ''
  try {
    trial.value = (await startTrial({ config: props.form, note: note.value, branch_ids: picked.value })).trial
    picked.value = []; note.value = ''
  } catch (e) { error.value = e instanceof ApiError && e.code === 'ASSIST_TRIAL_RUNNING' ? t('al.t.busy') : (e as Error).message }
  busy.value = false
}
async function end(adopt: boolean) {
  const tr = running.value
  if (!tr || !confirm(t(adopt ? 'al.t.adopt_confirm' : 'al.t.stop_confirm'))) return
  busy.value = true; error.value = ''
  try { trial.value = (await endTrial(tr.id, adopt)).trial; if (adopt) emit('changed') } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
// "分流 Haiku 5.5 · 回复 Sonnet 5.5 / Opus 5.5"
const summary = (m: AssistModels) => t('al.t.summary', { r: modelName(m.route.model), p: tiersOf(m).map(tr => modelName(m.reply[tr].model)).join(' / ') })
const ended = computed(() => {
  const tr = trial.value
  if (!tr || tr.status === 'running') return ''
  return tr.status === 'adopted' ? t('al.t.status.adopted', { v: tr.adopted_version ?? '' }) : t('al.t.status.stopped')
})
const pct = (a: number, b: number) => (b ? Math.round(a * 100 / b) + '%' : '—')
</script>

<template>
  <div class="card" data-testid="am-trial">
    <h3>{{ t('al.t.title') }}</h3>
    <p class="small muted">{{ t('al.t.hint') }}</p>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <template v-if="trial">
      <div class="small" data-testid="mt-state">
        <b v-if="running">{{ t('al.t.running', { n: trial.stores.length, d: fmtDateTime(trial.at) }) }}</b>
        <span v-else>{{ t('al.t.ended', { s: ended }) }} · {{ fmtDateTime(trial.ended_at ?? trial.at) }}</span>
        <template v-if="trial.note"> · {{ trial.note }}</template>
      </div>
      <div class="small muted">{{ summary(trial.config) }}</div>
      <div class="small">{{ trial.stores.map(s => s.name).join('、') }}</div>
      <table class="data mt-sides">
        <thead><tr><th></th><th class="right">{{ t('al.t.c.cases') }}</th><th class="right">{{ t('al.t.c.direct') }}</th><th class="right">{{ t('al.t.c.bad') }}</th>
          <th class="right">{{ t('al.t.c.per') }}</th></tr></thead>
        <tbody><tr v-for="s in trial.sides" :key="s.side" :data-side="s.side"><td>{{ t('al.t.side.' + s.side) }}</td><td class="right num">{{ s.cases }}</td>
          <td class="right num">{{ pct(s.direct, s.cases) }}</td><td class="right num">{{ pct(s.bad, s.cases) }}</td><td class="right num">{{ usd(s.per_case_usd) }}</td></tr></tbody>
      </table>
      <div v-if="running" class="row" style="gap:8px">
        <button class="btn primary small" :disabled="busy" data-testid="mt-adopt" @click="end(true)">{{ t('al.t.adopt') }}</button>
        <button class="btn small" :disabled="busy" data-testid="mt-stop" @click="end(false)">{{ t('al.t.stop') }}</button>
      </div>
    </template>
    <div v-if="!running" class="mt-new">
      <label class="small">{{ t('al.t.stores') }}
        <select v-model.number="pick" data-testid="mt-pick" @change="add"><option :value="0">{{ t('al.t.pick') }}</option>
          <option v-for="b in branches" :key="b.id" :value="b.id" :disabled="picked.includes(b.id)">{{ b.name }} · {{ b.merchant_name }}</option></select></label>
      <div class="row wrap" style="gap:6px">
        <span v-for="id in picked" :key="id" class="tag">{{ nameOf(id) }} <button class="btn link small" @click="picked = picked.filter(x => x !== id)">×</button></span>
      </div>
      <input v-model.trim="note" maxlength="300" :placeholder="t('al.t.note')" data-testid="mt-note" />
      <button class="btn small" :disabled="busy || !picked.length || !form" data-testid="mt-start" @click="start">{{ t('al.t.start') }}</button>
      <small class="muted">{{ t('al.t.start_hint') }}</small>
    </div>
  </div>
</template>

<style>
.mt-sides td, .mt-sides th { padding: 4px 6px; font-size: 13px; }
.mt-new { display: grid; gap: 8px; margin-top: 8px; }
.mt-new select, .mt-new input { width: 100%; }
</style>
