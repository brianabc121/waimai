<script setup lang="ts">
// The back office's "员工 → 申请审批" (docs/STAFF_REQUEST_DESIGN.md §10, effect
// pictures 01, 10): what waits for the reader by kind, every request of the
// store, the people's leave, and the store's rules. A manager or the owner
// opens one and decides it here; "替员工记一张" writes one down for a person
// who asked in words.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { stableKey } from '../../retry'
import { currencySymbol, locale, money, t, toMajor, whenText } from '../../i18n'
import { can, currentRole, session } from '../../session'
import { amountText, dayText, kindIcon, leaveName, leaveWhen, rqError, rqKinds, rqTitle, statusClass, statusText,
  type AdvanceAsk, type LeaveAsk, type LeaveBalance, type LeaveEntry, type LeavePeople, type LeavePerson, type LeaveType, type OvertimeAsk, type PunchAsk,
  type ReceiptCall, type RequestBox, type RequestSettings, type ResignAsk, type RqKind, type StaffMove, type StaffRequest, type SupplierPay } from '../../requests'
import type { ShiftChoice } from '../../rota'
import RequestBody from './RequestBody.vue'
import LeaveForm from './LeaveForm.vue'
import OvertimeForm from './OvertimeForm.vue'
import AdvanceForm from './AdvanceForm.vue'
import PaySheet from './PaySheet.vue'
import StaffLedger from './StaffLedger.vue'
import PayrollSheet from './PayrollSheet.vue'
import ResignForm from './ResignForm.vue'
import ActionsTab from './ActionsTab.vue'
import StoreRules from './StoreRules.vue'
import '../../discipline'
import '../../officeStrings'
import './strings'
import './moneyStrings'
import MoneyBox from './MoneyBox.vue'

const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const route = useRoute(), router = useRouter()
const owner = computed(() => currentRole()?.role === 'owner')
const lang = () => `lang=${locale.value}`
type Tab = 'todo' | 'all' | 'topay' | 'ledger' | 'payroll' | 'leave' | 'settings' | 'discipline'
// paying the staff (§7.4) and their accounts (§7.5)
const mayPay = computed(() => can('request.pay'))
const mayLedger = computed(() => can('staff.money'))
// warnings and praise (§8): whoever was given them; someone with only them
// sees that tab alone
const mayDiscipline = computed(() => can('discipline.manage'))
const mayBox = computed(() => can('request.approve'))
const jgReview = ref(0)
const tab = ref<Tab>('todo')
const error = ref(''), notice = ref(''), busy = ref(false)

// ---- the box: what waits for the reader, or all the store's ----
const box = ref<RequestBox | null>(null)
const kind = ref<'' | RqKind>('')
const status = ref(''), person = ref(0), from = ref(''), to = ref('')
// each read numbered: only the newest one's answer is shown (review 5b80f72 F09b-12)
let boxSeq = 0
async function loadBox() {
  const q = tab.value === 'all'
    ? `box=all&kind=${kind.value}&status=${status.value}&user=${person.value || ''}&from=${from.value}&to=${to.value}`
    : tab.value === 'topay' ? 'box=topay' : 'box=todo'
  const n = ++boxSeq
  try {
    const x = await get<RequestBox>(`${base}/requests?${q}&${lang()}`)
    if (n === boxSeq) { box.value = x; error.value = '' }
  } catch (e) { if (n === boxSeq) error.value = rqError(e) }
}
const items = computed(() => (box.value?.items ?? []).filter(r => tab.value !== 'todo' || !kind.value || r.kind === kind.value))
watch([kind, status, person, from, to], () => { if (tab.value === 'all') void loadBox() })

// one request, opened on the right
const one = ref<StaffRequest | null>(null)
// what becomes of each shift of a leave being approved (§6.4)
const shiftChoices = ref<Record<number, ShiftChoice>>({})
// the word on each receipt of a claim being approved (§7.2)
const receiptCalls = ref<Record<number, ReceiptCall>>({})
// the request opened last is the one shown: an answer to one clicked before
// it is left, so its shifts and receipts never go with another (review
// 5b80f72 F09b-2)
let openSeq = 0
async function open(id: number) {
  const n = ++openSeq
  error.value = ''; note.value = ''
  try {
    const x = await get<StaffRequest>(`${base}/requests/${id}?${lang()}`)
    if (n !== openSeq) return
    const shifts: Record<number, ShiftChoice> = {}, calls: Record<number, ReceiptCall> = {}
    for (const s of x.leave?.look?.shifts ?? []) if (s.id && !s.how) shifts[s.id] = { how: 'open', who: '' }
    for (const r of x.receipts ?? []) calls[r.id] = { id: r.id, ok: r.ok ?? true, note: r.note }
    one.value = x; shiftChoices.value = shifts; receiptCalls.value = calls
  } catch (e) { if (n === openSeq) error.value = rqError(e) }
  // the address names the request, and no longer the tab it was opened
  // from: `tab=ledger` left there sent the page back to the account at
  // once, and the request never showed (review 21f1e0c F08+F09a+F09b-2)
  if (n === openSeq && Number(route.query.id) !== id) void router.replace({ query: { ...route.query, id, ...leftTab(tab.value) } })
}
// the parts of the address that name a tab the page is no longer on
const leftTab = (now: Tab) => route.query.tab && route.query.tab !== now ? { tab: undefined, user: undefined } : {}
const note = ref('')
// One key for one press of a button that changes a balance or a state
// (AGENTS.md, the balance rule): pressed again after a lost answer it is the
// same press, and the server answers with what the first one did (review
// 5b80f72 F09b-18).
const actKey = stableKey()
async function decide(action: string) {
  const r = one.value
  if (!r) return
  if (action === 'return' && !note.value.trim()) { error.value = t('rq.o.return_why'); return }
  if ((action === 'reject' || action === 'revoke') && !confirm(t(action === 'revoke' && r.kind !== 'leave' ? 'rq.o.confirm_call_off' : 'rq.o.confirm_' + action, { no: r.no }))) return
  busy.value = true; error.value = ''
  try {
    const shifts = action === 'approve' ? Object.entries(shiftChoices.value).map(([id, c]) => ({ id: Number(id), how: c.how, who: c.how === 'assign' ? c.who : '' })) : []
    if (shifts.some(x => x.how === 'assign' && !x.who)) { error.value = t('ro.l.pick'); busy.value = false; return }
    const receipts = action === 'approve' ? Object.values(receiptCalls.value) : []
    if (receipts.some(x => !x.ok && !x.note.trim())) { error.value = t('jc.b.refuse_ph'); busy.value = false; return }
    const body = { action, note: note.value, shifts, receipts }
    await post(`${base}/requests/${r.id}/decide`, body, { 'Idempotency-Key': actKey.for({ decide: r.id, ...body }) }); actKey.done()
    window.dispatchEvent(new Event('requests-changed')) // the number on the menu
    notice.value = t('rq.o.done_' + action, { no: r.no }); note.value = ''
    await loadBox(); await open(r.id)
  } catch (e) { error.value = rqError(e, r.currency) }
  busy.value = false
}
// paying one request, and undoing a payment the person did not get (§7.4)
const paying = ref(false)
async function paid(x: StaffMove | SupplierPay) {
  paying.value = false; supplying.value = false
  notice.value = t('jc.p.done_pay', { n: money(x.amount, x.currency) })
  if (one.value) { const id = one.value.id; await loadBox(); await open(id) }
}
// a purchase's supplier paid by the store (§7.3), and a payment undone
const supplying = ref(false)
async function cancelSupplier(x: SupplierPay) {
  const r = one.value
  if (!r || !confirm(t('jc.c.cancel_confirm'))) return
  busy.value = true; error.value = ''
  try {
    await post(`${base}/staff-money/supplier/${x.id}/cancel`, {}, { 'Idempotency-Key': actKey.for({ cancel_supplier: x.id }) }); actKey.done()
    notice.value = t('jc.p.cancelled'); await loadBox(); await open(r.id)
  } catch (e) { error.value = rqError(e) }
  busy.value = false
}
// a purchase that came to more than its line: settled at the receipts
// approved, or sent back to the person (§7.3)
async function checkBuy(action: 'approve' | 'return') {
  const r = one.value
  if (!r) return
  if (action === 'return' && !note.value.trim()) { error.value = t('rq.o.return_why'); return }
  const receipts = action === 'approve' ? Object.values(receiptCalls.value) : []
  if (receipts.some(x => !x.ok && !x.note.trim())) { error.value = t('jc.b.refuse_ph'); return }
  busy.value = true; error.value = ''
  try {
    // with the button's key like every other button here that moves a
    // person's money (BALANCE_CHECK W20; review 21f1e0c F08+F09a+F09b-13)
    const body = { action, note: note.value, receipts }
    await post(`${base}/requests/${r.id}/settle`, body, { 'Idempotency-Key': actKey.for({ settle: r.id, ...body }) }); actKey.done()
    window.dispatchEvent(new Event('requests-changed'))
    notice.value = t(action === 'approve' ? 'jc.c.checked' : 'rq.o.done_return', { no: r.no }); note.value = ''
    await loadBox(); await open(r.id)
  } catch (e) { error.value = rqError(e, r.currency) }
  busy.value = false
}
async function cancelMove(x: StaffMove) {
  const r = one.value
  if (!r || !confirm(t('jc.b.cancel_confirm'))) return
  busy.value = true; error.value = ''
  try {
    await post(`${base}/staff-money/${x.id}/cancel`, {}, { 'Idempotency-Key': actKey.for({ cancel_move: x.id }) }); actKey.done()
    notice.value = t('jc.p.cancelled'); await loadBox(); await open(r.id)
  } catch (e) { error.value = rqError(e) }
  busy.value = false
}
const mayRevokeAdvance = (r: StaffRequest) => r.status === 'approved' && r.kind === 'advance' && !!r.money && r.money.paid === 0
// a purchase nothing was paid on yet, a leaving not carried out yet, may be called off
const mayCallOff = (r: StaffRequest) => mayRevokeAdvance(r) || (r.status === 'approved' && ((r.kind === 'purchase' && !!r.purchase?.may_call_off)
  || (r.kind === 'resign' && !r.resign?.done_at)))
async function comment() {
  const r = one.value
  if (!r || !note.value.trim()) return
  busy.value = true
  try { await post(`${base}/requests/${r.id}/comment`, { note: note.value }); note.value = ''; await open(r.id) } catch (e) { error.value = rqError(e) }
  busy.value = false
}
const ended = (r: StaffRequest) => !!r.leave && Date.parse(r.leave.ends_at) <= Date.now()
const mayForward = (r: StaffRequest) => !owner.value && r.approver !== 'owner' && r.status === 'pending'

// ---- the people's leave ----
const people = ref<LeavePeople | null>(null)
async function loadPeople() {
  try { people.value = await get<LeavePeople>(`${base}/leave?${lang()}`) } catch (e) { error.value = rqError(e) }
}
const ltypes = computed(() => (people.value?.types ?? []).filter(x => x.active))
const balOf = (p: LeavePerson, id: number) => p.balances.find(b => b.type.id === id)
const picked = ref<LeavePerson | null>(null)
const entries = ref<LeaveEntry[]>([])
async function pickPerson(p: LeavePerson) {
  picked.value = p; adj.value = { type_id: ltypes.value.find(x => x.yearly !== null)?.id ?? ltypes.value[0]?.id ?? 0, amount: 1, reason: '' }
  try { entries.value = (await get<{ entries: LeaveEntry[] }>(`${base}/leave/${p.user_id}`)).entries } catch (e) { error.value = rqError(e) }
}
const typeName = (id: number) => { const x = people.value?.types.find(y => y.id === id); return x ? leaveName(x.code, x.name) : '' }
const typeUnit = (id: number) => people.value?.types.find(y => y.id === id)?.unit ?? 'day'
const adj = ref({ type_id: 0, amount: 1, reason: '' })
async function adjust() {
  if (!picked.value) return
  busy.value = true; error.value = ''
  try {
    await post(`${base}/leave-adjust`, { user_id: picked.value.user_id, ...adj.value })
    notice.value = t('rq.o.adjusted'); await loadPeople()
    const p = people.value?.people.find(x => x.user_id === picked.value!.user_id)
    if (p) await pickPerson(p)
  } catch (e) { error.value = rqError(e) }
  busy.value = false
}

// ---- the store's rules and kinds of leave ----
const set = ref<RequestSettings | null>(null)
const types = ref<LeaveType[]>([])
async function loadSettings() {
  try {
    set.value = await get<RequestSettings>(`${base}/request-settings`)
    // read again, the boxes are new ones that hold what was read: one left
    // unreadable before the tab was changed kept every save back (review bea0966 F06…F11a-2)
    badBox.value = {}
    types.value = (await get<{ types: LeaveType[] }>(`${base}/leave-types?${lang()}`)).types
  } catch (e) { error.value = rqError(e) }
}
// the boxes of money that cannot be read now: empty, they would mean "no limit"
const badBox = ref<Record<string, boolean>>({})
async function saveSettings() {
  if (!set.value) return
  if (Object.values(badBox.value).some(Boolean)) { error.value = t('jc.s.bad_box'); return }
  busy.value = true; error.value = ''
  try { set.value = await put<RequestSettings>(`${base}/request-settings`, set.value); notice.value = t('rq.o.saved') } catch (e) { error.value = rqError(e) }
  busy.value = false
}
const addBlackout = () => set.value?.blackout.push({ from: box.value?.today ?? '', to: box.value?.today ?? '', note: '' })
const editingType = ref<LeaveType | null>(null)
const newType = (): LeaveType => ({ id: 0, code: '', name: '', color: '#7c3aed', paid: false, unit: 'day', hours_ok: false, yearly: null, after_months: 0,
  each_max: null, proof_over: null, carry_max: 0, grant_on: 'jan1', from_overtime: false, sort: 0, active: true })
async function saveType() {
  const x = editingType.value
  if (!x) return
  busy.value = true; error.value = ''
  try {
    await (x.id ? put(`${base}/leave-types/${x.id}`, x) : post(`${base}/leave-types`, x))
    editingType.value = null; notice.value = t('rq.o.saved'); await loadSettings()
  } catch (e) { error.value = rqError(e) }
  busy.value = false
}
const numOrNull = (v: string) => v === '' ? null : Number(v)
// money typed in the store's units with cents, kept in cents; empty is no line

// ---- writing one down for a person ----
const filing = ref(false)
const fk = ref<RqKind>('leave'), fUser = ref(0), fTitle = ref(''), fBody = ref('')
const fLeave = ref<LeaveAsk>({ type_id: 0, unit: 'day', from: '', to: '', half: '', start: '', end: '', cover_id: null })
const fPunch = ref<PunchAsk>({ day: '', which: 'off', on: '', off: '' })
const fOvertime = ref<OvertimeAsk>({ day: '', start: '', end: '', pay: 'comp' })
const fAdvance = ref<AdvanceAsk>({ amount: 0, repay: 'cash', per_month: 0, by_day: '' })
const fResign = ref<ResignAsk>({ last_day: '' })
// a swap is not written down for someone: the manager changes the rota
// itself; a claim needs the person's own receipts and photos; borrowing
// asked in words only the owner writes down (only the owner approves it),
// and a leaving too; a purchase is the person's own, bought and handed in
const fileKinds = computed(() => rqKinds.filter(k => k !== 'swap' && k !== 'expense' && k !== 'purchase' && ((k !== 'advance' && k !== 'resign') || owner.value)))
const filable = computed(() => (box.value?.people ?? []).filter(p => p.role !== 'owner' && (owner.value || p.role !== 'manager')))
const fBalances = computed<LeaveBalance[]>(() => {
  const p = people.value?.people.find(x => x.user_id === fUser.value)
  return p ? p.balances : (people.value?.types ?? []).map(type => ({ type, left: null, pending: 0, used: 0, granted: 0, eligible: true }))
})
async function startFiling() {
  if (!people.value) await loadPeople()
  const today = box.value?.today ?? ''
  fUser.value = 0; fk.value = 'leave'; fTitle.value = ''; fBody.value = ''
  fLeave.value = { type_id: people.value?.types.find(x => x.active)?.id ?? 0, unit: 'day', from: today, to: today, half: '', start: '', end: '', cover_id: null }
  fPunch.value = { day: today, which: 'off', on: '', off: '' }
  fOvertime.value = { day: today, start: '', end: '', pay: 'comp' }
  fAdvance.value = { amount: 0, repay: 'cash', per_month: 0, by_day: '' }
  fResign.value = { last_day: today }
  filing.value = true; error.value = ''
}
async function file() {
  busy.value = true; error.value = ''
  try {
    const r = await post<StaffRequest>(`${base}/requests`, { user_id: fUser.value, kind: fk.value, title: fTitle.value, body: fBody.value,
      leave: fk.value === 'leave' ? fLeave.value : undefined, punch: fk.value === 'punch' ? fPunch.value : undefined,
      overtime: fk.value === 'overtime' ? fOvertime.value : undefined, advance: fk.value === 'advance' ? fAdvance.value : undefined,
      resign: fk.value === 'resign' ? fResign.value : undefined })
    filing.value = false; notice.value = t('rq.o.filed', { no: r.no }); tab.value = 'all'; await loadBox(); await open(r.id)
  } catch (e) { error.value = rqError(e, box.value?.currency) }
  busy.value = false
}

function go(which: Tab) {
  tab.value = which; error.value = ''; notice.value = ''
  if (which === 'todo' || which === 'all' || which === 'topay') { kind.value = ''; void loadBox() }
  if (which === 'leave') void loadPeople()
  if (which === 'settings') void loadSettings()
  if (which === 'payroll' && !box.value) void loadBox()
  const leftAction = !!Number(route.query.action) && which !== 'discipline'
  const left = leftTab(which)
  if (leftAction || 'tab' in left) void router.replace({ query: { ...route.query, ...left, ...(leftAction ? { action: undefined, tab: undefined } : {}) } })
}
onMounted(async () => {
  // a push about money opens the person's account (§7.4: "没收到")
  if (route.query.tab === 'ledger' && mayLedger.value) { tab.value = 'ledger'; void loadBox(); return }
  if (route.query.tab === 'topay' && mayPay.value) { go('topay'); return }
  if (route.query.tab === 'payroll' && mayLedger.value) { tab.value = 'payroll'; void loadBox(); return }
  // a push about a warning opens it (§8.2)
  if ((route.query.tab === 'discipline' || !mayBox.value) && mayDiscipline.value) { tab.value = 'discipline'; return }
  await loadBox()
  const id = Number(route.query.id)
  if (id) {
    if (!box.value?.items.some(r => r.id === id)) { tab.value = 'all'; await loadBox() }
    await open(id)
  } else if (box.value?.items[0]) await open(box.value.items[0].id)
})
// a link from a person's file to a request, a letter or an account on this
// same page: the address moves and the page follows it (review 5b80f72 F09b-4)
// A tab named in the address is followed when the address comes to name it
// (the tab, the person or the letter is another), not at every change: the
// request opened from an account adds its `id`, and that is no reason to go
// back to the account (F08+F09a+F09b-2).
watch(() => [route.query.id, route.query.tab, route.query.action, route.query.user] as const, ([id, tb, action, user], [, wasTb, wasAction, wasUser]) => {
  const named = tb !== wasTb || action !== wasAction || user !== wasUser
  if (named && tb === 'ledger' && mayLedger.value) { if (tab.value !== 'ledger') { tab.value = 'ledger'; void loadBox() }; return }
  if (named && (tb === 'discipline' || Number(action)) && mayDiscipline.value) { tab.value = 'discipline'; return }
  const n = Number(id)
  if (!n || n === one.value?.id) return
  if (tab.value !== 'todo' && tab.value !== 'all') tab.value = 'all'
  void loadBox().then(() => open(n))
})
const counts = computed(() => box.value?.counts ?? {})
const label = (r: StaffRequest) => r.leave ? leaveWhen(r.leave) : r.punch ? dayText(r.punch.day) : r.overtime ? dayText(r.overtime.day)
  : r.swap?.shift ? dayText(r.swap.shift.day) : r.purchase ? money(r.purchase.spent ?? r.purchase.budget, r.currency) + (r.purchase.settle === 'check' ? ' · ' + t('jc.c.st.check') : '')
  : r.resign ? t('rq.rs.last', { day: dayText(r.resign.last_day) })
  : r.receipts?.length ? t('jc.f.total', { n: r.receipts.length, sum: money(r.amount, r.currency) }) : ''
const fileOk = computed(() => !!fUser.value && (fk.value !== 'other' || !!fTitle.value.trim()) && (fk.value !== 'advance' || fAdvance.value.amount > 0)
  && (fk.value !== 'resign' || !!fResign.value.last_day))
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page" data-testid="requests">
      <div class="ox-head">
        <div><h1>{{ t('rq.nav') }}</h1><p class="ox-sub">{{ t('rq.o.sub') }}</p></div>
        <div class="ox-acts"><button data-help="rq-file" v-if="mayBox" class="btn" data-testid="rq-file" @click="startFiling">＋ {{ t('rq.o.file') }}</button></div>
      </div>
      <nav class="ox-tabs">
        <template v-if="mayBox">
        <button :class="{ on: tab === 'todo' }" data-tab="todo" @click="go('todo')">{{ t('rq.o.tab.todo') }} <span v-if="box?.todo" class="ox-pill brand plain n">{{ box.todo }}</span></button>
        <button :class="{ on: tab === 'all' }" data-tab="all" @click="go('all')">{{ t('rq.o.tab.all') }}</button>
        <button v-if="mayPay" :class="{ on: tab === 'topay' }" data-tab="topay" @click="go('topay')">{{ t('jc.l.topay_tab') }} <span v-if="box?.to_pay" class="ox-pill brand plain n">{{ box.to_pay }}</span></button>
        <button v-if="mayLedger" :class="{ on: tab === 'ledger' }" data-tab="ledger" @click="go('ledger')">{{ t('jc.l.tab') }}</button>
        <button v-if="mayLedger" :class="{ on: tab === 'payroll' }" data-tab="payroll" @click="go('payroll')">{{ t('jc.m.tab') }}</button>
        </template>
        <button v-if="mayDiscipline" :class="{ on: tab === 'discipline' }" data-tab="discipline" @click="go('discipline')">{{ t('jg.tab') }}
          <span v-if="jgReview" class="ox-pill brand plain n">{{ jgReview }}</span></button>
        <template v-if="mayBox">
        <button :class="{ on: tab === 'leave' }" data-tab="leave" @click="go('leave')">{{ t('rq.o.tab.leave') }}</button>
        <button :class="{ on: tab === 'settings' }" data-tab="settings" @click="go('settings')">{{ t('rq.o.tab.settings') }}</button>
        </template>
      </nav>
      <div v-if="error" class="banner bad" data-testid="rq-error">{{ error }}</div>
      <div v-if="notice" class="banner ok" data-testid="rq-notice">{{ notice }}</div>

      <!-- the box: kinds, the list, one request -->
      <section v-if="tab === 'todo' || tab === 'all' || tab === 'topay'" class="rq-inbox" :class="{ all: tab !== 'todo' }">
        <aside v-if="tab === 'todo'" class="ox-rail">
          <div class="ox-rail-h">{{ t('rq.o.to_decide') }}</div>
          <div class="ox-rail-list">
            <button class="ox-cat" :class="{ on: !kind }" data-kind="" @click="kind = ''"><span class="nm">{{ t('rq.o.all_kinds') }}</span><span class="n">{{ box?.todo ?? 0 }}</span></button>
            <button v-for="k in rqKinds" :key="k" class="ox-cat" :class="{ on: kind === k }" :data-kind="k" @click="kind = k">
              <span>{{ kindIcon[k] }}</span><span class="nm">{{ t('rq.kind.' + k) }}</span><span class="n">{{ counts[k] ?? 0 }}</span></button>
          </div>
          <p class="ox-rail-tip">{{ t('rq.o.rail_tip') }}</p>
        </aside>
        <div class="ox-panel rq-list">
          <div v-if="tab === 'all'" class="ox-tools rq-filters">
            <select v-model="kind" data-testid="rq-f-kind"><option value="">{{ t('rq.o.all_kinds') }}</option>
              <option v-for="k in rqKinds" :key="k" :value="k">{{ t('rq.kind.' + k) }}</option></select>
            <select v-model="status" data-testid="rq-f-status"><option value="">{{ t('rq.o.all_states') }}</option>
              <option v-for="s in ['pending', 'returned', 'approved', 'rejected', 'withdrawn', 'revoked']" :key="s" :value="s">{{ t('rq.st.' + s) }}</option></select>
            <select v-model.number="person" data-testid="rq-f-person"><option :value="0">{{ t('rq.o.everyone') }}</option>
              <option v-for="p in box?.people ?? []" :key="p.id" :value="p.id">{{ p.name }}</option></select>
            <input v-model="from" type="date" :aria-label="t('rq.f.from')" /><input v-model="to" type="date" :aria-label="t('rq.f.to')" />
          </div>
          <p v-else class="small muted rq-order">{{ t(tab === 'topay' ? 'jc.l.topay_hint' : 'rq.o.oldest_first') }}</p>
          <button v-for="r in items" :key="r.id" class="rq-item" :class="{ on: one?.id === r.id }" :data-no="r.no" @click="open(r.id)">
            <span class="rq-item-h"><span>{{ kindIcon[r.kind] }}</span><b class="grow">{{ rqTitle(r) }}</b>
              <span class="ox-pill" :class="statusClass(r.status)">{{ statusText(r) }}</span></span>
            <span class="small muted">{{ r.user_name }} · {{ label(r) }} · {{ whenText(r.submitted_at) }}<template v-if="r.file_count"> · 📷{{ r.file_count }}</template></span>
            <span v-if="r.money?.late" class="small bad" data-testid="rq-item-late">{{ t('jc.b.late') }}</span>
          </button>
          <p v-if="box && !items.length" class="ox-empty">{{ t(tab === 'todo' ? 'rq.o.nothing' : tab === 'topay' ? 'jc.l.topay_none' : 'rq.o.none') }}</p>
        </div>
        <div class="ox-panel rq-one" data-testid="rq-one">
          <template v-if="one">
            <RequestBody :r="one" side="office" :choices="shiftChoices" :calls="receiptCalls" :busy="busy" @pay="paying = true" @cancel="cancelMove"
              @supplier="supplying = true" @unsupplier="cancelSupplier" />
            <template v-if="one.can_decide">
              <textarea v-model="note" rows="2" maxlength="500" data-testid="rq-note" :placeholder="t('rq.o.note_ph')"></textarea>
              <div v-if="one.status === 'pending'" class="rq-acts">
                <button class="btn primary" :disabled="busy" data-act="approve" @click="decide('approve')">✓ {{ t('rq.o.approve') }}</button>
                <button class="btn" :disabled="busy" data-act="reject" @click="decide('reject')">{{ t('rq.o.reject') }}</button>
                <button class="btn" :disabled="busy" data-act="return" @click="decide('return')">{{ t('rq.o.return') }}</button>
                <button v-if="mayForward(one)" class="btn" :disabled="busy" data-act="forward" @click="decide('forward')">{{ t('rq.o.forward') }}</button>
              </div>
              <div v-else-if="one.status === 'approved' && one.revoke" class="rq-acts">
                <button class="btn primary" :disabled="busy" data-act="revoke" @click="decide('revoke')">{{ t('rq.o.revoke_yes') }}</button>
                <button class="btn" :disabled="busy" data-act="revoke_no" @click="decide('revoke_no')">{{ t('rq.o.revoke_no') }}</button>
              </div>
              <div v-else-if="one.purchase?.can_check" class="rq-acts" data-testid="rq-check">
                <button class="btn primary" :disabled="busy" data-act="settle" @click="checkBuy('approve')">✓ {{ t('jc.c.settle_go') }}</button>
                <button class="btn" :disabled="busy" data-act="settle_return" @click="checkBuy('return')">{{ t('rq.o.return') }}</button>
              </div>
              <div v-else-if="(one.status === 'approved' && one.kind === 'leave' && !ended(one)) || mayCallOff(one)" class="rq-acts">
                <button class="btn danger" :disabled="busy" data-act="revoke" @click="decide('revoke')">{{ t(one.kind === 'leave' ? 'rq.o.revoke' : 'rq.o.call_off') }}</button>
                <button class="btn" :disabled="busy || !note.trim()" data-act="comment" @click="comment">{{ t('rq.o.comment') }}</button>
              </div>
              <p v-if="one.status === 'pending'" class="small muted">{{ t(one.kind === 'leave' ? 'rq.o.after_leave' : one.kind === 'punch' ? 'rq.o.after_punch'
                : one.kind === 'swap' ? 'rq.o.after_swap' : one.kind === 'overtime' ? 'rq.o.after_overtime' : one.kind === 'advance' ? 'rq.o.after_advance'
                : one.kind === 'expense' ? 'rq.o.after_expense' : one.kind === 'purchase' ? 'rq.o.after_purchase' : one.kind === 'resign' ? 'rq.o.after_resign' : 'rq.o.after_other') }}</p>
              <p v-else-if="one.purchase?.can_check" class="small muted">{{ t('jc.c.check_hint', { n: money(one.purchase.line, one.currency) }) }}</p>
            </template>
            <form v-else class="row rq-comment" @submit.prevent="comment">
              <input v-model="note" maxlength="500" :placeholder="t('rq.o.comment_ph')" data-testid="rq-note" />
              <button class="btn" :disabled="busy || !note.trim()">{{ t('rq.o.comment') }}</button>
            </form>
            <p v-if="one.status === 'pending' && !one.can_decide" class="small muted">{{ t('rq.o.not_yours') }}</p>
          </template>
          <p v-else class="ox-empty">{{ t('rq.o.pick') }}</p>
        </div>
      </section>

      <!-- the staff's accounts -->
      <StaffLedger v-else-if="tab === 'ledger'" :base="base" :user="Number(route.query.user) || 0" @open="id => { tab = 'all'; void loadBox().then(() => open(id)) }" @changed="loadBox" />

      <!-- the month's sheet -->
      <PayrollSheet v-else-if="tab === 'payroll' && box" :base="base" :today="box.today" />

      <!-- the people's leave -->
      <section v-else-if="tab === 'leave' && people" class="ox-stack" data-testid="rq-leave-tab">
        <div class="ox-panel" data-testid="rq-off">
          <div class="ox-panel-h"><h2>{{ t('rq.o.off_week') }}</h2></div>
          <div v-for="o in people.off" :key="o.request_id" class="rq-off small">
            <b>{{ o.name }}</b> · {{ typeName(o.type_id) }} · {{ o.first === o.last ? dayText(o.first) : `${dayText(o.first)} – ${dayText(o.last)}` }} · {{ o.no }}</div>
          <p v-if="!people.off.length" class="small muted">{{ t('rq.o.off_none') }}</p>
        </div>
        <div class="ox-split wide">
          <div class="ox-panel flush">
            <div class="ox-scroll">
              <table class="data">
                <thead><tr><th>{{ t('rq.o.person') }}</th><th v-for="x in ltypes" :key="x.id" class="num">{{ leaveName(x.code, x.name) }}</th></tr></thead>
                <tbody>
                  <tr v-for="p in people.people" :key="p.user_id" :class="{ picked: picked?.user_id === p.user_id }" :data-person="p.name" @click="pickPerson(p)">
                    <td><b>{{ p.name }}</b><div class="small muted">{{ t('role.' + p.role) }}<template v-if="p.hired_on"> · {{ t('rq.b.hired', { day: p.hired_on }) }}</template></div></td>
                    <td v-for="x in ltypes" :key="x.id" class="num">
                      <template v-if="balOf(p, x.id)?.left !== null && balOf(p, x.id)"><b>{{ amountText(balOf(p, x.id)!.left!, x.unit) }}</b>
                        <div class="small muted">{{ t('rq.o.used', { n: amountText(balOf(p, x.id)!.used, x.unit) }) }}</div></template>
                      <span v-else class="small muted">{{ balOf(p, x.id)?.used ? t('rq.o.used', { n: amountText(balOf(p, x.id)!.used, x.unit) }) : '—' }}</span>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p class="small muted rq-foot">{{ t('rq.o.leave_foot') }}</p>
          </div>
          <div class="ox-panel" data-testid="rq-person">
            <template v-if="picked">
              <div class="ox-panel-h"><h2>{{ picked.name }}</h2></div>
              <div v-for="(e, i) in entries" :key="i" class="rq-entry small" :data-kind="e.kind">
                <span class="grow">{{ typeName(e.type_id) }} · {{ t('rq.o.e.' + e.kind) }}<template v-if="e.no"> · {{ e.no }}</template><template v-if="e.note"> · {{ e.note }}</template>
                  <span class="muted"> · {{ e.by }} {{ whenText(e.at) }}</span></span>
                <b :class="e.amount < 0 ? 'bad' : 'ok'">{{ e.amount > 0 ? '+' : '' }}{{ amountText(e.amount, typeUnit(e.type_id)) }}</b>
              </div>
              <p v-if="!entries.length" class="small muted">{{ t('rq.o.no_entries') }}</p>
              <form v-if="owner" class="stack rq-adjust" data-testid="rq-adjust" @submit.prevent="adjust">
                <h3>{{ t('rq.o.adjust') }}</h3>
                <div class="row"><select v-model.number="adj.type_id"><option v-for="x in ltypes" :key="x.id" :value="x.id">{{ leaveName(x.code, x.name) }}</option></select>
                  <input v-model.number="adj.amount" type="number" step="0.5" data-testid="rq-adjust-n" /></div>
                <input v-model="adj.reason" maxlength="200" :placeholder="t('rq.o.adjust_why')" data-testid="rq-adjust-why" />
                <button class="btn primary" :disabled="busy || !adj.reason.trim() || !adj.amount">{{ t('rq.o.adjust_go') }}</button>
              </form>
            </template>
            <p v-else class="small muted">{{ t('rq.o.pick_person') }}</p>
          </div>
        </div>
      </section>

      <!-- the store's rules -->
      <section v-else-if="tab === 'settings' && set" class="ox-split" data-testid="rq-settings">
        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('rq.o.s.kinds') }}</h2></div>
          <div v-for="k in rqKinds" :key="k" class="rq-setrow" :data-kind="k">
            <label class="chk"><input v-model="set.kinds[k].on" type="checkbox" :disabled="!owner" /> {{ kindIcon[k] }} {{ t('rq.kind.' + k) }}</label>
            <select v-model="set.kinds[k].approver" :disabled="!owner || !set.kinds[k].on || k === 'advance' || k === 'resign'">
              <option value="any">{{ t('rq.o.s.any') }}</option><option value="owner">{{ t('rq.o.s.owner') }}</option>
              <option v-if="k === 'swap'" value="none">{{ t('rq.o.s.none') }}</option></select>
          </div>
          <p class="small muted">{{ t('rq.o.s.kinds_hint') }}</p>
          <div class="ox-panel-h rq-h2"><h2>{{ t('rq.o.s.rules') }}</h2></div>
          <label class="rq-setrow">{{ t('rq.o.s.notice') }}<input v-model.number="set.notice_days" type="number" min="0" max="60" :disabled="!owner" data-testid="rq-s-notice" /></label>
          <label class="rq-setrow">{{ t('rq.o.s.day_hours') }}<input v-model.number="set.day_hours" type="number" min="1" max="24" step="0.5" :disabled="!owner" /></label>
          <label class="rq-setrow">{{ t('rq.o.s.punch_flag') }}<input v-model.number="set.punch_flag" type="number" min="0" max="31" :disabled="!owner" /></label>
          <label class="rq-setrow">{{ t('jc.s.owner_over') }}<span class="rq-money">{{ currencySymbol(box?.currency) }}<MoneyBox v-model="set.owner_over" open @bad="badBox.owner_over = $event"
            :placeholder="set.owner_over_default != null ? t('jc.s.owner_default', { n: toMajor(set.owner_over_default) }) : ''" :disabled="!owner" data-testid="rq-s-owner-over" /></span></label>
          <label class="rq-setrow">{{ t('jc.s.advance_cap') }}<span class="rq-money">{{ currencySymbol(box?.currency) }}<MoneyBox v-model="set.advance_cap" open @bad="badBox.advance_cap = $event"
            :placeholder="t('jc.s.no_limit')" :disabled="!owner" data-testid="rq-s-advance-cap" /></span></label>
          <label class="rq-setrow">{{ t('jc.s.purchase_over') }}<span class="rq-money"><input v-model.number="set.purchase_over" type="number" min="0" max="100" :disabled="!owner" data-testid="rq-s-purchase-over" />%</span></label>
          <p class="small muted">{{ t('jc.s.hint') }}</p>
          <div class="rq-setrow">{{ t('rq.o.s.proof_days') }}
            <div class="ox-chips"><button v-for="d in [30, 90, 180, 365]" :key="d" type="button" :class="{ on: set.proof_days === d }" :disabled="!owner" @click="set.proof_days = d">{{ t('rq.n_days', { n: d }) }}</button></div></div>
          <div class="ox-panel-h rq-h2"><h2>{{ t('rq.o.s.blackout') }}</h2><button v-if="owner" class="btn small" type="button" data-testid="rq-s-blackout-add" @click="addBlackout">＋</button></div>
          <div v-for="(b, i) in set.blackout" :key="i" class="row rq-black">
            <input v-model="b.from" type="date" :disabled="!owner" /><input v-model="b.to" type="date" :min="b.from" :disabled="!owner" />
            <input v-model="b.note" maxlength="40" :placeholder="t('rq.o.s.blackout_ph')" :disabled="!owner" />
            <button v-if="owner" class="btn link" type="button" @click="set.blackout.splice(i, 1)">×</button>
          </div>
          <p class="small muted">{{ t('rq.o.s.blackout_hint') }}</p>
          <button v-if="owner" class="btn primary" :disabled="busy" data-testid="rq-s-save" @click="saveSettings">{{ t('rq.o.save') }}</button>
          <p v-else class="small muted">{{ t('rq.o.s.owner_only') }}</p>
        </div>
        <div class="ox-panel" data-testid="rq-types">
          <div class="ox-panel-h"><h2>{{ t('rq.o.s.types') }}</h2><span class="grow"></span>
            <button v-if="owner" class="btn small" data-testid="rq-type-new" @click="editingType = newType()">＋ {{ t('rq.o.s.type_new') }}</button></div>
          <div v-for="x in types" :key="x.id" class="rq-type" :data-type="x.code || x.name" :class="{ off: !x.active }">
            <span class="dot" :style="{ background: x.color || '#999' }"></span>
            <span class="grow"><b>{{ leaveName(x.code, x.name) }}</b>
              <span class="small muted"> · {{ x.paid ? t('rq.o.s.paid') : t('rq.b.unpaid') }}
                · {{ x.yearly !== null ? t('rq.o.s.yearly_n', { n: amountText(x.yearly, x.unit) }) : x.from_overtime ? t('rq.o.s.overtime') : x.each_max !== null ? t('rq.f.each_max', { n: amountText(x.each_max, x.unit) }) : t('rq.f.no_limit') }}
                <template v-if="x.after_months"> · {{ t('rq.o.s.after_n', { n: x.after_months }) }}</template>
                <template v-if="x.proof_over !== null"> · {{ x.proof_over ? t('rq.o.s.proof_n', { n: x.proof_over }) : t('rq.o.s.proof_always') }}</template>
                <template v-if="!x.active"> · {{ t('rq.o.s.off') }}</template></span></span>
            <button v-if="owner" class="btn link small" @click="editingType = { ...x }">{{ t('rq.o.edit') }}</button>
          </div>
          <form v-if="editingType" class="stack rq-typeform" data-testid="rq-type-form" @submit.prevent="saveType">
            <label>{{ t('rq.o.s.t_name') }}<input v-model="editingType.name" maxlength="20" :placeholder="editingType.code ? leaveName(editingType.code, '') : ''" data-testid="rq-type-name" /></label>
            <div class="row wrap">
              <label class="chk"><input v-model="editingType.paid" type="checkbox" /> {{ t('rq.o.s.paid') }}</label>
              <label class="chk"><input v-model="editingType.hours_ok" type="checkbox" /> {{ t('rq.o.s.hours_ok') }}</label>
              <label class="chk"><input v-model="editingType.active" type="checkbox" /> {{ t('rq.o.s.on') }}</label>
              <input v-model="editingType.color" type="color" :aria-label="t('rq.o.s.color')" />
            </div>
            <div class="row wrap">
              <label>{{ t('rq.o.s.t_yearly') }}<input :value="editingType.yearly ?? ''" type="number" min="0" max="400" step="0.5" data-testid="rq-type-yearly"
                @input="editingType.yearly = numOrNull(($event.target as HTMLInputElement).value)" /></label>
              <label>{{ t('rq.o.s.t_each') }}<input :value="editingType.each_max ?? ''" type="number" min="0" max="400" step="0.5"
                @input="editingType.each_max = numOrNull(($event.target as HTMLInputElement).value)" /></label>
              <label>{{ t('rq.o.s.t_after') }}<input v-model.number="editingType.after_months" type="number" min="0" max="120" /></label>
              <label>{{ t('rq.o.s.t_proof') }}<input :value="editingType.proof_over ?? ''" type="number" min="0" step="0.5"
                @input="editingType.proof_over = numOrNull(($event.target as HTMLInputElement).value)" /></label>
              <label>{{ t('rq.o.s.t_carry') }}<input v-model.number="editingType.carry_max" type="number" min="0" max="400" step="0.5" /></label>
              <label>{{ t('rq.o.s.t_grant') }}<select v-model="editingType.grant_on"><option value="jan1">{{ t('rq.o.s.jan1') }}</option><option value="hired">{{ t('rq.o.s.hired') }}</option></select></label>
            </div>
            <p class="small muted">{{ t('rq.o.s.t_hint') }}</p>
            <div class="row"><button class="btn primary" :disabled="busy || (!editingType.code && !editingType.name.trim())" data-testid="rq-type-save">{{ t('rq.o.save') }}</button>
              <button class="btn" type="button" @click="editingType = null">{{ t('cancel') }}</button></div>
          </form>
        </div>
      </section>
      <StoreRules v-if="tab === 'settings' && set" />
      <ActionsTab v-if="tab === 'discipline'" :open-id="Number(route.query.action) || null" @count="jgReview = $event" @settings="go('settings')" />
    </div>

    <PaySheet v-if="paying && one && one.money" :base="base" mode="pay" :name="one.user_name" :user-id="one.user_id" :request-id="one.id"
      :max="one.money.may_pay" :currency="one.money.currency" @done="paid" @close="paying = false" />
    <PaySheet v-if="supplying && one && one.purchase" :base="base" mode="supplier" :name="one.purchase.vendor || one.title" :user-id="one.user_id" :request-id="one.id"
      :vendor="one.purchase.vendor" :max="one.purchase.supplier_left" :currency="one.currency" @done="paid" @close="supplying = false" />

    <!-- writing one down for a person -->
    <div v-if="filing" class="sheet-mask" @click.self="filing = false">
      <div class="sheet ox-sheet" data-testid="rq-file-sheet">
        <div class="sheet-head row between"><h2>{{ t('rq.o.file') }}</h2><button class="btn link" :aria-label="t('close')" @click="filing = false">×</button></div>
        <div class="sheet-body stack">
          <p class="small muted">{{ t('rq.o.file_hint') }}</p>
          <div v-if="error" class="banner bad small">{{ error }}</div>
          <select v-model.number="fUser" data-testid="rq-file-user"><option :value="0">{{ t('rq.o.file_who') }}</option>
            <option v-for="p in filable" :key="p.id" :value="p.id">{{ p.name }} · {{ t('role.' + p.role) }}</option></select>
          <div class="ox-chips"><button v-for="k in fileKinds" :key="k" type="button" :class="{ on: fk === k }" :data-kind="k" @click="fk = k">{{ kindIcon[k] }} {{ t('rq.kind.' + k) }}</button></div>
          <LeaveForm v-if="fk === 'leave'" v-model="fLeave" :balances="fBalances" :mates="[]" :today="box?.today ?? ''" />
          <template v-else-if="fk === 'punch'">
            <input v-model="fPunch.day" type="date" />
            <div class="ox-chips"><button v-for="w in ['on', 'off', 'both'] as const" :key="w" type="button" :class="{ on: fPunch.which === w }" @click="fPunch.which = w">{{ t('rq.punch.' + w) }}</button></div>
            <div class="row"><input v-if="fPunch.which !== 'off'" v-model="fPunch.on" type="time" :aria-label="t('rq.f.on_at')" />
              <input v-if="fPunch.which !== 'on'" v-model="fPunch.off" type="time" :aria-label="t('rq.f.off_at')" /></div>
          </template>
          <OvertimeForm v-else-if="fk === 'overtime'" v-model="fOvertime" :today="box?.today ?? ''" />
          <AdvanceForm v-else-if="fk === 'advance'" v-model="fAdvance" :currency="box?.currency ?? ''" :today="box?.today ?? ''" />
          <ResignForm v-else-if="fk === 'resign'" v-model="fResign" today="" />
          <input v-else v-model="fTitle" maxlength="60" :placeholder="t('rq.f.title_ph')" data-testid="rq-file-title" />
          <textarea v-model="fBody" rows="2" maxlength="1000" :placeholder="t('rq.o.file_body')"></textarea>
          <button class="btn primary block" :disabled="busy || !fileOk" data-testid="rq-file-go" @click="file">{{ t('rq.o.file_go') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.rq-inbox { display: grid; grid-template-columns: 200px minmax(260px, 360px) minmax(0, 1fr); gap: 14px; align-items: start; }
.rq-inbox.all { grid-template-columns: minmax(300px, 420px) minmax(0, 1fr); }
.rq-inbox > * { min-width: 0; }
.rq-list { padding: 8px; display: grid; gap: 4px; }
.rq-order { margin: 4px 8px; }
.rq-filters { padding: 6px; margin: 0; }
.rq-filters select, .rq-filters input { flex: 1 1 120px; min-width: 0; }
.rq-item { display: grid; gap: 4px; border: 0; border-inline-start: 3px solid transparent; background: none; text-align: start; font: inherit; color: inherit; padding: 10px; border-radius: 8px; cursor: pointer; }
.rq-item:hover { background: #fbf4ea; }
.rq-item.on { background: var(--pink); border-inline-start-color: var(--brand); }
.rq-item-h { display: flex; gap: 6px; align-items: center; }
.rq-one { display: grid; gap: 10px; position: sticky; top: 12px; }
.rq-acts { display: flex; flex-wrap: wrap; gap: 8px; }
.rq-comment { gap: 8px; } .rq-comment input { flex: 1; min-width: 0; }
.rq-off { padding: 6px 0; border-bottom: 1px solid #f0e6d8; }
.rq-foot { padding: 10px 14px; margin: 0; }
.rq-entry { display: flex; gap: 10px; padding: 7px 0; border-bottom: 1px solid #f0e6d8; }
.rq-entry .ok { color: var(--ok); } .rq-entry .bad { color: var(--bad); }
.rq-adjust { margin-top: 12px; }
.rq-adjust .row > * { flex: 1; min-width: 0; }
.rq-setrow { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 8px 0; border-bottom: 1px solid #f0e6d8; flex-wrap: wrap; }
.rq-setrow input[type=number] { width: 90px; }
.rq-setrow select { width: auto; }
.rq-money { display: inline-flex; align-items: center; gap: 4px; }
.rq-money input[type=number] { width: 120px; }
.rq-h2 { margin-top: 18px; }
.rq-black { gap: 6px; margin-bottom: 6px; } .rq-black input { flex: 1 1 110px; min-width: 0; }
.rq-type { display: flex; align-items: center; gap: 10px; padding: 8px 0; border-bottom: 1px solid #f0e6d8; }
.rq-type.off { opacity: .55; }
.rq-type .dot { width: 10px; height: 10px; border-radius: 50%; flex: none; }
.rq-typeform { margin-top: 12px; padding: 12px; border: 1px solid var(--line); border-radius: 10px; background: #fff; }
.rq-typeform label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.rq-typeform .row.wrap > label { flex: 1 1 130px; }
.rq-typeform label.chk { display: flex; align-items: center; color: var(--ink); }
@media (max-width: 1180px) { .rq-inbox { grid-template-columns: 180px minmax(0, 1fr); } .rq-inbox .rq-one { grid-column: 1 / -1; position: static; } }
@media (max-width: 860px) { .rq-inbox, .rq-inbox.all { grid-template-columns: minmax(0, 1fr); } }
</style>
