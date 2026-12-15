<script setup lang="ts">
// 收货 of a transfer from another store (docs/INVENTORY_DESIGN.md §12): what
// came of each line (what was sent, unless changed), and who bears what did
// not (the sending store by default; the workbench does not choose). Once
// taken in it is not undone. In the back office on a computer it is a whole
// page with a grid (docs/INVENTORY_FORM_DESIGN.md §14.6): sent, came, short,
// Enter going down what came. Anything short is taken in with a photo of
// what came, and the sending store is asked to agree (G1, 2026-12-13).
import { computed, reactive, ref } from 'vue'
import { post } from '../../api'
import { t } from '../../i18n'
import { qtyNum, qtyText, stockError, toMilli, unitLabel } from '../../stock'
import '../../stockTransfer'
import type { TransferDoc } from '../../stockTransfer'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import StockGrid from './StockGrid.vue'
import StockPhotos from './StockPhotos.vue'
import StockPage, { type Watch } from './StockPage.vue'
import '../../stockGridMore'

const props = defineProps<{ base: string; doc: TransferDoc; work?: boolean }>()
const emit = defineEmits<{ close: []; done: [TransferDoc] }>()
const got = reactive<Record<number, string>>(Object.fromEntries(props.doc.lines.map(l => [l.id!, qtyNum(l.qty)])))
const lossBy = ref<'from' | 'to'>('from')
const error = ref('')
const busy = ref(false)
const photos = ref<number[]>([])
const shooting = ref(false)
const shortOf = (id: number, qty: number) => {
  const v = String(got[id] ?? '').trim()
  return v === '' ? qty : qty - toMilli(v)
}

const anyShort = computed(() => props.doc.lines.some(l => shortOf(l.id!, l.qty) > 0))

async function save() {
  if (busy.value || shooting.value) return
  for (const l of props.doc.lines) {
    const v = String(got[l.id!] ?? '').trim()
    const g = v === '' ? 0 : toMilli(v)
    if (g < 0 || g > l.qty || Number.isNaN(g)) { error.value = t('kc.tf.rc.hint'); return }
  }
  if (anyShort.value && !photos.value.length) { error.value = t('kc.err.TRANSFER_PHOTO'); return }
  error.value = ''; busy.value = true
  try {
    const d = await post<TransferDoc>(`${props.base}/stock/transfers/${props.doc.id}/receive`, {
      lines: props.doc.lines.map(l => ({ line_id: l.id, got: String(got[l.id!] ?? '').trim() === '' ? 0 : toMilli(got[l.id!]) })),
      loss_by: props.work ? 'from' : lossBy.value,
      photo_ids: anyShort.value ? photos.value : [],
    })
    emit('done', d)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}

// ---- the page and its grid on a computer, in the back office (§14.6) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value && !props.work)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
type Line = TransferDoc['lines'][number]
const expiring = props.doc.lines.some(l => l.expires_on)
const cols = computed<GridCol[]>(() => [
  { key: 'item', label: t('kc.gd.col.item'), kind: 'show', width: '30%', test: 'grid-item', get: (l: Line) => l.name },
  { key: 'unit', label: t('kc.gd.col.unit'), kind: 'show', width: '70px', test: 'grid-unit', get: (l: Line) => unitLabel(l.unit) },
  ...(expiring ? [{ key: 'expires', label: t('kc.gd.col.batch'), kind: 'show', width: '100px', test: 'grid-expires', get: (l: Line) => l.expires_on ?? '' } as GridCol] : []),
  { key: 'sent', label: t('kc.tf.col.sent'), kind: 'show', width: '90px', right: true, test: 'grid-sent', get: (l: Line) => qtyNum(l.qty) },
  { key: 'got', label: t('kc.tf.col.got'), kind: 'num', calc: true, stop: true, width: '90px', right: true, test: 'grid-got',
    get: (l: Line) => got[l.id!] ?? '', set: (l: Line, v: Cell) => { got[l.id!] = v == null ? '' : String(v) },
    mark: (l: Line) => shortOf(l.id!, l.qty) > 0 ? 'warn' : '' },
  { key: 'short', label: t('kc.gd.col.lost'), kind: 'show', width: '90px', right: true, test: 'grid-short',
    get: (l: Line) => shortOf(l.id!, l.qty) > 0 ? qtyNum(shortOf(l.id!, l.qty)) : '' },
])
const watchList = computed<Watch[]>(() => props.doc.lines.flatMap((l, i) => {
  const s = shortOf(l.id!, l.qty)
  if (s < 0) return [{ i, col: 'got', kind: 'bad', text: t('kc.gd.w.over', { row: i + 1, name: l.name }) }]
  return s > 0 ? [{ i, col: 'got', kind: 'warn', text: t('kc.tf.rc.short', { qty: qtyText(s, l.unit) }) + ' · ' + l.name }] : []
}))
</script>

<template>
  <!-- the back office on a computer: a page with a grid (§14.6) -->
  <StockPage v-if="page" test="transfer-receive" :signs="[t('kc.gd.sign.send'), t('kc.gd.sign.receive')]" prefix="transfer-receive" :title="t('kc.tf.rc.title', { no: doc.no })" :send="t('kc.tf.rc.ok')"
    :busy="busy || shooting" :error="error" :watch="watchList" cur="" @close="emit('close')" @cards="switchTo(false)" @send="save"
    @goto="(i, c) => sheetRef?.focusAt(i, c)">
    <template #fields>
      <div class="field wide2"><span>{{ t('kc.tf.route', { from: doc.from_name, to: doc.to_name }) }}</span><span class="sup small muted">{{ t('kc.tf.rc.hint') }}</span></div>
      <label class="field"><span>{{ t('kc.tf.rc.loss_by') }}</span>
        <select v-model="lossBy" data-testid="transfer-loss-by">
          <option value="from">{{ t('kc.tf.rc.by_from', { store: doc.from_name }) }}</option>
          <option value="to">{{ t('kc.tf.rc.by_to') }}</option></select></label>
    </template>
    <StockGrid ref="sheetRef" kind="transfer-receive" :cols="cols" :rows="doc.lines" test="transfer-receive-grid" @submit="save" />
    <template v-if="anyShort">
      <StockPhotos v-model="photos" :base="base" :label="t('kc.tf.rc.photo')" data-testid="transfer-photos" @error="m => error = m" @busy="b => shooting = b" />
      <small v-if="lossBy === 'from'" class="muted">{{ t('kc.tf.rc.ask_hint') }}</small>
    </template>
    <small class="muted">{{ t('kc.tf.locked') }}</small>
  </StockPage>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center" data-testid="transfer-receive" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ t('kc.tf.rc.title', { no: doc.no }) }}</h2>
        <button v-if="wide && !work" type="button" class="btn small" data-testid="transfer-receive-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div class="small muted">{{ t('kc.tf.route', { from: doc.from_name, to: doc.to_name }) }} · {{ t('kc.tf.rc.hint') }}</div>
        <div v-for="l in doc.lines" :key="l.id" class="rline" :data-stock="l.name">
          <span><b>{{ l.name }}</b><span class="small muted"> · {{ t('kc.tf.col.sent') }} {{ qtyText(l.qty, l.unit) }}</span>
            <span v-if="l.expires_on" class="small muted"> · {{ t('kc.tf.expires', { day: l.expires_on }) }}</span></span>
          <label class="got"><input v-model="got[l.id!]" type="number" min="0" step="any" :aria-label="t('kc.tf.col.got')" data-testid="transfer-got" />
            <span>{{ unitLabel(l.unit) }}</span></label>
          <span v-if="shortOf(l.id!, l.qty) > 0" class="short small" data-testid="transfer-short">{{ t('kc.tf.rc.short', { qty: qtyText(shortOf(l.id!, l.qty), l.unit) }) }}</span>
        </div>
        <label v-if="!work" class="field"><span>{{ t('kc.tf.rc.loss_by') }}</span>
          <select v-model="lossBy" data-testid="transfer-loss-by">
            <option value="from">{{ t('kc.tf.rc.by_from', { store: doc.from_name }) }}</option>
            <option value="to">{{ t('kc.tf.rc.by_to') }}</option></select></label>
        <template v-if="anyShort">
          <StockPhotos v-model="photos" :base="base" :label="t('kc.tf.rc.photo')" data-testid="transfer-photos" @error="m => error = m" @busy="b => shooting = b" />
          <small v-if="work || lossBy === 'from'" class="muted">{{ t('kc.tf.rc.ask_hint') }}</small>
        </template>
        <small class="muted">{{ t('kc.tf.locked') }}</small>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy || shooting" data-testid="transfer-receive-ok">{{ t('kc.tf.rc.ok') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.rline { display: grid; grid-template-columns: minmax(0, 1fr) 140px; gap: 4px 8px; align-items: center; border-top: 1px solid var(--line); padding-top: 8px; }
.got { display: flex; gap: 6px; align-items: center; }
.got input { width: 100%; }
.short { grid-column: 1 / -1; color: #9a5b00; }
</style>
