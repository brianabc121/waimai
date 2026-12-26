<script setup lang="ts">
// The people and the stores a search of the plaza finds, over the posts it
// finds (docs/FOLLOW_DESIGN.md GS47), each with its follow button: three of
// each, and the rest when asked.
import { reactive, watch } from 'vue'
import { findAccounts, type AccountsFound } from '../../follows'
import { t } from '../../i18n'
import FollowAccounts from './FollowAccounts.vue'

const props = defineProps<{ q: string }>()
// how many it found, for the page to know the search was not for nothing
const emit = defineEmits<{ found: [n: number] }>()
const found = reactive<AccountsFound & { all: { people: boolean; stores: boolean } }>({ people: [], stores: [], all: { people: false, stores: false } })
let seq = 0
watch(() => props.q, async q => {
  const n = ++seq
  found.people = []; found.stores = []; found.all.people = found.all.stores = false
  emit('found', 0)
  if (!q) return
  try {
    const got = await findAccounts(q)
    if (n === seq) { found.people = got.people; found.stores = got.stores; emit('found', got.people.length + got.stores.length) }
  } catch { /* the posts found show without them */ }
}, { immediate: true })
const KINDS = ['people', 'stores'] as const
</script>

<template>
  <div v-if="found.people.length || found.stores.length" class="ffd" data-testid="plaza-accounts">
    <template v-for="k in KINDS" :key="k">
      <section v-if="found[k].length" :data-kind="k">
        <h3>{{ t('fo.sr.' + k) }}</h3>
        <FollowAccounts :rows="found.all[k] ? found[k] : found[k].slice(0, 3)" source="search" />
        <button v-if="!found.all[k] && found[k].length > 3" type="button" class="more" data-testid="plaza-accounts-more" @click="found.all[k] = true">{{ t('fo.sr.more', { n: found[k].length }) }}</button>
      </section>
    </template>
  </div>
</template>

<style scoped>
.ffd { display: grid; gap: 10px; margin: 0 0 12px; }
@media (min-width: 900px) { .ffd { grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; } }
section { background: var(--paper, #fffaf2); border: 1px solid var(--line, #efe6d8); border-radius: 14px; padding: 10px 14px 4px; }
h3 { margin: 0; font-size: 13px; font-weight: 700; color: var(--muted, #8a7a6a); }
.more { display: block; width: 100%; border: 0; border-top: 1px solid var(--line, #efe6d8); background: none; color: var(--red, #a02c20); font: inherit; font-size: 13px; padding: 9px 0; cursor: pointer; }
</style>
