<script setup lang="ts">
// 拍票据 (docs/INVOICE_SCAN_DESIGN.md §5, 效果图 02): at the top of a receipt
// on a phone, one big button. A page is photographed (or picked from the
// album), up to 3 of one note; they are read on the server while the page
// counts the seconds and says to count the goods meanwhile. The note read
// fills the receipt (ready). One may go away: back here, a note read and not
// taken in is waiting ("接着看"). A note too hard to read is taken again; one
// that cannot be read now leaves its photos on the receipt to fill in by
// hand (photos).
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { shrinkTo } from '../../photo'
import { sendFile } from '../../directUpload'
import { stockError } from '../../stock'
import { NOTE_PAGES, NOTE_PHOTO_BYTES, NOTE_PHOTO_SIDE, type StockNote } from '../../stockNotes'

const props = defineProps<{ base: string; supplierId: number }>()
const emit = defineEmits<{ ready: [StockNote]; photos: [number[]]; busy: [boolean] }>()

const pages = ref<{ id: number; url: string }[]>([])
const phase = ref<'idle' | 'wait'>('idle')
const busy = ref(false)
const fail = ref('')
// reading again helps (too hard to read, not a note)
const retake = ref(false)
const secs = ref(0)
const waiting = ref<StockNote[]>([])
let timer: ReturnType<typeof setTimeout> | null = null
let tick: ReturnType<typeof setInterval> | null = null
let gone = false

function setBusy(b: boolean) { busy.value = b; emit('busy', b) }
async function add(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = [...(input.files ?? [])].slice(0, NOTE_PAGES - pages.value.length)
  input.value = ''
  if (!files.length) return
  fail.value = ''; retake.value = false
  setBusy(true)
  try {
    for (const file of files) {
      const small = await shrinkTo(file, NOTE_PHOTO_SIDE, NOTE_PHOTO_BYTES)
      const r = await sendFile<{ id: number }>(`${props.base}/stock/photos`, 'stock_photo', small)
      pages.value.push({ id: r.id, url: URL.createObjectURL(small) })
    }
  } catch (e) { fail.value = stockError(e) } finally { setBusy(false) }
}
// the pages' previews are let go once they leave (review 5b80f72 F05a-17)
function setPages(next: typeof pages.value) {
  const keep = new Set(next.map(p => p.url))
  for (const p of pages.value) if (!keep.has(p.url)) URL.revokeObjectURL(p.url)
  pages.value = next
}
function dropPage(id: number) { setPages(pages.value.filter(p => p.id !== id)) }

async function start() {
  if (!pages.value.length || busy.value) return
  fail.value = ''
  setBusy(true)
  try {
    const n = await post<StockNote>(`${props.base}/stock/notes`, { photo_ids: pages.value.map(p => p.id), supplier_id: props.supplierId > 0 ? props.supplierId : null })
    follow(n)
  } catch (e) {
    fail.value = stockError(e)
    // none left today, turned off: the photos stay to fill it in by hand
    if (e instanceof ApiError && (e.code === 'NOTE_LIMIT' || e.code === 'NOTE_OFF')) handOver(pages.value.map(p => p.id))
  } finally { setBusy(false) }
}
function handOver(ids: number[]) {
  emit('photos', ids)
  setPages([])
}
// a note being read: asked again every 2 seconds
function follow(n: StockNote) {
  // gone while the note was asked for: no ticking left behind (F05a-18)
  if (gone) return
  if (n.status === 'ready') { done(n); return }
  if (n.status === 'failed') { failed(n); return }
  // the same pages as a note taken in already (§7.4)
  if (n.status === 'used' || n.status === 'dropped') {
    stop()
    setPages([])
    fail.value = t('kc.err.NOTE_USED') + (n.doc_no ? ' · ' + n.doc_no : '')
    retake.value = true
    return
  }
  if (phase.value !== 'wait') {
    phase.value = 'wait'
    secs.value = Math.max(0, Math.round((Date.now() - Date.parse(n.created_at)) / 1000))
    stopTick(); tick = setInterval(() => { secs.value++ }, 1000)
  }
  timer = setTimeout(async () => {
    try { follow(await get<StockNote>(`${props.base}/stock/notes/${n.id}`)) } catch (e) { stop(); fail.value = stockError(e) }
  }, 2000)
}
function stopTick() { if (tick) { clearInterval(tick); tick = null } }
function stop() {
  if (timer) { clearTimeout(timer); timer = null }
  stopTick()
  phase.value = 'idle'
}
function done(n: StockNote) {
  stop()
  setPages([])
  waiting.value = waiting.value.filter(x => x.id !== n.id)
  emit('ready', n)
}
function failed(n: StockNote) {
  stop()
  waiting.value = waiting.value.filter(x => x.id !== n.id)
  fail.value = t('kc.nt.f.' + (n.failed || 'service'))
  retake.value = n.failed === 'unreadable' || n.failed === 'not_invoice'
  if (retake.value) setPages([])
  else handOver(n.pages)
}
async function resume(n: StockNote) {
  try { follow(await get<StockNote>(`${props.base}/stock/notes/${n.id}`)) } catch (e) { fail.value = stockError(e) }
}
async function drop(n: StockNote) {
  if (!confirm(t('kc.nt.drop_ask'))) return
  try {
    await post(`${props.base}/stock/notes/${n.id}/drop`, {})
    waiting.value = waiting.value.filter(x => x.id !== n.id)
  } catch (e) { fail.value = stockError(e) }
}
onMounted(async () => {
  try { waiting.value = await get<StockNote[]>(`${props.base}/stock/notes`) } catch { /* none */ }
  // one still being read: the seconds go on here
  const r = waiting.value.find(n => n.status === 'reading')
  if (r) follow(r)
})
onBeforeUnmount(() => { gone = true; if (timer) clearTimeout(timer); stopTick(); setPages([]) })
const ready = () => waiting.value.filter(n => n.status === 'ready')
</script>

<template>
  <section class="nbox" data-testid="note-box">
    <!-- a note read before and not taken in -->
    <div v-for="n in ready()" :key="n.id" class="resume" data-testid="note-resume">
      <span class="grow"><b>{{ n.supplier ? t('kc.nt.ready', { name: n.supplier }) : t('kc.nt.ready_any') }}</b>
        <span class="small muted"> · {{ n.look ? t('kc.nt.look_n', { n: n.look }) : t('kc.nt.look_none') }}</span></span>
      <button type="button" class="btn small primary" data-testid="note-resume-go" @click="resume(n)">{{ t('kc.nt.resume') }}</button>
      <button type="button" class="btn small" data-testid="note-resume-drop" @click="drop(n)">{{ t('kc.nt.drop') }}</button>
    </div>

    <div v-if="phase === 'wait'" class="wait" data-testid="note-wait">
      <span class="spin" aria-hidden="true"></span>
      <b>{{ t('kc.nt.reading', { s: secs }) }}</b>
      <p class="small muted">{{ t('kc.nt.reading_tip') }}</p>
    </div>
    <template v-else>
      <div v-if="pages.length" class="pages">
        <span v-for="p in pages" :key="p.id" class="pg">
          <img :src="p.url" alt="" data-testid="note-shot" />
          <button type="button" class="x" :aria-label="t('delete')" @click="dropPage(p.id)">×</button></span>
        <label v-if="pages.length < NOTE_PAGES" class="pg add" :class="{ busy }">
          <input type="file" accept="image/*" capture="environment" data-testid="note-more" @change="add" />＋<small>{{ t('kc.nt.more') }}</small></label>
      </div>
      <button v-if="pages.length" type="button" class="btn primary big" :disabled="busy" data-testid="note-go" @click="start">{{ t('kc.nt.go') }}</button>
      <template v-else>
        <label class="btn primary big shoot" :class="{ busy }" data-testid="note-shoot">📷 {{ t('kc.nt.shoot') }}
          <input type="file" accept="image/*" capture="environment" data-testid="note-input" @change="add" /></label>
        <div class="row sub">
          <label class="linkish small">{{ t('kc.nt.album') }}
            <input type="file" accept="image/*" multiple data-testid="note-album" @change="add" /></label>
          <span class="small muted">{{ t('kc.nt.shoot_hint') }}</span>
        </div>
      </template>
      <small v-if="pages.length" class="muted">{{ t('kc.nt.max') }}</small>
    </template>
    <div v-if="fail" class="banner small" :class="retake ? 'bad' : 'warn'" data-testid="note-fail">{{ fail }}
      <span v-if="!retake" class="muted"> · {{ t('kc.nt.by_hand') }}</span></div>
    <span v-for="n in waiting.filter(x => x.status === 'reading' && phase !== 'wait')" :key="n.id" class="small muted">{{ t('kc.nt.waiting') }}</span>
  </section>
</template>

<style scoped>
.nbox { border: 1px dashed #f0b27a; border-radius: 12px; padding: 12px; display: grid; gap: 10px; background: #fffaf5; }
.resume { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.grow { flex: 1; min-width: 0; }
.big { width: 100%; font-size: 17px; padding: 14px; justify-content: center; }
.shoot { position: relative; cursor: pointer; display: flex; align-items: center; gap: 6px; }
.shoot input, .linkish input, .pg.add input { display: none; }
.busy { opacity: .5; pointer-events: none; }
.sub { gap: 10px; align-items: center; flex-wrap: wrap; }
.linkish { color: var(--brand); cursor: pointer; text-decoration: underline; white-space: nowrap; }
.pages { display: flex; gap: 8px; flex-wrap: wrap; }
.pg { position: relative; width: 72px; height: 96px; }
.pg img { width: 100%; height: 100%; object-fit: cover; border-radius: 10px; border: 1px solid var(--line); display: block; }
.pg.add { display: grid; place-items: center; align-content: center; border: 1px dashed var(--line); border-radius: 10px; cursor: pointer; color: var(--muted); font-size: 20px; background: #fff; }
.pg.add small { font-size: 11px; }
.x { position: absolute; top: -6px; inset-inline-end: -6px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: #0009; color: #fff; cursor: pointer; line-height: 1; }
.wait { display: grid; gap: 4px; justify-items: center; text-align: center; padding: 8px 0; }
.wait p { margin: 0; }
.spin { width: 28px; height: 28px; border-radius: 50%; border: 3px solid #f0b27a; border-top-color: transparent; animation: spin 1s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
</style>
