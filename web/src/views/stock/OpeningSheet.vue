<script setup lang="ts">
// Excel 期初 (docs/INVENTORY_DESIGN.md §5.6): the sheet is read first and
// shown row by row (new, there already, wrong); taking it makes the stock
// items and one opening document (QC-), undone as a whole within 7 days.
// Nothing is taken while a row is wrong.
import { computed, ref } from 'vue'
import { newKey, upload } from '../../api'
import { money, t } from '../../i18n'
import { qtyText, stockError, type StockOpening, type StockOpeningRow } from '../../stock'
import '../../stockGridMore'

const props = defineProps<{ base: string; cur: string }>()
const emit = defineEmits<{ close: []; done: [StockOpening] }>()

const file = ref<File | null>(null)
const read = ref<StockOpening | null>(null)
const error = ref('')
const busy = ref(false)
// one key for the sheet as read: taking it twice takes it once
let key = newKey()
const wrong = computed(() => read.value?.counts.error ?? 0)
const template = computed(() => `/api/v1${props.base}/stock/opening/template`)

async function choose(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!f) return
  file.value = f; read.value = null; error.value = ''; key = newKey(); busy.value = true
  try { read.value = await upload<StockOpening>(`${props.base}/stock/opening`, f) } catch (x) { error.value = stockError(x) } finally { busy.value = false }
}
async function take() {
  if (!file.value || wrong.value) return
  busy.value = true; error.value = ''
  try {
    const out = await upload<StockOpening>(`${props.base}/stock/opening?apply=1`, file.value, { 'Idempotency-Key': key })
    if (out.done) emit('done', out)
    else read.value = out
  } catch (x) { error.value = stockError(x) } finally { busy.value = false }
}
const why = (r: StockOpeningRow) => {
  const k = 'kc.op.e.' + r.code
  const s = t(k)
  return s === k ? r.error ?? '' : s
}
const qtyOf = (r: StockOpeningRow) => r.unit_qty ? qtyText(r.unit_qty, r.unit_name || r.unit || '') : '—'
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide" data-testid="opening-sheet">
      <div class="sheet-head"><h2>{{ t('kc.op.title') }}</h2></div>
      <div class="sheet-body stack">
        <p class="small muted">{{ t('kc.op.how') }}</p>
        <div class="row picks">
          <a class="btn" :href="template" download data-testid="opening-template">{{ t('kc.op.template') }}</a>
          <label class="btn primary">{{ t('kc.op.pick') }}
            <input type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" hidden data-testid="opening-file" @change="choose" /></label>
          <span v-if="file" class="small muted">{{ file.name }}</span>
        </div>
        <div v-if="busy && !read" class="muted">{{ t('kc.op.reading') }}</div>
        <div v-if="error" class="banner bad" data-testid="opening-error">{{ error }}</div>
        <template v-if="read">
          <div class="row between">
            <b data-testid="opening-counts">{{ t('kc.op.counts', { new: read.counts.new ?? 0, exists: read.counts.exists ?? 0, error: wrong }) }}</b>
            <b v-if="read.total != null" data-testid="opening-total">{{ t('kc.op.total', { amount: money(read.total, cur) }) }}</b>
          </div>
          <div v-if="wrong" class="banner bad small" data-testid="opening-fix">{{ t('kc.op.fix') }}</div>
          <div class="ox-scroll rows">
            <table class="data" data-testid="opening-rows">
              <thead><tr><th>{{ t('kc.op.col.row') }}</th><th>{{ t('kc.col.name') }}</th><th class="right">{{ t('kc.rc.qty') }}</th>
                <th v-if="read.total != null" class="right">{{ t('kc.rc.amount') }}</th><th>{{ t('kc.op.col.result') }}</th></tr></thead>
              <tbody>
                <tr v-for="r in read.rows" :key="r.row" :data-row="r.row" :data-result="r.result">
                  <td class="muted">{{ r.row }}</td>
                  <td><span v-if="r.item_code" class="ox-code">{{ r.item_code }}</span> <b>{{ r.name || '—' }}</b><span v-if="r.class" class="small muted"> · {{ t('kc.class.' + r.class) }}</span></td>
                  <td class="right">{{ qtyOf(r) }}<div v-if="r.have != null" class="small muted">{{ t('kc.op.col.have') }} {{ qtyText(r.have, r.unit ?? '') }}</div></td>
                  <td v-if="read.total != null" class="right ox-money">{{ r.amount != null ? money(r.amount, cur) : '' }}</td>
                  <td><span class="ox-pill" :class="r.result === 'error' ? 'bad' : r.result === 'new' ? 'ok' : 'warn'">{{ t('kc.op.r.' + r.result) }}</span>
                    <div v-if="r.result === 'error'" class="small bad-text" data-testid="opening-why">{{ why(r) }}</div></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button type="button" class="btn primary grow" :disabled="busy || !read || !!wrong || !read.rows.length" data-testid="opening-go" @click="take">{{ t('kc.op.go') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.stack p { margin: 0; }
.picks { gap: 8px; align-items: center; flex-wrap: wrap; }
.picks label.btn { cursor: pointer; }
.sheet.wide { max-width: 760px; }
.rows { max-height: 46vh; overflow: auto; }
.bad-text { color: var(--brand); }
</style>
