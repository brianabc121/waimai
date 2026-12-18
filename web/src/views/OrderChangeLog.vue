<script setup lang="ts">
// An order's change log (docs/ORDER_EDIT_DESIGN.md §5.4, mockup 02): its
// changes of details with before and after, why, who was told and when the
// rider saw it, and the steps the order's audit log has, newest first.
import { ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { money, t, whenText } from '../i18n'
import { fieldName } from '../orderFields'
import { actionText, valueText } from '../orderEdit'
import '../cashChange'
import '../handoffWords'
import type { OrderLogEntry } from '../types'

const props = defineProps<{ orderId: number; version?: number; count?: number; timezone?: string; currency?: string }>()
const open = ref(false)
const rows = ref<OrderLogEntry[] | null>(null)
const error = ref('')

async function toggle() {
  open.value = !open.value
  if (open.value) await load()
}
// an open log follows the order as it changes
watch(() => [props.orderId, props.version], () => { if (open.value) void load() })
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = await get<{ changes: OrderLogEntry[] }>(`/merchant/orders/${props.orderId}/changes`)
    if (mine()) rows.value = r.changes
  } catch (e) {
    if (mine()) error.value = (e as Error).message
  }
}
defineExpose({ show: () => { if (!open.value) void toggle() } })

// a ticket checked before the delivery left (docs/HANDOFF_CHECK_DESIGN.md §8): what was typed, whose bag it was
function checkLine(e: OrderLogEntry): string {
  const d = e.detail ?? {}
  return [t('hc.l.typed', { d: String(d.typed ?? '') }),
    e.action === 'handoff.check_wrong' ? t(d.matched ? 'hc.l.matched' : 'hc.l.nobody') : '',
    d.tripped ? t('hc.l.tripped') : '', d.offline ? t('hc.l.offline') : ''].filter(Boolean).join(' · ')
}

function who(e: OrderLogEntry): string {
  if (e.by_type === 'staff' || e.by_type === 'admin') return e.by
  return [t('oe.l.by.' + e.by_type), e.by].filter(Boolean).join(' ')
}
const when = (at: string | null) => at ? whenText(at, props.timezone) : ''
const cash = (v: number) => money(v, props.currency)
</script>

<template>
  <div class="stack ocl" data-testid="change-log">
    <button class="btn small" style="align-self:flex-start" data-testid="change-log-btn" @click="toggle">{{ count ? t('oe.log_n', { n: count }) : t('oe.log') }}</button>
    <template v-if="open">
      <div v-if="error" class="banner bad small">{{ error }}</div>
      <div v-else-if="rows && !rows.length" class="small muted">{{ t('oe.l.empty') }}</div>
      <div v-for="(e, i) in rows ?? []" :key="i" class="ocl-row small" :class="{ chg: !!e.change }" :data-action="e.action" data-testid="change-row">
        <div class="row between wrap"><b>{{ actionText(e.action) }}<template v-if="e.rider"> · {{ e.rider }}</template></b>
          <span class="muted">{{ when(e.at) }}<template v-if="who(e)"> · {{ who(e) }}</template></span></div>
        <template v-if="e.change">
          <!-- a discount after the rider set off (docs/CASH_CHANGE_DESIGN.md §4.3) -->
          <template v-if="e.change.amount">
            <div data-testid="change-amount">{{ t('lq.l.collect', { from: cash(e.change.amount.collect_from), to: cash(e.change.amount.collect_to) }) }}</div>
            <div>{{ t('lq.l.total', { from: cash(e.change.amount.total_from), to: cash(e.change.amount.total_to) }) }}</div>
          </template>
          <div v-for="d in e.change.fields.filter(x => x.field !== 'amount')" :key="d.field" data-testid="change-diff">{{ fieldName(d.field) }}:
            <s class="muted">{{ valueText(d.field, d.from, timezone) }}</s> → <b>{{ valueText(d.field, d.to, timezone) }}</b></div>
          <div v-if="e.change.zone_from || e.change.zone_to" data-testid="change-zone">{{ t('oe.m.zone') }}:
            <s class="muted">{{ e.change.zone_from || t('oe.m.outside') }}</s> → <b>{{ e.change.zone_to || t('oe.m.outside') }}</b></div>
          <div v-if="e.change.money" data-testid="change-money">{{ t('oe.l.money', { fee_from: cash(e.change.money.fee_from), fee_to: cash(e.change.money.fee_to),
            from: cash(e.change.money.total_from), to: cash(e.change.money.total_to) }) }}<template v-if="e.change.money.fee_typed">{{ t('oe.l.typed') }}</template></div>
          <div class="muted">{{ t('oe.l.why', { s: t('oe.r.' + e.change.reason) + (e.change.reason_note ? ' · ' + e.change.reason_note : '') }) }}
            <template v-if="e.change.told_customer"> · {{ t('oe.l.told') }}</template>
            <template v-if="e.change.rider"> · {{ t('oe.l.rider', { name: e.change.rider }) }}
              <span :style="{ color: e.change.rider_seen_at ? 'var(--ok)' : 'var(--bad)' }" data-testid="change-rider-seen">{{ e.change.rider_seen_at ? t('oe.l.rider_seen', { time: when(e.change.rider_seen_at) }) : t('oe.l.rider_unseen') }}</span></template></div>
        </template>
        <div v-else-if="e.action === 'order.change_rejected' && e.detail" class="muted" data-testid="change-row-why">{{ t('oe.l.why', { s: e.detail.reason === 'other' ? String(e.detail.note ?? '') : t('oe.rq.r.' + e.detail.reason) }) }}</div>
        <div v-else-if="e.action === 'order.change_expired' && e.detail" class="muted" data-testid="change-row-why">{{ t('oe.l.why', { s: t('oe.l.end.' + e.detail.why) }) }}</div>
        <div v-else-if="e.action.startsWith('handoff.check') && e.detail" class="muted" data-testid="change-row-check">{{ checkLine(e) }}</div>
        <div v-else-if="actionText(e.action) === t('oe.a.other')" class="muted">{{ e.action }}</div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.ocl-row { border-inline-start: 3px solid var(--line); padding: 4px 0 4px 10px; }
.ocl-row.chg { border-inline-start-color: #e5b93c; background: #fffbeb; }
</style>
