<script setup lang="ts">
// 直接入库 (docs/INVENTORY_DESIGN.md §9.6): goods that came in without an
// order, line by line at what they cost. The key of one form goes with
// every try, so a slow network never takes the goods in twice.
import { computed, reactive, ref } from 'vue'
import { get, newKey, post } from '../../api'
import { money, t, toMinor } from '../../i18n'
import { finePrice, scanned, stockError, toMilli, type StockDoc, type StockOverview } from '../../stock'

const props = defineProps<{ overview: StockOverview; base: string; cur: string }>()
const emit = defineEmits<{ close: []; done: [StockDoc] }>()

interface Line { stock_item_id: number; unit_id: number; qty: string; price: string; amount: string; byAmount: boolean }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '', price: '', amount: '', byAmount: false })
const f = reactive({ supplier: '', note: '', lines: [blank()] as Line[] })
const key = newKey()
const error = ref('')
const busy = ref(false)
const items = computed(() => props.overview.items)
const itemOf = (id: number) => items.value.find(x => x.id === id)
function pick(l: Line) {
  const it = itemOf(l.stock_item_id)
  l.unit_id = (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
}
// the last price in the unit bought, for a hint
function last(l: Line): string {
  const it = itemOf(l.stock_item_id)
  const p = it?.level?.last_price
  if (p == null || !it) return ''
  const u = it.units.find(x => x.id === l.unit_id)
  return finePrice(u ? Math.round(p * u.factor / 1000) : p, props.cur)
}
function lineAmount(l: Line): number {
  if (l.byAmount) return toMinor(l.amount)
  return Math.round(Number(l.qty || 0) * toMinor(l.price))
}
const total = computed(() => f.lines.reduce((s, l) => s + (l.stock_item_id ? lineAmount(l) : 0), 0))

// 扫条码 (§5.5): a code jumps to its line, one more of its unit; a new
// line when there is none
const code = ref('')
const scanNote = ref('')
async function scan() {
  const c = code.value.trim()
  code.value = ''
  if (!c) return
  let hit = scanned(items.value, c)
  if (!hit) {
    try {
      const h = await get<{ stock_item_id: number; unit_id: number | null }>(`${props.base}/stock/barcodes/${encodeURIComponent(c)}`)
      const it = itemOf(h.stock_item_id)
      if (it) hit = { item: it, unit: h.unit_id ?? 0 }
    } catch { /* not found */ }
  }
  if (!hit) { scanNote.value = t('kc.rc.scan_none', { code: c }); return }
  const { item, unit } = hit
  let l = f.lines.find(x => x.stock_item_id === item.id && x.unit_id === unit)
  if (!l) {
    l = f.lines.find(x => !x.stock_item_id)
    if (!l) { l = blank(); f.lines.push(l) }
    l.stock_item_id = item.id; l.unit_id = unit; l.qty = '0'
  }
  l.qty = String(Number(l.qty || 0) + 1)
  scanNote.value = t('kc.rc.scan_hit', { name: item.name, unit: item.units.find(u => u.id === unit)?.name ?? item.unit })
}

async function save() {
  const lines = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (!lines.length) { error.value = t('kc.rc.need_line'); return }
  error.value = ''; busy.value = true
  try {
    const d = await post<StockDoc>(`${props.base}/stock/receipts`, {
      supplier_name: f.supplier, note: f.note,
      lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty), price: toMinor(l.price),
        amount: l.byAmount ? toMinor(l.amount) : null })),
    }, { 'Idempotency-Key': key })
    emit('done', d)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="receive-form" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ t('kc.rc.new') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="receive-error">{{ error }}</div>
        <div class="grid2">
          <label class="field"><span>{{ t('kc.rc.supplier') }}</span><input v-model="f.supplier" maxlength="60" :placeholder="t('kc.rc.supplier_ph')" data-testid="receive-supplier" /></label>
          <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" /></label>
        </div>
        <label class="field scan"><span>{{ t('kc.rc.scan') }}</span>
          <input v-model="code" inputmode="numeric" autocomplete="off" maxlength="32" :placeholder="t('kc.rc.scan_ph')" data-testid="receive-scan"
            @keydown.enter.prevent="scan" />
          <small v-if="scanNote" class="muted" data-testid="receive-scan-note">{{ scanNote }}</small></label>
        <div v-for="(l, i) in f.lines" :key="i" class="rline" data-testid="receive-line">
          <select v-model="l.stock_item_id" class="it" data-testid="receive-item" @change="pick(l)">
            <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <input v-model="l.qty" type="number" min="0" step="any" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="receive-qty" />
          <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="receive-unit">
            <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
            <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select>
          <input v-model="l.price" type="number" min="0" step="any" :placeholder="t('kc.rc.price')" :aria-label="t('kc.rc.price')" data-testid="receive-price"
            @input="l.byAmount = false" />
          <input :value="l.byAmount ? l.amount : (lineAmount(l) / 100).toFixed(2)" type="number" min="0" step="0.01" :aria-label="t('kc.rc.amount')"
            data-testid="receive-amount" @input="l.amount = ($event.target as HTMLInputElement).value; l.byAmount = true" />
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
          <small v-if="last(l)" class="muted hint">{{ t('kc.rc.last', { price: last(l) }) }}</small>
        </div>
        <div class="row between">
          <button v-if="f.lines.length < 100" type="button" class="btn small" data-testid="receive-add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
          <b data-testid="receive-total">{{ t('kc.rc.total', { amount: money(total, cur) }) }}</b>
        </div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="receive-post">{{ t('kc.rc.post') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.rline { display: grid; grid-template-columns: minmax(0, 2fr) 80px 80px 90px 100px auto; gap: 6px; align-items: center; }
.rline .hint { grid-column: 1 / -1; margin-top: -2px; }
.sheet.wide { max-width: 760px; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .rline { grid-template-columns: 1fr 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .rline .it { grid-column: 1 / -1; }
}
</style>
