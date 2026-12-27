<script setup lang="ts">
// 冷启动 › 批量任务 (docs/OPS_API_DESIGN.md YY34, YY40, mockup 05): every
// key's batches (posts, the directory's entries, the news's leads), how far
// each is and what came of each item (posted, being checked, scheduled,
// moved to a later day, duplicate, refused and why, and what it made); the
// back office stops any.
import '../../opsAdmin'
import { onMounted, ref, watch } from 'vue'
import { get, post } from '../../../../api'
import { t } from '../../../../i18n'
import { JOB_ITEM_STATUSES, type OpsJob, type OpsJobItem, type OpsKey } from '../../opsAdmin'
import { fmtDateTime } from '../../util'

const jobs = ref<OpsJob[]>([]), more = ref(false), keys = ref<OpsKey[]>([]), error = ref('')
async function load(next = false) {
  try {
    const r = await get<{ jobs: OpsJob[]; more: boolean }>('/admin/ops/jobs?offset=' + (next ? jobs.value.length : 0))
    jobs.value = next ? [...jobs.value, ...r.jobs] : r.jobs; more.value = r.more; error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(async () => {
  void load()
  try { keys.value = (await get<{ keys: OpsKey[] }>('/admin/ops/keys')).keys } catch { /* the key's number shows instead */ }
})
const keyName = (id: number) => keys.value.find(k => k.id === id)?.name ?? '#' + id
const tone = (s: string) => ({ queued: '', running: 'info', done: 'ok', cancelled: 'warn' }[s] ?? '')
const itemTone = (s: string) => ({ ok: 'ok', valid: 'ok', scheduled: 'info', rolled: 'info', checking: 'warn', duplicate: 'warn', refused: 'bad' }[s] ?? '')
const countsOf = (j: OpsJob) => JOB_ITEM_STATUSES.filter(s => j.counts?.[s]).map(s => ({ s, n: j.counts[s] }))

const sel = ref<OpsJob | null>(null), items = ref<OpsJobItem[]>([]), itemsMore = ref(false), status = ref(''), busy = ref(false)
let asked = 0
async function loadItems(next = false) {
  if (!sel.value) return
  const n = ++asked
  try {
    const qs = new URLSearchParams({ status: status.value, offset: String(next ? items.value.length : 0) })
    const r = await get<{ items: OpsJobItem[]; more: boolean }>(`/admin/ops/jobs/${sel.value.id}/items?` + qs)
    if (n !== asked) return
    items.value = next ? [...items.value, ...r.items] : r.items; itemsMore.value = r.more
  } catch (e) { if (n === asked) error.value = (e as Error).message }
}
async function pick(j: OpsJob) {
  status.value = ''
  try { sel.value = (await get<{ job: OpsJob }>(`/admin/ops/jobs/${j.id}`)).job } catch (e) { error.value = (e as Error).message; return }
  void loadItems()
}
watch(status, () => { void loadItems() })
async function cancel() {
  if (!sel.value || !confirm(t('ad.ops.j.cancel_q', { id: sel.value.id }))) return
  busy.value = true
  try {
    const j = (await post<{ job: OpsJob }>(`/admin/ops/jobs/${sel.value.id}/cancel`, {})).job
    sel.value = j
    const i = jobs.value.findIndex(x => x.id === j.id)
    if (i >= 0) jobs.value[i] = j
    void loadItems()
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const why = (x: OpsJobItem) => {
  const e = x.error ?? {}
  return [e.code, e.message, (e.details as Record<string, unknown> | undefined)?.field].filter(Boolean).join(' · ')
}
</script>

<template>
  <div class="ojt" data-testid="ocs-jobs">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="two">
      <div class="card flush">
        <table class="data" data-testid="ocs-job-list">
          <thead><tr><th>{{ t('ad.ops.j.id') }}</th><th>{{ t('ad.ops.j.key') }}</th><th>{{ t('ad.ops.j.progress') }}</th><th>{{ t('ad.ops.j.counts') }}</th>
            <th>{{ t('ad.ops.j.made') }}</th><th>{{ t('ad.ops.j.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="j in jobs" :key="j.id" class="click" :class="{ on: sel?.id === j.id }" :data-job="j.id" @click="pick(j)">
              <td class="mono">#{{ j.id }} <span class="tag" :data-kind="j.kind">{{ t('ad.ops.j.kind.' + j.kind) }}</span><span v-if="j.validate_only" class="tag">{{ t('ad.ops.j.validate') }}</span><div v-if="j.note" class="muted small">{{ j.note }}</div></td>
              <td class="small">{{ keyName(j.key_id) }}</td>
              <td class="num"><div class="prog"><i :style="{ width: (j.done * 100 / j.total) + '%' }"></i></div><span class="small">{{ j.done }} / {{ j.total }}</span></td>
              <td><span v-for="c in countsOf(j)" :key="c.s" class="tag" :class="itemTone(c.s)">{{ t('ad.ops.ji.' + c.s) }} {{ c.n }}</span></td>
              <td class="small">{{ fmtDateTime(j.created_at) }}</td>
              <td><span class="tag" :class="tone(j.status)" data-testid="ocs-job-state">{{ t('ad.ops.j.st.' + j.status) }}</span></td>
            </tr>
            <tr v-if="!jobs.length"><td colspan="6" class="muted">{{ t('ad.ops.j.none') }}</td></tr>
          </tbody>
        </table>
        <div v-if="more" class="row center"><button class="btn small" @click="load(true)">{{ t('ad.ops.j.more') }}</button></div>
      </div>

      <div v-if="sel" class="card" data-testid="ocs-job">
        <div class="head"><h3>{{ t('ad.ops.j.id') }} #{{ sel.id }} · {{ keyName(sel.key_id) }}</h3>
          <span class="tag" :class="tone(sel.status)">{{ t('ad.ops.j.st.' + sel.status) }}</span></div>
        <p class="small muted">{{ sel.done }} / {{ sel.total }} · {{ fmtDateTime(sel.created_at) }}<template v-if="sel.finished_at"> → {{ fmtDateTime(sel.finished_at) }}</template>
          <template v-if="sel.spread"> · {{ t('ad.ops.j.spread', { from: fmtDateTime(sel.spread.from), to: fmtDateTime(sel.spread.to) }) }}</template></p>
        <div class="row wrap"><div class="tabs">
          <button type="button" :class="{ on: status === '' }" @click="status = ''">{{ t('ad.ops.j.all') }}</button>
          <button v-for="c in countsOf(sel)" :key="c.s" type="button" :class="{ on: status === c.s }" :data-status="c.s" @click="status = c.s">{{ t('ad.ops.ji.' + c.s) }} {{ c.n }}</button>
        </div>
          <span class="grow"></span>
          <button v-if="sel.status === 'queued' || sel.status === 'running'" class="btn bad small" :disabled="busy" data-testid="ocs-job-cancel" @click="cancel">{{ t('ad.ops.j.cancel') }}</button></div>
        <table class="data small" data-testid="ocs-job-items">
          <thead><tr><th>{{ t('ad.ops.j.seq') }}</th><th>{{ t('ad.ops.j.ref') }}</th><th>{{ t('ad.ops.j.status') }}</th><th>{{ t('ad.ops.j.made_it') }}</th><th>{{ t('ad.ops.j.why') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in items" :key="x.seq" :data-item="x.status">
              <td class="num">{{ x.seq + 1 }}</td>
              <td class="mono">{{ x.ref }}</td>
              <td><span class="tag" :class="itemTone(x.status)">{{ t('ad.ops.ji.' + x.status) }}</span>
                <div v-if="x.publish_at" class="muted">{{ fmtDateTime(x.publish_at) }}</div></td>
              <td><a v-if="x.post_id" :href="'/p/' + x.post_id" target="_blank" rel="noopener">#{{ x.post_id }}</a>
                <a v-else-if="x.entry_id && x.code" :href="'/directory/' + x.code" target="_blank" rel="noopener" class="mono">{{ x.code }}</a>
                <router-link v-else-if="x.lead_id" to="/admin/news/inbox">{{ t(x.code === 'joined' ? 'ad.ops.j.lead_joined' : 'ad.ops.j.lead', { id: x.lead_id }) }}</router-link></td>
              <td class="why">{{ why(x) }}</td>
            </tr>
          </tbody>
        </table>
        <div v-if="itemsMore" class="row center"><button class="btn small" @click="loadItems(true)">{{ t('ad.ops.j.more') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ojt { display: grid; gap: 12px; }
.two { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px; align-items: start; }
@media (max-width: 1200px) { .two { grid-template-columns: 1fr; } }
.ojt tr.on td { background: #f5f7fa; }
.ojt .tag { margin: 0 4px 2px 0; }
.head { display: flex; gap: 8px; align-items: center; justify-content: space-between; }
h3 { margin: 0; font-size: 15px; }
p { margin: 6px 0; }
.row { gap: 8px; align-items: center; margin-bottom: 8px; }
.prog { width: 90px; height: 6px; background: #eee; border-radius: 3px; overflow: hidden; }
.prog i { display: block; height: 100%; background: #7b5cc4; }
.why { max-width: 320px; overflow-wrap: anywhere; }
</style>
