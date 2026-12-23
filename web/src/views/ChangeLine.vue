<script setup lang="ts">
// The change of the note a customer said they pay a delivery with, on their own order page
// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.3): how it will be given (back in cash, into their balance at the store, or
// the notes back and the rest stored), with another way to choose until the order is given to a rider; once
// delivered, what the rider wrote down they handed over and what went into the balance.
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t } from '../i18n'
import { apiChangeError, changeChoices, planError, type ChangeTo } from '../change'
import type { Order } from '../types'

const props = defineProps<{ order: Order; token: string }>()
const emit = defineEmits<{ update: [o: Order] }>()

const cur = computed(() => props.order.currency)
const m = (v: number) => money(v, cur.value)
const tc = computed(() => props.order.tender_change ?? null)
const way = computed(() => props.order.change_to ?? 'cash')
// what the note they said leaves over what is taken at the door
const change = computed(() => {
  const o = props.order
  if (o.payment_status !== 'unpaid' || !o.cash_tender) return 0
  return Math.max(0, o.cash_tender - (o.cash_due ?? o.due ?? o.totals.total))
})
const line = computed(() => {
  const o = props.order, c = tc.value
  if (c?.done) {
    if (c.given == null) return ''
    const a = { g: m(c.given), b: m(c.back), s: m(c.store) }
    return c.store > 0 ? t(c.back > 0 ? 'zl.o.done_back' : 'zl.o.done', a) : way.value !== 'cash' && c.back > 0 ? t('zl.o.done_none', a) : ''
  }
  if (!change.value || !o.cash_tender) return ''
  const g = m(o.cash_tender)
  if (c && !c.why && c.store > 0) return c.back > 0 ? t('zl.o.notes', { g, b: m(c.back), s: m(c.store) }) : t('zl.o.credit', { g, s: m(c.store) })
  // back in cash: said only where there was something to choose
  return c || o.change_open ? t('zl.o.cash', { g, s: m(change.value) }) : ''
})
const cannot = computed(() => !tc.value?.done && !!tc.value?.why && change.value > 0 ? t('zl.o.cannot', { s: m(change.value) }) : '')
const stored = computed(() => !!tc.value?.done && tc.value.store > 0)

// choosing another way: until the order is with a rider
const choices = computed(() => changeChoices(change.value, props.order.change_open))
const open = ref(false)
const busy = ref(false)
const error = ref('')
const saved = ref(false)
async function pick(to: ChangeTo) {
  if (busy.value || to === way.value) { open.value = false; return }
  busy.value = true; error.value = ''; saved.value = false
  try {
    emit('update', await post<Order>(`/customer/orders/${props.token}/change-to`, { change_to: to }))
    open.value = false; saved.value = true
  } catch (e) {
    error.value = (e instanceof ApiError && apiChangeError(e.code, e.details, cur.value)) || (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <div v-if="line" class="zl-line" data-testid="od-change">
    <dt>{{ t('zl.o.label') }}</dt>
    <dd>
      <span data-testid="od-change-line" :data-store="tc?.store ?? 0">{{ line }}</span>
      <small v-if="cannot" class="zl-warn" data-testid="od-change-cannot">{{ cannot }}</small>
      <router-link v-if="stored" class="zl-link" :to="`/me/store-credit/${order.branch_id}`" data-testid="od-change-balance">{{ t('zl.o.see') }} ›</router-link>
      <button v-if="choices.length > 1 && !open" type="button" class="zl-link" data-testid="od-change-edit" @click="open = true; saved = false">{{ t('zl.o.edit') }}</button>
      <small v-if="saved" class="zl-ok" data-testid="od-change-saved">{{ t('zl.o.saved') }}</small>
      <div v-if="open" class="zl-ways" data-testid="od-change-ways">
        <button v-for="c in choices" :key="c.to" type="button" :class="{ on: way === c.to }" :disabled="busy || !!c.err" :data-way="c.to" @click="pick(c.to)">
          <template v-if="c.to === 'cash'">{{ t('zl.cash', { s: m(c.back) }) }}</template>
          <template v-else-if="c.err">{{ t('zl.credit', { s: m(change) }) }} · {{ planError(c, cur) }}</template>
          <template v-else-if="c.to === 'credit'">{{ t('zl.credit', { s: m(c.store) }) }}</template>
          <template v-else>{{ t('zl.notes', { b: m(c.back), s: m(c.store) }) }}</template>
        </button>
      </div>
      <small v-if="error" class="zl-warn" data-testid="od-change-error">{{ error }}</small>
    </dd>
  </div>
</template>

<style scoped>
dt { color: var(--ink); flex: none; }
dd { margin: 0; min-width: 0; text-align: end; overflow-wrap: anywhere; display: flex; flex-direction: column; align-items: flex-end; gap: 4px; }
.zl-warn { color: var(--red, #b23a2b); }
.zl-ok { color: #1d7a46; }
.zl-link { font: inherit; font-size: 13px; color: var(--red, #8b1a1a); background: none; border: 0; padding: 0; cursor: pointer; text-decoration: none; }
.zl-ways { display: flex; flex-direction: column; gap: 6px; align-self: stretch; }
.zl-ways button { font: inherit; font-size: 13px; text-align: left; padding: 8px 10px; border: 1px solid #e3d6c6; border-radius: 10px; background: #fff; color: inherit; cursor: pointer; }
.zl-ways button.on { border-color: var(--red, #8b1a1a); background: #fdf3ee; }
.zl-ways button:disabled { opacity: .6; cursor: default; }
</style>
