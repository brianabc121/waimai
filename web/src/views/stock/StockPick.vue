<script setup lang="ts">
// Picking many stock items at once (F7, docs/INVENTORY_FORM_DESIGN.md
// §14.5, Q27): kinds on the left (this supplier's, used lately, all, each
// category, those with a usual level), the stock items on the right with a
// quantity to write; a quantity written is a stock item picked. 按标准量补齐
// writes, for each one shown with a usual level, what fills it up (usual −
// in stock − on the way), rounded up to the unit chosen. Put in the grid,
// the rows already there get the quantity added.
import { computed, onMounted, reactive, ref } from 'vue'
import { t } from '../../i18n'
import { calcQty } from '../../gridCalc'
import { haveOf, MILLI, qtyNum, type StockCategory, type StockItem, unitLabel } from '../../stock'
import '../../stockGridMore'
import { fillUp, hasPar, parOf } from '../../stockTemplates'

import type { Picked } from '../../stockGridTools'
export type { Picked }

const props = defineProps<{ items: StockItem[]; categories: StockCategory[]; first?: Set<number> }>()
const emit = defineEmits<{ close: []; add: [Picked[]] }>()

type Tab = 'mine' | 'recent' | 'all' | 'par' | `c${number}`
const tabs = computed(() => [
  ...(props.first?.size ? [{ id: 'mine' as Tab, name: t('kc.gm.mine') }] : []),
  ...(props.items.some(x => x.recent) ? [{ id: 'recent' as Tab, name: t('kc.gm.recent') }] : []),
  { id: 'all' as Tab, name: t('kc.gm.p.all') },
  { id: 'par' as Tab, name: t('kc.gm.p.par') },
  ...props.categories.filter(c => props.items.some(x => x.category_id === c.id)).map(c => ({ id: `c${c.id}` as Tab, name: c.name })),
])
const tab = ref<Tab>('all')
const q = ref('')
// what is written, by stock item: the quantity typed and the unit (0 the base unit)
const qty = reactive<Record<number, string>>({})
const unit = reactive<Record<number, number>>({})
// what the form lets be written, as typing finds it: the stock items of goods
// sold by the piece too (a transfer leaves those out itself)
const usable = computed(() => props.items.filter(x => !(x.class === 'semi' && x.semi_mode === 'expand')))
const shown = computed(() => {
  const w = q.value.trim().toLowerCase()
  return usable.value.filter(x => {
    if (w) return x.name.toLowerCase().includes(w) || (x.code ?? '').toLowerCase().startsWith(w) || (x.py ?? '').startsWith(w)
    switch (tab.value) {
      case 'mine': return !!props.first?.has(x.id)
      case 'recent': return !!x.recent
      case 'all': return true
      case 'par': return hasPar(x)
      default: return x.category_id === Number(tab.value.slice(1))
    }
  })
})
const factorOf = (x: StockItem) => x.units.find(u => u.id === unit[x.id])?.factor ?? MILLI
const picked = computed(() => usable.value.filter(x => (calcQty(qty[x.id] ?? '') ?? 0) > 0))
onMounted(() => {
  for (const x of usable.value) unit[x.id] = x.units.find(u => u.buy_default)?.id ?? 0
  if (props.first?.size) tab.value = 'mine'
})
function fill() {
  for (const x of shown.value) {
    // the usual level in a number or in days of use, as a template fills up
    // (review 5b80f72 F05b-12: only the number counted here)
    const n = fillUp(x, factorOf(x))
    if (n == null) continue
    qty[x.id] = n > 0 ? String(n / MILLI) : ''
  }
}
function put() {
  emit('add', picked.value.map(x => ({ stock_item_id: x.id, unit_id: unit[x.id] || null, qty: String(calcQty(qty[x.id]) ?? '') })))
}
const base = (x: StockItem, v?: number | null) => v == null ? '' : `${qtyNum(v)} ${unitLabel(x.unit)}`
function key(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); if (picked.value.length) put() }
  else if (e.key === 'Escape') { e.preventDefault(); emit('close') }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center pick" data-testid="stock-pick" @keydown="key">
      <div class="sheet-head row between"><h2>{{ t('kc.gm.pick') }}</h2>
        <input v-model="q" type="search" class="find" :placeholder="t('kc.gm.p.find')" data-testid="pick-find" /></div>
      <div class="pbody">
        <nav class="ptabs">
          <button v-for="x in tabs" :key="x.id" type="button" :class="{ on: tab === x.id && !q.trim() }" :data-tab="x.id"
            data-testid="pick-tab" @click="tab = x.id; q = ''">{{ x.name }}</button>
        </nav>
        <div class="plist">
          <table class="data">
            <thead><tr><th>{{ t('kc.gd.col.item') }}</th><th>{{ t('kc.gd.col.unit') }}</th><th class="right">{{ t('kc.gm.p.have') }}</th>
              <th class="right">{{ t('kc.gm.p.par_col') }}</th><th class="right">{{ t('kc.gm.p.way') }}</th><th class="right">{{ t('kc.gm.p.qty') }}</th></tr></thead>
            <tbody>
              <tr v-for="x in shown" :key="x.id" data-testid="pick-row" :data-item="x.name" :class="{ on: (calcQty(qty[x.id] ?? '') ?? 0) > 0 }">
                <td><span v-if="x.code" class="ox-code">{{ x.code }}</span> {{ x.name }}</td>
                <td><select v-model.number="unit[x.id]" data-testid="pick-unit">
                  <option :value="0">{{ unitLabel(x.unit) }}</option>
                  <option v-for="u in x.units" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select></td>
                <td class="right small">{{ base(x, haveOf(x.level)) }}</td>
                <td class="right small" data-testid="pick-par">{{ base(x, parOf(x)) }}</td>
                <td class="right small">{{ x.level?.on_way ? base(x, x.level.on_way) : '' }}</td>
                <td class="right"><input v-model="qty[x.id]" class="q" inputmode="decimal" autocomplete="off" data-testid="pick-qty" /></td>
              </tr>
              <tr v-if="!shown.length"><td colspan="6" class="ox-empty">{{ t('kc.gm.p.none') }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>
      <div class="sheet-foot row between">
        <span class="row"><button type="button" class="btn small" data-testid="pick-fill" @click="fill">{{ t('kc.gm.p.fill') }}</button>
          <small class="muted">{{ t('kc.gm.p.fill_hint') }}</small></span>
        <span class="row"><small class="muted">{{ t('kc.gm.p.added') }}</small>
          <button type="button" class="btn" @click="emit('close')">{{ t('cancel') }}</button>
          <button type="button" class="btn primary" :disabled="!picked.length" data-testid="pick-in" @click="put">
            {{ t('kc.gm.p.in', { n: picked.length }) }}</button></span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pick { width: min(960px, 96vw); max-width: min(960px, 96vw); max-height: 88vh; display: flex; flex-direction: column; }
.plist td:first-child { min-width: 200px; }
.find { width: 260px; }
.pbody { display: grid; grid-template-columns: 180px 1fr; gap: 12px; min-height: 0; flex: 1; padding: 0 16px; }
.ptabs { display: flex; flex-direction: column; gap: 2px; overflow: auto; }
.ptabs button { text-align: start; border: 0; background: transparent; padding: 7px 10px; border-radius: 6px; cursor: pointer; font: inherit; color: var(--ink); }
.ptabs button.on { background: #fdf1e6; color: #c8102e; font-weight: 600; }
.plist { overflow: auto; min-height: 240px; max-height: 62vh; }
.plist tr.on td { background: #fffaf0; }
.plist input.q { width: 90px; text-align: end; }
.plist select { min-width: 70px; }
.sheet-foot { padding: 12px 16px; gap: 8px; flex-wrap: wrap; border-top: 1px solid var(--line); }
.row { gap: 8px; align-items: center; display: flex; }
</style>
