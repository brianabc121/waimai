<script setup lang="ts">
// A word from the store (block "hello", up to two on a page): the owner's
// title and a few lines, else the template's greeting and the store's own
// introduction. Its settings show each kind of words and choice a block
// takes: text, textarea, select, toggle.
import { computed } from 'vue'
import { t, useStore, type PageSection } from '@hm/theme'

const props = defineProps<{ section: PageSection }>()
const store = useStore()
const s = computed(() => props.section.settings)
const title = computed(() => String(s.value.title || '') || t('starter.hello.title'))
const body = computed(() => String(s.value.body || '') || store.value.intro)
</script>

<template>
  <section class="st-hello" :class="{ boxed: s.boxed !== false, center: s.align === 'center' }">
    <h2>{{ title }}</h2>
    <p v-if="body">{{ body }}</p>
  </section>
</template>

<style scoped>
.st-hello { max-width: calc(var(--hm-page-w) + 32px); margin: 12px auto 0; padding: 4px 16px; }
.st-hello.boxed { background: var(--hm-surface); border: 1px solid var(--hm-line); border-radius: var(--hm-radius); padding: 14px 16px; margin-inline: max(16px, calc((100% - var(--hm-page-w)) / 2)); }
.st-hello.center { text-align: center; }
.st-hello h2 { font-size: 16px; margin: 0 0 4px; overflow-wrap: anywhere; }
.st-hello p { margin: 0; color: var(--hm-muted); white-space: pre-line; overflow-wrap: anywhere; }
</style>
