<script setup lang="ts">
// The head office's option templates (docs/CHAIN_DESIGN.md §7.6): specs,
// things to add and flavours written once, put on the head office's goods and
// handed down with them. The store's template page serves (OptionTemplates.vue
// with base /hq/:mid); a store's copy is locked there but for sold out.
import { computed, onMounted, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import type { HQItemsView } from '../../hqItems'
import type { Category } from '../../types'
import OptionTemplates from '../OptionTemplates.vue'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.items') && !session.user?.is_platform_admin)
const view = ref<HQItemsView | null>(null)
const error = ref('')
async function load() {
  error.value = ''
  try { view.value = await get<HQItemsView>(`${base.value}/items`) } catch (e) { error.value = hqErr(e) }
}
onMounted(load)
// the goods by category, as the template page lists items to put it on
const cats = computed(() => (view.value?.categories ?? []).map(c => ({ id: c.id, name: c.name, name_en: c.name_en, sort: c.sort,
  items: (view.value?.items ?? []).filter(i => i.category_id === c.id) })) as unknown as Category[])
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-templates">
    <div class="ox-head">
      <div><h1>{{ t('ls.nav.templates') }}</h1><p class="ox-sub">{{ t('ls.ot.sub') }}</p></div>
      <div class="ox-acts"><router-link class="btn" to="/hq/items">{{ t('ls.nav.items') }} ›</router-link></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <OptionTemplates v-if="view" :base="base" :cats="cats" :can-edit="may" :cur="view.currency" @changed="load" />
  </div>
  </div>
</template>
