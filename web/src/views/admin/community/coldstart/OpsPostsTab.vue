<script setup lang="ts">
// 冷启动 › 运营内容 (docs/OPS_API_DESIGN.md YY36, YY41): every post of the
// accounts with its source as its page says it, its state and what it
// brought; those checked first wait in the community's queue.
import '../../opsAdmin'
import { onMounted, reactive, ref, watch } from 'vue'
import { get } from '../../../../api'
import { t } from '../../../../i18n'
import { addPage } from '../../../../im/pageMerge'
import { before } from '../../../../opsLists'
import type { AdminPlaza } from '../community'
import { allOpsAccounts, opsAccountName, type OpsAccount, type OpsPostRow, type OpsSource } from '../../opsAdmin'
import { fmtDateTime } from '../../util'

defineProps<{ plazas: AdminPlaza[] }>()
const posts = ref<OpsPostRow[]>([]), more = ref(false), error = ref(''), reading = ref(false)
const accounts = ref<OpsAccount[]>([]), sources = ref<OpsSource[]>([])
const f = reactive({ account_id: 0, plaza_id: 0, source_id: 0, status: '' })
let asked = 0
async function load(next = false) {
  const n = ++asked
  reading.value = true
  try {
    const qs = new URLSearchParams({ status: f.status, before: next ? before(posts.value) : '0' })
    for (const k of ['account_id', 'plaza_id', 'source_id'] as const) if (f[k]) qs.set(k, String(f[k]))
    const r = await get<{ posts: OpsPostRow[]; more: boolean }>('/admin/ops/posts?' + qs)
    if (n !== asked) return
    posts.value = next ? addPage(posts.value, r.posts, x => x.id) : r.posts; more.value = r.more; error.value = ''
  } catch (e) { if (n === asked) error.value = (e as Error).message }
  if (n === asked) reading.value = false
}
watch(f, () => { void load() })
onMounted(async () => {
  void load()
  const [a, s] = await Promise.allSettled([allOpsAccounts(), get<{ sources: OpsSource[] }>('/admin/ops/sources')])
  if (a.status === 'fulfilled') accounts.value = a.value
  if (s.status === 'fulfilled') sources.value = s.value.sources
})
const STATUSES = ['published', 'preparing', 'pending', 'checking', 'scheduled', 'folded', 'removed', 'deleted']
const tone = (s: string) => ({ published: 'ok', preparing: 'info', pending: 'warn', checking: 'warn', scheduled: 'info', removed: 'bad', deleted: '' }[s] ?? '')
// the whole of a post is read here: only one that is out has a page
const wide = ref(new Set<number>())
const widen = (id: number) => { const w = new Set(wide.value); if (!w.delete(id)) w.add(id); wide.value = w }
const long = (b: string) => b.length > 90 || b.split('\n').length > 3
const stText = (s: string) => { const k = 'ad.ops.c.st.' + s; const v = t(k); return v === k ? s : v }
</script>

<template>
  <div class="opt" data-testid="ocs-posts">
    <div class="row wrap filters">
      <select v-model.number="f.account_id" data-testid="ocs-p-account"><option :value="0">{{ t('ad.ops.c.account_all') }}</option>
        <option v-for="a in accounts" :key="a.id" :value="a.id">{{ opsAccountName(a.id, a.name) }}</option></select>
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
            <td class="body"><div class="tx" :class="{ wide: wide.has(p.id) }">{{ p.body }}</div>
              <button v-if="long(p.body)" type="button" class="btn link small" data-testid="ocs-p-all" @click="widen(p.id)">{{ t(wide.has(p.id) ? 'ad.ops.c.less' : 'ad.ops.c.all') }}</button>
              <div class="src small">{{ t('ad.ops.c.src') }}：{{ p.src.name }}<template v-if="p.src.date"> · {{ p.src.date }}</template>
                <a v-if="p.src.url" :href="p.src.url" target="_blank" rel="noopener nofollow"> ↗</a>
                <span v-if="p.src.ai" class="tag info">{{ t('ad.ops.c.ai') }}</span></div>
              <div v-if="p.check" class="small warnc">{{ t('ad.ops.c.checked', { why: p.check }) }}</div></td>
            <td class="small">{{ opsAccountName(p.account_id, p.account) }}<div class="muted">{{ p.key }}</div></td>
            <td class="small">{{ p.plaza }}</td>
            <td><span class="tag" :class="tone(p.status)" data-testid="ocs-p-state">{{ stText(p.status) }}</span></td>
            <td class="small">{{ fmtDateTime(p.publish_at) }}<div>
              <a v-if="p.status === 'published'" :href="'/p/' + p.id" target="_blank" rel="noopener" data-testid="ocs-p-see">{{ t('ad.ops.c.see') }} ›</a>
              <router-link v-else-if="p.case_id" :to="{ path: '/admin/community', query: { case: String(p.case_id) } }" data-testid="ocs-p-case">{{ t('ad.ops.c.case') }} ›</router-link></div></td>
            <td class="right num">{{ p.likes }} / {{ p.comments }}</td>
          </tr>
          <tr v-if="!posts.length"><td colspan="6" class="muted">{{ t('ad.ops.c.none') }}</td></tr>
        </tbody>
      </table>
      <div v-if="more" class="row center"><button class="btn small" :disabled="reading" data-testid="ocs-p-more" @click="load(true)">{{ t('ad.ops.j.more') }}</button></div>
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
.tx.wide { -webkit-line-clamp: unset; }
.src { color: var(--muted); margin-top: 4px; }
.src .tag { margin-inline-start: 6px; }
.warnc { color: var(--warn, #b26a00); }
</style>
