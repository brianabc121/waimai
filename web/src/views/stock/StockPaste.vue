<script setup lang="ts">
// Rows pasted from Excel or a chat, before they go into the grid (docs/
// INVENTORY_FORM_DESIGN.md §14.5, Q28): each put to a stock item the way a
// delivery note's lines are (as last time, the same name, its code, a
// barcode); a red one found none and is picked by hand or dropped before
// they go in. What is picked by hand is remembered for the next time.
import { computed, reactive } from 'vue'
import { t } from '../../i18n'
import { qtyNum, type StockItem, unitLabel } from '../../stock'
import type { InvoiceLine } from '../../stockTools'
import '../../stockGridMore'

import type { PasteRow } from '../../stockGridTools'
export type { PasteRow }

const props = defineProps<{ lines: InvoiceLine[]; labels: string[]; items: StockItem[]; prices?: boolean }>()
const emit = defineEmits<{ close: []; add: [PasteRow[]] }>()

// no unit written and none remembered: the unit it is bought in
const buyUnit = (id: number) => props.items.find(x => x.id === id)?.units.find(u => u.buy_default)?.id ?? 0
const rows = reactive(props.lines.map((l, i) => ({
  name: l.name, unit_text: l.unit_text ?? '', label: props.labels[i] ?? l.name, stock_item_id: l.stock_item_id,
  unit_id: l.unit_id ?? (!l.unit_sure && !l.unit_text ? buyUnit(l.stock_item_id) : 0),
  qty: l.unit_qty ? qtyNum(l.unit_qty) : '', was: l.unit_qty ? qtyNum(l.unit_qty) : '', price: l.price != null ? String(l.price / 100) : '',
  match: l.match as string, hand: false, gone: false,
})))
// as the form gives them (a transfer leaves out those of goods sold by the piece)
const usable = computed(() => props.items)
const itemOf = (id: number) => props.items.find(x => x.id === id)
const live = computed(() => rows.filter(r => !r.gone))
const ready = computed(() => live.value.length > 0 && live.value.every(r => r.stock_item_id > 0))
function chose(r: (typeof rows)[number]) {
  r.hand = true
  r.match = 'hand'
  const it = itemOf(r.stock_item_id)
  r.unit_id = it?.units.find(u => u.buy_default)?.id ?? 0
}
function put() {
  emit('add', live.value.map(r => ({ stock_item_id: r.stock_item_id, unit_id: r.unit_id || null, qty: r.qty, price: r.price, invoice: r.name, unit_text: r.unit_text,
    // (a line that came without a quantity too: 5000 typed for "sack" taught
    // the system that a sack is 1 g, review bea0966 F05a+F05b-9)
    hand: r.hand, qty_changed: r.qty.trim() !== r.was })))
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center paste" data-testid="stock-paste">
      <div class="sheet-head"><h2>{{ t('kc.gm.paste', { n: live.length }) }}</h2>
        <small class="muted">{{ t('kc.gm.paste_hint') }}</small></div>
      <div class="sheet-body">
        <table class="data">
          <thead><tr><th>#</th><th>{{ t('kc.gm.paste_name') }}</th><th>{{ t('kc.gd.col.item') }}</th><th>{{ t('kc.gd.col.unit') }}</th>
            <th class="right">{{ t('kc.gd.col.qty') }}</th><th v-if="prices" class="right">{{ t('kc.gd.col.price') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="(r, i) in rows" :key="i">
              <tr v-if="!r.gone" data-testid="paste-row" :data-row="i" :class="{ bad: !r.stock_item_id }">
                <td class="muted">{{ i + 1 }}</td>
                <td>{{ r.label }}<span v-if="r.label !== r.name" class="small muted"> · {{ r.name }}</span></td>
                <td><select v-model.number="r.stock_item_id" data-testid="paste-item" @change="chose(r)">
                  <option :value="0">{{ t('kc.gm.paste_pick') }}</option>
                  <option v-for="x in usable" :key="x.id" :value="x.id">{{ x.code ? x.code + ' ' : '' }}{{ x.name }}</option></select>
                  <span v-if="r.match" class="tag" data-testid="paste-match">{{ t('kc.gm.m.' + r.match) }}</span></td>
                <!-- the unit picked by hand is kept too, for the name in the unit it was written in (review 21f1e0c B05…B08-3) -->
                <td><select v-model.number="r.unit_id" :disabled="!r.stock_item_id" data-testid="paste-unit" @change="r.hand = true">
                  <option :value="0">{{ unitLabel(itemOf(r.stock_item_id)?.unit) }}</option>
                  <option v-for="u in itemOf(r.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select></td>
                <td class="right"><input v-model="r.qty" class="n" inputmode="decimal" data-testid="paste-qty" /></td>
                <td v-if="prices" class="right"><input v-model="r.price" class="n" inputmode="decimal" data-testid="paste-price" /></td>
                <td><button type="button" class="btn small link" data-testid="paste-drop" @click="r.gone = true">{{ t('kc.gm.paste_drop') }}</button></td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button type="button" class="btn primary grow" :disabled="!ready" data-testid="paste-in" @click="put">{{ t('kc.gm.paste_in') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.paste { width: min(960px, 96vw); max-width: min(960px, 96vw); max-height: 88vh; display: flex; flex-direction: column; }
.paste select[data-testid=paste-item] { width: 240px; }
.paste select[data-testid=paste-unit] { min-width: 70px; }
.paste .sheet-body { overflow: auto; }
tr.bad td { background: #fdecea; }
.tag { margin-inline-start: 6px; font-size: 11px; color: #1d7a3a; background: #e8f5ec; border-radius: 4px; padding: 0 5px; }
input.n { width: 90px; text-align: end; }
select { max-width: 240px; }
.sheet-foot { padding: 12px 16px; gap: 8px; border-top: 1px solid var(--line); }
</style>
