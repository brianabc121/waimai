<script setup lang="ts">
// A line's chosen tags and note on the store's screens (orders, kitchen,
// packing): each template's tags under its title ("甜度：少糖"), the item
// note last and bold, its tags then the words typed
// (docs/OPTION_TEMPLATE_DESIGN.md §4.4).
import { computed } from 'vue'
import { t } from '../i18n'
import { lineTagRows } from '../notes'
import '../gifts'
import type { LineNoteTag } from '../types'

const props = defineProps<{ it: { note?: string; note_tags?: LineNoteTag[]; gift?: boolean }; inline?: boolean }>()
const rows = computed(() => lineTagRows(props.it))
</script>

<template>
  <component :is="inline ? 'span' : 'div'" v-if="rows.length || it.gift" class="note-kitchen" data-testid="line-notes">
    <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
    <template v-for="(r, i) in rows" :key="i"><br v-if="i && !inline" />
      <span v-if="!r.note" class="t">{{ r.title }}：{{ r.names.join(' ') }}</span>
      <b v-else class="nk-note">{{ r.title || t('note') }}：{{ r.names.join(' · ') }}</b></template>
  </component>
</template>
