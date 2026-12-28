<script setup lang="ts">
// 冷启动 › 新闻 (docs/OPS_API_DESIGN.md YY71–YY77, mockup 07): every news
// the keys wrote, with its editor, where it stands, whether the editor took
// it (saved it since: it is theirs, NEWS_TAKEN) and a change of the key's
// waiting; putting it out is the editor's, on the desk.
import '../../opsAdmin'
import { onMounted, reactive, ref, watch } from 'vue'
import { get } from '../../../../api'
import { t } from '../../../../i18n'
import { addPage } from '../../../../im/pageMerge'
import { before } from '../../../../opsLists'
import type { OpsKey, OpsNewsRow } from '../../opsAdmin'
import { fmtDateTime } from '../../util'

const STATUSES = ['draft', 'review', 'scheduled', 'published', 'removed']
const rows = ref<OpsNewsRow[]>([]), more = ref(false), error = ref(''), keys = ref<OpsKey[]>([]), reading = ref(false)
const f = reactive({ key_id: 0, status: '' })
let asked = 0
async function load(next = false) {
  const n = ++asked
  reading.value = true
  try {
    const qs = new URLSearchParams({ status: f.status, before: next ? before(rows.value) : '0' })
    if (f.key_id) qs.set('key_id', String(f.key_id))
    const r = await get<{ articles: OpsNewsRow[]; more: boolean }>('/admin/ops/news?' + qs)
    if (n !== asked) return
    rows.value = next ? addPage(rows.value, r.articles, x => x.id) : r.articles; more.value = r.more; error.value = ''
  } catch (e) { if (n === asked) error.value = (e as Error).message }
  if (n === asked) reading.value = false
}
watch(f, () => { void load() })
onMounted(async () => {
  void load()
  try { keys.value = (await get<{ keys: OpsKey[] }>('/admin/ops/keys')).keys.filter(k => k.perms.includes('news')) } catch { /* the key's name shows from the row */ }
})
const tone = (s: string) => ({ draft: '', review: 'warn', scheduled: 'info', published: 'ok', removed: 'bad' }[s] ?? '')
const stText = (s: string) => { const k = 'ad.ops.n.st.' + s; const v = t(k); return v === k ? s : v }
const kindText = (k: string) => { const x = 'ad.ops.n.k.' + k; const v = t(x); return v === x ? k : v }
</script>

<template>
  <div class="onw" data-testid="ocs-news">
    <div class="row wrap filters">
      <select v-model.number="f.key_id" data-testid="ocs-n-key"><option :value="0">{{ t('ad.ops.y.key_all') }}</option>
        <option v-for="k in keys" :key="k.id" :value="k.id">{{ k.name }}</option></select>
      <select v-model="f.status" data-testid="ocs-n-status"><option value="">{{ t('ad.ops.n.status_all') }}</option>
        <option v-for="s in STATUSES" :key="s" :value="s">{{ stText(s) }}</option></select>
      <span class="grow"></span>
      <router-link :to="{ path: '/admin/news', query: { view: 'ops_me' } }" class="btn small" data-testid="ocs-n-desk">{{ t('ad.ops.n.to_desk') }} ›</router-link>
      <router-link to="/admin/news/inbox" class="btn small">{{ t('ad.ops.n.to_inbox') }} ›</router-link>
    </div>
    <p class="small muted">{{ t('ad.ops.n.hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <table class="data" data-testid="ocs-n-list">
        <thead><tr><th>{{ t('ad.ops.n.title') }}</th><th>{{ t('ad.ops.n.kind') }}</th><th>{{ t('ad.ops.n.editor') }}</th><th>{{ t('ad.ops.n.state') }}</th>
          <th>{{ t('ad.ops.n.made') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="x in rows" :key="x.id" :data-id="x.id" :data-status="x.status">
            <td><b>{{ x.title }}</b><div class="muted small">{{ x.key }}<template v-if="x.ref"> · {{ x.ref }}</template>
              <template v-if="x.link"> · <a :href="x.link" target="_blank" rel="noopener nofollow">{{ t('ops.src.open') }}</a></template></div></td>
            <td class="small">{{ kindText(x.kind) }}<span v-if="x.ai" class="tag info">{{ t('ad.ops.n.ai') }}</span></td>
            <td class="small">{{ x.editor_name || x.editor }}</td>
            <td><span class="tag" :class="tone(x.status)" data-testid="ocs-n-state">{{ stText(x.status) }}</span>
              <span v-if="x.taken" class="tag" data-testid="ocs-n-taken">{{ t('ad.ops.n.taken') }}</span>
              <span v-if="x.pending" class="tag warn" data-testid="ocs-n-pending">{{ x.pending_ops ? t('ad.ops.n.pending_ops') : t('ad.ops.n.pending') }}</span>
              <div v-if="x.status === 'draft' || x.status === 'review'" class="muted small">{{ x.missing.length ? t('ad.ops.n.missing', { n: x.missing.length }) : t('ad.ops.n.ready') }}</div></td>
            <td class="small">{{ fmtDateTime(x.created_at) }}<div v-if="x.published_at" class="muted">→ {{ fmtDateTime(x.published_at) }}</div></td>
            <td><router-link :to="'/admin/news/' + x.id" class="btn small" data-testid="ocs-n-open">{{ t('ad.ops.n.open') }}</router-link></td>
          </tr>
          <tr v-if="!rows.length"><td colspan="6" class="muted">{{ t('ad.ops.n.none') }}</td></tr>
        </tbody>
      </table>
      <div v-if="more" class="row center"><button class="btn small" :disabled="reading" data-testid="ocs-n-more" @click="load(true)">{{ t('ad.ops.n.more') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.onw { display: grid; gap: 10px; }
.filters { gap: 8px; align-items: center; }
.filters select { width: 180px; }
.onw .tag { margin: 0 4px 2px 0; }
p { margin: 0; }
</style>
