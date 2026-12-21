<script setup lang="ts">
// What the store knows of a delivery that failed (docs/DELIVERY_FAIL_DESIGN.md
// §4.3, mockup 03): why and who said so, how long ago, the rider's wait at the
// door and calls, the door photo, what the customer asked since, and the
// customer's failed deliveries before; or the outside courier that brought it
// back (§4.5). The dispatch desk's yellow card and the order's details show
// the same.
import { computed } from 'vue'
import { money, t } from '../i18n'
import { hm } from '../dispatch'
import { codeText, minutesSince, photoTaken, waitedMinutes } from '../deliveryFail'
import FailRecordTag from './FailRecordTag.vue'
import type { Order } from '../types'

const props = defineProps<{ o: Order; now: number }>()
const d = computed(() => props.o.delivery)
// an outside courier that brought it back (§4.5): which, why, who of the staff noted it, its fee
const cf = computed(() => d.value ? undefined : props.o.courier_fail)
const cfWhy = computed(() => cf.value ? codeText(cf.value.code, cf.value.reason ?? '') : '')
const cfWords = computed(() => cf.value && cf.value.code !== 'other' && cf.value.reason ? cf.value.reason : '')
const why = computed(() => codeText(d.value?.fail_code, d.value?.fail_reason ?? '') || d.value?.fail_reason || '')
// the rider's own words, said after the reason when there is a reason too
const words = computed(() => d.value?.fail_code && d.value.fail_code !== 'other' && d.value.fail_reason && d.value.fail_reason !== why.value ? d.value.fail_reason : '')
// a member of staff who reported it for the rider (StaffFail, the finish dialog)
const byStaff = computed(() => !!d.value?.failed_by && d.value.failed_by !== d.value.rider_name)
const asked = computed(() => props.o.redeliver_asked_at ? hm(props.o.redeliver_asked_at, props.o.timezone) : '')
const changeAsked = computed(() => props.o.change_request?.status === 'pending')
// a minute or more at the door; a refusal right after the wait began shows none
const waited = computed(() => waitedMinutes(d.value))
</script>

<template>
  <div v-if="d" class="fi small" data-testid="fail-info" :data-code="d.fail_code">
    <div class="fi-line"><b class="fi-why">{{ why }}</b><template v-if="words"> · “{{ words }}”</template>
      <span v-if="d.failed_at" class="muted"> · {{ t('sb.d.failed_for', { n: minutesSince(d.failed_at, now) }) }}</span>
      <span v-if="d.failed_by || d.rider_name" class="muted"> · {{ byStaff ? t('sb.d.by_store', { name: d.failed_by ?? '' }) : t('sb.d.by', { name: d.rider_name }) }}</span></div>
    <div v-if="waited || d.calls || d.texts" class="fi-line muted" data-testid="fail-wait">
      <template v-if="waited">{{ t('sb.d.waited', { n: waited }) }}</template>
      <template v-if="waited && (d.calls || d.texts)"> · </template>
      <template v-if="d.calls || d.texts">{{ t('sb.d.contacts', { c: d.calls ?? 0, m: d.texts ?? 0 }) }}</template></div>
    <div class="fi-line">
      <a v-if="photoTaken(d)" class="fi-photo" :href="`/api/v1/merchant/orders/${o.id}/proof`" target="_blank" rel="noopener" data-testid="fail-photo" @click.stop>📷 {{ t('sb.d.photo') }}</a>
      <span v-else-if="d.photo_later" class="muted" data-testid="fail-photo-later">{{ t('sb.d.photo_later') }}</span>
      <span v-if="asked" class="tag ok" data-testid="fail-asked">{{ t('sb.d.asked', { time: asked }) }}</span>
      <span v-if="changeAsked" class="tag warn" data-testid="fail-change">{{ t('sb.d.change_asked') }}</span>
      <FailRecordTag :record="o.fail_record" :order-id="o.id" :tz="o.timezone" />
    </div>
  </div>
  <div v-else-if="cf" class="fi small" data-testid="fail-info" :data-code="cf.code" data-courier="1">
    <div class="fi-line"><b class="fi-why">{{ cfWhy }}</b><template v-if="cfWords"> · “{{ cfWords }}”</template>
      <span v-if="cf.failed_at" class="muted"> · {{ t('sb.d.failed_for', { n: minutesSince(cf.failed_at, now) }) }}</span>
      <span class="muted" data-testid="fail-courier"> · {{ cf.failed_by ? t('sb.d.courier_by', { s: cf.service ?? '', name: cf.failed_by }) : t('sb.d.courier', { s: cf.service ?? '' }) }}</span>
      <span v-if="cf.fee" class="muted"> · {{ t('sb.d.courier_fee', { s: money(cf.fee, o.currency) }) }}</span></div>
    <div class="fi-line">
      <span v-if="asked" class="tag ok" data-testid="fail-asked">{{ t('sb.d.asked', { time: asked }) }}</span>
      <span v-if="changeAsked" class="tag warn" data-testid="fail-change">{{ t('sb.d.change_asked') }}</span>
      <FailRecordTag :record="o.fail_record" :order-id="o.id" :tz="o.timezone" />
    </div>
  </div>
</template>

<style scoped>
.fi { display: grid; gap: 3px; }
.fi-line { display: flex; flex-wrap: wrap; gap: 4px 6px; align-items: center; line-height: 1.5; }
.fi-line:empty { display: none; }
.fi-why { color: #92400e; }
.fi-photo { color: inherit; text-decoration: underline; }
</style>
