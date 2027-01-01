<script setup lang="ts">
// 每周一体检, on the 成长 tab (docs/HELPER_GROW_DESIGN.md ZS78, 效果图 10,
// 第三批下): the server's search on the test set and the model's evaluation,
// against the week before; what came out worse; the sentences the search
// lost, each with the things learned since without which it finds them
// again, to take back at a press. 立刻体检一次 runs it now, as this week's.
import { computed, ref } from 'vue'
import { post } from '../../api'
import { t } from '../../i18n'
import { fmtDateTime } from './util'
import { points, type WeekLearnt, type Weekly, type WeekModel, type WeekSearch } from './helperAdmin'

const props = defineProps<{ weekly: Weekly | null }>()
const emit = defineEmits<{ ran: [] }>()
const busy = ref(false), error = ref('')
async function run() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await post('/admin/helper/learn/weekly')
    emit('ran')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
async function withdraw(l: WeekLearnt) {
  if (busy.value || !confirm(t('ad.fh.wk.withdraw_q', { p: l.phrase }))) return
  busy.value = true
  error.value = ''
  try {
    await post(`/admin/helper/learned/${l.id}/withdraw`)
    emit('ran')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const c = computed(() => props.weekly?.check ?? null)
interface Row { k: string; now: string; was: string; bad: boolean }
const pt = (k: number, n: number) => n > 0 ? points(k, n).toFixed(1) + '%' : '—'
// those with no answer are neither right nor wrong (review 1184f67 B57d-16)
const answered = (m: WeekModel) => m.n - m.failed
const rows = computed<Row[]>(() => {
  const x = c.value
  if (!x) return []
  // against the week before on the sentences both weeks have (B57d-15)
  const b = x.before, s: WeekSearch = x.same?.n ? x.same : x.search
  const out: Row[] = [
    { k: 'top1', now: pt(s.top1, s.n), was: b ? pt(b.top1, b.n) : '—', bad: x.worse.includes('top1') },
    { k: 'top3', now: pt(s.top3, s.n), was: b ? pt(b.top3, b.n) : '—', bad: x.worse.includes('top3') },
  ]
  const m: WeekModel | undefined = x.model, mb = x.model_before
  const waiting = x.model_why ? '—' : '…'
  if (m || mb) {
    out.push({ k: 'model_right', now: m ? pt(m.right + m.choose, answered(m)) : waiting, was: mb ? pt(mb.right + mb.choose, answered(mb)) : '—', bad: x.worse.includes('model_right') })
    out.push({ k: 'model_wrong', now: m ? pt(m.wrong, answered(m)) : waiting, was: mb ? pt(mb.wrong, answered(mb)) : '—', bad: x.worse.includes('model_wrong') })
  }
  return out
})
</script>

<template>
  <div class="card" data-testid="fh-weekly">
    <div class="head"><h3>{{ t('ad.fh.wk.title') }}</h3>
      <button class="btn small" :disabled="busy" data-testid="fh-weekly-run" @click="run">{{ busy ? '…' : t('ad.fh.wk.run') }}</button></div>
    <p class="muted small">{{ t('ad.fh.wk.hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="!weekly" class="muted small" data-testid="fh-weekly-none">{{ t('ad.fh.wk.none') }}</div>
    <template v-else-if="c">
      <div class="muted small">{{ t('ad.fh.wk.when', { d: weekly.day, at: weekly.ended_at ? fmtDateTime(weekly.ended_at) : '…' }) }}
        {{ t('ad.fh.wk.n', { n: c.search.n }) }}
        <span v-if="c.new?.n" data-testid="fh-weekly-new">{{ t('ad.fh.wk.new', { n: c.new.n, k: c.new.top3 }) }}</span></div>
      <table class="data">
        <thead><tr><th></th><th class="right">{{ t('ad.fh.wk.now') }}</th><th class="right">{{ t('ad.fh.wk.before') }}</th></tr></thead>
        <tbody><tr v-for="r in rows" :key="r.k" :data-testid="'fh-weekly-' + r.k"><td>{{ t('ad.fh.wk.k.' + r.k) }}</td>
          <td class="right"><b :class="{ 'fh-bad': r.bad }">{{ r.now }}</b></td><td class="right muted">{{ r.was }}</td></tr></tbody>
      </table>
      <p v-if="c.model?.failed" class="muted small" data-testid="fh-weekly-model-failed">{{ t('ad.fh.wk.model_failed', { n: c.model.failed }) }}</p>
      <p v-if="c.model_why" class="muted small" data-testid="fh-weekly-model-why">{{ t('ad.fh.wk.model_why.' + c.model_why) }}</p>
      <p class="small" :class="c.worse.length ? 'fh-bad' : 'fh-good'" data-testid="fh-weekly-verdict">
        {{ c.worse.length ? t('ad.fh.wk.worse', { w: c.worse.map(w => t('ad.fh.wk.w.' + w)).join('、') }) : c.before ? t('ad.fh.wk.fine') : t('ad.fh.wk.first') }}</p>
      <div v-if="c.lost.length" data-testid="fh-weekly-lost">
        <h4>{{ t('ad.fh.wk.lost', { n: c.lost_n }) }}</h4>
        <div v-for="(l, i) in c.lost" :key="i" class="fh-lost">
          <div><b>“{{ l.q }}”</b> <span class="muted small">{{ t('ad.fh.side.' + l.side) }} · {{ l.lang }}</span></div>
          <div class="small">{{ t('ad.fh.wk.want', { w: l.want.map(r => r.title).join('、') }) }}
            <span class="muted">{{ t('ad.fh.wk.top', { w: l.top.map(r => r.title).join('、') || '—' }) }}</span></div>
          <div v-if="!l.culprits.length" class="muted small">{{ t('ad.fh.wk.no_culprit') }}</div>
          <div v-for="x in l.culprits" :key="x.id" class="small fh-culprit" data-testid="fh-weekly-culprit">
            {{ t('ad.fh.wk.culprit', { k: t('ad.fh.l.k.' + x.kind), p: x.phrase, e: x.entries.map(r => r.title).join('、') }) }}
            <button v-if="x.status === 'watch' || x.status === 'live'" class="btn small" :disabled="busy" data-testid="fh-weekly-withdraw" @click="withdraw(x)">{{ t('ad.fh.l.withdraw') }}</button>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.fh-good { color: #2a6b3a; }
.fh-bad { color: #a02c20; }
.fh-lost { border-top: 1px solid #eee; padding: 6px 0; }
.fh-culprit { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; margin-top: 2px; }
h4 { margin: 10px 0 4px; font-size: 13px; }
</style>
