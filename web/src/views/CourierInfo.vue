<script setup lang="ts">
// The outside courier written down on an order, for whoever packs it (docs/COURIER_PICKUP_DESIGN.md §4, §5.2,
// picture 02, 05): the platform and the rider as typed, large, the tracking link, when it was called and by whom,
// how long it has waited, the fee and who pays it (§14.1). Yellow when packed and the courier is not here after
// 15 minutes (Q7); nothing rings. The buttons are the page's (slot).
import { computed } from 'vue'
import { money, t } from '../i18n'
import type { CourierJob, Order } from '../types'
import { hm } from '../dispatch'
import { booked, calledMins, courierDue, courierLate, feeText, packed, packedMins } from '../courierPickup'

const props = defineProps<{ job: CourierJob; order: Order; now: number; tz?: string; due?: boolean }>()

const late = computed(() => courierLate(props.order, props.job, props.now))
const meta = computed(() => {
  const j = props.job, o = props.order, n = props.now
  if (!booked(j)) return [j.handed_at ? t('dsp.cr.handed_at', { time: hm(j.handed_at, props.tz) }) : '', j.booked_by ? t('dsp.cr.booked_by', { name: j.booked_by }) : '']
  return [t('dsp.cr.booked_at', { time: hm(j.created_at, props.tz) }), j.booked_by ? t('dsp.cr.booked_by', { name: j.booked_by }) : '',
    packed(o) && o.packed_at ? t('dsp.cr.packed_wait', { n: packedMins(o, n) }) : t('dsp.cr.cooking'), t('dsp.cr.waited', { n: calledMins(j, n) })]
})
const fee = computed(() => feeText(props.job))
const due = computed(() => props.due && booked(props.job) ? courierDue(props.order) : 0)
</script>

<template>
  <div class="cri" :class="{ late, on: !booked(job) }" data-testid="courier-info" :data-status="job.status" :data-late="late || undefined">
    <div class="cri-h">
      <span class="cri-tag">{{ t('dsp.cr.tag') }}</span>
      <b class="cri-who" data-testid="courier-who">{{ job.service }}<template v-if="job.rider"> · {{ job.rider }}</template></b>
      <a v-if="job.track_url" class="cri-lnk" :href="job.track_url" target="_blank" rel="noopener noreferrer">{{ t('dsp.cr.track_link') }} ↗</a>
    </div>
    <div v-if="!job.rider" class="cri-none">{{ t('dsp.cr.no_rider') }}</div>
    <div class="cri-m">{{ meta.filter(Boolean).join(' · ') }}<template v-if="fee"> · <span data-testid="courier-fee">{{ fee }}</span></template><template
        v-if="due"> · <b class="cri-due" data-testid="courier-due">{{ t('dsp.cr.pay_first', { s: money(due, order.currency) }) }}</b></template></div>
    <div v-if="$slots.default" class="cri-a"><slot /></div>
  </div>
</template>

<style scoped>
.cri { border-inline-start: 3px solid #2f6fb0; background: #eaf2fb; border-radius: 8px; padding: 6px 9px; display: grid; gap: 3px; font-size: 13px; }
.cri.on { background: #f1f5fa; }
.cri.late { border-color: #c98a00; background: #fff4d6; }
.cri-h { display: flex; gap: 6px; align-items: baseline; flex-wrap: wrap; }
.cri-tag { font-size: 11px; font-weight: 800; color: #fff; background: #2f6fb0; border-radius: 5px; padding: 0 5px; }
.cri.late .cri-tag { background: #c98a00; }
.cri-who { font-size: 14.5px; overflow-wrap: anywhere; }
.cri-lnk { font-size: 12.5px; color: #2f5f8a; white-space: nowrap; }
.cri-none { color: #7a5200; font-size: 12.5px; }
.cri-m { color: var(--muted); font-size: 12px; }
.cri-due { color: #7a5200; }
.cri-a { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 2px; }
</style>
