<script setup lang="ts">
// 库存 → 加工 (docs/INVENTORY_DESIGN.md §6.3): the semi-finished items kept
// in stock, each with its book and what one batch makes, and the batches
// made (加工单 SC-): what the recipe says, what came out, the yield (出成率,
// marked below 90%), what it cost and per unit (to who may see costs), who;
// a manager may undo one for 7 days.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { finePrice, qtyText, stockError, type StockOverview, unitLabel } from '../../stock'
import { LOW_YIELD, yieldText, type MakeDoc, type MakeList } from '../../stockMake'
import MakeForm from './MakeForm.vue'

const props = defineProps<{ base: string; cur: string; overview: StockOverview; manage: boolean }>()
const emit = defineEmits<{ changed: [] }>()

const list = ref<MakeList | null>(null)
const error = ref('')
const notice = ref('')
const making = ref(0)
const open = ref(0)
async function load() {
  try { list.value = await get<MakeList>(`${props.base}/stock/makes`); error.value = '' } catch (e) { error.value = stockError(e) }
}
onMounted(load)
defineExpose({ load })

const amt = (v: number | null | undefined) => v != null ? money(v, props.cur) : '—'
// per base unit: "₱0.06 / g" (up to 4 decimals)
const per = (d: MakeDoc) => d.total == null || d.qty <= 0 ? '—'
  : t('kc.mk.per', { amount: finePrice(Math.round(d.total * 1e6 / d.qty), props.cur), unit: unitLabel(d.unit) })
async function done(d: MakeDoc) {
  making.value = 0
  notice.value = t('kc.mk.done', { no: d.no, name: d.name, qty: qtyText(d.qty, d.unit) })
  await load()
  emit('changed')
}
async function undo(d: MakeDoc) {
  if (!confirm(t('kc.mk.undo_confirm', { no: d.no }))) return
  error.value = ''; notice.value = ''
  try {
    await post(`${props.base}/stock/makes/${d.id}/undo`, {})
    notice.value = t('kc.mk.undone', { no: d.no })
    await load()
    emit('changed')
  } catch (e) { error.value = stockError(e) }
}
const costs = computed(() => !!list.value?.can_cost)
</script>

<template>
  <div class="stack" data-testid="make-panel">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="make-notice">{{ notice }}</div>
    <template v-if="list">
      <div v-if="!list.semis.length" class="ox-panel muted" data-testid="make-none">{{ t('kc.mk.none') }}</div>
      <div v-else class="semis">
        <div v-for="s in list.semis" :key="s.id" class="ox-panel semi" :data-semi="s.name">
          <div class="row between"><b>{{ s.name }}</b><span class="muted small" data-testid="make-book">{{ t('kc.mk.book', { qty: qtyText(s.qty, s.unit) }) }}</span></div>
          <div class="small muted">{{ t('kc.mk.batch_is', { qty: qtyText(s.batch_qty, s.unit) }) }} ·
            {{ s.parts.map(p => `${p.name} ${qtyText(p.qty, p.unit)}`).join('、') }}</div>
          <button class="btn small primary" data-act="make" @click="making = s.id; notice = ''">{{ t('kc.mk.new') }}</button>
        </div>
      </div>

      <div class="ox-panel">
        <b>{{ t('kc.mk.list') }}</b>
        <div v-if="!list.docs.length" class="muted small" style="margin-top: 8px">{{ t('kc.mk.no_docs') }}</div>
        <div v-else class="tbl-wrap">
          <table class="ox-table">
            <thead><tr>
              <th>{{ t('kc.mk.col.no') }}</th><th>{{ t('kc.mk.col.when') }}</th><th>{{ t('kc.mk.col.what') }}</th>
              <th class="num">{{ t('kc.mk.col.plan') }}</th><th class="num">{{ t('kc.mk.col.qty') }}</th><th class="num">{{ t('kc.mk.col.yield') }}</th>
              <th v-if="costs" class="num">{{ t('kc.mk.col.cost') }}</th><th v-if="costs" class="num">{{ t('kc.mk.col.unit_cost') }}</th>
              <th>{{ t('kc.mk.col.by') }}</th><th></th></tr></thead>
            <tbody>
              <template v-for="d in list.docs" :key="d.id">
                <tr :data-doc="d.no" :data-status="d.status" data-testid="make-row" :class="{ voided: d.status === 'voided' }" @click="open = open === d.id ? 0 : d.id">
                  <td class="code">{{ d.no }}</td><td class="small">{{ whenText(d.created_at) }}</td><td>{{ d.name }}</td>
                  <td class="num">{{ qtyText(d.plan, d.unit) }}</td><td class="num" data-testid="make-qty">{{ qtyText(d.qty, d.unit) }}</td>
                  <td class="num"><span class="yp" :class="{ low: d.yield_bp < LOW_YIELD }" :title="d.yield_bp < LOW_YIELD ? t('kc.mk.low') : ''"
                    data-testid="make-yield-cell">{{ yieldText(d.yield_bp) }}</span></td>
                  <td v-if="costs" class="num" data-testid="make-total">{{ amt(d.total) }}</td><td v-if="costs" class="num small">{{ per(d) }}</td>
                  <td class="small">{{ d.by }}</td>
                  <td class="right">
                    <span v-if="d.status === 'voided'" class="pill">{{ t('kc.mk.st.voided') }}</span>
                    <button v-else-if="manage && d.undo_until" class="btn small link" data-act="undo" @click.stop="undo(d)">{{ t('kc.mk.undo') }}</button></td>
                </tr>
                <tr v-if="open === d.id" class="detail"><td :colspan="costs ? 10 : 8">
                  <div class="small">{{ t('kc.mk.batches_n', { n: d.batches / 1000 }) }}<span v-if="d.note"> · {{ d.note }}</span></div>
                  <div v-for="l in d.lines" :key="l.stock_item_id" class="row between small dl"><span>{{ l.name }}</span>
                    <span>{{ qtyText(l.qty, l.unit) }}<span v-if="l.amount != null"> · {{ amt(l.amount) }}</span></span></div>
                </td></tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>
    </template>
    <MakeForm v-if="making && list" :base="base" :semis="list.semis" :items="overview.items" :pick="making"
      @close="making = 0" @done="done" />
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 12px; }
.semis { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 10px; }
.semi { display: grid; gap: 6px; align-content: start; }
.semi .btn { justify-self: start; }
.tbl-wrap { overflow-x: auto; margin-top: 8px; }
.num { text-align: right; white-space: nowrap; }
.right { text-align: right; }
.code { font-family: ui-monospace, monospace; font-size: 12px; }
.yp { padding: 1px 8px; border-radius: 999px; background: #e8f5ec; color: #1e7b3c; }
.yp.low { background: #fff4e0; color: #9a5b00; }
tr.voided td { color: var(--muted); text-decoration: line-through; }
tr.voided td:last-child { text-decoration: none; }
tr[data-testid="make-row"] { cursor: pointer; }
.detail td { background: #fdf8f1; }
.dl { border-top: 1px dashed var(--line); padding-top: 3px; margin-top: 3px; }
.pill { font-size: 12px; padding: 1px 8px; border-radius: 999px; background: #eee; color: #666; }
</style>
