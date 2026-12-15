<script setup lang="ts">
// Importing goods from pictures of a price list
// (docs/MENU_IMAGE_IMPORT_DESIGN.md): upload the pictures, wait while they
// are read, go through the rows next to the picture, confirm. Nothing is
// written to the store before the confirmation. The store's back office and
// the platform use it with their own API base; the head office (hq) for its
// goods, which reach the stores when it hands them down (§24.9).
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ApiError, blob, get, post, put, del, upload } from '../api'
import { hqErr } from '../hqMenu'
import { money, t } from '../i18n'
import '../bulkImport'
import { shrinkPicture, type ImgImport, type ImgPic, type ImgRow, type UndoResult } from '../bulkImport'

const props = defineProps<{ base: string; cur: string; id: number; cats: string[]; hq?: boolean }>()
const emit = defineEmits<{ close: []; changed: [] }>()

const data = ref<ImgImport | null>(null)
const step = ref<'upload' | 'review'>('upload')
const error = ref('')
const busy = ref(false)
const path = computed(() => `${props.base}/image-imports/${props.id}`)
let alive = true
let timer = 0

function take(m: ImgImport) {
  data.value = m
  for (const g of m.images) void thumb(g)
  if (m.reading > 0 && !timer) timer = window.setTimeout(poll, 1500)
}
// a read sent before an edit was saved, or answered while one is saving, is
// older than the rows on the page: not taken, read again a moment later
// (review 5b80f72 F04-13)
let edits = 0
async function refresh() {
  const at = edits
  const m = await get<ImgImport>(path.value)
  if (at === edits && saving.value === 0) take(m)
  else if (alive && !timer) timer = window.setTimeout(poll, 1500)
}
async function poll() {
  timer = 0
  if (!alive) return
  try { await refresh() } catch { if (alive && !timer) timer = window.setTimeout(poll, 4000) }
}
onMounted(async () => {
  try {
    const m = await get<ImgImport>(path.value)
    take(m)
    if (m.rows.length > 0 && m.reading === 0) step.value = 'review'
  } catch (e) { error.value = (e as Error).message }
})
onBeforeUnmount(() => {
  alive = false
  clearTimeout(timer)
  for (const u of Object.values(urls)) URL.revokeObjectURL(u)
})

// ---- pictures ----
const urls = reactive<Record<number, string>>({})
const asked = new Set<number>()
async function thumb(g: ImgPic) {
  if (asked.has(g.id) || g.media_type === 'application/pdf') return
  asked.add(g.id)
  try { urls[g.id] = await blob(`${path.value}/images/${g.id}`) } catch { asked.delete(g.id) }
}

const sending = ref<{ name: string; error: string }[]>([])
const over = ref(false)
const upErr = (e: unknown) => {
  const code = e instanceof ApiError ? e.code : ''
  const d = e instanceof ApiError ? e.details : null
  if (code === 'VISION_LIMIT') return t('bi.up.limit', { n: d?.limit ?? 0 })
  if (code === 'TOO_MANY_IMAGES') return t('bi.up.many', { n: d?.max ?? 20 })
  if (code === 'FILE_TOO_LARGE') return t('bi.up.large')
  if (code === 'VISION_OFF') return t('bi.off')
  if (code === 'VALIDATION') return t('bi.up.type')
  return (e as Error).message
}
async function addFiles(list: FileList | File[] | null | undefined) {
  const files = Array.from(list ?? [])
  if (!files.length || busy.value) return
  busy.value = true
  error.value = ''
  for (const f of files) {
    const line = reactive({ name: f.name, error: '' })
    sending.value.push(line)
    try {
      const body = await shrinkPicture(f)
      await upload(`${path.value}/images?filename=${encodeURIComponent(f.name)}`, body)
      sending.value = sending.value.filter(x => x !== line)
      await refresh()
    } catch (e) { line.error = upErr(e) }
  }
  busy.value = false
}
function picked(e: Event) {
  const input = e.target as HTMLInputElement
  void addFiles(input.files).then(() => { input.value = '' })
}
function dropped(e: DragEvent) { over.value = false; void addFiles(e.dataTransfer?.files) }

async function act(fn: () => Promise<unknown>) {
  error.value = ''
  try { await fn(); await refresh() } catch (e) { error.value = hqErr(e) }
}
const retry = (g: ImgPic) => act(() => post(`${path.value}/images/${g.id}/retry`))
const removePic = (g: ImgPic) => { if (confirm(t('bi.pic_remove_q'))) void act(() => del(`${path.value}/images/${g.id}`)) }

const done = computed(() => data.value?.images.filter(g => g.status === 'done').length ?? 0)
const failed = computed(() => data.value?.images.filter(g => g.status === 'failed').length ?? 0)

// ---- the rows ----
type Status = ImgRow['status']
const filter = ref<'' | Status | 'unsure'>('')
const sel = ref(0)
const page = ref(0) // the picture shown
const showPic = ref(false) // phones: the picture is folded away
const statuses: Status[] = ['new', 'same', 'price', 'maybe', 'fix']
const unsure = (r: ImgRow) => r.unsure.length > 0 || !!r.price_unchecked
const counts = computed(() => {
  const c: Record<string, number> = { new: 0, same: 0, price: 0, maybe: 0, fix: 0, unsure: 0 }
  for (const r of data.value?.rows ?? []) { c[r.status]++; if (unsure(r)) c.unsure++ }
  return c
})
const shown = computed(() => (data.value?.rows ?? []).filter(r => !filter.value || (filter.value === 'unsure' ? unsure(r) : r.status === filter.value)))
const groups = computed(() => {
  const out: { name: string; fresh: boolean; rows: ImgRow[] }[] = []
  for (const r of shown.value) {
    const name = r.category || t('bi.no_cat')
    let g = out.find(x => x.name === name)
    if (!g) { g = { name, fresh: r.new_category, rows: [] }; out.push(g) }
    g.rows.push(r)
  }
  return out
})
const catList = computed(() => [...new Set([...props.cats, ...(data.value?.rows ?? []).map(r => r.category).filter(Boolean)])])
const pics = computed(() => data.value?.images.filter(g => g.status === 'done' || urls[g.id]) ?? [])
const pic = computed(() => pics.value.find(g => g.id === page.value) ?? pics.value[0])
const selRow = computed(() => data.value?.rows.find(r => r.id === sel.value))
const box = computed(() => {
  const r = selRow.value, g = pic.value
  if (!r || !g || r.image_id !== g.id || !g.width || r.box.every(v => v === 0)) return null
  const pc = (v: number, of: number) => (v / of * 100).toFixed(2) + '%'
  return { left: pc(r.box[0], g.width), top: pc(r.box[1], g.height), width: pc(r.box[2] - r.box[0], g.width), height: pc(r.box[3] - r.box[1], g.height) }
})
function pick(r: ImgRow) {
  sel.value = r.id
  if (r.image_id) page.value = r.image_id
}

// Saves go one after another, so that an answer never overwrites a later edit.
let chain: Promise<unknown> = Promise.resolve()
const saving = ref(0)
function save(patch: Record<string, unknown>) {
  saving.value++; edits++
  chain = chain.then(async () => {
    try { data.value = await put<ImgImport>(`${path.value}/rows`, patch); error.value = '' } catch (e) { error.value = (e as Error).message }
    saving.value--
  })
  return chain
}
const edit = (r: ImgRow, change: Record<string, unknown>) => save({ edit: [{ id: r.id, ...change }] })
const val = (e: Event) => (e.target as HTMLInputElement).value
const removeRow = (r: ImgRow) => save({ remove: [r.id] })
const split = (r: ImgRow) => save({ split: [r.id] })
function addRow() {
  const cat = selRow.value?.category || data.value?.rows[0]?.category || props.cats[0] || ''
  void save({ add: [{ name: '', category: cat, price_text: '' }] }).then(() => {
    filter.value = ''
    const last = data.value?.rows[data.value.rows.length - 1]
    if (last) sel.value = last.id
  })
}
function setDecision(r: ImgRow, d: string) { void edit(r, { decision: d, set_code: d === 'update' && r.set_code }) }
// every "new" row at once
function allNew(d: 'create' | 'skip') {
  const rows = (data.value?.rows ?? []).filter(r => r.status === 'new' && r.decision !== d)
  if (rows.length) void save({ edit: rows.map(r => ({ id: r.id, decision: d })) })
}

const basePrice = (r: ImgRow) => r.variants.length >= 2
  ? (r.variants.every(v => v.price != null) ? Math.min(...r.variants.map(v => v.price!)) : null) : r.price
const options = (r: ImgRow): string[] => r.status === 'new' ? ['create', 'skip'] : r.status === 'same' ? ['skip'] : r.status === 'fix' ? [] : ['update', 'create', 'skip']
const decisionText = (r: ImgRow, d: string) => d === 'update' ? t(r.status === 'maybe' ? 'bi.d.same_item' : 'bi.d.update') : d === 'create' ? t(r.status === 'new' ? 'bi.d.create' : 'bi.d.create_other') : t(r.status === 'price' ? 'bi.d.keep' : 'bi.d.skip')

// ---- sizes of one row ----
const sizes = reactive<{ id: number; group: string; list: { name: string; price_text: string }[] }>({ id: 0, group: '', list: [] })
function openSizes(r: ImgRow) {
  if (sizes.id === r.id) { sizes.id = 0; return }
  sizes.id = r.id
  sizes.group = r.variant_group
  sizes.list = r.variants.length ? r.variants.map(v => ({ name: v.name, price_text: v.price_text })) : [{ name: '', price_text: r.price_text }, { name: '', price_text: '' }]
}
function saveSizes(r: ImgRow) {
  const list = sizes.list.filter(v => v.name.trim() || v.price_text.trim())
  void edit(r, list.length >= 2 ? { variants: list, variant_group: sizes.group } : { variants: [], price_text: list[0]?.price_text ?? '' })
  sizes.id = 0
}

// ---- comparing a row with the store's item ----
const cmp = reactive<{ row: ImgRow | null; decision: string; setCode: boolean }>({ row: null, decision: '', setCode: false })
function compare(r: ImgRow) { Object.assign(cmp, { row: r, decision: r.decision, setCode: r.set_code }) }
function saveCompare() {
  if (!cmp.row || !cmp.decision) return
  void edit(cmp.row, { decision: cmp.decision, set_code: cmp.decision === 'update' && cmp.setCode })
  cmp.row = null
}

// ---- confirming ----
const confirming = ref(false)
const publish = ref(false)
const moved = ref(false)
const plan = computed(() => data.value?.plan)
const total = computed(() => (plan.value ? plan.value.create + plan.value.update_price + plan.value.update_code : 0))
const priceChanges = computed(() => (data.value?.rows ?? []).filter(r => r.decision === 'update' && r.match && basePrice(r) != null && basePrice(r) !== r.match.price))
const codeChanges = computed(() => (data.value?.rows ?? []).filter(r => r.decision === 'update' && r.set_code && r.match))
async function apply() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  await chain
  try {
    data.value = await post<ImgImport>(`${path.value}/apply`, { publish: publish.value })
    confirming.value = false
    moved.value = false
    emit('changed')
  } catch (e) {
    confirming.value = false
    if (e instanceof ApiError && e.code === 'CATALOG_CHANGED' && e.details?.rows) {
      data.value = e.details as ImgImport
      moved.value = true
      filter.value = ''
    } else if (e instanceof ApiError && e.code === 'IMPORT_BLOCKED') {
      error.value = t('bi.blocked', { n: e.details?.rows ?? 0 })
    } else error.value = (e as Error).message
  }
  busy.value = false
}

// ---- taking it back ----
const undo = reactive<{ open: boolean; res: UndoResult | null }>({ open: false, res: null })
async function askUndo() {
  error.value = ''
  try { undo.res = await get<UndoResult>(`${path.value}/undo`); undo.open = true } catch (e) { error.value = (e as Error).message }
}
async function doUndo() {
  busy.value = true
  try { data.value = await post<ImgImport>(`${path.value}/undo`); undo.open = false; emit('changed') } catch (e) { error.value = (e as Error).message; undo.open = false }
  busy.value = false
}
async function giveUp() {
  if (data.value?.images.length && !confirm(tx('bi.cancel_q'))) return
  try { await post(`${path.value}/cancel`) } catch { /* nothing to give up */ }
  emit('changed')
  emit('close')
}
// the head office's words where the store's say "store"
const hqWords: Record<string, string> = { 'bi.in_store': 'ls.bi.in_hq', 'bi.cmp_store': 'ls.bi.cmp_hq', 'bi.on_sale': 'ls.bi.handed',
  'bi.draft': 'ls.bi.not_handed', 'bi.moved': 'ls.bi.moved', 'bi.cmp_title': 'ls.bi.cmp_title', 'bi.o.update': 'ls.bi.o.update',
  'bi.o.create': 'ls.bi.o.create', 'bi.o.skip': 'ls.bi.o.skip', 'bi.r.code_conflict': 'ls.bi.r.code_conflict',
  'bi.b.code_taken': 'ls.bi.b.code_taken', 'bi.code_used': 'ls.bi.code_used', 'bi.cancel_q': 'ls.bi.cancel_q' }
const tx = (key: string, vars?: Record<string, string | number>) => t(props.hq && hqWords[key] ? hqWords[key] : key, vars)
const reasonText = (r: ImgRow) => [...r.reasons.map(x => tx('bi.r.' + x)), ...r.blockers.map(x => tx('bi.b.' + x))].join('；')
</script>

<template>
  <div class="bi-full warm" data-testid="image-import">
    <header class="bi-top">
      <button class="btn" data-testid="bi-close" @click="emit('close')">‹ {{ t('back') }}</button>
      <h2>{{ t('bi.img_title') }}</h2>
      <ol v-if="data?.status === 'parsed'" class="bi-steps">
        <li :class="{ on: step === 'upload' }">1 {{ t('bi.step_upload') }}</li>
        <li :class="{ on: step === 'review' && !confirming }">2 {{ t('bi.step_review') }}</li>
        <li :class="{ on: confirming }">3 {{ t('bi.step_confirm') }}</li>
      </ol>
      <span class="grow"></span>
      <span v-if="saving" class="muted small">{{ t('bi.saving') }}</span>
      <button v-if="data?.status === 'parsed'" class="btn small" data-testid="bi-giveup" @click="giveUp">{{ t('bi.give_up') }}</button>
    </header>

    <div class="bi-main">
      <div v-if="error" class="banner bad" data-testid="bi-error">{{ error }}</div>
      <div v-if="!data && !error" class="muted">{{ t('loading') }}</div>

      <!-- finished -->
      <template v-if="data && data.status !== 'parsed'">
        <div v-if="data.status === 'applied'" class="banner ok bi-done" data-testid="bi-done">
          <b>{{ t('bi.done') }}</b>
          <span>{{ t('bi.done_counts', { c: data.created_count, u: data.updated_count }) }}</span>
          <span v-if="hq" data-testid="bi-hq-done"> {{ t('ls.bi.done_hint') }}</span>
        </div>
        <div v-else-if="data.status === 'undone'" class="banner info" data-testid="bi-undone">
          <b>{{ t('bi.undone') }}</b>
          <span v-if="data.undo_result"> {{ t('bi.undo_counts', { r: data.undo_result.removed, p: data.undo_result.prices_restored, k: data.undo_result.kept_items + data.undo_result.prices_kept }) }}</span>
          <div v-if="data.undo_result?.kept.length" class="small">{{ t('bi.undo_kept') }}{{ data.undo_result.kept.join('、') }}</div>
        </div>
        <div v-else class="banner info">{{ t('bi.st.cancelled') }}</div>
        <div class="row wrap" style="margin: 12px 0">
          <button class="btn primary" data-testid="bi-to-list" @click="emit('close')">{{ t('bi.to_list') }}</button>
          <button v-if="data.can_undo" class="btn" data-testid="bi-undo" @click="askUndo">{{ t('bi.undo') }}</button>
          <span v-if="data.can_undo" class="muted small">{{ t('bi.undo_hint') }}</span>
        </div>
        <div class="bi-card">
          <div v-for="r in data.rows.filter(x => x.decision !== 'skip' && !x.blockers.length)" :key="r.id" class="bi-res">
            <span class="bi-tag" :class="r.decision === 'create' ? 'new' : 'price'">{{ t(r.decision === 'create' ? 'bi.s.new' : 'bi.res_updated') }}</span>
            <span class="ox-code">{{ r.code }}</span><b>{{ r.name }}</b>
            <span class="muted small">{{ r.category }}</span>
            <span class="grow"></span>
            <span v-if="r.decision === 'update' && r.match && basePrice(r) !== r.match.price" class="muted strike">{{ money(r.match.price, cur) }}</span>
            <span class="ox-money">{{ basePrice(r) != null ? money(basePrice(r)!, cur) : '' }}</span>
          </div>
        </div>
      </template>

      <!-- step 1: the pictures -->
      <template v-else-if="data && step === 'upload'">
        <label class="bi-drop" :class="{ over }" data-testid="bi-drop" @dragover.prevent="over = true" @dragleave="over = false" @drop.prevent="dropped">
          <b>{{ t('bi.drop') }}</b>
          <span>{{ t('bi.drop_hint', { n: 20 }) }}</span>
          <input type="file" accept="image/jpeg,image/png,image/webp,image/heic,application/pdf" multiple hidden data-testid="bi-file" :disabled="busy" @change="picked" />
        </label>
        <div v-for="s in sending" :key="s.name" class="bi-sending" :class="{ bad: s.error }">
          <b>{{ s.name }}</b>
          <span v-if="s.error" data-testid="bi-up-error">{{ s.error }}</span><span v-else>{{ t('bi.uploading') }}</span>
          <button v-if="s.error" class="btn small" @click="sending = sending.filter(x => x !== s)">×</button>
        </div>
        <div v-if="data.images.length" class="bi-thumbs">
          <div v-for="g in data.images" :key="g.id" class="bi-th" :class="{ bad: g.status === 'failed' }" :data-status="g.status" data-testid="bi-pic">
            <div class="pic"><img v-if="urls[g.id]" :src="urls[g.id]" alt="" /><span v-else>{{ g.media_type === 'application/pdf' ? 'PDF' : '' }}</span></div>
            <div v-if="g.status === 'queued' || g.status === 'reading'" class="bar"><i></i></div>
            <div class="cap">
              <span class="name">{{ g.filename }}</span>
              <span v-if="g.status === 'done'" class="bi-tag new">{{ t('bi.pic_done', { n: g.item_count }) }}</span>
              <span v-else-if="g.status === 'failed'" class="bi-tag fix">{{ t('bi.pic_failed') }}</span>
              <span v-else class="bi-tag run">{{ t('bi.pic_reading') }}</span>
            </div>
            <div v-if="g.status === 'failed'" class="why">{{ t('bi.e.' + (g.error || 'service')) }}</div>
            <div class="ops">
              <button v-if="g.status === 'failed' && g.error !== 'not_price_list'" class="btn small" data-testid="bi-retry" @click="retry(g)">{{ t('bi.retry') }}</button>
              <button class="btn small" @click="removePic(g)">{{ t('bi.remove') }}</button>
            </div>
          </div>
        </div>
        <div class="bi-tips">
          <div><b>{{ t('bi.tip1') }}</b>{{ t('bi.tip1b') }}</div>
          <div><b>{{ t('bi.tip2') }}</b>{{ t('bi.tip2b') }}</div>
          <div><b>{{ t('bi.tip3') }}</b>{{ t('bi.tip3b') }}</div>
          <div><b>{{ t('bi.tip4') }}</b>{{ t('bi.tip4b') }}</div>
        </div>
        <div class="bi-foot">
          <span data-testid="bi-progress">{{ data.reading ? t('bi.reading', { done, total: data.images.length }) : data.images.length ? t('bi.read_all', { n: data.rows.length, bad: failed }) : t('bi.none_yet') }}</span>
          <span class="grow"></span>
          <button class="btn primary" :disabled="data.rows.length === 0 || data.reading > 0" data-testid="bi-next" @click="step = 'review'">{{ t('bi.next') }}</button>
        </div>
      </template>

      <!-- step 2: the rows next to the picture -->
      <template v-else-if="data">
        <div v-if="moved" class="banner warn" data-testid="bi-moved">{{ tx('bi.moved') }}</div>
        <div v-if="data.reading" class="banner info">{{ t('bi.reading', { done, total: data.images.length }) }}</div>
        <div class="bi-rev">
          <aside class="bi-view" :class="{ open: showPic }">
            <button class="btn small bi-view-toggle" @click="showPic = !showPic">{{ t(showPic ? 'bi.hide_pic' : 'bi.show_pic') }}</button>
            <div class="pg">
              <button v-for="(g, i) in pics" :key="g.id" :class="{ on: pic?.id === g.id }" @click="page = g.id">{{ i + 1 }}</button>
              <button class="add" data-testid="bi-more-pics" @click="step = 'upload'">＋ {{ t('bi.more_pics') }}</button>
            </div>
            <div v-if="pic" class="frame">
              <img v-if="urls[pic.id]" :src="urls[pic.id]" alt="" />
              <div v-else class="nopic">{{ pic.media_type === 'application/pdf' ? t('bi.pdf_no_view') : pic.filename }}</div>
              <div v-if="box" class="bi-box" :style="box" data-testid="bi-box"></div>
            </div>
            <div v-if="data.notes.category.length || data.notes.other.length" class="bi-notes" data-testid="bi-notes">
              <b>{{ t('bi.notes') }}</b>
              <div v-for="(n, i) in data.notes.category" :key="'c' + i">{{ n.category }}：{{ n.text }}</div>
              <div v-for="(n, i) in data.notes.other" :key="'o' + i">{{ n.text }}</div>
              <div class="muted small">{{ t('bi.notes_hint') }}</div>
            </div>
          </aside>
          <section class="bi-list">
            <div class="bi-chips" data-testid="bi-chips">
              <button :class="{ on: filter === '' }" @click="filter = ''">{{ t('bi.all') }} <b>{{ data.rows.length }}</b></button>
              <button v-for="s in statuses" :key="s" :class="[{ on: filter === s }, s]" :data-status="s" @click="filter = s">{{ t('bi.s.' + s) }} <b>{{ counts[s] }}</b></button>
              <button v-if="counts.unsure" :class="{ on: filter === 'unsure' }" @click="filter = 'unsure'">{{ t('bi.unsure') }} <b>{{ counts.unsure }}</b></button>
              <span class="grow"></span>
              <button v-if="counts.new" class="link" @click="allNew(plan && plan.create ? 'skip' : 'create')">{{ t(plan && plan.create ? 'bi.all_skip' : 'bi.all_create') }}</button>
            </div>
            <datalist id="bi-cats"><option v-for="c in catList" :key="c" :value="c" /></datalist>
            <div class="bi-rows">
              <div class="bi-row bi-headrow">
                <span>{{ t('bi.c.status') }}</span><span>{{ t('bi.c.code') }}</span><span>{{ t('bi.c.name') }}</span><span>{{ t('category') }}</span>
                <span>{{ t('price') }}</span><span>{{ t('bi.c.do') }}</span><span></span>
              </div>
              <template v-for="g in groups" :key="g.name">
                <div class="bi-grp">{{ g.name }} <small>{{ g.rows.length }}</small><span v-if="g.fresh" class="bi-tag maybe">{{ t('import_new_cat') }}</span></div>
                <template v-for="r in g.rows" :key="r.id">
                  <div class="bi-row" :class="{ sel: sel === r.id, off: r.decision === 'skip' && r.status !== 'fix', moved: r.changed }" :data-row="r.name" :data-status="r.status" :data-decision="r.decision" @click="pick(r)">
                    <span class="st">
                      <span class="bi-tag" :class="r.status">{{ t('bi.s.' + r.status) }}</span>
                      <span v-if="r.changed" class="bi-tag fix">{{ t('bi.changed') }}</span>
                      <span v-if="unsure(r)" class="bi-tag unsure" :title="t('bi.unsure_hint')">{{ t('bi.unsure') }}</span>
                    </span>
                    <input class="code" :value="r.code" maxlength="12" :placeholder="t('bi.c.code')" :class="{ err: r.reasons.includes('code_long') || r.reasons.includes('code_conflict') || r.reasons.includes('code_dup_batch') || r.blockers.includes('code_taken') }" data-f="code" @change="edit(r, { code: val($event) })" />
                    <span class="nm">
                      <input :value="r.name" :placeholder="t('bi.c.name')" :class="{ err: r.reasons.includes('name_missing') || r.reasons.includes('dup_in_batch'), unsure: r.unsure.includes('name') }" data-f="name" @change="edit(r, { name: val($event) })" />
                      <small v-if="r.name_alt" class="muted">{{ r.name_alt }}</small>
                    </span>
                    <input class="cat" list="bi-cats" :value="r.category" :placeholder="t('category')" :class="{ err: r.reasons.includes('category_missing') }" data-f="category" @change="edit(r, { category: val($event) })" />
                    <span class="pr">
                      <template v-if="r.variants.length >= 2">
                        <button class="bi-sizes" data-testid="bi-sizes" @click.stop="openSizes(r)">
                          <i v-for="(v, i) in r.variants" :key="i" :class="{ err: v.price == null }">{{ v.name || '?' }} {{ v.price != null ? money(v.price, cur) : v.price_text || '—' }}</i>
                        </button>
                      </template>
                      <template v-else>
                        <input :value="r.price != null ? (r.price / 100) : r.price_text" inputmode="decimal" :placeholder="t('price')" :class="{ err: r.reasons.includes('price_missing'), unsure: r.unsure.includes('price') || r.price_unchecked }" data-f="price" @change="edit(r, { price_text: val($event) })" />
                        <button class="link small" @click.stop="openSizes(r)">{{ t('bi.sizes_add') }}</button>
                      </template>
                      <small v-if="r.match && r.status !== 'fix'" class="was" :class="{ diff: basePrice(r) !== r.match.price }">{{ tx('bi.in_store') }} {{ money(r.match.price, cur) }}</small>
                    </span>
                    <span class="dc">
                      <span v-if="r.status === 'fix'" class="why" data-testid="bi-why">{{ reasonText(r) }}</span>
                      <template v-else>
                        <select :value="r.decision" :class="{ err: r.blockers.length }" data-f="decision" @change="setDecision(r, val($event))">
                          <option v-if="r.status === 'maybe'" value="" disabled>{{ t('bi.d.pick') }}</option>
                          <option v-for="d in options(r)" :key="d" :value="d">{{ decisionText(r, d) }}</option>
                        </select>
                        <button v-if="r.match" class="link small" data-testid="bi-compare" @click.stop="compare(r)">{{ t('bi.compare') }}</button>
                        <small v-if="r.blockers.includes('code_taken')" class="why">{{ t('bi.b.code_taken') }}</small>
                      </template>
                    </span>
                    <button class="rm" :title="t('bi.remove')" data-testid="bi-row-remove" @click.stop="removeRow(r)">×</button>
                  </div>
                  <div v-if="sizes.id === r.id" class="bi-sz" @click.stop>
                    <label>{{ t('bi.sizes_group') }} <input v-model="sizes.group" placeholder="规格" maxlength="40" /></label>
                    <div v-for="(v, i) in sizes.list" :key="i" class="one">
                      <input v-model="v.name" :placeholder="t('bi.sizes_name')" maxlength="40" /><input v-model="v.price_text" inputmode="decimal" :placeholder="t('price')" />
                      <button class="rm" @click="sizes.list.splice(i, 1)">×</button>
                    </div>
                    <div class="row wrap">
                      <button class="btn small" @click="sizes.list.push({ name: '', price_text: '' })">＋ {{ t('bi.sizes_more') }}</button>
                      <button class="btn small primary" data-testid="bi-sizes-save" @click="saveSizes(r)">{{ t('save') }}</button>
                      <button v-if="r.variants.length >= 2" class="btn small" data-testid="bi-split" @click="split(r); sizes.id = 0">{{ t('bi.split') }}</button>
                    </div>
                    <div class="muted small">{{ t('bi.sizes_note') }}</div>
                  </div>
                </template>
              </template>
              <div v-if="!shown.length" class="ox-empty">{{ t('bi.no_rows') }}</div>
            </div>
            <button class="btn small" data-testid="bi-add-row" style="margin-top:10px" @click="addRow">＋ {{ t('bi.add_row') }}</button>
          </section>
        </div>
        <div class="bi-foot">
          <span v-if="plan" data-testid="bi-plan">{{ t('bi.plan', { c: plan.create, p: plan.update_price, s: plan.skip }) }}
            <b v-if="plan.blocked" class="need" data-testid="bi-blocked">{{ t('bi.blocked', { n: plan.blocked }) }}</b></span>
          <span class="grow"></span>
          <button class="btn primary" :disabled="!plan || plan.blocked > 0 || total === 0 || data.reading > 0 || saving > 0" data-testid="bi-confirm" @click="confirming = true">{{ t('bi.confirm', { n: total }) }}</button>
        </div>
      </template>
    </div>

    <!-- the row against the store's item -->
    <div v-if="cmp.row && cmp.row.match" class="sheet-mask" @click.self="cmp.row = null">
      <div class="sheet center bi-dlg" data-testid="bi-cmp">
        <div class="sheet-head"><h2>{{ tx('bi.cmp_title') }}</h2></div>
        <div class="sheet-body">
          <div class="bi-cmp">
            <div class="box"><h3>{{ t('bi.cmp_pic') }}</h3><div class="n">{{ cmp.row.name }}</div>
              <div>{{ t('bi.c.code') }}：{{ cmp.row.code || '—' }}</div><div>{{ t('category') }}：{{ cmp.row.category }}</div>
              <div class="ox-money">{{ basePrice(cmp.row) != null ? money(basePrice(cmp.row)!, cur) : '—' }}</div></div>
            <div class="vs">{{ cmp.row.match.by === 'name' ? '=' : '≈' }}</div>
            <div class="box"><h3>{{ tx('bi.cmp_store') }}<span class="bi-tag" :class="cmp.row.match.published ? 'new' : 'same'">{{ tx(cmp.row.match.published ? 'bi.on_sale' : 'bi.draft') }}</span></h3><div class="n">{{ cmp.row.match.name }}</div>
              <div>{{ t('bi.c.code') }}：{{ cmp.row.match.code || '—' }}</div><div>{{ t('category') }}：{{ cmp.row.match.category }}</div>
              <div class="ox-money">{{ money(cmp.row.match.price, cur) }}</div></div>
          </div>
          <div class="bi-opts">
            <label v-for="d in options(cmp.row)" :key="d" class="opt" :class="{ on: cmp.decision === d }" :data-opt="d">
              <input v-model="cmp.decision" type="radio" :value="d" />
              <span><b>{{ decisionText(cmp.row, d) }}</b>
                <small v-if="d === 'update'">{{ basePrice(cmp.row) !== cmp.row.match.price ? tx('bi.o.update', { from: money(cmp.row.match.price, cur), to: basePrice(cmp.row) != null ? money(basePrice(cmp.row)!, cur) : '' }) : t('bi.o.same') }}</small>
                <small v-else-if="d === 'create'">{{ tx('bi.o.create') }}</small>
                <small v-else>{{ tx('bi.o.skip') }}</small></span>
            </label>
          </div>
          <label v-if="cmp.decision === 'update' && cmp.row.match.code_differs && cmp.row.match.code_free" class="row" style="margin-top:10px">
            <input v-model="cmp.setCode" type="checkbox" data-testid="bi-set-code" /> {{ t('bi.set_code', { code: cmp.row.code }) }}</label>
          <p v-else-if="cmp.row.match.code_differs && !cmp.row.match.code_free" class="muted small">{{ tx('bi.code_used', { code: cmp.row.code }) }}</p>
        </div>
        <div class="sheet-foot row"><button class="btn grow" @click="cmp.row = null">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="!cmp.decision" data-testid="bi-cmp-ok" @click="saveCompare">{{ t('bi.ok') }}</button></div>
      </div>
    </div>

    <!-- step 3: confirm -->
    <div v-if="confirming && plan" class="sheet-mask" @click.self="confirming = false">
      <div class="sheet center bi-dlg" data-testid="bi-confirm-dlg">
        <div class="sheet-head"><h2>{{ t('bi.confirm_title') }}</h2></div>
        <div class="sheet-body">
          <div class="bi-sum">
            <div><b>{{ plan.create }}</b>{{ t('bi.sum_create') }}</div><div><b>{{ plan.update_price }}</b>{{ t('bi.sum_price') }}</div>
            <div><b>{{ plan.new_categories }}</b>{{ t('bi.sum_cats') }}</div><div><b>{{ plan.skip }}</b>{{ t('bi.sum_skip') }}</div>
          </div>
          <div v-if="priceChanges.length" class="bi-changes" data-testid="bi-price-changes">
            <b>{{ t('bi.price_changes') }}</b>
            <div v-for="r in priceChanges" :key="r.id"><span>{{ r.match!.name }}</span><span class="muted strike">{{ money(r.match!.price, cur) }}</span><span class="ox-money">{{ money(basePrice(r)!, cur) }}</span></div>
            <div class="muted small">{{ t('bi.price_note') }}</div>
          </div>
          <div v-if="codeChanges.length" class="bi-changes">
            <b>{{ t('bi.code_changes') }}</b>
            <div v-for="r in codeChanges" :key="r.id"><span>{{ r.match!.name }}</span><span class="muted strike">{{ r.match!.code || '—' }}</span><span class="ox-code">{{ r.code }}</span></div>
          </div>
          <p v-if="hq" class="muted small" style="margin-top:12px" data-testid="bi-hq-note">{{ t('ls.bi.no_publish') }}</p>
          <template v-else>
            <label class="row" style="margin-top:12px"><input v-model="publish" type="checkbox" data-testid="bi-publish" /> {{ t('bi.publish') }}</label>
            <p class="muted small">{{ t(publish ? 'bi.publish_on' : 'bi.publish_off') }}</p>
          </template>
          <p class="bi-note">{{ t('bi.confirm_note') }}</p>
        </div>
        <div class="sheet-foot row"><button class="btn grow" @click="confirming = false">{{ t('bi.back_review') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="bi-apply" @click="apply">{{ t('bi.confirm', { n: total }) }}</button></div>
      </div>
    </div>

    <!-- taking it back -->
    <div v-if="undo.open && undo.res" class="sheet-mask" @click.self="undo.open = false">
      <div class="sheet center bi-dlg" data-testid="bi-undo-dlg">
        <div class="sheet-head"><h2>{{ t('bi.undo_title') }}</h2></div>
        <div class="sheet-body">
          <p>{{ t('bi.undo_will', { r: undo.res.removed, p: undo.res.prices_restored }) }}</p>
          <p v-if="undo.res.kept_items + undo.res.prices_kept > 0" class="bi-note">{{ t('bi.undo_keep', { n: undo.res.kept_items + undo.res.prices_kept }) }}{{ undo.res.kept.join('、') }}</p>
          <p class="muted small">{{ t('bi.undo_orders') }}</p>
          <p v-if="hq" class="muted small">{{ t('ls.bi.undo_note') }}</p>
        </div>
        <div class="sheet-foot row"><button class="btn grow" @click="undo.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy" data-testid="bi-undo-ok" @click="doUndo">{{ t('bi.undo') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.bi-full { position: fixed; inset: 0; z-index: 55; background: var(--bg, #f7f1e7); display: flex; flex-direction: column; }
.bi-top { display: flex; align-items: center; gap: 12px; padding: 10px 16px; background: var(--card, #fffdf9); border-bottom: 1px solid var(--line); flex-wrap: wrap; }
.bi-top h2 { font-size: 18px; margin: 0; }
.bi-steps { display: flex; gap: 6px; list-style: none; margin: 0; padding: 0; font-size: 13px; color: var(--muted); }
.bi-steps li { padding: 3px 10px; border-radius: 14px; background: #f3ebdf; white-space: nowrap; }
.bi-steps li.on { background: var(--brand); color: #fff; font-weight: 700; }
.bi-main { flex: 1; overflow: auto; padding: 14px 16px 0; display: flex; flex-direction: column; gap: 10px; }
.bi-card { background: var(--card, #fffdf9); border: 1px solid var(--line); border-radius: 12px; padding: 6px 14px; }
.bi-res { display: flex; gap: 10px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line); flex-wrap: wrap; }
.bi-res:last-child { border-bottom: 0; }
.bi-done { display: flex; gap: 10px; flex-wrap: wrap; }
.strike { text-decoration: line-through; }

.bi-tag { display: inline-block; border-radius: 10px; padding: 1px 9px; font-size: 12px; font-weight: 700; white-space: nowrap; }
.bi-tag.new { background: #e3f4e6; color: #1f7a35; } .bi-tag.same { background: #ece8e1; color: #6b6259; }
.bi-tag.price { background: #fdeccb; color: #a35c00; } .bi-tag.maybe { background: #e6e9fb; color: #3b47b5; }
.bi-tag.fix { background: #fbe0da; color: #b3261e; } .bi-tag.run { background: #e2effa; color: #1c5f99; }
.bi-tag.unsure { background: #fff; color: #a35c00; border: 1px dashed #d9a441; }

.bi-drop { display: block; border: 2px dashed #d8c6ad; border-radius: 12px; background: #fffaf2; padding: 26px 16px; text-align: center; color: #6b5a4e; cursor: pointer; }
.bi-drop.over { border-color: var(--brand); background: #fff3ec; }
.bi-drop b { display: block; font-size: 16px; color: #2b211c; margin-bottom: 4px; }
.bi-sending { display: flex; gap: 10px; align-items: center; padding: 6px 12px; border-radius: 8px; background: #f3ebdf; font-size: 13px; }
.bi-sending.bad { background: var(--bad-soft); color: var(--bad); }
.bi-thumbs { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 12px; }
.bi-th { border: 1px solid var(--line); border-radius: 10px; background: #fff; overflow: hidden; }
.bi-th.bad { border-color: #c7402d; }
.bi-th .pic { height: 150px; background: #efe6d6; display: grid; place-items: center; color: #8a7b6f; font-weight: 700; }
.bi-th .pic img { width: 100%; height: 100%; object-fit: cover; object-position: top; }
.bi-th.bad .pic img { filter: brightness(.75); }
.bi-th .bar { height: 4px; background: #eadfce; overflow: hidden; }
.bi-th .bar i { display: block; height: 100%; width: 40%; background: #1c5f99; animation: bi-run 1.2s linear infinite; }
@keyframes bi-run { from { transform: translateX(-100%); } to { transform: translateX(250%); } }
.bi-th .cap { padding: 6px 8px; font-size: 12px; display: flex; justify-content: space-between; align-items: center; gap: 6px; }
.bi-th .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.bi-th .why { padding: 0 8px 6px; font-size: 12px; color: var(--bad); }
.bi-th .ops { display: flex; gap: 6px; padding: 0 8px 8px; justify-content: flex-end; }
.bi-tips { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 10px; font-size: 12px; color: #6b5a4e; }
.bi-tips div { background: #fffaf2; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
.bi-tips b { display: block; color: #2b211c; font-size: 13px; }
.bi-foot { position: sticky; bottom: 0; margin: auto -16px 0; display: flex; gap: 12px; align-items: center; flex-wrap: wrap; background: var(--card, #fffdf9); border-top: 1px solid var(--line);
  padding: 10px 16px calc(10px + env(safe-area-inset-bottom)); box-shadow: 0 -4px 14px #0001; }
.bi-foot .need { color: var(--bad); margin-inline-start: 8px; }

.bi-rev { display: grid; grid-template-columns: minmax(280px, 400px) minmax(0, 1fr); gap: 14px; align-items: start; }
.bi-view { position: sticky; top: 0; background: var(--card, #fffdf9); border: 1px solid var(--line); border-radius: 12px; padding: 10px; max-height: calc(100vh - 150px); overflow: auto; }
.bi-view-toggle { display: none; }
.bi-view .pg { display: flex; gap: 6px; margin-bottom: 8px; flex-wrap: wrap; }
.bi-view .pg button { border: 1px solid var(--line); background: #fff; border-radius: 6px; padding: 2px 9px; font: inherit; font-size: 12px; cursor: pointer; }
.bi-view .pg button.on { background: var(--brand); color: #fff; border-color: var(--brand); }
.bi-view .pg .add { border-style: dashed; }
.bi-view .frame { position: relative; border: 1px solid #d9cbb6; border-radius: 6px; overflow: hidden; }
.bi-view .frame img { display: block; width: 100%; }
.bi-view .nopic { padding: 40px 10px; text-align: center; color: var(--muted); }
.bi-box { position: absolute; outline: 2px solid var(--brand); background: rgba(160, 44, 32, .14); border-radius: 3px; pointer-events: none; transition: all .15s; }
.bi-notes { margin-top: 10px; font-size: 13px; background: #fff6e0; border: 1px solid #f0d9a0; border-radius: 8px; padding: 8px 10px; color: #6b4a00; }

.bi-chips { display: flex; gap: 8px; flex-wrap: wrap; margin-bottom: 10px; align-items: center; }
.bi-chips > button:not(.link) { border: 1px solid var(--line); background: #fff; border-radius: 16px; padding: 4px 12px; font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.bi-chips > button.on { background: #2b211c; color: #fff; border-color: #2b211c; }
.link { border: 0; background: none; color: var(--brand); font: inherit; font-weight: 600; cursor: pointer; padding: 0; white-space: nowrap; }
.link.small { font-size: 12px; }
.bi-rows { background: var(--card, #fffdf9); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.bi-row { display: grid; grid-template-columns: 92px 78px minmax(120px, 1.4fr) minmax(90px, .8fr) minmax(130px, 1fr) minmax(140px, 1fr) 26px; gap: 8px; align-items: center; padding: 7px 10px; border-bottom: 1px solid #f1e8da; }
.bi-headrow { font-size: 12px; color: var(--muted); font-weight: 600; background: #fbf6ec; }
.bi-grp { background: #f6eedf; font-weight: 700; padding: 6px 10px; display: flex; gap: 8px; align-items: center; }
.bi-grp small { font-weight: 400; color: var(--muted); }
.bi-row.sel { background: #fff3ec; }
.bi-row.moved { box-shadow: inset 3px 0 #c7402d; }
.bi-row.off input { color: #a39a90; background: #f6f3ee; }
.bi-row input, .bi-row select, .bi-sz input { width: 100%; min-width: 0; border: 1px solid #e3d6c3; border-radius: 6px; background: #fff; padding: 4px 8px; min-height: 30px; font: inherit; }
.bi-row input.err, .bi-row select.err { border-color: #c7402d; background: #fdf0ec; }
.bi-row input.unsure { border-style: dashed; border-color: #d9a441; background: #fffaf0; }
.bi-row .st { display: flex; flex-direction: column; gap: 3px; align-items: flex-start; }
.bi-row .nm small, .bi-row .pr small { display: block; font-size: 12px; }
.bi-row .pr { display: flex; flex-direction: column; gap: 2px; align-items: flex-start; }
.bi-row .pr .link { color: var(--muted); font-weight: 400; }
.bi-row .was { color: var(--muted); } .bi-row .was.diff { color: #a35c00; font-weight: 600; }
.bi-row .dc { display: flex; flex-direction: column; gap: 2px; align-items: flex-start; }
.bi-row .why, .bi-th .why { font-size: 12px; color: var(--bad); }
.bi-sizes { border: 1px solid #e3d6c3; border-radius: 6px; background: #fff; padding: 3px 6px; display: flex; flex-wrap: wrap; gap: 4px; cursor: pointer; font: inherit; text-align: start; }
.bi-sizes i { font-style: normal; font-size: 12px; background: #f3ebdf; border-radius: 4px; padding: 0 5px; white-space: nowrap; }
.bi-sizes i.err { background: #fbe0da; color: #b3261e; }
.rm { border: 0; background: none; color: #a39a90; font-size: 18px; cursor: pointer; padding: 0 4px; }
.bi-sz { padding: 10px 14px; background: #fffaf2; border-bottom: 1px solid #f1e8da; display: grid; gap: 8px; max-width: 520px; }
.bi-sz .one { display: grid; grid-template-columns: 1fr 1fr 26px; gap: 8px; }
.bi-sz label { display: flex; gap: 8px; align-items: center; white-space: nowrap; font-size: 13px; }

.bi-dlg { max-width: 720px; width: 100%; }
.bi-cmp { display: grid; grid-template-columns: 1fr 40px 1fr; margin-bottom: 12px; }
.bi-cmp .box { border: 1px solid var(--line); border-radius: 10px; padding: 12px; background: #fff; min-width: 0; }
.bi-cmp .box h3 { font-size: 12px; color: var(--muted); font-weight: 600; margin: 0 0 6px; display: flex; gap: 6px; align-items: center; }
.bi-cmp .box .n { font-size: 17px; font-weight: 700; overflow-wrap: anywhere; }
.bi-cmp .vs { display: grid; place-items: center; color: var(--muted); font-weight: 700; font-size: 18px; }
.bi-opts { display: grid; gap: 8px; }
.bi-opts .opt { border: 1.5px solid #e3d6c3; border-radius: 10px; padding: 10px 12px; display: flex; gap: 10px; align-items: flex-start; background: #fff; cursor: pointer; }
.bi-opts .opt.on { border-color: var(--brand); background: #fff6f1; }
.bi-opts .opt small { display: block; color: var(--muted); font-size: 12.5px; }
.bi-sum { display: grid; grid-template-columns: repeat(4, 1fr); gap: 10px; }
.bi-sum div { border: 1px solid var(--line); border-radius: 10px; padding: 10px 6px; background: #fff; text-align: center; font-size: 13px; }
.bi-sum b { display: block; font-size: 24px; }
.bi-changes { margin-top: 12px; display: grid; gap: 4px; }
.bi-changes > div:not(.muted) { display: grid; grid-template-columns: 1fr auto auto; gap: 12px; padding: 4px 0; border-bottom: 1px solid #f1e8da; }
.bi-note { background: #fff6e0; border: 1px solid #f0d9a0; border-radius: 8px; padding: 8px 12px; font-size: 13px; color: #6b4a00; }

@media (max-width: 900px) {
  .bi-steps { display: none; }
  .bi-rev { grid-template-columns: minmax(0, 1fr); }
  .bi-view { position: static; max-height: none; }
  .bi-view-toggle { display: inline-block; margin-bottom: 8px; }
  .bi-view:not(.open) .pg, .bi-view:not(.open) .frame, .bi-view:not(.open) .bi-notes { display: none; }
  .bi-view:not(.open) { padding: 6px 10px; }
  .bi-view:not(.open) .bi-view-toggle { margin-bottom: 0; }
  .bi-headrow { display: none; }
  .bi-row { grid-template-columns: 76px minmax(0, 1fr) minmax(0, 1fr) 26px; grid-template-areas: "st st st rm" "code nm nm nm" "cat cat pr pr" "dc dc dc dc"; }
  .bi-row .st { grid-area: st; flex-direction: row; } .bi-row .code { grid-area: code; } .bi-row .nm { grid-area: nm; }
  .bi-row .cat { grid-area: cat; } .bi-row .pr { grid-area: pr; } .bi-row .dc { grid-area: dc; } .bi-row .rm { grid-area: rm; }
  .bi-sum { grid-template-columns: repeat(2, 1fr); }
  .bi-cmp { grid-template-columns: minmax(0, 1fr); gap: 6px; } .bi-cmp .vs { padding: 2px; }
}
</style>
