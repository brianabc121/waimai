<script setup lang="ts">
// 冷启动 › 运营内容 (docs/OPS_API_DESIGN.md YY36, YY41): every post of the
// accounts with its source as its page says it, its state and what it
// brought; those checked first wait in the community's queue.
import '../../opsAdmin'
import { onMounted, reactive, ref, watch } from 'vue'
import { get } from '../../../../api'
import { t } from '../../../../i18n'
import type { AdminPlaza } from '../community'
import type { OpsAccount, OpsPostRow, OpsSource } from '../../opsAdmin'
import { fmtDateTime } from '../../util'

defineProps<{ plazas: AdminPlaza[] }>()
const posts = ref<OpsPostRow[]>([]), more = ref(false), error = ref('')
const accounts = ref<OpsAccount[]>([]), sources = ref<OpsSource[]>([])
const f = reactive({ account_id: 0, plaza_id: 0, source_id: 0, status: '' })
let asked = 0
async function load(next = false) {
  const n = ++asked
  try {
    const qs = new URLSearchParams({ status: f.status, offset: String(next ? posts.value.length : 0) })
    for (const k of ['account_id', 'plaza_id', 'source_id'] as const) if (f[k]) qs.set(k, String(f[k]))
    const r = await get<{ posts: OpsPostRow[]; more: boolean }>('/admin/ops/posts?' + qs)
    if (n !== asked) return
    posts.value = next ? [...posts.value, ...r.posts] : r.posts; more.value = r.more; error.value = ''
  } catch (e) { if (n === asked) error.value = (e as Error).message }
}
watch(f, () => { void load() })
onMounted(async () => {
  void load()
  try {
    const [a, s] = await Promise.all([get<{ accounts: OpsAccount[] }>('/admin/ops/accounts'), get<{ sources: OpsSource[] }>('/admin/ops/sources')])
    accounts.value = a.accounts; sources.value = s.sources
  } catch { /* the filters stay short */ }
})
const STATUSES = ['published', 'pending', 'checking', 'scheduled', 'folded', 'removed', 'deleted']
const tone = (s: string) => ({ published: 'ok', pending: 'warn', checking: 'warn', scheduled: 'info', removed: 'bad', deleted: '' }[s] ?? '')
const stText = (s: string) => { const k = 'ad.ops.c.st.' + s; const v = t(k); return v === k ? s : v }
</script>

<template>
  <div class="opt" data-testid="ocs-posts">
    <div class="row wrap filters">
      <select v-model.number="f.account_id" data-testid="ocs-p-account"><option :value="0">{{ t('ad.ops.c.account_all') }}</option>
        <option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.name }}</option></select>
      <select v-model.number="f.plaza_id"><option :value="0">{{ t('ad.ops.a.all_cities') }}</option>
        <option v-for="p in plazas" :key="p.id" :value="p.id">{{ p.name }}</option></select>
      <select v-model.number="f.source_id"><option :value="0">{{ t('ad.ops.c.src_all') }}</option>
        <option v-for="s in sources" :key="s.id" :value="s.id">{{ s.name }}</option></select>
      <select v-model="f.status" data-testid="ocs-p-status"><option value="">{{ t('ad.ops.c.status_all') }}</option>
        <option v-for="s in STATUSES" :key="s" :value="s">{{ stText(s) }}</option></select>
      <span class="grow"></span>
      <router-link :to="{ path: '/admin/community', query: { source: 'ops_check' } }" class="btn small" data-testid="ocs-p-queue">{{ t('ad.ops.c.queue') }} ›</router-link>
    </div>
    <p class="small muted">{{ t('ad.ops.c.queue_hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="card flush">
      <table class="data" data-testid="ocs-post-list">
        <thead><tr><th>{{ t('ad.ops.c.body') }}</th><th>{{ t('ad.ops.a.account') }}</th><th>{{ t('ad.ops.a.city') }}</th><th>{{ t('ad.ops.a.state') }}</th>
          <th>{{ t('ad.ops.c.when') }}</th><th class="right">{{ t('ad.ops.c.numbers') }}</th></tr></thead>
        <tbody>
          <tr v-for="p in posts" :key="p.id" :data-post="p.id">
            <td class="body"><div class="tx">{{ p.body }}</div>
              <div class="src small">{{ t('ad.ops.c.src') }}：{{ p.src.name }}<template v-if="p.src.date"> · {{ p.src.date }}</template>
                <a v-if="p.src.url" :href="p.src.url" target="_blank" rel="noopener nofollow"> ↗</a>
                <span v-if="p.src.ai" class="tag info">{{ t('ad.ops.c.ai') }}</span></div>
              <div v-if="p.check" class="small warnc">{{ t('ad.ops.c.checked', { why: p.check }) }}</div></td>
            <td class="small">{{ p.account }}<div class="muted">{{ p.key }}</div></td>
            <td class="small">{{ p.plaza }}</td>
            <td><span class="tag" :class="tone(p.status)" data-testid="ocs-p-state">{{ stText(p.status) }}</span></td>
            <td class="small">{{ fmtDateTime(p.publish_at) }}<div><a :href="'/p/' + p.id" target="_blank" rel="noopener">{{ t('ad.ops.c.see') }} ›</a></div></td>
            <td class="right num">{{ p.likes }} / {{ p.comments }}</td>
          </tr>
          <tr v-if="!posts.length"><td colspan="6" class="muted">{{ t('ad.ops.c.none') }}</td></tr>
        </tbody>
      </table>
      <div v-if="more" class="row center"><button class="btn small" @click="load(true)">{{ t('ad.ops.j.more') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
/* table.data td says start, which a td.right loses to */
.data td.right { text-align: end; }
.opt { display: grid; gap: 10px; }
.opt p { margin: 0; }
.filters { gap: 8px; align-items: center; }
.filters select { width: 170px; }
.body { max-width: 460px; }
.tx { white-space: pre-line; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.src { color: var(--muted); margin-top: 4px; }
.src .tag { margin-inline-start: 6px; }
.warnc { color: var(--warn, #b26a00); }
</style>
