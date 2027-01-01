<script setup lang="ts">
// 我的集运 (docs/PARCEL_DESIGN.md §4.3): the forwarders the customer joined,
// each with their mark and how many parcels are on the way, in stock and
// shipping; one opens its page (the address, the parcels, packing).
import { ref, watch } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { onOwnSite } from '../../site'
import MeIntro from '../me/MeIntro.vue'
import MePage from '../me/MePage.vue'
import { describe, me } from '../me/me'
import type { ParcelStoreBrief } from '../../parcel'
import './parcelMarket'

const stores = ref<ParcelStoreBrief[] | null>(null), error = ref('')
watch(() => me.profile?.id, async id => {
  if (!id) return
  try { stores.value = (await get<{ stores: ParcelStoreBrief[] }>('/me/parcel-stores')).stores } catch (e) { error.value = describe(e) }
}, { immediate: true })
// the forwarders compared are the platform's page, not on a store's own site (platformPaths.ts)
const ship = onOwnSite('/ship')
const n = (s: ParcelStoreBrief, k: string) => s.counts?.[k] ?? 0
</script>

<template>
  <MePage :title="t('jy.c.mine')" layout="two">
    <MeIntro :title="t('jy.c.mine')" :sub="t('jy.c.mine_sub')" icon="M3.5 7.5 12 3l8.5 4.5v9L12 21l-8.5-4.5zM3.5 7.5 12 12l8.5-4.5M12 12v9" />
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="stores && !stores.length" class="card empty" data-testid="parcel-stores-empty">{{ t('jy.c.no_store') }}
      <div v-if="ship"><router-link to="/ship" class="me-go" data-testid="parcel-find">{{ t('jy.c.find') }} ›</router-link></div></div>
    <router-link v-for="s in stores ?? []" :key="s.slug" :to="`/me/parcels/${s.slug}`" class="card stack cell ps" data-testid="parcel-store" :data-slug="s.slug">
      <div class="row between"><b>{{ s.name }}</b><span class="mark">{{ s.mark }}</span></div>
      <div class="small muted">{{ t('jy.c.counts', { f: n(s, 'forecast'), s: n(s, 'stored') + n(s, 'problem'), t: s.shipments }) }}</div>
    </router-link>
    <router-link v-if="ship && stores?.length" to="/ship" class="card cell ps ship" data-testid="parcel-ship">📦 {{ t('jy.sh.title') }} ›</router-link>
  </MePage>
</template>

<style scoped>
.ps { color: var(--ink); text-decoration: none; }
.ship { color: var(--red); font-weight: 600; }
.mark { font-family: ui-monospace, Menlo, monospace; font-weight: 700; color: var(--red); letter-spacing: .5px; }
</style>
