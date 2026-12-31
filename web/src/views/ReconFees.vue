<script setup lang="ts">
// The takings page's 平台服务费 section (docs/PLATFORM_FEE_DESIGN.md §4.6,
// FW11): what was booked at this store in the period and what the merchant
// owes now. It is owed to the platform and no part of the takings above.
// Shown to those who see the bills, once there is something to show.
import { computed, ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { type FeePeriod } from '../fees'
import { money, t } from '../i18n'
import '../fees'

const props = defineProps<{ bid: number; from: string; to: string }>()
const p = ref<FeePeriod | null>(null)
const turn = latest()
watch(() => [props.bid, props.from, props.to], async () => {
  // other days or another store: the numbers before are not theirs, on their
  // way or when the days are none (review d70f746 F18-25)
  const mine = turn.next()
  p.value = null
  if (!props.from || !props.to || props.from > props.to) return
  try {
    const r = await get<FeePeriod>(`/merchant/branches/${props.bid}/fees/period?from=${props.from}&to=${props.to}`)
    if (mine()) p.value = r
  } catch {
    if (mine()) p.value = null // the takings stand without it
  }
}, { immediate: true })
const show = computed(() => !!p.value && (p.value.orders > 0 || p.value.returns > 0 || p.value.adjusts > 0 || p.value.due !== 0))
const m = (v: number) => (v < 0 ? '−' : '') + money(Math.abs(v), p.value?.currency)
</script>

<template>
  <div v-if="show && p" class="ox-panel stack" data-testid="rc-fees">
    <div class="ox-panel-h"><h2>{{ t('fw.rc.title') }}</h2><span class="muted small">{{ t('fw.rc.hint') }}</span><span class="grow"></span>
      <router-link class="btn small" to="/merchant/fees">{{ t('fw.rc.open') }}</router-link></div>
    <table class="data">
      <tbody>
        <tr><td>{{ t('fw.rc.charged', { n: p.orders }) }}</td><td class="r" data-testid="rc-fees-charged">{{ m(p.charged) }}</td></tr>
        <tr v-if="p.returns"><td>{{ t('fw.rc.returned', { n: p.returns }) }}</td><td class="r" data-testid="rc-fees-returned">{{ m(-p.returned) }}</td></tr>
        <tr v-if="p.adjusts"><td>{{ t('fw.rc.adjusted', { n: p.adjusts }) }}</td><td class="r" data-testid="rc-fees-adjusted">{{ m(p.adjusted) }}</td></tr>
        <tr class="sum"><td>{{ t('fw.rc.net') }}</td><td class="r" data-testid="rc-fees-net"><b>{{ m(p.net) }}</b></td></tr>
        <tr><td>{{ p.stores > 1 ? t('fw.rc.due_chain', { n: p.stores }) : t('fw.rc.due') }}</td><td class="r" data-testid="rc-fees-due">{{ m(p.due) }}</td></tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
</style>
