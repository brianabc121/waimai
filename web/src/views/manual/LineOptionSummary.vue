<script lang="ts">
export interface LineOptionRow {
  key: string
  title: string
  animate?: boolean
  value: string | { id: number; code?: string; label: string; qty: number; amount: string }[]
}
</script>

<script setup lang="ts">
defineProps<{ rows: LineOptionRow[] }>()
</script>

<template>
  <div v-for="row in rows" :key="row.key" class="line-spec" data-testid="mo-line-option-summary">
    <span class="line-spec-tag">{{ row.title }}</span>
    <Transition v-if="typeof row.value === 'string'" name="option-text" :appear="row.animate">
      <span :key="row.animate ? row.value : row.key">{{ row.value }}</span>
    </Transition>
    <ul v-else class="line-addon-list" role="list">
      <li v-for="addon in row.value" :key="addon.id" data-testid="mo-line-addon-summary">
        <span v-if="addon.code" class="line-code">{{ addon.code }}</span>
        <Transition name="option-text" :appear="row.animate" appear-active-class="option-text-enter-active option-text-grow">
          <span :key="addon.qty">{{ addon.label }}</span>
        </Transition>
        <Transition name="option-text" :appear="row.animate" appear-active-class="option-text-enter-active option-text-grow">
          <span :key="addon.qty" class="line-addon-amount">{{ addon.amount }}</span>
        </Transition>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.line-spec { display: grid; grid-template-columns: fit-content(42%) minmax(0, 1fr); align-items: baseline; gap: 6px;
  margin-block-start: 4px; color: var(--muted); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere; }
.line-spec-tag { padding: 1px 5px; border: 1px solid #bdd6ec; border-radius: 4px; background: #eef6ff;
  color: #244c73; font-size: 11px; font-weight: 600; }
.line-addon-list { display: grid; gap: 2px; margin: 0; padding: 0; padding-inline-start: 7px;
  border-inline-start: 1px solid #c9b99f; list-style: none; }
.line-addon-list .line-code { margin-inline-end: 5px; }
.line-addon-amount { margin-inline-start: 4px; color: #74685d; font-size: 11px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.line-addon-amount::before { content: '·'; margin-inline-end: 4px; }
</style>
