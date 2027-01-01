<script setup lang="ts">
// 找零存余额: the desk writes down for a customer what they pay the rider with and how they want the change, after the
// order is placed (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4, §14.2 item 7): all of it into their balance at the store,
// cash back, or the notes back and the rest stored. The amount is typed, no less than what the rider takes. No code
// is asked (the money goes to the customer, none comes from them); they are told, and may change it back in their
// order. Not once the order is given to a rider: the change to carry went with it, and the desk takes the order back
// first.
import { computed, nextTick, onMounted, ref } from 'vue'
import { amountMinor } from '../amountText'
import { ApiError, get, post } from '../api'
import { money, t } from '../i18n'
import { cashKeys, cashRule, type CashRule } from '../cash'
import { apiChangeError, changeChoices, planError, wayOut, type ChangeChoice, type ChangeRule, type ChangeTo } from '../change'
import { moneyShape } from '../moneyFmt'
import { can, session } from '../session'
import type { Order } from '../types'

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ done: [o: Order]; close: [] }>()

interface StaffChange { open: boolean; why?: string; due: number; cash_tender?: number; change_to: ChangeTo; rule: ChangeRule | null }
const v = ref<StaffChange | null>(null)
// what the customer said they pay with when that is no longer enough
const less = computed(() => v.value?.cash_tender && v.value.cash_tender < v.value.due ? v.value.due - v.value.cash_tender : 0)
const failed = ref(false), busy = ref(false), error = ref('')
// what is typed; the way starts at the balance, what the sheet is for, unless the order keeps the notes way
const text = ref(''), way = ref<ChangeTo>('credit')
const table = ref<CashRule | null>(null)
const box = ref<HTMLInputElement | null>(null)
const cur = computed(() => props.order.currency)
const symbol = computed(() => moneyShape(cur.value).symbol)
const m = (n: number) => money(n, cur.value)

async function load() {
  failed.value = false
  try {
    const r = await get<StaffChange>(`/merchant/orders/${props.order.id}/change-to`)
    // an amount below what is due now is no answer: it is asked again
    // (it read as "paid exactly", review d70f746 F18-18)
    v.value = r; text.value = r.cash_tender && r.cash_tender >= r.due ? String(r.cash_tender / 100) : ''; way.value = r.change_to === 'notes' ? 'notes' : 'credit'
  } catch { failed.value = true; return }
  // on a computer ready to type in; on a phone the keyboard would hide the rest
  if (matchMedia('(pointer: fine)').matches) void nextTick(() => box.value?.select())
  table.value = await cashRule(props.order.branch_id)
}
onMounted(load)
// not while it is being saved: the answer says whether it was
function shut() { if (!busy.value) emit('close') }

const typed = computed(() => amountMinor(text.value))
const bad = computed(() => !text.value.trim() ? '' : typed.value === null ? t('cc.unread') : v.value && typed.value < v.value.due ? t('cc.short', { s: m(v.value.due) }) : '')
const tender = computed(() => bad.value ? 0 : typed.value ?? 0)
// a tap instead of typing: the exact amount and the round ones of the country's cash table
const keys = computed(() => v.value ? [v.value.due, ...cashKeys(v.value.due, table.value)] : [])
const change = computed(() => v.value && tender.value > v.value.due ? tender.value - v.value.due : 0)
const ways = computed(() => changeChoices(change.value, v.value?.rule))
const picked = computed(() => ways.value.find(c => c.to === way.value && !c.err) ?? ways.value[0] ?? null)
// with no change of it the way kept stays as it is: only the amount counts (review 1184f67 F18-5)
const same = computed(() => !!v.value && tender.value === (v.value.cash_tender ?? 0) && (!change.value || (picked.value?.to ?? 'cash') === v.value.change_to))
// the balance first; where nothing may be stored now it stays there, grey, with why under it
const shown = computed<(ChangeChoice & { off?: boolean })[]>(() => !change.value ? [] : ways.value.length
  ? [...ways.value].sort((a, b) => Number(b.to === 'credit') - Number(a.to === 'credit'))
  : [{ to: 'credit', back: 0, store: change.value, off: true }, { to: 'cash', back: change.value, store: 0 }])
const label = (to: string) => t(to === 'credit' ? 'zl.d.h_store' : to === 'notes' ? 'zl.r.to_notes' : 'zl.mo.cash')
// what a way comes to, also one that cannot be done now (its plan says everything back in cash, review 1184f67 F18-3)
const split = (c: ChangeChoice) => wayOut(c.to, change.value, v.value?.rule)
const under = (c: ChangeChoice) => c.to === 'notes' ? t('zl.r.plan_notes', { b: m(split(c).back), s: m(split(c).store) }) : m(change.value)
const off = computed(() => {
  if (!change.value || ways.value.length) return null
  const why = v.value?.rule?.why || 'country'
  if (why === 'customer') return { text: t('zl.mo.need_phone') }
  // the platform's page is for the platform's own alone (review 1184f67 F18-4)
  if (why === 'country') return { text: t('zl.s.why.country'), go: session.user?.is_platform_admin ? '/admin/pay-methods?tab=cash' : undefined }
  return { text: t(['store', 'new_store', 'frozen', 'cap'].includes(why) ? 'zl.s.why.' + why : 'zl.s.off'), go: why === 'store' && can('settings') ? '/merchant/settings#set-pay' : undefined }
})

async function save() {
  if (!v.value || busy.value || !tender.value || same.value) return
  busy.value = true; error.value = ''
  try {
    emit('done', await post<Order>(`/merchant/orders/${props.order.id}/change-to`, { cash_tender: tender.value, change_to: picked.value?.to ?? 'cash' }))
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'TENDER_SHORT' ? t('cc.err.TENDER_SHORT', { s: m(Number((e.details as { due?: number } | undefined)?.due ?? 0)) })
      : (e instanceof ApiError && apiChangeError(e.code, e.details, cur.value)) || (e as Error).message
    // the amount, the rule or the order changed meanwhile: shown as it is now,
    // with what they typed and picked still there (review 1184f67 F18-1)
    if (e instanceof ApiError && e.status >= 400 && e.status < 500) {
      const was = text.value, to = way.value
      await load()
      if (v.value?.open) { text.value = was; way.value = to } else if (!failed.value) error.value = '' // the sheet says why it is closed
    }
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="shut" @keydown.esc.stop="shut">
    <form class="sheet center cw" role="dialog" aria-modal="true" aria-labelledby="cw-title" data-testid="change-way-sheet" @submit.prevent="save">
      <header class="cw-head">
        <div><h2 id="cw-title">{{ t('zl.s.title') }}</h2>
          <p>{{ order.public_no }}<span v-if="v && !failed" data-testid="change-way-due" :data-due="v.due"> · {{ t('zl.s.due', { s: m(v.due) }) }}</span></p></div>
        <button type="button" class="cw-x" :aria-label="t('close')" :disabled="busy" data-testid="change-way-close" @click="shut">×</button>
      </header>
      <div class="cw-body">
        <div v-if="failed" class="banner bad row between">{{ t('zl.s.load_failed') }}<button type="button" class="btn small" @click="load">{{ t('retry') }}</button></div>
        <template v-else-if="v">
          <div v-if="!v.open" class="banner warn small" data-testid="change-way-closed" :data-why="v.why">{{ t(v.why === 'paid' || v.why === 'over' || v.why === 'nothing' ? 'zl.s.' + v.why : 'zl.s.closed') }}</div>
          <template v-else>
            <div v-if="less" class="banner warn small" data-testid="change-way-short" :data-short="less">{{ t('cc.says_short', { s: m(v.cash_tender!), c: m(less) }) }}</div>
            <div>
              <label class="cw-label" for="cw-tender">{{ t('cc.tender_staff') }}</label>
              <div class="cw-money" :class="{ bad }">
                <span aria-hidden="true">{{ symbol }}</span>
                <input id="cw-tender" ref="box" v-model="text" inputmode="decimal" autocomplete="off" maxlength="14" :placeholder="t('cc.other_ph', { s: m(v.due) })"
                  :aria-invalid="!!bad" aria-describedby="cw-bad" data-testid="change-way-tender" />
              </div>
              <div v-if="bad" id="cw-bad" class="cw-bad" role="alert" data-testid="change-way-bad">{{ bad }}</div>
              <div class="cw-keys">
                <button v-for="(k, i) in keys" :key="k" type="button" :class="{ on: tender === k }" data-testid="change-way-key" :data-amount="k"
                  @click="text = String(k / 100)">{{ i ? m(k) : t('cc.exact', { s: m(k) }) }}</button>
              </div>
            </div>
            <div v-if="tender && !change" class="small muted" data-testid="change-way-none">{{ t('zl.s.no_change') }}</div>
            <div v-else-if="change">
              <div class="cw-label">{{ t('zl.mo.label', { s: m(change) }) }}</div>
              <div class="cw-ways" role="group" :aria-label="t('zl.mo.label', { s: m(change) })" :data-change="change">
                <button v-for="c in shown" :key="c.to" type="button" class="cw-way" :class="{ on: (picked?.to ?? 'cash') === c.to }" :disabled="c.off || !!c.err"
                  :aria-pressed="(picked?.to ?? 'cash') === c.to" :data-testid="'change-way-' + c.to" :data-store="split(c).store" :data-back="split(c).back" @click="way = c.to">
                  <b>{{ label(c.to) }}</b><small>{{ under(c) }}</small></button>
              </div>
              <div v-for="c in ways.filter(x => x.err).slice(0, 1)" :key="c.to" class="cw-note" data-testid="change-way-why">{{ planError(c, cur) }}</div>
              <div v-if="off" class="cw-note warn" data-testid="change-way-off" :data-why="v.rule?.why">{{ off.text }}
                <a v-if="off.go" :href="off.go" target="_blank" rel="noopener" data-testid="change-way-go">{{ t('zl.s.why.go') }} ›</a></div>
              <div v-else-if="picked?.store" class="cw-note">{{ t('zl.s.tell') }}</div>
            </div>
          </template>
        </template>
        <div v-if="error" class="banner bad" role="alert">{{ error }}</div>
      </div>
      <footer v-if="v?.open" class="cw-foot">
        <button class="btn primary" :disabled="busy || !tender || same" data-testid="change-way-save">{{ t('save') }}</button>
      </footer>
    </form>
  </div>
</template>

<style scoped>
/* the order details' colours, as RiderPickSheet */
.cw { --cw-line: #ebe2d7; --cw-quiet: #f8f5f0; --cw-muted: #7a6c62; --cw-accent: #963c25; max-width: 420px; background: #fffdf9; overflow: hidden; }
.cw-head { flex: none; display: flex; align-items: flex-start; gap: 12px; padding: 18px 20px 12px; }
.cw-head > div { flex: 1; min-width: 0; }
.cw-head h2 { margin: 0; font-size: 18px; font-weight: 800; line-height: 1.3; }
.cw-head p { margin: 3px 0 0; color: var(--cw-muted); font-size: 13px; }
.cw-x { flex: none; width: 36px; height: 36px; border: 1px solid var(--cw-line); border-radius: 9px; background: #fff; color: var(--ink); font: inherit; font-size: 20px; line-height: 1; cursor: pointer; }
.cw-body { display: grid; gap: 18px; padding: 4px 20px 18px; overflow-y: auto; }
.cw-label { display: block; margin-block-end: 7px; font-size: 13px; font-weight: 700; }
.cw-money { display: flex; align-items: center; gap: 8px; padding-inline: 14px; border: 1px solid #dccfc2; border-radius: 11px; background: #fff; font-size: 22px; font-weight: 700; }
.cw-money > span { color: var(--cw-muted); }
.cw-money input { flex: 1; min-width: 0; height: 50px; padding: 0; border: 0; outline: none; background: none; font: inherit; color: var(--ink); }
.cw-money input::placeholder { font-size: 15px; font-weight: 400; color: #a89a8e; }
.cw-money:focus-within { border-color: var(--cw-accent); box-shadow: 0 0 0 3px rgba(150, 60, 37, .14); }
.cw-money.bad { border-color: var(--bad); }
.cw-bad { margin-block-start: 6px; color: var(--bad); font-size: 13px; }
.cw-keys { display: flex; flex-wrap: wrap; gap: 7px; margin-block-start: 9px; }
.cw-keys button { min-height: 32px; padding: 4px 12px; border: 1px solid var(--cw-line); border-radius: 999px; background: #fff; color: var(--ink); font: inherit; font-size: 13px; cursor: pointer; }
.cw-keys button.on { border-color: var(--cw-accent); color: var(--cw-accent); font-weight: 650; }
.cw-ways { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr); gap: 8px; }
.cw-way { display: grid; align-content: center; gap: 2px; min-height: 58px; padding: 8px 6px; border: 1px solid var(--cw-line); border-radius: 11px; background: #fff; color: var(--ink); font: inherit; text-align: center; cursor: pointer; }
.cw-way b { font-size: 14px; }
.cw-way small { color: var(--cw-muted); font-size: 12px; line-height: 1.35; }
.cw-way.on { border-color: var(--cw-accent); background: #fbf1ec; color: var(--cw-accent); box-shadow: inset 0 0 0 1px var(--cw-accent); }
.cw-way:disabled { opacity: .5; cursor: not-allowed; }
.cw-keys button:focus-visible, .cw-way:focus-visible, .cw-x:focus-visible { outline: 2px solid var(--cw-accent); outline-offset: 2px; }
.cw-note { margin-block-start: 9px; color: var(--cw-muted); font-size: 12.5px; line-height: 1.5; }
.cw-note.warn { color: #9a4a00; }
.cw-note a { color: var(--cw-accent); font-weight: 700; white-space: nowrap; }
.cw-foot { flex: none; padding: 0 20px calc(18px + env(safe-area-inset-bottom)); }
.cw-foot .btn { width: 100%; min-height: 46px; justify-content: center; border-radius: 11px; font-size: 15px; }
</style>
