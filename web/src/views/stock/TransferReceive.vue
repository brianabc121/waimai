<script setup lang="ts">
// 收货 of a transfer from another store (docs/INVENTORY_DESIGN.md §12): what
// came of each line (what was sent, unless changed), and who bears what did
// not (the sending store by default; the workbench does not choose). Once
// taken in it is not undone.
import { reactive, ref } from 'vue'
import { post } from '../../api'
import { t } from '../../i18n'
import { qtyNum, qtyText, stockError, toMilli } from '../../stock'
import '../../stockTransfer'
import type { TransferDoc } from '../../stockTransfer'

const props = defineProps<{ base: string; doc: TransferDoc; work?: boolean }>()
const emit = defineEmits<{ close: []; done: [TransferDoc] }>()
const got = reactive<Record<number, string>>(Object.fromEntries(props.doc.lines.map(l => [l.id!, qtyNum(l.qty)])))
const lossBy = ref<'from' | 'to'>('from')
const error = ref('')
const busy = ref(false)
const shortOf = (id: number, qty: number) => {
  const v = String(got[id] ?? '').trim()
  return v === '' ? qty : qty - toMilli(v)
}

async function save() {
  for (const l of props.doc.lines) {
    const v = String(got[l.id!] ?? '').trim()
    const g = v === '' ? 0 : toMilli(v)
    if (g < 0 || g > l.qty || Number.isNaN(g)) { error.value = t('kc.tf.rc.hint'); return }
  }
  error.value = ''; busy.value = true
  try {
    const d = await post<TransferDoc>(`${props.base}/stock/transfers/${props.doc.id}/receive`, {
      lines: props.doc.lines.map(l => ({ line_id: l.id, got: String(got[l.id!] ?? '').trim() === '' ? 0 : toMilli(got[l.id!]) })),
      loss_by: props.work ? 'from' : lossBy.value,
    })
    emit('done', d)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center" data-testid="transfer-receive" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ t('kc.tf.rc.title', { no: doc.no }) }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div class="small muted">{{ t('kc.tf.route', { from: doc.from_name, to: doc.to_name }) }} · {{ t('kc.tf.rc.hint') }}</div>
        <div v-for="l in doc.lines" :key="l.id" class="rline" :data-stock="l.name">
          <span><b>{{ l.name }}</b><span class="small muted"> · {{ t('kc.tf.col.sent') }} {{ qtyText(l.qty, l.unit) }}</span>
            <span v-if="l.expires_on" class="small muted"> · {{ t('kc.tf.expires', { day: l.expires_on }) }}</span></span>
          <label class="got"><input v-model="got[l.id!]" type="number" min="0" step="any" :aria-label="t('kc.tf.col.got')" data-testid="transfer-got" />
            <span>{{ l.unit }}</span></label>
          <span v-if="shortOf(l.id!, l.qty) > 0" class="short small" data-testid="transfer-short">{{ t('kc.tf.rc.short', { qty: qtyText(shortOf(l.id!, l.qty), l.unit) }) }}</span>
        </div>
        <label v-if="!work" class="field"><span>{{ t('kc.tf.rc.loss_by') }}</span>
          <select v-model="lossBy" data-testid="transfer-loss-by">
            <option value="from">{{ t('kc.tf.rc.by_from', { store: doc.from_name }) }}</option>
            <option value="to">{{ t('kc.tf.rc.by_to') }}</option></select></label>
        <small class="muted">{{ t('kc.tf.locked') }}</small>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="transfer-receive-ok">{{ t('kc.tf.rc.ok') }}</button>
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
