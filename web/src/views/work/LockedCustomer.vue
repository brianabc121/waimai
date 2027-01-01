<script setup lang="ts">
// The customer's card of an order whose ticket the rider has not checked
// yet (docs/RIDER_VERIFY_DESIGN.md §3, mockup 3): the server sent none of
// it, so there is nothing behind the grey bars. The delivery area, about how
// far and by when is what there is; the ways to reach the customer are grey.
// offline: the digits were typed without signal and the server not told yet.
import { t } from '../../i18n'
import type { Order } from '../../types'
import ZoneTag from '../ZoneTag.vue'
import LockIcon from './LockIcon.vue'
import '../../handoffWords'

defineProps<{ o: Order; about: string; offline?: boolean }>()
</script>

<template>
  <div class="card stack lc" data-testid="rider-locked-card">
    <div class="row between"><b>{{ t('hc.lock_t') }}</b><span class="tag warn lc-tag"><LockIcon /> {{ t('hc.lock_tag') }}</span></div>
    <div v-if="offline" class="small">{{ t('hc.lock_off') }}</div>
    <div v-else class="lc-bars" aria-hidden="true"><i style="width:26%"></i><i style="width:40%"></i><i style="width:74%"></i></div>
    <div><ZoneTag v-if="o.zone_name" :name="o.zone_name" :color="o.zone_color" /> {{ about }}</div>
    <div class="row">
      <button type="button" class="btn grow" disabled>{{ t('navigate') }}</button>
      <button type="button" class="btn grow" disabled>{{ t('call') }}</button>
      <button type="button" class="btn grow" disabled>{{ t('sb.r.text') }}</button>
    </div>
  </div>
</template>

<style scoped>
.lc { border-color: #f0c27a; background: #fffdf7; }
.lc-tag { display: inline-flex; gap: 4px; align-items: center; }
.lc-bars { display: flex; flex-wrap: wrap; gap: 10px 12px; }
.lc-bars i { height: 12px; border-radius: 6px; background: #e7dfd4; }
</style>
