<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { get, post } from '../../api'
import { t } from '../../i18n'
import Pager from './Pager.vue'
import { count, fmtDateTime, qs } from './util'

// The "files and clean-up" tab (docs/OBJECT_STORAGE_DESIGN.md §8.2): what the
// object store holds, what the daily clean-up did, what the weekly comparison
// of the buckets with our records found, and the trash.
interface Kind { kind: string; files: number; bytes: number; in_use: number }
interface Stray { id: number; problem: 'orphan' | 'missing'; bucket: string; key: string; size: number; found_at: string }
interface Files {
  ready: number; ready_bytes: number; pending: number; trashed: number; trashed_bytes: number; kinds: Kind[]
  expired: number; moved_to_trash: number; deleted: number; reconciled_at: string | null; strays: Stray[]
  trash_days: number; private_trash_days: number
}
interface Trashed { id: number; kind: string; key: string; mime: string; size: number; private: boolean; store: string; trashed_at: string; gone_at: string }

const files = ref<Files | null>(null)
const trash = reactive({ items: [] as Trashed[], total: 0, page: 1, q: '' })
const error = ref(''), note = ref(''), busy = ref('')
const size = (n: number) => n >= 1 << 30 ? (n / (1 << 30)).toFixed(1) + ' GB' : n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + ' MB' : Math.ceil(n / 1024) + ' KB'
const kindName = (k: string) => t('ad.sf.kind.' + k) === 'ad.sf.kind.' + k ? k : t('ad.sf.kind.' + k)

async function load() {
  try {
    files.value = await get<Files>('/admin/storage/files')
    const r = await get<{ files: Trashed[]; total: number }>('/admin/storage/trash' + qs({ q: trash.q, page: trash.page }))
    trash.items = r.files; trash.total = r.total
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
const search = () => { trash.page = 1; void load() }
const go = (p: number) => { trash.page = p; void load() }

async function act(key: string, fn: () => Promise<string>) {
  if (busy.value) return
  busy.value = key; error.value = ''; note.value = ''
  try { note.value = await fn(); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = ''
}
const reconcile = () => act('reconcile', async () => {
  const r = await post<{ orphans: number; missing: number }>('/admin/storage/reconcile')
  return r.orphans + r.missing === 0 ? t('ad.sf.reconciled_ok') : t('ad.sf.reconciled_n', { n: r.orphans + r.missing })
})
const restore = (f: Trashed) => act('r' + f.id, async () => {
  await post('/admin/storage/trash/' + f.id + '/restore')
  return t('ad.sf.restored')
})
const resolve = (s: Stray) => {
  if (!confirm(t(s.problem === 'orphan' ? 'ad.sf.confirm_orphan' : 'ad.sf.confirm_missing', { key: s.key }))) return
  void act('s' + s.id, async () => { await post('/admin/storage/strays/' + s.id + '/resolve'); return t('ad.sf.resolved') })
}
</script>

<template>
  <div>
    <div v-if="error" class="banner bad" data-testid="sf-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="sf-note">{{ note }}</div>
    <template v-if="files">
      <div class="sf-tiles">
        <div class="card"><small>{{ t('ad.sf.ready') }}</small><b data-testid="sf-ready">{{ count(files.ready) }}</b><span>{{ size(files.ready_bytes) }}</span></div>
        <div class="card"><small>{{ t('ad.sf.pending') }}</small><b>{{ count(files.pending) }}</b><span>{{ t('ad.sf.pending_hint') }}</span></div>
        <div class="card"><small>{{ t('ad.sf.trash') }}</small><b data-testid="sf-trashed">{{ count(files.trashed) }}</b><span>{{ size(files.trashed_bytes) }}</span></div>
        <div class="card" :class="{ warn: files.strays.length }"><small>{{ t('ad.sf.strays') }}</small><b data-testid="sf-strays">{{ count(files.strays.length) }}</b>
          <span>{{ files.reconciled_at ? t('ad.sf.reconciled_at', { at: fmtDateTime(files.reconciled_at) }) : t('ad.sf.never_reconciled') }}</span></div>
      </div>

      <div class="sf-cols">
        <div class="card flush">
          <div class="head pad"><h2>{{ t('ad.sf.by_kind') }}</h2></div>
          <table class="data">
            <thead><tr><th>{{ t('ad.sf.kind') }}</th><th class="right">{{ t('ad.sf.files') }}</th><th class="right">{{ t('ad.sf.in_use') }}</th><th class="right">{{ t('ad.sf.size') }}</th></tr></thead>
            <tbody>
              <tr v-for="k in files.kinds" :key="k.kind" :data-kind="k.kind"><td>{{ kindName(k.kind) }}</td><td class="right num">{{ count(k.files) }}</td>
                <td class="right num">{{ count(k.in_use) }}</td><td class="right num">{{ size(k.bytes) }}</td></tr>
              <tr v-if="!files.kinds.length"><td colspan="4" class="muted center">{{ t('ad.sf.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="card">
          <div class="head"><h2>{{ t('ad.sf.cleaned') }}</h2></div>
          <div class="sf-line"><span>{{ t('ad.sf.c_expired') }}</span><b class="num">{{ count(files.expired) }}</b></div>
          <div class="sf-line"><span>{{ t('ad.sf.c_trashed') }}</span><b class="num">{{ count(files.moved_to_trash) }}</b></div>
          <div class="sf-line"><span>{{ t('ad.sf.c_deleted') }}</span><b class="num">{{ count(files.deleted) }}</b></div>
          <p class="small muted">{{ t('ad.sf.rules', { pub: files.trash_days, priv: files.private_trash_days }) }}</p>
        </div>
      </div>

      <div class="card flush">
        <div class="head pad">
          <h2>{{ t('ad.sf.strays') }}</h2>
          <button class="btn small" :disabled="!!busy" data-testid="sf-reconcile" @click="reconcile">{{ busy === 'reconcile' ? t('ad.sf.reconciling') : t('ad.sf.reconcile') }}</button>
        </div>
        <p class="small muted pad">{{ t('ad.sf.strays_hint') }}</p>
        <table v-if="files.strays.length" class="data">
          <thead><tr><th>{{ t('ad.sf.problem') }}</th><th>{{ t('ad.sf.where') }}</th><th class="right">{{ t('ad.sf.size') }}</th><th>{{ t('ad.sf.found') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="s in files.strays" :key="s.id" :data-stray="s.key">
              <td><span class="tag warn">{{ t('ad.sf.p_' + s.problem) }}</span></td>
              <td class="mono small sf-key">{{ t('ad.sf.bucket_' + s.bucket) }} / {{ s.key }}</td>
              <td class="right num">{{ s.size ? size(s.size) : '—' }}</td>
              <td class="small">{{ fmtDateTime(s.found_at) }}</td>
              <td class="right"><button class="btn small" :disabled="!!busy" data-testid="sf-resolve" @click="resolve(s)">{{ t(s.problem === 'orphan' ? 'ad.sf.delete_file' : 'ad.sf.mark_gone') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="card flush">
        <div class="head pad">
          <h2>{{ t('ad.sf.trash') }}</h2>
          <input v-model.trim="trash.q" :placeholder="t('ad.sf.search')" style="width:240px" data-testid="sf-search" @keyup.enter="search" />
        </div>
        <table class="data">
          <thead><tr><th>{{ t('ad.sf.kind') }}</th><th>{{ t('ad.sf.where') }}</th><th>{{ t('ad.sf.store') }}</th><th class="right">{{ t('ad.sf.size') }}</th>
            <th>{{ t('ad.sf.trashed_at') }}</th><th>{{ t('ad.sf.gone_at') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="f in trash.items" :key="f.id" :data-trash="f.key">
              <td>{{ kindName(f.kind) }} <span v-if="f.private" class="tag">{{ t('ad.sf.private') }}</span></td>
              <td class="mono small sf-key">{{ f.key }}</td>
              <td>{{ f.store || '—' }}</td>
              <td class="right num">{{ size(f.size) }}</td>
              <td class="small">{{ fmtDateTime(f.trashed_at) }}</td>
              <td class="small">{{ fmtDateTime(f.gone_at) }}</td>
              <td class="right"><button class="btn small" :disabled="!!busy" data-testid="sf-restore" @click="restore(f)">{{ t('ad.sf.restore') }}</button></td>
            </tr>
            <tr v-if="!trash.items.length"><td colspan="7" class="muted center">{{ t('ad.sf.trash_empty') }}</td></tr>
          </tbody>
        </table>
        <div class="pad"><Pager :total="trash.total" :page="trash.page" :size="50" @go="go" /></div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.sf-tiles { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-bottom: 16px; }
.sf-tiles .card { margin: 0; display: flex; flex-direction: column; gap: 2px; }
.sf-tiles small { color: var(--muted, #8a929c); font-size: 12.5px; }
.sf-tiles b { font-size: 24px; line-height: 1.3; font-variant-numeric: tabular-nums; }
.sf-tiles span { font-size: 12.5px; color: var(--muted, #8a929c); }
.sf-tiles .warn b { color: var(--warn, #b26a00); }
.sf-cols { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr); gap: 16px; align-items: start; }
.card { margin-bottom: 16px; }
.pad { padding: 12px 16px; margin: 0; }
p.pad { padding-top: 0; }
.sf-line { display: flex; justify-content: space-between; padding: 8px 0; border-top: 1px solid var(--line, #eee); font-size: 13.5px; }
.sf-line:first-of-type { border-top: 0; }
.sf-key { word-break: break-all; max-width: 380px; }
.center { text-align: center; padding: 18px; }
table.data td.right { text-align: end; }
@media (max-width: 1000px) { .sf-cols { grid-template-columns: 1fr; } .sf-tiles { grid-template-columns: 1fr 1fr; } }
</style>
