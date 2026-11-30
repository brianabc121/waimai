<script setup lang="ts">
// The way into a brand's customer group (docs/CUSTOMER_GROUP_DESIGN.md
// §7.1, mockup 01): a line on the store's page under its coupons, or a small
// card on an order's page that can be put away. Nothing shows when the
// brand has no group, or groups are closed where the store is.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { storeGroupEntry, type GroupEntry } from '../../groups'

const props = defineProps<{ slug: string; brand?: number; kind?: 'line' | 'order' }>()
const g = ref<GroupEntry | null>(null)
const away = ref(false)
const awayKey = computed(() => 'grp-card-x:' + props.slug)
watch(() => [props.slug, props.brand], async () => {
  g.value = null
  if (!props.slug) return
  try { away.value = props.kind === 'order' && localStorage.getItem(awayKey.value) === '1' } catch { away.value = false }
  if (away.value) return
  g.value = (await storeGroupEntry(props.slug, props.brand ?? 0).catch(() => ({ group: null }))).group
}, { immediate: true })
const to = computed(() => g.value?.mine ? `/groups/${g.value.mine}` : `/g/${g.value?.code}?from=${props.kind === 'order' ? 'order' : 'store'}`)
function putAway() {
  away.value = true
  try { localStorage.setItem(awayKey.value, '1') } catch { /* private window */ }
}
</script>

<template>
  <router-link v-if="g && kind !== 'order'" :to="to" class="grp-entry" data-testid="group-entry" :data-mine="!!g.mine || null">
    <span class="grp-entry-tag">{{ t('grp.title') }}</span>
    <span class="grow">{{ g.name }}<template v-if="g.members"> · {{ t('grp.entry_members', { n: g.members }) }}</template></span>
    <span class="more">{{ g.mine ? t('grp.entry_open') : t('grp.entry_join') }} <span class="rtl-flip">›</span></span>
  </router-link>
  <div v-else-if="g && !away && !g.mine" class="grp-ocard" data-testid="group-order-card">
    <span class="grp-ocard-ic">{{ t('grp.mark') }}</span>
    <router-link :to="to" class="grow"><b>{{ t('grp.order_card', { name: g.name }) }}</b><small v-if="g.members">{{ t('grp.entry_members', { n: g.members }) }}</small></router-link>
    <router-link :to="to" class="btn small">{{ t('grp.entry_join') }}</router-link>
    <button type="button" class="grp-ocard-x" :aria-label="t('grp.order_card_x')" :title="t('grp.order_card_x')" data-testid="group-order-card-x" @click="putAway">×</button>
  </div>
</template>

<style>
.grp-entry { display: flex; gap: 8px; align-items: center; margin-top: 8px; padding: 7px 10px; border-radius: 10px; background: #fff6e3; border: 1px solid #f0dcae; color: var(--ink); font-size: 13px; }
.grp-entry .grow { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.grp-entry-tag { flex: none; background: var(--red, #a02c20); color: var(--gold, #f4cf73); border-radius: 5px; padding: 1px 6px; font-size: 12px; font-weight: 600; }
.grp-entry .more { flex: none; color: var(--red, #a02c20); font-weight: 600; }
.grp-ocard { display: flex; gap: 10px; align-items: center; background: var(--paper, #fffaf2); border: 1px solid #f0dcae; border-radius: 14px; padding: 10px 12px; }
.grp-ocard .grow { min-width: 0; display: grid; gap: 2px; color: var(--ink); }
.grp-ocard b { font-size: 14px; font-weight: 600; } .grp-ocard small { color: var(--muted); font-size: 12px; }
.grp-ocard-ic { flex: none; width: 36px; height: 36px; border-radius: 10px; background: var(--red, #a02c20); color: var(--gold, #f4cf73); display: grid; place-items: center; font-weight: 700; }
.grp-ocard .btn.small { flex: none; background: #fff; color: var(--red, #a02c20); border: 1px solid var(--red, #a02c20); }
.grp-ocard-x { flex: none; border: 0; background: none; color: var(--muted); font-size: 18px; cursor: pointer; padding: 0 2px; }
</style>
