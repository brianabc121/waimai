<script setup lang="ts">
// 库存待办 on top of the workbench's task page (docs/INVENTORY_FORM_DESIGN.md
// §12, Q14): the purchase orders due to come, transfers to take in, the
// semi-finished items due to be made (§10, Q12) and the counts going on,
// each only to who is ticked to do it; shown when there is something. A
// row's button opens its form under 我的 → 库存; a semi-finished item is
// recorded here in one tap (a batch by the recipe), or said to be enough
// for today.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { get, newKey, post } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import { qtyNum, qtyText, stockError, type StockDoc, unitLabel } from '../../stock'
import { docSupplier, leftOf } from '../../stockBuy'
import type { MakeDoc } from '../../stockMake'
import type { MakeDue, StockTodo } from '../../stockTodo'

const props = defineProps<{ active: boolean }>()
// open: what to open under 我的 → 库存 ("order:<id>", "transfer:<id>", "count:<sheet>", "make:<item>")
const emit = defineEmits<{ open: [string]; count: [number] }>()
const base = `/work/branches/${session.branchId}`
const todo = ref<StockTodo | null>(null)
const error = ref('')
const notice = ref('')
const busy = ref(0)
async function load() {
  try {
    todo.value = await get<StockTodo>(`${base}/stock/todo`)
    error.value = ''
  } catch (e) { todo.value = null; error.value = stockError(e) }
  emit('count', todo.value?.n ?? 0)
}
onMounted(load)
watch(() => props.active, on => { if (on) void load() })
// every 5 minutes while the page is open: a semi-finished item gets short as it sells
const timer = window.setInterval(() => { if (props.active && !document.hidden) void load() }, 5 * 60_000)
onBeforeUnmount(() => window.clearInterval(timer))

// late: due before the store's today
const orderTitle = (d: StockDoc) => {
  const on = todo.value?.due[d.id] ?? ''
  return on && on < (todo.value?.today ?? '') ? t('kc.td.order_late', { supplier: docSupplier(d), day: on.slice(5) }) : t('kc.td.order', { supplier: docSupplier(d) })
}
const orderLines = (d: StockDoc) => d.lines.filter(l => leftOf(l) > 0).map(l => `${l.name} ${qtyNum(leftOf(l))} ${unitLabel(l.unit_name)}`).join('、')
const makeWhy = (m: MakeDue) => {
  if (m.qty == null) return m.why === 'use' ? t('kc.td.need_blind') : m.why === 'low' ? t('kc.td.low_blind') : ''
  const parts = [t('kc.td.left', { qty: qtyText(m.qty, m.unit) })]
  if (m.why === 'low' && m.line != null) parts.push(t('kc.td.below', { qty: qtyText(m.line, m.unit) }))
  else if (m.need != null) parts.push(t('kc.td.need', { from: m.from ?? '', to: m.to === '00:00' ? '24:00' : m.to ?? '', qty: qtyText(m.need, m.unit) }))
  return parts.join(' · ')
}
const recipe = (m: MakeDue) => t('kc.td.recipe', { parts: m.parts.map(p => `${p.name} ${qtyText(p.qty, p.unit)}`).join('、'),
  name: m.name, qty: qtyText(m.batch_qty, m.unit) })
async function made(m: MakeDue, n: number) {
  busy.value = m.id; notice.value = ''; error.value = ''
  try {
    const d = await post<MakeDoc>(`${base}/stock/makes`, { stock_item_id: m.id, batches: n * 1000, qty: 0, note: '', lines: [] },
      { 'Idempotency-Key': newKey() })
    notice.value = m.qty == null ? t('kc.td.made_ok_blind', { no: d.no, name: d.name, n })
      : t('kc.td.made_ok', { no: d.no, name: d.name, qty: qtyText(d.qty, d.unit) })
    await load()
  } catch (e) { error.value = stockError(e) } finally { busy.value = 0 }
}
async function enough(m: MakeDue) {
  busy.value = m.id; notice.value = ''; error.value = ''
  try {
    await post(`${base}/stock/makes/enough/${m.id}`, {})
    notice.value = t('kc.td.enough_ok', { name: m.name })
    await load()
  } catch (e) { error.value = stockError(e) } finally { busy.value = 0 }
}
defineExpose({ load })
</script>

<template>
  <div v-if="todo?.n || notice || error" class="section wtodo" data-testid="stock-todo">
    <div class="row head"><span class="small muted">📦 {{ t('kc.td.title') }}</span><span v-if="todo?.n" class="tag n">{{ todo.n }}</span></div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-if="notice" class="banner ok small" data-testid="stock-todo-notice">{{ notice }}</div>
    <template v-if="todo">
      <div v-for="d in todo.orders" :key="'o' + d.id" class="card row trow" data-kind="order" :data-doc="d.no">
        <span class="ic">🚚</span>
        <span class="grow"><b>{{ orderTitle(d) }}</b><span class="small muted sub">{{ d.no }} · {{ orderLines(d) }}</span></span>
        <button class="btn small primary" data-act="receive" @click="emit('open', 'order:' + d.id)">{{ t('kc.td.receive') }}</button>
      </div>
      <div v-for="d in todo.transfers" :key="'t' + d.id" class="card row trow" data-kind="transfer" :data-doc="d.no">
        <span class="ic">📦</span>
        <span class="grow"><b>{{ t('kc.td.transfer', { store: d.from_name }) }}</b>
          <span class="small muted sub">{{ d.no }} · {{ d.lines.map(l => `${l.name} ${qtyText(l.qty, l.unit)}`).join('、') }}</span></span>
        <button class="btn small" data-act="receive" @click="emit('open', 'transfer:' + d.id)">{{ t('kc.td.receive') }}</button>
      </div>
      <div v-for="m in todo.makes" :key="'m' + m.id" class="card stack tmake" data-kind="make" :data-stock="m.name" :data-why="m.why">
        <div class="row between"><b>{{ t(m.why === 'out' ? 'kc.td.make_out' : 'kc.td.make_title', { name: m.name }) }}</b><span class="pill due">{{ t('kc.td.due') }}</span></div>
        <div class="small muted" data-testid="stock-todo-why">{{ makeWhy(m) }}<template v-if="m.qty != null"> · {{ t('kc.td.batch', { qty: qtyText(m.batch_qty, m.unit) }) }}</template></div>
        <div class="row btns">
          <button class="btn small primary" :disabled="busy === m.id" data-act="made1" @click="made(m, 1)">{{ t('kc.td.made1') }}</button>
          <button class="btn small" :disabled="busy === m.id" data-act="made2" @click="made(m, 2)">{{ t('kc.td.made2') }}</button>
          <button class="btn small" :disabled="busy === m.id" data-act="enough" @click="enough(m)">{{ t('kc.td.enough') }}</button>
          <button class="btn small link" data-act="other" @click="emit('open', 'make:' + m.id)">{{ t('kc.td.other') }}</button>
        </div>
        <div v-if="m.parts.length" class="small note">ⓘ {{ recipe(m) }}</div>
      </div>
      <div v-for="s in todo.counts" :key="'c' + s.id" class="card row trow" data-kind="count" :data-sheet="s.name">
        <span class="ic">🔢</span>
        <span class="grow"><b>{{ t('kc.td.count', { name: s.name }) }}</b>
          <span v-if="s.open" class="small muted sub">{{ t('kc.td.count_sub', { done: s.open.counted, n: s.open.lines }) }}</span></span>
        <button class="btn small" data-act="count" @click="emit('open', 'count:' + s.id)">{{ t('kc.td.go_count') }}</button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.wtodo { display: flex; flex-direction: column; gap: 8px; padding-bottom: 0; }
.head { gap: 8px; align-items: center; }
.tag.n { background: #fff1d6; color: #9a5b00; border-radius: 999px; padding: 0 8px; font-weight: 700; }
.trow { gap: 10px; align-items: center; }
.ic { width: 36px; height: 36px; border-radius: 10px; background: #f6eee4; display: grid; place-items: center; flex: none; font-size: 18px; }
.sub { display: block; margin-top: 2px; }
.tmake { gap: 6px; border: 1px solid #f2b48a; }
.pill.due { font-size: 12px; padding: 1px 8px; border-radius: 999px; background: #fdecea; color: #b3261e; white-space: nowrap; }
.btns { gap: 6px; flex-wrap: wrap; }
.note { background: #eef4fd; color: #234a7a; border-radius: 8px; padding: 6px 8px; }
</style>
