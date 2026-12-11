<script setup lang="ts">
// A new 调拨单 DB- (to another store of the merchant, maybe for its request)
// or 要货单 YH- (from another store), docs/INVENTORY_DESIGN.md §12: the
// store, the lines (a stock item that keeps a book, in any of its units),
// a note. A transfer leaves this store's book at once, at the average cost.
import { computed, reactive, ref } from 'vue'
import { newKey, post } from '../../api'
import { t } from '../../i18n'
import { qtyNum, stockError, toMilli, type StockOverview } from '../../stock'
import type { StockStore, TransferDoc, TransferPrefill } from '../../stockTransfer'

const props = defineProps<{ base: string; overview: StockOverview; stores: StockStore[]; prefill: TransferPrefill }>()
const emit = defineEmits<{ close: []; done: [TransferDoc] }>()
const asking = props.prefill.kind === 'request'
interface Line { stock_item_id: number; unit_id: number; qty: string }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '' })
const f = reactive({
  store: props.prefill.store ?? (props.stores.length === 1 && props.stores[0].enabled ? props.stores[0].id : 0),
  note: '',
  lines: props.prefill.lines.length
    ? props.prefill.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(l.unit_qty) }))
    : [blank()],
})
const key = newKey()
const error = ref('')
const busy = ref(false)
// what keeps a book of its own: not a good's own, not taken from its parts
const picks = computed(() => props.overview.items.filter(x => !x.for_item && !(x.class === 'semi' && x.semi_mode === 'expand')))
const itemOf = (id: number) => props.overview.items.find(x => x.id === id)
function pick(l: Line) {
  const it = itemOf(l.stock_item_id)
  l.unit_id = (it?.units.find(u => u.buy_default) ?? null)?.id ?? 0
}

async function save() {
  const lines = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (!f.store || !lines.length) { error.value = t('kc.tf.form.need'); return }
  error.value = ''; busy.value = true
  const body = {
    note: f.note,
    lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(String(l.qty).trim()) })),
    ...(asking ? { from_branch: f.store } : { to_branch: f.store, request_id: props.prefill.request_id ?? null }),
  }
  try {
    emit('done', await post<TransferDoc>(`${props.base}/stock/${asking ? 'requests' : 'transfers'}`, body, { 'Idempotency-Key': key }))
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="transfer-form" :data-kind="prefill.kind" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ asking ? t('kc.tf.ask') : t('kc.tf.new') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="transfer-error">{{ error }}</div>
        <div class="grid2">
          <label class="field"><span>{{ asking ? t('kc.tf.form.from') : t('kc.tf.form.to') }}</span>
            <select v-model="f.store" :disabled="!!prefill.request_id" data-testid="transfer-store">
              <option :value="0" disabled>{{ t('kc.tf.form.pick') }}</option>
              <option v-for="s in stores" :key="s.id" :value="s.id" :disabled="!s.enabled">{{ s.enabled ? s.name : t('kc.tf.form.off', { name: s.name }) }}</option>
            </select></label>
          <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="200" data-testid="transfer-note" /></label>
        </div>
        <div v-for="(l, i) in f.lines" :key="i" class="tline" data-testid="transfer-line">
          <select v-model="l.stock_item_id" class="it" data-testid="transfer-item" @change="pick(l)">
            <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <input v-model="l.qty" type="number" min="0" step="any" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="transfer-qty" />
          <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="transfer-unit">
            <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
            <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select>
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
        </div>
        <button v-if="f.lines.length < 100" type="button" class="btn small add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
        <small class="muted">{{ asking ? t('kc.tf.form.ask_hint') : t('kc.tf.form.hint') }}</small>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="transfer-post">{{ asking ? t('kc.tf.form.ask') : t('kc.tf.form.send') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.tline { display: grid; grid-template-columns: minmax(0, 2fr) 100px 100px auto; gap: 6px; align-items: center; }
.add { justify-self: start; }
.sheet.wide { max-width: 680px; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .tline { grid-template-columns: 1fr 1fr auto; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .tline .it { grid-column: 1 / -1; }
}
</style>
