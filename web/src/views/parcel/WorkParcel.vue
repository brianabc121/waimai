<script setup lang="ts">
// The parcel pages on the staff workbench (docs/PARCEL_DESIGN.md §5.9, effect
// picture 10): someone who holds the warehouse post (in China: intake,
// packing, loading batches) or the pickup point post (here: arrivals and
// handing over) opens the same pages as the back office, under a bar that
// goes back to the workbench and switches between their pages.
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { can, currentRole } from '../../session'
import ParcelDeskView from './ParcelDeskView.vue'
import ParcelOrdersView from './ParcelOrdersView.vue'
import ParcelBatchesView from './ParcelBatchesView.vue'
import ParcelArrivalsView from './ParcelArrivalsView.vue'
import '../../parcel'
import '../../officeNav' // the names of its tabs, as in the desk's menu (jy.n.*)

const props = defineProps<{ page: 'desk' | 'pack' | 'batches' | 'arrivals' }>()
const router = useRouter()
const pages = computed(() => [
  ...(can('parcel.inbound', 'warehouse') ? ['desk'] : []), ...(can('parcel.pack', 'warehouse') ? ['pack'] : []),
  ...(can('parcel.batch', 'warehouse') ? ['batches'] : []), ...(can('parcel.pickup', 'pickup_point') ? ['arrivals'] : []),
])
const name = { desk: 'jy.n.desk', pack: 'jy.n.pack', batches: 'jy.n.batches', arrivals: 'jy.n.arrivals' }
</script>

<template>
  <div class="wp" data-testid="work-parcel">
    <header class="wp-bar">
      <button class="btn link back" data-testid="wp-back" @click="router.push('/work')">‹ {{ t('my_workbench') }}</button>
      <b>{{ currentRole()?.branch_name }}</b>
    </header>
    <nav class="ox-tabs wp-tabs">
      <router-link v-for="p in pages" :key="p" :to="`/work/parcel/${p}`" :class="{ on: p === props.page }" :data-page="p">{{ t(name[p as keyof typeof name]) }}</router-link>
    </nav>
    <ParcelDeskView v-if="props.page === 'desk'" />
    <ParcelOrdersView v-else-if="props.page === 'pack'" pack />
    <ParcelBatchesView v-else-if="props.page === 'batches'" />
    <ParcelArrivalsView v-else />
  </div>
</template>

<style scoped>
.wp { min-height: 100vh; background: var(--bg, #f7f2ea); }
.wp-bar { display: flex; align-items: center; gap: 10px; padding: 10px 14px; background: var(--brand); color: #fff; }
.wp-bar .back { color: #fff; }
.wp-tabs { background: #fff; padding: 0 8px; }
</style>
