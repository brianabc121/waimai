<script setup lang="ts">
// The "bulk import" tab of the goods page: the spreadsheet import, the
// import from pictures, and the history of both. The platform's back office
// shows the same panel for the store it is working on, and the head office
// (hq) for its goods (docs/CHAIN_DESIGN.md §24.9).
import { onMounted, reactive, ref } from 'vue'
import { get, post } from '../api'
import { t } from '../i18n'
import '../bulkImport'
import '../hqMenu'
import type { ImportRecord, UndoResult, VisionStatus } from '../bulkImport'
import MenuImportDialog from './MenuImportDialog.vue'
import ImageImport from './ImageImport.vue'

const props = defineProps<{ base: string; cur: string; cats: string[]; canEdit: boolean; hq?: boolean }>()
const emit = defineEmits<{ changed: [] }>()

const list = ref<ImportRecord[]>([])
const vision = ref<VisionStatus | null>(null)
const error = ref('')
const excel = ref(false)
const image = ref(0) // the picture import that is open
const busy = ref(false)

async function load() {
  try {
    const r = await get<{ imports: ImportRecord[]; vision: VisionStatus }>(`${props.base}/imports`)
    list.value = r.imports; vision.value = r.vision; error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
defineExpose({ load })

async function startImage() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    // an import left half way is picked up again
    const open = list.value.find(r => r.kind === 'image' && r.status === 'parsed')
    image.value = open ? open.id : (await post<{ id: number }>(`${props.base}/image-imports`)).id
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
function closed() { image.value = 0; void load() }
function changed() { emit('changed'); void load() }

const undo = reactive<{ rec: ImportRecord | null; res: UndoResult | null }>({ rec: null, res: null })
async function askUndo(r: ImportRecord) {
  error.value = ''
  try { undo.res = await get<UndoResult>(`${props.base}/image-imports/${r.id}/undo`); undo.rec = r } catch (e) { error.value = (e as Error).message }
}
async function doUndo() {
  if (!undo.rec) return
  busy.value = true
  try { await post(`${props.base}/image-imports/${undo.rec.id}/undo`); changed() } catch (e) { error.value = (e as Error).message }
  undo.rec = null
  busy.value = false
}

const when = (s: string) => new Date(s).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const status = (r: ImportRecord) => r.kind === 'image' && r.status === 'parsed' && r.reading > 0 ? 'pending' : r.status
const tagClass = (r: ImportRecord) => ({ applied: 'ok', failed: 'bad', parsed: 'warn', pending: 'info' } as Record<string, string>)[status(r)] ?? ''
const who = (r: ImportRecord) => r.uploader === 'platform' ? t('bi.platform') : r.uploader || '—'
// the head office's words where the store's say "store"
const tx = (key: string) => t(props.hq && ['bi.intro', 'bi.xl_desc', 'bi.img_b1', 'bi.img_b2'].includes(key) ? 'ls.' + key : key)
</script>

<template>
  <div class="bi" data-testid="bulk-import">
    <p class="bi-intro">{{ tx('bi.intro') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="bi-ways">
      <div class="bi-way" data-testid="way-excel" data-help="imp-excel">
        <div class="ic"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="3" y="4" width="18" height="16" rx="2" /><path d="M3 10h18M3 15h18M9 4v16M15 4v16" /></svg></div>
        <div class="tx">
          <h2>{{ t('bi.xl_title') }}</h2>
          <p>{{ tx('bi.xl_desc') }}</p>
          <div class="row wrap">
            <button data-help="imp-excel-go" class="btn" :disabled="!canEdit" data-testid="open-import" @click="excel = true">{{ t('bi.xl_btn') }}</button>
            <a class="btn" :href="`/api/v1${base}/menu-imports/template`" download>{{ t('download_template') }}</a>
          </div>
        </div>
      </div>
      <div class="bi-way ai" data-testid="way-image" data-help="imp-photo">
        <div class="ic"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M4 8h3l2-3h6l2 3h3v11H4z" /><circle cx="12" cy="13" r="3.5" /></svg></div>
        <div class="tx">
          <h2>{{ t('bi.img_title') }}</h2>
          <p>{{ t('bi.img_desc') }}</p>
          <ul><li>{{ tx('bi.img_b1') }}</li><li>{{ tx('bi.img_b2') }}</li><li>{{ t('bi.img_b3') }}</li></ul>
          <div v-if="vision && !vision.enabled" class="banner warn" data-testid="vision-off">{{ t('bi.off') }}</div>
          <div v-else class="row wrap">
            <button class="btn primary" :disabled="!canEdit || busy || !vision" data-testid="open-image-import" @click="startImage">{{ t('bi.img_btn') }}</button>
            <span v-if="vision" class="muted small" data-testid="vision-left">{{ t('bi.left', { n: Math.max(0, vision.limit - vision.used) }) }}</span>
          </div>
        </div>
      </div>
    </div>

    <div class="bi-hist">
      <h2>{{ t('bi.history') }}</h2>
      <div class="ox-scroll">
        <table data-help="imp-history" class="data" data-testid="import-history">
          <thead><tr><th>{{ t('bi.h.time') }}</th><th>{{ t('bi.h.kind') }}</th><th>{{ t('bi.h.what') }}</th><th>{{ t('bi.h.result') }}</th><th>{{ t('bi.h.who') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in list" :key="r.id" :data-kind="r.kind" :data-status="r.status">
              <td class="nowrap">{{ when(r.created_at) }}</td>
              <td>{{ t('bi.kind.' + r.kind) }}</td>
              <td>{{ r.kind === 'image' ? t('bi.h_images', { n: r.images }) : r.filename }}</td>
              <td><span class="tag" :class="tagClass(r)">{{ t('bi.st.' + status(r)) }}</span>
                <span v-if="r.status === 'applied' || r.status === 'undone'" class="small muted"> {{ t('bi.h_result', { c: r.created_count, u: r.updated_count }) }}</span>
                <span v-else-if="r.status === 'failed'" class="small muted"> {{ r.error }}</span></td>
              <td>{{ who(r) }}</td>
              <td class="right nowrap">
                <template v-if="r.kind === 'image'">
                  <button v-if="r.status === 'parsed' && canEdit" class="btn small" data-testid="import-continue" @click="image = r.id">{{ t('bi.continue') }}</button>
                  <button v-else-if="r.status !== 'cancelled'" class="btn small" data-testid="import-view" @click="image = r.id">{{ t('bi.view') }}</button>
                  <button v-if="r.can_undo && canEdit" class="btn small" data-testid="import-undo" @click="askUndo(r)">{{ t('bi.undo') }}</button>
                </template>
              </td>
            </tr>
            <tr v-if="!list.length"><td colspan="6" class="ox-empty">{{ t('bi.no_history') }}</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <MenuImportDialog v-if="excel" :hq="hq" :title="hq ? t('ls.xi.title') : undefined" :base="base" :cur="cur" @imported="changed" @close="excel = false; load()" />
    <ImageImport v-if="image" :id="image" :hq="hq" :base="base" :cur="cur" :cats="cats" @changed="changed" @close="closed" />

    <div v-if="undo.rec && undo.res" class="sheet-mask" @click.self="undo.rec = null">
      <div class="sheet center" data-testid="undo-dialog">
        <div class="sheet-head"><h2>{{ t('bi.undo_title') }}</h2></div>
        <div class="sheet-body">
          <p>{{ t('bi.undo_will', { r: undo.res.removed, p: undo.res.prices_restored }) }}</p>
          <p v-if="undo.res.kept_items + undo.res.prices_kept > 0" class="banner warn">{{ t('bi.undo_keep', { n: undo.res.kept_items + undo.res.prices_kept }) }}{{ undo.res.kept.join('、') }}</p>
          <p class="muted small">{{ t('bi.undo_orders') }}</p>
          <p v-if="hq" class="muted small" data-testid="undo-hq-note">{{ t('ls.bi.undo_note') }}</p>
        </div>
        <div class="sheet-foot row"><button class="btn grow" @click="undo.rec = null">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="undo-ok" @click="doUndo">{{ t('bi.undo') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.bi { display: grid; gap: 14px; margin-top: 14px; grid-template-columns: minmax(0, 1fr); }
.bi-intro { margin: 0; color: var(--muted); }
.bi-ways { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 14px; }
.bi-way { display: flex; gap: 14px; align-items: flex-start; background: var(--card, #fffdf9); border: 1px solid var(--line); border-radius: 12px; padding: 16px; }
.bi-way.ai { border-color: var(--brand); box-shadow: 0 0 0 2px #fbeae3; }
.bi-way .ic { width: 52px; height: 52px; border-radius: 12px; background: #fbeae3; color: var(--brand); display: grid; place-items: center; flex: none; }
.bi-way .ic svg { width: 28px; height: 28px; }
.bi-way .tx { min-width: 0; }
.bi-way h2 { font-size: 17px; margin: 0; }
.bi-way p { color: #6b5a4e; font-size: 13.5px; margin: 4px 0 10px; }
.bi-way ul { margin: 0 0 12px; padding-inline-start: 18px; color: #6b5a4e; font-size: 13.5px; }
.bi-hist { background: var(--card, #fffdf9); border: 1px solid var(--line); border-radius: 12px; padding: 14px 16px; min-width: 0; }
.bi-hist h2 { font-size: 16px; margin: 0 0 8px; }
.nowrap { white-space: nowrap; }
td .btn + .btn { margin-inline-start: 6px; }
</style>
