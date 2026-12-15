<script setup lang="ts">
// What goes with an item on the customer's cart, checkout and order pages
// (docs/OPTION_TEMPLATE_DESIGN.md §4.4): the specs in grey (with the price
// before extras when there are some); then one row per template, labelled
// with the template's title: priced extras in red, one per row with the price
// on the right, free tags in gold; the item note last, its tags then the
// customer's own words.
import { money, t } from '../i18n'
import type { ExtraRow } from '../extras'
import type { TagRow } from '../notes'
import '../toppings'

defineProps<{ specs: string[]; adds: ExtraRow[]; rows: TagRow[]; cur: string; tid: string; base?: number | null }>()
</script>

<template>
  <div class="lx">
    <div v-if="specs.length || (adds.length && base != null)" class="lx-spec">{{ [...specs, adds.length && base != null ? t('tp.c.unit', { p: money(base, cur) }) : ''].filter(Boolean).join(' · ') }}</div>
    <div v-for="(r, i) in adds" :key="'a' + i + r.title" class="lx-row" :data-testid="`${tid}-toppings`"><span class="lx-lab add">{{ r.title }}</span>
      <div class="lx-adds">
        <div v-for="(x, i) in r.items" :key="i" class="lx-add"><span class="k">+ {{ x.name }}</span><span v-if="x.price" class="p">{{ money(x.price, cur) }}</span></div>
      </div></div>
    <div v-for="(r, i) in rows" :key="(r.note ? 'n' : 't') + i + r.title" class="lx-row" :data-testid="r.note ? `${tid}-memo` : `${tid}-notes`">
      <span class="lx-lab" :class="r.note ? 'nt' : 'fl'">{{ r.title || t('tp.c.note') }}</span>
      <span class="lx-v">{{ r.names.join(' · ') }}</span></div>
  </div>
</template>

<style scoped>
.lx { min-width: 0; }
.lx-spec { color: var(--muted); font-size: 12.5px; margin-top: 2px; overflow-wrap: anywhere; }
.lx-row { display: flex; gap: 6px; align-items: flex-start; margin-top: 4px; font-size: 12.5px; line-height: 1.45; }
.lx-lab { flex: none; max-width: 40%; overflow: hidden; text-overflow: ellipsis; font-size: 11px; font-weight: 700; line-height: 16px; border-radius: 4px; padding: 1px 5px; margin-top: 1px; white-space: nowrap; }
.lx-lab.add { background: var(--red, #a02c20); color: #fff; }
.lx-lab.fl { background: var(--gold-soft, #fbe7b3); color: var(--red-deep, #8f251b); }
.lx-lab.nt { background: #efe6da; color: var(--muted); }
.lx-v { min-width: 0; overflow-wrap: anywhere; color: var(--ink); }
.lx-adds { flex: 1; min-width: 0; border-inline-start: 2px solid #f0c9a6; padding-inline-start: 8px; }
.lx-add { display: flex; justify-content: space-between; gap: 8px; line-height: 20px; }
.lx-add .k { color: var(--red-deep, #8f251b); font-weight: 600; min-width: 0; overflow-wrap: anywhere; }
.lx-add .p { flex: none; color: var(--ink); font-variant-numeric: tabular-nums; }
</style>
