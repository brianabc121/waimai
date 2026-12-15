<script setup lang="ts">
// 做了一批 (加工单 SC-, docs/INVENTORY_DESIGN.md §6.3): a semi-finished item
// kept in stock, how many batches, what came out (the recipe's by default:
// less is the yield), what was used (the recipe × the batches, or written by
// hand). The same form for the back office and the workbench; the cost is
// the server's (what was used, at the average cost of the moment), and only
// the back office sees it. One key for every try of the form.
import { computed, reactive, ref, watch } from 'vue'
import { newKey, post } from '../../api'
import { t } from '../../i18n'
import { qtyNum, qtyText, stockError, toMilli, type StockItem, unitLabel } from '../../stock'
import { yieldText, type MakeDoc, type MakeSemi } from '../../stockMake'

const props = defineProps<{ base: string; semis: MakeSemi[]; items: StockItem[]; pick?: number; work?: boolean }>()
const emit = defineEmits<{ close: []; done: [MakeDoc] }>()

interface Line { stock_item_id: number; qty: string }
const f = reactive({ id: props.pick ?? (props.semis.length === 1 ? props.semis[0].id : 0), batches: '1', out: '', note: '' })
const own = ref(false)
const lines = ref<Line[]>([])
const error = ref('')
const busy = ref(false)
const key = newKey()

const semi = computed(() => props.semis.find(s => s.id === f.id) ?? null)
const batches = computed(() => toMilli(f.batches))
// what the recipe says this many batches make and take
const plan = computed(() => semi.value ? Math.round(semi.value.batch_qty * batches.value / 1000) : 0)
const recipe = computed<Line[]>(() => (semi.value?.parts ?? []).map(p => ({ stock_item_id: p.stock_item_id,
  qty: qtyNum(Math.round(p.qty * batches.value / 1000)) })))
// (a number input's v-model gives a number once something is written)
const blankOut = computed(() => String(f.out ?? '').trim() === '')
const out = computed(() => blankOut.value ? plan.value : toMilli(f.out))
const yieldBP = computed(() => plan.value > 0 && out.value > 0 ? Math.round(out.value * 10000 / plan.value) : 0)
watch(() => f.id, () => { f.out = ''; own.value = false })
function editUsed() { lines.value = recipe.value.map(l => ({ ...l })); own.value = true }
const nameOf = (id: number) => semi.value?.parts.find(p => p.stock_item_id === id) ?? props.items.find(x => x.id === id)
// what may be used: anything kept on a book, not the item itself
const usable = computed(() => props.items.filter(x => x.id !== f.id && !(x.class === 'semi' && x.semi_mode === 'expand')))

async function save() {
  if (!semi.value) { error.value = t('kc.mk.need_semi'); return }
  if (batches.value <= 0) { error.value = t('kc.mk.need_batches'); return }
  // 0 written is not "as the recipe says" (blank is): the server takes 0 as
  // not written and books the whole batch. A batch all spoiled is not made:
  // what it used is written off (review 5b80f72 F05a-6, brian chose this)
  if (!blankOut.value && !(out.value > 0)) { error.value = t('kc.mk.out_zero'); return }
  const used = own.value ? lines.value.filter(l => l.stock_item_id && toMilli(l.qty) > 0) : []
  if (own.value && !used.length) { error.value = t('kc.mk.need_used'); return }
  error.value = ''; busy.value = true
  try {
    const d = await post<MakeDoc>(`${props.base}/stock/makes`, { stock_item_id: f.id, batches: batches.value,
      qty: blankOut.value ? 0 : out.value, note: f.note,
      lines: used.map(l => ({ stock_item_id: l.stock_item_id, qty: toMilli(l.qty) })) }, { 'Idempotency-Key': key })
    emit('done', d)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center mform" data-testid="make-form" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ t('kc.mk.new') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="make-error">{{ error }}</div>
        <div class="field"><span>{{ t('kc.mk.semi') }}</span>
          <div class="chips">
            <button v-for="s in semis" :key="s.id" type="button" class="chip" :class="{ on: f.id === s.id }" :data-semi="s.name"
              @click="f.id = s.id">{{ s.name }}</button>
          </div></div>
        <template v-if="semi">
          <div class="row nums">
            <label class="field"><span>{{ t('kc.mk.batches') }}</span>
              <input v-model="f.batches" type="number" min="0.1" max="100" step="any" required data-testid="make-batches" />
              <small class="muted">{{ t('kc.mk.batch_is', { qty: qtyText(semi.batch_qty, semi.unit) }) }}</small></label>
            <label class="field"><span>{{ t('kc.mk.out') }} ({{ unitLabel(semi.unit) }})</span>
              <input v-model="f.out" type="number" min="0" step="any" :placeholder="qtyNum(plan)" data-testid="make-out" />
              <small class="muted">{{ t('kc.mk.out_hint', { qty: qtyText(plan, semi.unit) }) }}</small></label>
          </div>
          <div v-if="yieldBP && yieldBP !== 10000" class="yield" :class="{ low: yieldBP < 9000 }" data-testid="make-yield">
            {{ t('kc.mk.col.yield') }} {{ yieldText(yieldBP) }}</div>

          <div class="box">
            <div class="row between"><b>{{ t('kc.mk.used') }}</b>
              <button v-if="!own" type="button" class="btn small link" data-act="edit-used" @click="editUsed">{{ t('kc.mk.edit_used') }}</button>
              <button v-else type="button" class="btn small link" data-act="reset-used" @click="own = false">{{ t('kc.mk.reset_used') }}</button></div>
            <template v-if="!own">
              <div v-for="l in recipe" :key="l.stock_item_id" class="row between used" data-testid="make-used">
                <span>{{ nameOf(l.stock_item_id)?.name }}</span><span>{{ l.qty }} {{ unitLabel(nameOf(l.stock_item_id)?.unit) }}</span></div>
            </template>
            <template v-else>
              <div v-for="(l, i) in lines" :key="i" class="uline" data-testid="make-line">
                <select v-model.number="l.stock_item_id">
                  <option :value="0" disabled>—</option>
                  <option v-for="x in usable" :key="x.id" :value="x.id">{{ x.name }}</option></select>
                <input v-model="l.qty" type="number" min="0" step="any" />
                <span class="muted small">{{ unitLabel(nameOf(l.stock_item_id)?.unit) }}</span>
                <button type="button" class="btn small link" :aria-label="t('kc.mk.reset_used')" @click="lines.splice(i, 1)">×</button>
              </div>
              <button type="button" class="btn small add" data-act="add-used" @click="lines.push({ stock_item_id: 0, qty: '' })">{{ t('kc.mk.add_used') }}</button>
            </template>
          </div>
          <label class="field"><span>{{ t('kc.mk.note') }}</span>
            <input v-model="f.note" maxlength="200" :placeholder="t('kc.mk.note_ph')" data-testid="make-note" /></label>
          <p v-if="work" class="small muted">{{ t('kc.mk.no_cost') }}</p>
        </template>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow2" :disabled="busy || !semi" data-testid="make-post">{{ t('kc.mk.post') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.mform { max-width: 520px; }
.stack { display: grid; gap: 12px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; cursor: pointer; }
.chip.on { border-color: var(--brand); color: var(--brand); background: #fdf0ec; }
.nums { gap: 10px; align-items: flex-start; }
.nums .field { flex: 1; min-width: 0; }
.box { border: 1px solid var(--line); border-radius: 10px; padding: 10px; display: grid; gap: 6px; }
.used { border-top: 1px dashed var(--line); padding-top: 4px; }
.uline { display: grid; grid-template-columns: minmax(0, 1fr) 90px 40px auto; gap: 6px; align-items: center; }
.add { justify-self: start; }
.yield { justify-self: start; font-size: 13px; padding: 2px 10px; border-radius: 999px; background: #e8f5ec; color: #1e7b3c; }
.yield.low { background: #fff4e0; color: #9a5b00; }
.grow2 { flex: 2; }
</style>
