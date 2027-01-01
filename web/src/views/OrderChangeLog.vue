<script setup lang="ts">
// An order's change log (docs/ORDER_EDIT_DESIGN.md §5.4), the second tab of
// the details popup (docs/ORDER_EDIT_POPUP_DESIGN.md §2.3): its changes of
// details with before and after, why, who was told and when the rider saw
// it, and the steps the order's audit log has, newest first on a line.
// "Only the changes" leaves the yellow ones.
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { money, t, whenText } from '../i18n'
import { fieldName, MONEY_FIELDS } from '../orderFields'
import { actionText, valueText } from '../orderEdit'
import '../cashChange'
import '../handoffWords'
import '../cash'
import '../change'
import '../orders'
import '../dispatch'
import MoneyLog from './MoneyLog.vue'
import { foodText, kindText } from '../riderSwap'
import type { OrderLogEntry } from '../types'

const props = defineProps<{ orderId: number; version?: number; timezone?: string; currency?: string; only?: boolean
  // the order's amounts as a third view (订单记录)
  amounts?: boolean }>()
const rows = ref<OrderLogEntry[] | null>(null)
const error = ref('')
const onlyChanges = ref(!!props.only)
const byMoney = ref(false)

onMounted(() => { void load() })
// the log follows the order as it changes
watch(() => [props.orderId, props.version], () => { void load() })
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
const changes = computed(() => (rows.value ?? []).filter(e => !!e.change))
const shown = computed(() => onlyChanges.value ? changes.value : rows.value ?? [])

// a ticket checked before the delivery left (docs/HANDOFF_CHECK_DESIGN.md §8): what was typed, whose bag it was
function checkLine(e: OrderLogEntry): string {
  const d = e.detail ?? {}
  return [t('hc.l.typed', { d: String(d.typed ?? '') }),
    e.action === 'handoff.check_wrong' ? t(d.matched ? 'hc.l.matched' : 'hc.l.nobody') : '',
    d.tripped ? t('hc.l.tripped') : '', d.offline ? t('hc.l.offline') : ''].filter(Boolean).join(' · ')
}

function who(e: OrderLogEntry): string {
  if (e.by_type === 'staff' || e.by_type === 'admin') return e.by
  // a kind without words of its own: the name alone, never the key of the words (F14-18)
  const key = 'oe.l.by.' + e.by_type, kind = t(key)
  return [kind === key ? '' : kind, e.by].filter(Boolean).join(' ')
}
// a failed delivery closed: the portions put back into stock (§3.3 of FAIL_WASTE_STATS_DESIGN)
const putN = (e: OrderLogEntry) => Object.values((e.detail?.back ?? {}) as Record<string, number>).reduce((s, n) => s + n, 0)
const way = (v: unknown) => t('zl.f.way.' + (v === 'credit' || v === 'notes' ? v : 'cash'))
const courierFee = (d: Record<string, unknown>) => t('dsp.cr.fee_line', { s: cash(Number(d.fee ?? 0)), by: t('dsp.cr.fee_by.' + (d.fee_by || 'store_cash')) })
// what a step was about: a change of rider on the way (docs/RIDER_SWAP_DESIGN.md §4.8), an amount, a line taken off
function swapLine(e: OrderLogEntry): string {
  const d = e.detail ?? {}
  switch (e.action) {
    case 'order.change_to': return [`${way(d.from)} → ${way(d.to)}`, d.tender != null ? `${t('cc.tender_staff')} ${cash(Number(d.tender))}` : ''].filter(Boolean).join(' · ')
    case 'order.credit_used': case 'order.refunded': case 'order.overpaid_refunded': return d.amount != null ? cash(Number(d.amount)) : ''
    case 'order.item_voided': case 'table.item_voided': return d.name ? `${d.name} ×${d.qty ?? 1}` : ''
    case 'order.bags_changed': return `${d.from} → ${d.to}`
    case 'rider.trouble': return [kindText(String(d.kind ?? '')), foodText(String(d.food ?? '')), d.place_note, d.note].filter(Boolean).join(' · ')
    case 'delivery.swap_arranged': return d.mode === 'back' ? t('jj.l.back')
      : d.mode === 'remake' ? [t('jj.s.mode.remake'), t('jj.w.old.' + (d.old === 'toss' ? 'toss' : 'bring')), d.waste ? t('jj.l.waste', { no: String(d.waste) }) : '',
        d.told ? t('jj.l.told') : ''].filter(Boolean).join(' · ')
      : [t('jj.s.mode.meet'), d.float_with ? t('jj.l.float_with') : d.from_store ? t('jj.l.float_store') : '', d.told ? t('jj.l.told') : ''].filter(Boolean).join(' · ')
    case 'delivery.swapped': return d.meters != null ? t('jj.l.meters', { n: Number(d.meters) }) : ''
    case 'delivery.swap_cancelled': case 'delivery.swap_missed': return d.why ? t('jj.l.why.' + d.why) : ''
    case 'cash.float_moved': case 'courier.over_refunded': return cash(Number(d.amount ?? 0))
    // which courier, and what of it was changed (docs/COURIER_PICKUP_DESIGN.md §5.2)
    case 'courier.booked': return [d.service, d.rider, courierFee(d)].filter(Boolean).join(' · ')
    case 'courier.edited': {
      const was = (d.was ?? {}) as Record<string, unknown>
      const diff = (a: unknown, b: unknown) => a === b ? '' : `${a || t('oe.empty')} → ${b || t('oe.empty')}`
      return [diff(was.service, d.service), diff(was.rider, d.rider), diff(courierFee(was), courierFee(d)), diff(was.track_url, d.track_url) && t('dsp.cr.track_link')].filter(Boolean).join(' · ')
    }
    case 'courier.handed': case 'courier.done': case 'courier.cancelled': case 'courier.failed': return [d.service, d.rider].filter(Boolean).join(' · ')
  }
  return ''
}
const when = (at: string | null) => at ? whenText(at, props.timezone) : ''
const cash = (v: number) => money(v, props.currency)
</script>

<template>
  <div class="ocl" data-testid="change-log">
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <template v-else-if="rows">
      <div class="ocl-chips" role="group">
        <button type="button" :class="{ on: !onlyChanges && !byMoney }" :aria-pressed="!onlyChanges && !byMoney" data-testid="change-log-all" @click="onlyChanges = byMoney = false">{{ t('oe.l.all', { n: rows.length }) }}</button>
        <button type="button" :class="{ on: onlyChanges && !byMoney }" :aria-pressed="onlyChanges && !byMoney" data-testid="change-log-only" @click="onlyChanges = true; byMoney = false">{{ t('oe.l.only', { n: changes.length }) }}</button>
        <button v-if="amounts" type="button" :class="{ on: byMoney }" :aria-pressed="byMoney" data-testid="change-log-money" @click="byMoney = true">{{ t('odx.money') }}</button>
      </div>
      <MoneyLog v-if="byMoney" :order-id="orderId" :version="version" :currency="currency" :timezone="timezone" />
      <div v-else-if="!shown.length" class="small muted">{{ t('oe.l.empty') }}</div>
      <ol v-else class="ocl-list">
        <li v-for="(e, i) in shown" :key="i" class="ocl-row" :class="{ chg: !!e.change }" :data-action="e.action" data-testid="change-row">
          <div class="ocl-l1"><b>{{ actionText(e.action) }}<template v-if="e.rider"> · {{ e.rider }}</template></b>
            <span class="ocl-when">{{ when(e.at) }}<template v-if="who(e)"> · {{ who(e) }}</template></span></div>
          <div v-if="e.change" class="ocl-box">
            <!-- a discount after the rider set off (docs/CASH_CHANGE_DESIGN.md §4.3) -->
            <template v-if="e.change.amount">
              <div data-testid="change-amount">{{ t('lq.l.collect', { from: cash(e.change.amount.collect_from), to: cash(e.change.amount.collect_to) }) }}</div>
              <div>{{ t('lq.l.total', { from: cash(e.change.amount.total_from), to: cash(e.change.amount.total_to) }) }}</div>
            </template>
            <div v-for="d in e.change.fields.filter(x => !MONEY_FIELDS.includes(x.field))" :key="d.field" data-testid="change-diff">{{ fieldName(d.field) }}:
              <s class="muted">{{ valueText(d.field, d.from, timezone) }}</s> → <b>{{ valueText(d.field, d.to, timezone) }}</b></div>
            <div v-if="e.change.zone_from || e.change.zone_to" data-testid="change-zone">{{ t('oe.m.zone') }}:
              <s class="muted">{{ e.change.zone_from || t('oe.m.outside') }}</s> → <b>{{ e.change.zone_to || t('oe.m.outside') }}</b></div>
            <div v-if="e.change.money" data-testid="change-money">{{ t('oe.l.money', { fee_from: cash(e.change.money.fee_from), fee_to: cash(e.change.money.fee_to),
              from: cash(e.change.money.total_from), to: cash(e.change.money.total_to) }) }}<template v-if="e.change.money.fee_typed">{{ t('oe.l.typed') }}</template></div>
            <div class="muted">{{ t('oe.l.why', { s: t('oe.r.' + e.change.reason) + (e.change.reason_note ? ' · ' + e.change.reason_note : '') }) }}
              <template v-if="e.change.told_customer"> · {{ t('oe.l.told') }}</template>
              <template v-if="e.change.rider"> · {{ t('oe.l.rider', { name: e.change.rider }) }}
                <span :style="{ color: e.change.rider_seen_at ? 'var(--ok)' : 'var(--bad)' }" data-testid="change-rider-seen">{{ e.change.rider_seen_at ? t('oe.l.rider_seen', { time: when(e.change.rider_seen_at) }) : t('oe.l.rider_unseen') }}</span></template></div>
          </div>
          <div v-else-if="e.action === 'order.change_rejected' && e.detail" class="ocl-sub" data-testid="change-row-why">{{ t('oe.l.why', { s: e.detail.reason === 'other' ? String(e.detail.note ?? '') : t('oe.rq.r.' + e.detail.reason) }) }}</div>
          <div v-else-if="e.action === 'order.change_expired' && e.detail" class="ocl-sub" data-testid="change-row-why">{{ t('oe.l.why', { s: t('oe.l.end.' + e.detail.why) }) }}</div>
          <div v-else-if="e.action.startsWith('handoff.check') && e.detail" class="ocl-sub" data-testid="change-row-check">{{ checkLine(e) }}</div>
          <div v-else-if="e.action === 'order.closed_after_failed_delivery' && e.detail && (e.detail.waste_no || putN(e))" class="ocl-sub"
            data-testid="change-row-waste">{{ [e.detail.waste_no ? t('oe.l.fail_waste', { no: String(e.detail.waste_no) }) : '',
              putN(e) ? t('oe.l.fail_put', { n: putN(e) }) : ''].filter(Boolean).join(' · ') }}</div>
          <div v-else-if="swapLine(e)" class="ocl-sub" data-testid="change-row-swap">{{ swapLine(e) }}</div>
          <div v-else-if="actionText(e.action) === t('oe.a.other')" class="ocl-sub">{{ e.action }}</div>
        </li>
      </ol>
    </template>
    <div v-else class="small muted">…</div>
  </div>
</template>

<style scoped>
.ocl { display: grid; gap: 10px; }
.ocl-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.ocl-chips button { border: 1px solid #ddd3c8; border-radius: 999px; padding: 0 11px; min-height: 28px; font: inherit; font-size: 12.5px; color: #4a3a2f; background: #fff; cursor: pointer; }
.ocl-chips button.on { border-color: var(--oe-accent, #953c27); color: var(--oe-accent, #953c27); background: #f8ebe6; font-weight: 700; }
.ocl-list { list-style: none; margin: 0; padding: 0 0 0 18px; position: relative; }
.ocl-list::before { content: ''; position: absolute; inset-inline-start: 5px; top: 8px; bottom: 8px; width: 2px; background: #ece3d8; }
.ocl-row { position: relative; padding: 5px 0 9px; font-size: 13.5px; }
.ocl-row::before { content: ''; position: absolute; inset-inline-start: -17px; top: 10px; width: 10px; height: 10px; box-sizing: border-box; border-radius: 50%;
  background: #fff; border: 2px solid #cbbcae; }
.ocl-row.chg::before { border-color: #e5b93c; background: #fff8db; }
.ocl-l1 { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; }
.ocl-l1 b { font-weight: 800; }
.ocl-when { margin-inline-start: auto; font-size: 12px; color: #7a6c62; white-space: nowrap; }
.ocl-box { margin-top: 5px; display: grid; gap: 3px; padding: 7px 10px; font-size: 12.5px; background: #fffbeb; border: 1px solid #f3e0a6; border-radius: 9px; }
.ocl-sub { margin-top: 1px; font-size: 12px; color: #7a6c62; }
</style>
