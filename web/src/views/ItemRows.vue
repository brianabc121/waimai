<script setup lang="ts">
// What was chosen with an item, the same on every page (itemRows.ts; brian
// 2026-12-19, as the table of 外卖下单 shows it): a row a group with its
// title in a small blue label, the extras one a line after a rule. size lg
// is for the kitchen's screens, read from further away; ink for a printed
// ticket, black on white. tid names the rows for the tests on the
// customer's pages: <tid>-toppings, <tid>-notes, <tid>-memo.
import type { ItemRow } from '../itemRows'

const props = withDefaults(defineProps<{ rows: ItemRow[]; size?: 'sm' | 'lg'; ink?: boolean; tid?: string }>(), { size: 'sm', ink: false, tid: '' })
const testid = (r: ItemRow) => !props.tid ? 'mo-line-option-summary'
  : `${props.tid}-${r.note ? 'memo' : Array.isArray(r.value) ? 'toppings' : 'notes'}`
</script>

<template>
  <div v-if="rows.length" class="item-rows" :class="[size, { ink }]">
    <div v-for="row in rows" :key="row.key" class="line-spec" :class="{ note: row.note }" :data-testid="testid(row)">
      <span class="line-spec-tag">{{ row.title }}</span>
      <Transition v-if="typeof row.value === 'string'" name="option-text" :appear="row.animate">
        <span :key="row.animate ? row.value : row.key" class="line-spec-text">{{ row.value }}</span>
      </Transition>
      <ul v-else class="line-addon-list" role="list">
        <li v-for="addon in row.value" :key="addon.id" data-testid="mo-line-addon-summary">
          <span v-if="addon.code" class="line-code">{{ addon.code }}</span>
          <Transition name="option-text" :appear="row.animate" appear-active-class="option-text-enter-active option-text-grow">
            <span :key="addon.qty">{{ addon.label }}</span>
          </Transition>
          <Transition v-if="addon.amount" name="option-text" :appear="row.animate" appear-active-class="option-text-enter-active option-text-grow">
            <span :key="addon.qty" class="line-addon-amount">{{ addon.amount }}</span>
          </Transition>
        </li>
      </ul>
    </div>
  </div>
</template>

<style scoped>
.item-rows { min-width: 0; }
.line-spec { display: grid; grid-template-columns: fit-content(42%) minmax(0, 1fr); align-items: baseline; gap: 6px;
  margin-block-start: 4px; color: var(--muted, #74685d); font-size: 12px; font-weight: 400; line-height: 1.4; overflow-wrap: anywhere; text-align: start; }
.line-spec-tag { padding: 1px 5px; border: 1px solid #bdd6ec; border-radius: 4px; background: #eef6ff;
  color: #244c73; font-size: 11px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.line-addon-list { display: grid; gap: 2px; margin: 0; padding: 0; padding-inline-start: 7px;
  border-inline-start: 1px solid #c9b99f; list-style: none; }
.line-addon-list .line-code { margin-inline-end: 5px; color: #8a6a55; font-size: 11px; }
.line-addon-amount { margin-inline-start: 4px; color: #74685d; font-size: 11px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.line-addon-amount::before { content: '·'; margin-inline-end: 4px; }

/* the kitchen's screens */
.lg .line-spec { gap: 8px; margin-block-start: 5px; color: #3b2a20; font-size: 15px; }
.lg .line-spec-tag { padding: 1px 7px; font-size: 13px; }
.lg .line-addon-list { gap: 3px; padding-inline-start: 9px; border-inline-start-width: 2px; }
.lg .line-addon-amount { font-size: 13px; }

/* a printed ticket: black on white, the label a thin box */
.ink .line-spec { color: #000; font-size: 12px; margin-block-start: 2px; }
.ink .line-spec-tag { border-color: #000; background: none; color: #000; font-size: 11px; }
.ink .line-addon-list { border-inline-start-color: #000; }
.ink .line-addon-amount { color: #000; }
@media print {
  .line-spec-tag { border-color: #000; background: none; color: #000; }
}
</style>
