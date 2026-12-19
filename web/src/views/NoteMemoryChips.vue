<script setup lang="ts">
// One row of 常用备注 (docs/NOTE_MEMORY_DESIGN.md §6): the phrases this person
// wrote before, and at the dine-in desk the store's 常写的 after them
// (dashed). A tap puts a phrase in the note after the others, another tap
// takes it out; 管理 opens the person's own list.
import { computed } from 'vue'
import { isZh, t } from '../i18n'
import { noteParts, toggleUsual } from '../handNote'
import '../noteMemoryStrings'

const props = withDefaults(defineProps<{ modelValue: string; mine: string[]; store?: string[]; max?: number; label?: string
  manage?: boolean; size?: 'lg' | 'md'; pill?: boolean; filter?: string }>(), { store: () => [], max: 50, size: 'md', label: '', filter: '' })
const emit = defineEmits<{ 'update:modelValue': [v: string]; manage: [] }>()
const on = (s: string) => noteParts(props.modelValue).includes(s)
const dim = (s: string) => !!props.filter && !s.includes(props.filter)
function tap(s: string) { emit('update:modelValue', toggleUsual(props.modelValue, s, props.max, isZh() ? '，' : ', ')) }
const shown = computed(() => props.mine.length + props.store.length > 0)
</script>

<template>
  <div v-if="shown" class="nm" :class="[size, { pill }]" data-testid="note-memory">
    <span class="k">{{ label || t('nm.mine') }}</span>
    <button v-for="s in mine" :key="'m' + s" type="button" class="c" :class="{ on: on(s), dim: dim(s) }" data-testid="nm-mine" @click="tap(s)">
      <template v-if="on(s)">✓ </template>{{ s }}</button>
    <template v-if="store.length">
      <span class="sep">{{ t('nm.store') }}</span>
      <button v-for="s in store" :key="'s' + s" type="button" class="c shop" :class="{ on: on(s), dim: dim(s) }" data-testid="nm-store" @click="tap(s)">
        <template v-if="on(s)">✓ </template>{{ s }}</button>
    </template>
    <button v-if="manage && mine.length" type="button" class="mg" data-testid="nm-manage" @click="emit('manage')">{{ t('nm.manage') }}</button>
  </div>
</template>

<style scoped>
.nm { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.k { font-size: 13px; font-weight: 700; color: #7b6657; margin-inline-end: 2px; }
.c { border: 1.5px solid #d9c8b0; background: #fff; color: #3b1f14; border-radius: 10px; padding: 0 12px; min-height: 36px; font: inherit; font-size: 14px; cursor: pointer;
  max-width: 100%; overflow-wrap: anywhere; text-align: start; }
.c.on { border-color: #a02c20; background: #fbeed6; color: #8f251b; font-weight: 700; }
.c.shop { border-style: dashed; color: #6b5444; }
.c.shop.on { color: #8f251b; }
.c.dim { opacity: .4; }
.sep { font-size: 12px; color: #9a8573; padding-inline-start: 6px; border-inline-start: 1px solid #e6d8c4; margin-inline-start: 2px; }
.mg { border: 0; background: none; color: #a02c20; font: inherit; font-size: 13px; padding: 4px 2px; cursor: pointer; margin-inline-start: auto; }
.lg .c { min-height: 44px; font-size: 15px; padding: 0 14px; }
.pill .c { border-radius: 999px; min-height: 32px; font-size: 13.5px; border-width: 1px; }
.pill .k { font-size: 12.5px; }
</style>
