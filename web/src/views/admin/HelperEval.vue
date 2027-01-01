<script setup lang="ts">
// The helper's 评测 tab (docs/HELPER_DESIGN.md 11.3, 第四批下之二): run the
// test set through the server's candidates and the model, by hand and one at
// a time; the runs, each question of one; and the questions people asked that
// the platform mended, copied as lines of the test set.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { usd } from './aiUsage'
import { fmtDateTime } from './util'
import { asTestLines, copyText, pct, type EvalRun, type Evals, type RealQuestion } from './helperAdmin'

const page = ref<Evals | null>(null)
const open = ref<EvalRun | null>(null)
const onlyBad = ref(true)
const error = ref(''), note = ref(''), busy = ref(false)
let timer = 0, gone = false, missed = false

const say = (e: unknown) => e instanceof ApiError && t('ad.fh.e.err.' + e.code) !== 'ad.fh.e.err.' + e.code ? t('ad.fh.e.err.' + e.code) : (e as Error).message
async function load() {
  // asked again after an answer that did not come too: the run goes on, and
  // the page stood still at it (review bea0966 F31-32)
  const again = () => { clearTimeout(timer); if (!gone && running.value) timer = window.setTimeout(load, 2000) }
  try {
    page.value = await get<Evals>('/admin/helper/evals')
    if (missed) { missed = false; error.value = '' }
    // a run going on: look again until it ends, and the one open with it
    const going = page.value.runs.find(r => r.status === 'running')
    const id = open.value?.id
    if (open.value && (open.value.status === 'running' || going?.id === id)) {
      const v = await get<EvalRun>(`/admin/helper/evals/${id}`)
      if (open.value?.id === id) open.value = v // another may be open by now (review 1184f67 F31-20)
    }
  } catch (e) { missed = true; error.value = say(e) }
  again()
}
async function start() {
  busy.value = true; error.value = ''; note.value = ''
  try { open.value = await post<EvalRun>('/admin/helper/evals'); await load() } catch (e) { error.value = say(e) } finally { busy.value = false }
}
let seen = 0
async function see(r: EvalRun) {
  error.value = ''
  const n = ++seen
  try {
    const v = await get<EvalRun>(`/admin/helper/evals/${r.id}`)
    if (n === seen) open.value = v
  } catch (e) { if (n === seen) error.value = say(e) }
}
const running = computed(() => page.value?.runs.find(r => r.status === 'running') ?? null)
const rows = computed(() => (open.value?.results ?? []).filter(r => !onlyBad.value || !r.right))
const share = (r: EvalRun, n: number) => pct(n, r.done)

async function copyReal() {
  error.value = ''; note.value = ''
  try {
    const { questions } = await get<{ questions: RealQuestion[] }>('/admin/helper/questions')
    if (!questions.length) { note.value = t('ad.fh.e.real_none'); return }
    lines.value = asTestLines(questions)
    const copied = await copyText(lines.value)
    note.value = t(copied ? 'ad.fh.e.copied' : 'ad.fh.e.not_copied', { n: questions.length })
  } catch (e) { error.value = say(e) }
}
const lines = ref('')

onMounted(load)
onBeforeUnmount(() => { gone = true; clearTimeout(timer) })
</script>

<template>
  <div class="fh-eval" data-testid="fh-eval">
    <div v-if="error" class="banner bad" data-testid="fh-eval-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="fh-eval-note">{{ note }}</div>
    <div v-if="page" class="card fh-set">
      <p class="muted small" style="margin:0">{{ t('ad.fh.e.about', { n: page.questions }) }}</p>
      <div class="row wrap" style="gap: 10px; align-items: center">
        <span v-if="page.model" data-testid="fh-eval-model">{{ t('ad.fh.e.model', { m: page.model }) }}</span>
        <span v-else class="banner warn" style="margin:0">{{ t('ad.fh.e.no_model') }}</span>
        <button class="btn primary" :disabled="busy || !page.model || !!running" data-testid="fh-eval-run" @click="start">{{ t('ad.fh.e.run') }}</button>
        <span v-if="running" class="muted" data-testid="fh-eval-running">{{ t('ad.fh.e.running', { d: running.done, n: running.n }) }}</span>
      </div>
    </div>

    <div v-if="page" class="card">
      <h3 style="margin-top:0">{{ t('ad.fh.e.runs') }}</h3>
      <p v-if="!page.runs.length" class="muted">{{ t('ad.fh.e.none') }}</p>
      <div v-else class="table-wrap">
        <table class="data" data-testid="fh-eval-runs">
          <thead><tr><th>{{ t('ad.fh.e.at') }}</th><th>{{ t('ad.fh.e.version') }}</th>
            <th class="right">{{ t('ad.fh.e.top1') }}</th><th class="right">{{ t('ad.fh.e.top3') }}</th><th class="right">{{ t('ad.fh.e.cands') }}</th>
            <th class="right">{{ t('ad.fh.e.right') }}</th><th class="right">{{ t('ad.fh.e.choose') }}</th><th class="right">{{ t('ad.fh.e.said_none') }}</th>
            <th class="right">{{ t('ad.fh.e.wrong') }}</th><th class="right">{{ t('ad.fh.e.failed') }}</th><th class="right">{{ t('ad.fh.e.cost') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in page.runs" :key="r.id" :class="{ on: open?.id === r.id }" data-testid="fh-eval-row" :data-status="r.status">
              <td class="nowrap">{{ fmtDateTime(r.created_at) }}<div class="muted small">{{ r.auto ? t('ad.fh.e.auto') : r.by }} · {{ t('ad.fh.e.status.' + r.status) }}<template v-if="r.status !== 'done'"> {{ r.done }}/{{ r.n }}</template></div></td>
              <td>{{ r.model }}<div class="muted small">{{ t('ad.fh.e.catalog', { c: r.catalog, v: r.platform_v }) }}</div></td>
              <td class="right" data-testid="fh-eval-top1">{{ share(r, r.top1) }}</td><td class="right" data-testid="fh-eval-top3">{{ share(r, r.top3) }}</td><td class="right">{{ share(r, r.in_cands) }}</td>
              <td class="right" data-testid="fh-eval-right">{{ share(r, r.right) }}</td><td class="right">{{ share(r, r.choose) }}</td><td class="right">{{ share(r, r.none) }}</td>
              <td class="right">{{ share(r, r.wrong) }}</td><td class="right">{{ share(r, r.failed) }}</td>
              <td class="right nowrap">{{ usd(r.cost_usd) }}<div class="muted small">{{ r.calls }}</div></td>
              <td><button class="btn small" data-testid="fh-eval-open" @click="see(r)">{{ t('ad.fh.e.open') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div v-if="open?.results" class="card" data-testid="fh-eval-detail">
      <div class="row between wrap"><h3 style="margin:0">#{{ open.id }} · {{ open.model }}</h3>
        <label class="row" style="gap: 6px"><input v-model="onlyBad" type="checkbox" data-testid="fh-eval-bad" />{{ t('ad.fh.e.only_bad') }}</label></div>
      <div class="table-wrap">
        <table class="data">
          <thead><tr><th>#</th><th>{{ t('ad.fh.e.q') }}</th><th>{{ t('ad.fh.e.want') }}</th><th>{{ t('ad.fh.e.server') }}</th><th>{{ t('ad.fh.e.got') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in rows" :key="r.n" data-testid="fh-eval-q">
              <td class="muted">{{ r.n }}</td>
              <td>{{ r.q }}<div class="muted small">{{ t('ad.fh.side.' + r.side) }} · {{ r.lang }}<template v-if="r.from === 'asked'"> · {{ t('ad.fh.e.asked') }}</template></div></td>
              <td class="small">{{ r.want.join(' ') }}</td>
              <td class="small" :class="{ muted: !r.in_cands }">{{ r.top.join(' ') }}</td>
              <td class="small"><span class="fh-chip" :class="{ on: r.right, down: !r.right && r.kind !== 'none' }">{{ t('ad.fh.e.kind.' + (r.kind || 'none')) }}</span> {{ r.got.join(' ') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div v-if="page" class="card fh-set">
      <h3 style="margin:0">{{ t('ad.fh.e.real') }}</h3>
      <p class="muted small" style="margin:0">{{ t('ad.fh.e.real_about') }}</p>
      <div class="row wrap" style="gap: 10px; align-items: center">
        <span data-testid="fh-eval-real">{{ page.real ? t('ad.fh.e.real_n', { n: page.real }) : t('ad.fh.e.real_none') }}</span>
        <button class="btn" :disabled="!page.real" data-testid="fh-eval-copy" @click="copyReal">{{ t('ad.fh.e.copy') }}</button>
      </div>
      <textarea v-if="lines" class="fh-lines" readonly rows="6" :value="lines" data-testid="fh-eval-lines"></textarea>
    </div>
  </div>
</template>

<style scoped>
.fh-eval { display: grid; gap: 12px; }
.fh-eval tr.on td { background: #f6f8fa; }
.fh-lines { width: 100%; font-family: ui-monospace, monospace; font-size: 12px; }
</style>
