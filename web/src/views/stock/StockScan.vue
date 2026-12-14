<script setup lang="ts">
// 扫一扫 under the workbench's 我的 → 库存 (docs/INVENTORY_FORM_DESIGN.md
// §12, Q14): a stock item's barcode asks 收货 / 报损 / 查数量; the code on a
// purchase order (its link, or its number DH-0031 typed) opens that order to
// take it in. The phone's own reader where the browser has one; a code may
// always be typed (a scanner gun types it and Enter).
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { haveOf, qtyText, type StockDoc, type StockItem, unitLabel } from '../../stock'
import { scanned } from '../../stockTodo'

const props = defineProps<{ base: string; orders: StockDoc[]; items: StockItem[]; can: { receive: boolean; waste: boolean; view: boolean } }>()
const emit = defineEmits<{ close: []; order: [StockDoc]; receive: [{ id: number; unit: number | null }]; waste: [number] }>()

interface Hit { stock_item_id: number; name: string; unit: string; unit_id: number | null; unit_name: string }
const typed = ref('')
const error = ref('')
const hit = ref<Hit | null>(null)
const looked = ref(false)
const busy = ref(false)
async function lookUp(raw: string) {
  error.value = ''; hit.value = null; looked.value = false
  const s = scanned(raw)
  if (!s) { error.value = t('kc.sc.not_found', { code: raw.trim() }); return }
  if ('order' in s || 'orderNo' in s) {
    const d = props.orders.find(x => 'order' in s ? x.id === s.order : x.no === s.orderNo)
    if (d) emit('order', d)
    else error.value = t('kc.sc.order_done', { no: 'orderNo' in s ? s.orderNo : raw.trim() })
    return
  }
  busy.value = true
  try { hit.value = await get<Hit>(`${props.base}/stock/barcodes/${encodeURIComponent(s.code)}`) } catch { error.value = t('kc.sc.not_found', { code: s.code }) }
  busy.value = false
}
function go() { const v = typed.value; typed.value = ''; void lookUp(v) }
const level = () => props.items.find(x => x.id === hit.value?.stock_item_id)?.level
// on a blind count now: no number until it is handed in (27.17)
const counting = () => !!props.items.find(x => x.id === hit.value?.stock_item_id)?.counting

// ---- the camera ----
const canDetect = typeof window !== 'undefined' && 'BarcodeDetector' in window
const scanning = ref(false)
const video = ref<HTMLVideoElement | null>(null)
let stream: MediaStream | null = null
let looking = false
type Detector = { detect(v: HTMLVideoElement): Promise<{ rawValue: string }[]> }
type DetectorClass = { new (o: object): Detector; getSupportedFormats?: () => Promise<string[]> }
const WANT = ['qr_code', 'ean_13', 'ean_8', 'upc_a', 'upc_e', 'code_128', 'code_39', 'itf']
async function startScan() {
  error.value = ''
  try {
    const D = (window as unknown as { BarcodeDetector: DetectorClass }).BarcodeDetector
    const have = D.getSupportedFormats ? await D.getSupportedFormats() : WANT
    const det = new D({ formats: WANT.filter(f => have.includes(f)) })
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' } })
    scanning.value = true
    await nextTick()
    if (!video.value) return stopScan()
    video.value.srcObject = stream
    await video.value.play()
    looking = true
    while (looking && video.value) {
      const found = await det.detect(video.value).catch(() => [])
      if (found.length) { stopScan(); await lookUp(found[0].rawValue); return }
      await new Promise(r => setTimeout(r, 300))
    }
  } catch { error.value = t('kc.sc.no_camera'); stopScan() }
}
function stopScan() {
  looking = false; scanning.value = false
  for (const tr of stream?.getTracks() ?? []) tr.stop()
  stream = null
}
onMounted(() => { if (canDetect) void startScan() })
onBeforeUnmount(stopScan)
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center" data-testid="stock-scan">
      <div class="sheet-head"><h2>{{ t('kc.sc.scan') }}</h2></div>
      <div class="sheet-body stack">
        <div class="small muted">{{ t('kc.sc.hint') }}</div>
        <div v-if="scanning" class="cam"><video ref="video" playsinline muted></video></div>
        <button v-else-if="canDetect" type="button" class="btn" @click="startScan">📷 {{ t('kc.sc.scan') }}</button>
        <form class="row look" @submit.prevent="go">
          <input v-model="typed" class="grow" autocomplete="off" :placeholder="t('kc.sc.type')" data-testid="stock-scan-code" />
          <button class="btn primary" :disabled="busy || !typed.trim()" data-testid="stock-scan-go">{{ t('kc.sc.go') }}</button>
        </form>
        <div v-if="error" class="banner bad small" data-testid="stock-scan-error">{{ error }}</div>
        <div v-if="hit" class="card stack found" data-testid="stock-scan-hit" :data-stock="hit.name">
          <b>{{ hit.name }}<span v-if="hit.unit_name" class="muted small"> · {{ unitLabel(hit.unit_name) }}</span></b>
          <div v-if="looked" class="small" data-testid="stock-scan-qty">{{ counting() ? '🙈 ' + t('kc.ct.status.counting') : level() ? t('kc.sc.have', { qty: qtyText(haveOf(level()!), hit.unit) }) : '—' }}</div>
          <div class="row btns">
            <button v-if="can.receive" type="button" class="btn primary" data-act="receive" @click="emit('receive', { id: hit.stock_item_id, unit: hit.unit_id })">{{ t('kc.wk.receive') }}</button>
            <button v-if="can.waste" type="button" class="btn" data-act="waste" @click="emit('waste', hit.stock_item_id)">{{ t('kc.wk.waste') }}</button>
            <button v-if="can.view" type="button" class="btn" data-act="look" @click="looked = true">{{ t('kc.sc.look') }}</button>
          </div>
        </div>
      </div>
      <div class="sheet-foot row"><button type="button" class="btn" @click="emit('close')">{{ t('close') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.cam video { width: 100%; max-height: 50vh; border-radius: 10px; background: #000; }
.look { gap: 8px; }
.btns { gap: 8px; flex-wrap: wrap; }
.found { gap: 8px; }
</style>
