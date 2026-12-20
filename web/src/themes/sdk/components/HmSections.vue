<script setup lang="ts">
// The owner's blocks of the page (useSections), in the owner's order, each
// drawn by the template's own component for its kind:
//   <HmSections :blocks="{ hello: Hello, goods: Goods }" />
// A block's component gets it as the prop `section` ({ id, type, settings })
// and should have one root element: it is marked data-hm-section, which the
// editor's preview scrolls to. A kind with no component is left out.
import type { Component } from 'vue'
import { menuOriginal } from '../../../i18n'
import { computed } from 'vue'
import { sectionsOf } from '../blocks'
import { useShell } from '../shell'

defineProps<{ blocks: Record<string, Component> }>()
const sh = useShell()
const sections = computed(() => sectionsOf(sh.store.value.theme, menuOriginal.value))
</script>

<template>
  <template v-for="s in sections" :key="s.id">
    <component :is="blocks[s.type]" v-if="blocks[s.type]" :section="s" :data-hm-section="s.id" />
  </template>
</template>
