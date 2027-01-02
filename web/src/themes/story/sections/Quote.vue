<script setup lang="ts">
// A customer's words the owner picked (block "quote", up to three): what
// they said and who said it. Nothing until the owner writes it. No stars:
// the words are the owner's own typing, not a rating anyone gave on the
// platform (review 21f1e0c F15-18).
import { computed } from 'vue'
import { type PageSection } from '@hm/theme'

const props = defineProps<{ section: PageSection }>()
const text = computed(() => String(props.section.settings.text || ''))
const who = computed(() => String(props.section.settings.who || ''))
</script>

<template>
  <section v-if="text" class="sy-quote">
    <blockquote>
      <p>“{{ text }}”</p>
      <footer v-if="who">{{ who }}</footer>
    </blockquote>
  </section>
</template>

<style scoped>
.sy-quote { max-width: calc(var(--hm-page-w) + 40px); margin: calc(36px * var(--hm-density, 1)) auto 0; padding: 0 20px; }
.sy-quote blockquote { margin: 0; padding: 28px 24px; border-radius: var(--hm-radius); background: var(--hm-brand); color: var(--hm-on-brand); }
.sy-quote p { margin: 0; font-size: clamp(20px, 5vw, 26px); line-height: 1.6; overflow-wrap: anywhere; white-space: pre-line; }
.sy-quote footer { margin-top: 12px; font-size: 14px; opacity: .9; }
</style>
