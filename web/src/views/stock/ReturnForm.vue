<script setup lang="ts">
// 退回供应商 TG- (docs/INVENTORY_DESIGN.md §9.4): what goes back, why, a
// photo. The stock goes out at its average cost; what the store owes the
// supplier comes down by what the supplier takes off (by default the last
// price paid this supplier for it, which may be changed). A supplier paid
// on the spot may give the money back there and then (§9.5): all of what
// it takes off unless less is typed.
import { computed, reactive, ref } from 'vue'
import { newKey, post } from '../../api'
import { t, toMinor } from '../../i18n'
import { stockError, toMilli, type StockDoc, type StockOverview } from '../../stock'
import { supplierName, type Supplier } from '../../stockBuy'
import StockPhotos from './StockPhotos.vue'

const props = defineProps<{ base: string; cur: string; overview: StockOverview; suppliers: Supplier[] }>()
const emit = defineEmits<{ close: []; done: [StockDoc] }>()
const REASONS = ['broken', 'wrong', 'expired', 'quality', 'other']
interface Line { stock_item_id: number; unit_id: number; qty: string; bill: string; reason: string }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '', bill: '', reason: 'broken' })
const f = reactive({ supplier_id: 0, note: '', photos: [] as number[], lines: [blank()] })
const back = reactive({ on: false, way: 'cash' as 'cash' | 'bank', amount: '', ref: '' })
const canBack = computed(() => !!props.overview.can_pay)
const key = newKey()
const error = ref('')
const busy = ref(false)
const shooting = ref(false)
const sup = computed(() => props.suppliers.find(s => s.id === f.supplier_id) ?? null)
// what this supplier supplies first
const picks = computed(() => {
  const mine = new Set(sup.value?.items.map(x => x.stock_item_id) ?? [])
  return [...props.overview.items].sort((a, b) => Number(mine.has(b.id)) - Number(mine.has(a.id)))
})
const itemOf = (id: number) => props.overview.items.find(x => x.id === id)
function pick(l: Line) {
  const si = sup.value?.items.find(x => x.stock_item_id === l.stock_item_id)
  const it = itemOf(l.stock_item_id)
  l.unit_id = si?.unit_id ?? (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
}

async function save() {
  const lines = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (!f.supplier_id || !lines.length) { error.value = t('kc.b.t.need'); return }
  error.value = ''; busy.value = true
  try {
    const d = await post<StockDoc>(`${props.base}/stock/returns`, {
      supplier_id: f.supplier_id, note: f.note, photo_ids: f.photos,
      refund: canBack.value && back.on ? { way: back.way, amount: toMinor(back.amount), ref: back.way === 'bank' ? back.ref : '' } : null,
      lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty),
        bill: l.bill === '' ? null : toMinor(l.bill), reason: l.reason })),
    }, { 'Idempotency-Key': key })
    emit('done', d)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="return-form" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ t('kc.b.t.new') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="return-error">{{ error }}</div>
        <div class="grid2">
          <label class="field"><span>{{ t('kc.rc.supplier') }}</span>
            <select v-model="f.supplier_id" data-testid="return-supplier" @change="back.on = sup?.terms === 'cash'"><option :value="0" disabled>{{ t('kc.b.r.pick') }}</option>
              <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
          <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" /></label>
        </div>
        <div v-for="(l, i) in f.lines" :key="i" class="tline" data-testid="return-line">
          <select v-model="l.stock_item_id" class="it" data-testid="return-item" @change="pick(l)">
            <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <input v-model="l.qty" type="number" min="0" step="any" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="return-qty" />
          <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="return-unit">
            <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
            <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select>
          <select v-model="l.reason" :aria-label="t('kc.b.t.reason')" data-testid="return-reason">
            <option v-for="r in REASONS" :key="r" :value="r">{{ t('kc.b.t.r.' + r) }}</option></select>
          <input v-model="l.bill" type="number" min="0" step="0.01" :placeholder="t('kc.b.t.bill')" :aria-label="t('kc.b.t.bill')" data-testid="return-bill" />
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
        </div>
        <small class="muted">{{ t('kc.b.t.bill_hint') }}</small>
        <button v-if="f.lines.length < 100" type="button" class="btn small add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
        <StockPhotos v-model="f.photos" :base="base" :label="t('kc.ws.photo')" @error="e => error = e" @busy="b => shooting = b" />
        <section v-if="canBack && f.supplier_id" class="paybox" data-testid="return-refund">
          <label class="check"><input v-model="back.on" type="checkbox" data-testid="return-refund-on" /><b>{{ t('kc.b.p.refund_now') }}</b></label>
          <div v-if="back.on" class="grid3">
            <select v-model="back.way" :aria-label="t('kc.b.p.way_back')" data-testid="return-refund-way">
              <option value="cash">{{ t('kc.b.p.w.cash') }}</option><option value="bank">{{ t('kc.b.p.w.bank') }}</option></select>
            <input v-model="back.amount" type="number" min="0" step="0.01" :placeholder="t('kc.b.t.bill')" :aria-label="t('kc.b.p.amount')" data-testid="return-refund-amount" />
            <input v-if="back.way === 'bank'" v-model="back.ref" maxlength="60" :placeholder="t('kc.b.p.ref')" />
          </div>
        </section>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy || shooting" data-testid="return-post">{{ t('kc.b.t.post') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.tline { display: grid; grid-template-columns: minmax(0, 2fr) 80px 80px 100px 110px auto; gap: 6px; align-items: center; }
.add { justify-self: start; }
.paybox { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 8px; }
.paybox .check { display: flex; gap: 8px; align-items: center; }
.grid3 { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 6px; }
.sheet.wide { max-width: 760px; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .tline { grid-template-columns: 1fr 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .tline .it { grid-column: 1 / -1; }
}
</style>
