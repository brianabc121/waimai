<script setup lang="ts">
// The desk writes down for a customer what they pay the rider with and how they want the change, after the order
// is placed (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4): cash back, all of it into their balance at the store, or the
// notes back and the rest stored. No code is asked (the money goes to the customer, none comes from them); they are
// told, and may change it back in their order. Not once the order is given to a rider: the change to carry went
// with it, and the desk takes the order back first.
import { computed, onMounted, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t } from '../i18n'
import { cashKeys, cashRule, type CashRule } from '../cash'
import { apiChangeError, changeChoices, planError, type ChangeRule, type ChangeTo } from '../change'
import type { Order } from '../types'

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ done: [o: Order]; close: [] }>()

interface StaffChange { open: boolean; due: number; cash_tender?: number; change_to: ChangeTo; rule: ChangeRule | null }
const v = ref<StaffChange | null>(null)
// what the customer said they pay with when that is no longer enough
const less = computed(() => v.value?.cash_tender && v.value.cash_tender < v.value.due ? v.value.due - v.value.cash_tender : 0)
const failed = ref(false), busy = ref(false), error = ref('')
const tender = ref(0), way = ref<ChangeTo>('cash')
const table = ref<CashRule | null>(null)
const cur = computed(() => props.order.currency)
const m = (n: number) => money(n, cur.value)

async function load() {
  failed.value = false
  try {
    const r = await get<StaffChange>(`/merchant/orders/${props.order.id}/change-to`)
    // an amount below what is due now is no answer: it is asked again
    // (it read as "paid exactly", review d70f746 F18-18)
    v.value = r; tender.value = (r.cash_tender ?? 0) >= r.due ? r.cash_tender! : 0; way.value = r.change_to
  } catch { failed.value = true; return }
  table.value = await cashRule(props.order.branch_id)
}
onMounted(load)
// not while it is being saved: the answer says whether it was
function shut() { if (!busy.value) emit('close') }

// the notes offered: the exact amount, the round amounts of the country's cash table, and what was said before
const keys = computed(() => {
  const d = v.value?.due ?? 0
  const ks = cashKeys(d, table.value)
  const was = v.value?.cash_tender
  return was && was > d && !ks.includes(was) ? [...ks, was].sort((a, b) => a - b) : ks
})
const change = computed(() => v.value && tender.value > v.value.due ? tender.value - v.value.due : 0)
const ways = computed(() => changeChoices(change.value, v.value?.rule))
const picked = computed(() => ways.value.find(c => c.to === way.value && !c.err) ?? ways.value[0] ?? null)
const same = computed(() => !!v.value && tender.value === (v.value.cash_tender ?? 0) && (picked.value?.to ?? 'cash') === v.value.change_to)

async function save() {
  if (!v.value || busy.value || !tender.value) return
  busy.value = true; error.value = ''
  try {
    emit('done', await post<Order>(`/merchant/orders/${props.order.id}/change-to`, { cash_tender: tender.value, change_to: picked.value?.to ?? 'cash' }))
  } catch (e) {
    error.value = (e instanceof ApiError && apiChangeError(e.code, e.details, cur.value)) || (e as Error).message
    // given to a rider meanwhile, or the rule changed: shown as it is now
    if (e instanceof ApiError && e.code === 'CHANGE_WAY_CLOSED') await load()
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="shut">
    <form class="sheet center" data-testid="change-way-sheet" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ t('zl.s.title') }} · {{ order.public_no }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="failed" class="banner bad row between">{{ t('zl.s.load_failed') }}<button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
        <template v-else-if="v">
          <div class="small muted" data-testid="change-way-due" :data-due="v.due">{{ t('zl.s.due', { s: m(v.due) }) }}</div>
          <div v-if="!v.open" class="banner warn small" data-testid="change-way-closed">{{ t('zl.s.closed') }}</div>
          <template v-else>
            <div v-if="less" class="banner warn small" data-testid="change-way-short" :data-short="less">{{ t('cc.says_short', { s: m(v.cash_tender!), c: m(less) }) }}</div>
            <label class="field"><span>{{ t('cc.tender_staff') }}</span>
              <select v-model.number="tender" data-testid="change-way-tender">
                <option :value="0" disabled>{{ t('zl.s.pick') }}</option>
                <option :value="v.due">{{ t('cc.exact', { s: m(v.due) }) }}</option>
                <option v-for="k in keys" :key="k" :value="k">{{ m(k) }}</option>
              </select></label>
            <div v-if="tender && !change" class="small muted" data-testid="change-way-none">{{ t('zl.s.no_change') }}</div>
            <template v-else-if="ways.length && picked">
              <div class="cw-ways" :data-change="change">
                <button v-for="c in ways" :key="c.to" type="button" class="cw-way" :class="{ on: picked.to === c.to }" :disabled="!!c.err"
                  :data-testid="'change-way-' + c.to" :data-store="c.store" :data-back="c.back" @click="way = c.to">
                  {{ c.to === 'cash' ? t('zl.cash', { s: m(change) }) : c.to === 'credit' ? t('zl.credit', { s: m(change) }) : t('zl.notes', { b: m(c.back), s: m(c.store) }) }}</button>
              </div>
              <div v-for="c in ways.filter(x => x.err)" :key="c.to" class="muted small" data-testid="change-way-why">{{ planError(c, cur) }}</div>
              <p class="small muted" style="margin:0">{{ t('zl.s.tell') }}</p>
            </template>
            <div v-else-if="change" class="small muted" data-testid="change-way-off">{{ v.rule?.why === 'customer' ? t('zl.mo.need_phone') : t('zl.s.off') }}</div>
          </template>
        </template>
        <div v-if="error" class="banner bad" role="alert">{{ error }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn" :disabled="busy" @click="shut">{{ t('cancel') }}</button>
        <button v-if="v?.open" class="btn primary" :disabled="busy || !tender || same" data-testid="change-way-save">{{ t('save') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.cw-ways { display: flex; flex-direction: column; gap: 6px; }
.cw-way { border: 1px solid var(--line); background: #fff; color: var(--ink); border-radius: 8px; padding: 9px 12px; font-size: 14px; text-align: start; cursor: pointer; }
.cw-way.on { border-color: #e8c97a; background: #fdf3d6; color: #8a5a12; font-weight: 600; }
.cw-way:disabled { opacity: .5; cursor: not-allowed; }
</style>
