<script setup lang="ts">
// A parcel forwarder's page (the classic template only): its lines, rules
// and real times, joining and forecasting parcels (docs/PARCEL_DESIGN.md §4.2).
import { computed, defineAsyncComponent } from 'vue'
import { sn } from '../../../i18n'
import { useShell } from '../shell'

const ParcelHome = defineAsyncComponent(() => import('../../../views/parcel/ParcelHome.vue'))
defineEmits<{ reviews: [] }>()
const sh = useShell()
const p = sh.parcel
const name = computed(() => sn(sh.store.value.branch))
</script>

<template>
  <ParcelHome v-if="p.info || p.failed" :slug="sh.slug" :info="p.info" :chat="`/chat/${sh.store.value.branch.slug}`" :store-name="name" join @reviews="$emit('reviews')" />
</template>
