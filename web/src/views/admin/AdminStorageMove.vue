<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { count, fmtDateTime } from './util'

// The "move the old files" tab (docs/OBJECT_STORAGE_DESIGN.md §10): copy the
// files kept in the database to the object store, watch for a while with a
// way back, then clear the bytes out of the database. Clearing cannot be undone.
interface Source { name: string; to_copy: number; to_copy_bytes: number; both: number; both_bytes: number }
interface Failure { source: string; key: string; attempts: number; error: string; at: string }
interface Move {
  step: 'off' | 'ready' | 'copying' | 'paused' | 'observing' | 'clearing' | 'done'
  read_from: 'store' | 'db'; sources: Source[]; to_copy: number; to_copy_bytes: number; both: number; both_bytes: number
  copied: number; copied_bytes: number; cleared: number; started_at: string | null; copied_at: string | null; cleared_at: string | null
  observed_days: number; observe_days: number; failures: Failure[]
}

const move = ref<Move | null>(null)
const error = ref(''), busy = ref(false), confirming = ref(false), typed = ref('')
const size = (n: number) => n >= 1 << 30 ? (n / (1 << 30)).toFixed(1) + ' GB' : n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + ' MB' : Math.ceil(n / 1024) + ' KB'
const named = (k: string) => t('ad.sf.kind.' + k) === 'ad.sf.kind.' + k ? k : t('ad.sf.kind.' + k)
// the small copies of a kind of photo (stock_photo_small)
const kindName = (k: string) => k.endsWith('_small') ? `${named(k.slice(0, -6))} · ${t('ad.sf.kind.small')}` : named(k)
let timer = 0

async function load() {
  try { move.value = await get<Move>('/admin/storage/move') } catch (e) { error.value = (e as Error).message }
}
onMounted(() => {
  void load()
  // the worker moves files in the background: the numbers follow it
  timer = window.setInterval(() => { if (move.value && (move.value.step === 'copying' || move.value.step === 'clearing')) void load() }, 3000)
})
onBeforeUnmount(() => clearInterval(timer))

async function act(action: string, body?: object) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { move.value = await post<Move>('/admin/storage/move/' + action, body) } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = t('ad.sm.err.' + code) === 'ad.sm.err.' + code ? (e as Error).message : t('ad.sm.err.' + code)
    // the step may have moved on: show where it is now
    if (code === 'MOVE_STATE' || code === 'MOVE_BUSY') await load()
  }
  busy.value = false
}
const total = computed(() => move.value ? move.value.to_copy + move.value.both : 0)
const percent = computed(() => total.value ? Math.round(move.value!.both * 100 / total.value) : 100)
const word = computed(() => t('ad.sm.clear_word'))
async function clear() {
  if (typed.value.trim() !== word.value) return
  await act('clear', { confirm: 'CLEAR' })
  confirming.value = false; typed.value = ''
}
const stepNo = computed(() => ({ off: 0, ready: 1, copying: 1, paused: 1, observing: 2, clearing: 3, done: 4 }[move.value?.step ?? 'off']))
</script>

<template>
  <div>
    <div v-if="error" class="banner bad" data-testid="sm-error">{{ error }}</div>
    <template v-if="move">
      <div v-if="move.step === 'off'" class="banner warn" data-testid="sm-off">{{ t('ad.sm.off') }}</div>
      <div class="banner info">{{ t('ad.sm.intro') }}</div>

      <div class="card">
        <ol class="sm-steps" :data-step="move.step" data-testid="sm-steps">
          <li :class="{ on: stepNo === 1, done: stepNo > 1 }"><b>{{ t('ad.sm.s1') }}</b><span>{{ t('ad.sm.s1_hint') }}</span></li>
          <li :class="{ on: stepNo === 2, done: stepNo > 2 }"><b>{{ t('ad.sm.s2') }}</b><span>{{ t('ad.sm.s2_hint', { n: move.observe_days }) }}</span></li>
          <li :class="{ on: stepNo === 3, done: stepNo > 3 }"><b>{{ t('ad.sm.s3') }}</b><span>{{ t('ad.sm.s3_hint') }}</span></li>
        </ol>

        <div class="sm-now">
          <template v-if="move.step === 'ready' || move.step === 'paused' || move.step === 'copying'">
            <div class="sm-bar"><i :style="{ width: percent + '%' }"></i></div>
            <p data-testid="sm-progress">{{ t('ad.sm.progress', { done: count(move.both), total: count(total), left: size(move.to_copy_bytes) }) }}
              <span v-if="move.step === 'copying'" class="tag ok">{{ t('ad.sm.copying') }}</span>
              <span v-else-if="move.step === 'paused'" class="tag warn">{{ t('ad.sm.paused') }}</span></p>
            <button v-if="move.step !== 'copying'" class="btn primary" :disabled="busy" data-testid="sm-start" @click="act('start')">{{ t(move.step === 'ready' ? 'ad.sm.start' : 'ad.sm.resume') }}</button>
            <button v-else class="btn" :disabled="busy" data-testid="sm-pause" @click="act('pause')">{{ t('ad.sm.pause') }}</button>
          </template>
          <template v-else-if="move.step === 'observing'">
            <p data-testid="sm-observing">{{ t('ad.sm.observing', { n: count(move.both), size: size(move.both_bytes), at: fmtDateTime(move.copied_at), days: move.observed_days }) }}</p>
            <p>{{ t('ad.sm.read_from') }}
              <b data-testid="sm-read">{{ t('ad.sm.read_' + move.read_from) }}</b>
              <button v-if="move.read_from === 'store'" class="btn small" :disabled="busy" data-testid="sm-read-db" @click="act('read_db')">{{ t('ad.sm.to_db') }}</button>
              <button v-else class="btn small" :disabled="busy" data-testid="sm-read-store" @click="act('read_store')">{{ t('ad.sm.to_store') }}</button>
            </p>
            <div v-if="!confirming">
              <button class="btn danger" :disabled="busy || move.read_from !== 'store' || move.failures.length > 0" data-testid="sm-clear" @click="confirming = true">{{ t('ad.sm.clear') }}</button>
              <span v-if="move.observed_days < move.observe_days" class="small muted"> {{ t('ad.sm.early', { n: move.observe_days, days: move.observed_days }) }}</span>
            </div>
            <div v-else class="sm-confirm" data-testid="sm-confirm">
              <p class="bad-text">{{ t('ad.sm.clear_warn', { n: count(move.both), size: size(move.both_bytes) }) }}</p>
              <p v-if="move.observed_days < move.observe_days" class="bad-text">{{ t('ad.sm.early', { n: move.observe_days, days: move.observed_days }) }}</p>
              <label>{{ t('ad.sm.type_word', { word }) }} <input v-model="typed" data-testid="sm-word" /></label>
              <button class="btn danger" :disabled="busy || typed.trim() !== word" data-testid="sm-clear-go" @click="clear">{{ t('ad.sm.clear_go') }}</button>
              <button class="btn" @click="confirming = false; typed = ''">{{ t('cancel') }}</button>
            </div>
          </template>
          <template v-else-if="move.step === 'clearing'">
            <p data-testid="sm-clearing">{{ t('ad.sm.clearing', { n: count(move.cleared), left: count(move.both) }) }}</p>
            <button class="btn" :disabled="busy" @click="act('pause')">{{ t('ad.sm.pause') }}</button>
          </template>
          <p v-else-if="move.step === 'done'" data-testid="sm-done">{{ move.cleared ? t('ad.sm.done', { n: count(move.cleared), at: fmtDateTime(move.cleared_at) }) : t('ad.sm.nothing') }}</p>
        </div>
      </div>

      <div class="card flush">
        <div class="head pad"><h2>{{ t('ad.sm.in_db') }}</h2></div>
        <table class="data">
          <thead><tr><th>{{ t('ad.sf.kind') }}</th><th class="right">{{ t('ad.sm.to_copy') }}</th><th class="right">{{ t('ad.sm.both') }}</th></tr></thead>
          <tbody>
            <tr v-for="s in move.sources" :key="s.name" :data-source="s.name">
              <td>{{ kindName(s.name) }}</td>
              <td class="right num">{{ count(s.to_copy) }} <span class="muted small">{{ s.to_copy ? size(s.to_copy_bytes) : '' }}</span></td>
              <td class="right num">{{ count(s.both) }} <span class="muted small">{{ s.both ? size(s.both_bytes) : '' }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="move.failures.length" class="card flush">
        <div class="head pad"><h2>{{ t('ad.sm.failures') }}</h2>
          <button class="btn small" :disabled="busy" data-testid="sm-retry" @click="act('retry')">{{ t('ad.sm.retry') }}</button></div>
        <table class="data">
          <thead><tr><th>{{ t('ad.sf.kind') }}</th><th>{{ t('ad.sm.row') }}</th><th>{{ t('ad.sm.why') }}</th><th>{{ t('ad.sf.found') }}</th></tr></thead>
          <tbody><tr v-for="f in move.failures" :key="f.source + f.key"><td>{{ kindName(f.source) }}</td><td class="mono small">{{ f.key }}</td>
            <td class="small">{{ f.error }}</td><td class="small">{{ fmtDateTime(f.at) }}</td></tr></tbody>
        </table>
      </div>
      <p class="small muted">{{ t('ad.sm.backup') }}</p>
    </template>
  </div>
</template>

<style scoped>
.card { margin-bottom: 16px; }
.pad { padding: 12px 16px; margin: 0; }
table.data td.right { text-align: end; }
.sm-steps { list-style: none; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin: 0 0 16px; padding: 0; counter-reset: s; }
.sm-steps li { counter-increment: s; border: 1px solid var(--line, #e5e7eb); border-radius: 10px; padding: 12px 14px; display: flex; flex-direction: column; gap: 4px; }
.sm-steps li b::before { content: counter(s) '. '; }
.sm-steps li span { font-size: 12.5px; color: var(--muted, #8a929c); line-height: 1.5; }
.sm-steps li.on { border-color: var(--accent, #d9480f); box-shadow: 0 0 0 1px var(--accent, #d9480f) inset; }
.sm-steps li.done b { color: var(--ok, #16803c); }
.sm-steps li.done b::after { content: ' ✓'; }
.sm-now p { margin: 0 0 12px; font-size: 14px; line-height: 1.7; }
.sm-bar { height: 8px; border-radius: 4px; background: var(--line, #e5e7eb); overflow: hidden; margin-bottom: 10px; }
.sm-bar i { display: block; height: 100%; background: var(--ok, #16803c); transition: width .3s; }
.sm-confirm { border: 1px solid var(--bad, #c62828); border-radius: 10px; padding: 14px; display: flex; flex-wrap: wrap; gap: 10px; align-items: center; }
.sm-confirm p { flex-basis: 100%; margin: 0; }
.sm-confirm input { width: 140px; }
.bad-text { color: var(--bad, #c62828); font-weight: 600; }
@media (max-width: 800px) { .sm-steps { grid-template-columns: 1fr; } }
</style>
