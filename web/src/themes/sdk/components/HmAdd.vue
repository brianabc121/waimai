<script setup lang="ts">
// "+" and the stepper of an item (推荐): an item with choices opens the
// platform's choices sheet; one that cannot be ordered now says so.
import { computed } from 'vue'
import { t } from '../../../i18n'
import { useShell } from '../shell'
import type { ThemeItem } from '../types'

const props = defineProps<{ item: ThemeItem }>()
const sh = useShell()
const qty = computed(() => sh.qtyOf(props.item.id))
</script>

<template>
  <span v-if="!sh.lookOnly.value" class="hm-add">
    <span v-if="!item.available" class="hm-off">{{ t('sold_out') }}</span>
    <button v-else-if="item.hasOptions" class="hm-choose" data-hm="add" @click.stop="sh.add(item.id)">
      {{ t('choose') }}<span v-if="qty"> · {{ qty }}</span></button>
    <template v-else>
      <template v-if="qty">
        <button class="hm-step" :aria-label="t('ax.less', { name: item.name })" @click.stop="sh.dec(item.id)">−</button>
        <span class="hm-qty">{{ qty }}</span>
      </template>
      <button class="hm-step hm-plus" data-hm="add" :aria-label="t('ax.add', { name: item.name })" @click.stop="sh.add(item.id)">+</button>
    </template>
  </span>
</template>

<style scoped>
.hm-add { display: inline-flex; align-items: center; gap: 8px; }
.hm-step { width: 32px; height: 32px; border-radius: 999px; border: 1.5px solid var(--hm-brand, var(--brand)); background: var(--hm-surface, #fff); color: var(--hm-brand, var(--brand)); font-size: 18px; line-height: 1; cursor: pointer; }
.hm-plus { background: var(--hm-brand, var(--brand)); color: var(--hm-on-brand, #fff); }
.hm-qty { min-width: 1.5em; text-align: center; font-variant-numeric: tabular-nums; }
.hm-choose { height: 32px; padding: 0 12px; border-radius: 999px; border: 1.5px solid var(--hm-brand, var(--brand)); background: var(--hm-surface, #fff); color: var(--hm-brand, var(--brand)); font-weight: 600; cursor: pointer; }
.hm-off { font-size: 12px; color: var(--hm-muted, var(--muted)); }
</style>
