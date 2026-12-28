<script setup lang="ts">
// 冷启动 › 黄页 (docs/OPS_API_DESIGN.md YY61–YY70, mockup 07): every entry
// the keys put in, with its source and where it stands now (in review,
// listed, claimed, folded…), checked by the platform or not; the numbers of
// those to check (黄页 › 待核实) and of those that may be there already
// (黄页 › 导入) lead there.
import '../../opsAdmin'
import { onMounted, reactive, ref, watch } from 'vue'
import { get } from '../../../../api'
import { t } from '../../../../i18n'
import { opsSrcLine } from '../../../../ops'
import { addPage } from '../../../../im/pageMerge'
import { before } from '../../../../opsLists'
import type { OpsKey, OpsYpRow } from '../../opsAdmin'
import { fmtDateTime } from '../../util'

const STATES = ['review', 'live', 'claimed', 'store', 'folded', 'paused', 'removed', 'deleted']
const rows = ref<OpsYpRow[]>([]), more = ref(false), error = ref(''), keys = ref<OpsKey[]>([]), reading = ref(false)
const counts = reactive({ imported: 0, imports: 0 })
const f = reactive({ key_id: 0, state: '' })
let asked = 0
async function load(next = false) {
  const n = ++asked
  reading.value = true
  try {
    const qs = new URLSearchParams({ state: f.state, before: next ? before(rows.value) : '0' })
    if (f.key_id) qs.set('key_id', String(f.key_id))
    const r = await get<{ entries: OpsYpRow[]; more: boolean }>('/admin/ops/directory?' + qs)
    if (n !== asked) return
    rows.value = next ? addPage(rows.value, r.entries, x => x.id) : r.entries; more.value = r.more; error.value = ''
  } catch (e) { if (n === asked) error.value = (e as Error).message }
  if (n === asked) reading.value = false
}
watch(f, () => { void load() })
onMounted(async () => {
  void load()
  const [k, c] = await Promise.allSettled([get<{ keys: OpsKey[] }>('/admin/ops/keys'),
    get<{ imported: number; imports: number }>('/admin/community/yp?tab=imported&q=&country=&offset=0')])
  if (k.status === 'fulfilled') keys.value = k.value.keys.filter(x => x.perms.includes('directory'))
  if (c.status === 'fulfilled') Object.assign(counts, { imported: c.value.imported, imports: c.value.imports })
})
const tone = (s: string) => ({ live: 'ok', claimed: 'info', store: 'info', review: 'warn', folded: 'warn', paused: 'warn', removed: 'bad', deleted: '' }[s] ?? '')
const stText = (s: string) => { const k = 'ad.ops.y.st.' + s; const v = t(k); return v === k ? s : v }
const gone = (s: string) => s === 'deleted' || s === 'removed'
// customers have no page of one being checked (review bea0966 F29-27)
const out = (s: string) => !gone(s) && s !== 'review'
</script>

<template>
  <div class="ody" data-testid="ocs-directory">
    <div class="row wrap filters">
      <select v-model.number="f.key_id" data-testid="ocs-y-key"><option :value="0">{{ t('ad.ops.y.key_all') }}</option>
        <option v-for="k in keys" :key="k.id" :value="k.id">{{ k.name }}</option></select>
      <select v-model="f.state" data-testid="ocs-y-state"><option value="">{{ t('ad.ops.y.state_all') }}</option>
        <option v-for="s in STATES" :key="s" :value="s">{{ stText(s) }}</option></select>
      <span class="grow"></span>
      <router-link :to="{ path: '/admin/community/yp', query: { tab: 'imported' } }" class="btn small" data-testid="ocs-y-check">{{ t('ad.ops.y.to_check') }}
        <i v-if="counts.imported" class="n hot">{{ counts.imported }}</i></router-link>
      <router-link :to="{ path: '/admin/community/yp', query: { tab: 'imports' } }" class="btn small" data-testid="ocs-y-imports">{{ t('ad.ops.y.to_imports') }}
        <i v-if="counts.imports" class="n">{{ counts.imports }}</i></router-link>
    </div>
    <p class="small muted">{{ t('ad.ops.y.hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <table class="data" data-testid="ocs-y-list">
        <thead><tr><th>{{ t('ad.ops.y.name') }}</th><th>{{ t('ad.ops.y.source') }}</th><th>{{ t('ad.ops.y.state') }}</th>
          <th class="right">{{ t('ad.ops.y.flags') }}</th><th>{{ t('ad.ops.y.made') }}</th></tr></thead>
        <tbody>
          <tr v-for="e in rows" :key="e.id" :data-code="e.code" :data-state="e.state">
            <td><a v-if="out(e.state)" :href="'/directory/' + e.code" target="_blank" rel="noopener"><b>{{ e.name }}</b></a><b v-else>{{ e.name }}</b>
              <div class="muted small">{{ e.category }} · {{ e.code }}<template v-if="e.ref"> · {{ e.ref }}</template>
                <template v-if="e.case_id"> · <router-link :to="{ path: '/admin/community', query: { case: String(e.case_id) } }" data-testid="ocs-y-case">{{ t('ad.ops.y.case') }} ›</router-link></template></div></td>
            <td class="small">{{ opsSrcLine(e.source) }}<template v-if="e.source.url"> · <a :href="e.source.url" target="_blank" rel="noopener nofollow">{{ t('ops.src.open') }}</a></template></td>
            <td><span class="tag" :class="tone(e.state)" data-testid="ocs-y-state-tag">{{ stText(e.state) }}</span>
              <span v-if="!gone(e.state) && e.state !== 'claimed' && e.state !== 'store'" class="tag" :class="e.verified ? 'ok' : 'warn'" data-testid="ocs-y-verified">
                {{ e.verified ? t('ad.ops.y.checked') : t('ad.ops.y.unchecked') }}</span></td>
            <td class="right num" :class="{ hot: e.flags > 0 }">{{ e.flags }}</td>
            <td class="small">{{ fmtDateTime(e.created_at) }}<div v-if="e.job_id" class="muted">{{ t('ad.ops.y.job', { id: e.job_id }) }}</div></td>
          </tr>
          <tr v-if="!rows.length"><td colspan="5" class="muted">{{ t('ad.ops.y.none') }}</td></tr>
        </tbody>
      </table>
      <div v-if="more" class="row center"><button class="btn small" :disabled="reading" data-testid="ocs-y-more" @click="load(true)">{{ t('ad.ops.y.more') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
/* table.data td says start, which a td.right loses to */
.data td.right { text-align: end; }
.ody { display: grid; gap: 10px; }
.filters { gap: 8px; align-items: center; }
.filters select { width: 180px; }
.ody .tag { margin: 0 4px 2px 0; }
.hot { color: #b3261e; font-weight: 600; }
.n { font-style: normal; margin-inline-start: 4px; background: #eef0f3; border-radius: 9px; padding: 0 6px; font-size: 12px; }
.n.hot { background: #b3261e; color: #fff; }
p { margin: 0; }
</style>
