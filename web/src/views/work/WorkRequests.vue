<script setup lang="ts">
// The person's requests (docs/STAFF_REQUEST_DESIGN.md §9, effect pictures 03,
// 04): on the workbench at the top of "我的", and in the back office's "我的申请"
// drawer. A new request, the person's requests going and done, one request
// with its steps, and what the person may still do with it (withdraw, put
// right and send again, call off a leave or come back early, add a photo,
// write a line).
import { computed, onMounted, ref, watch } from 'vue'
import { get, post, put } from '../../api'
import { sendFile } from '../../directUpload'
import { locale, t } from '../../i18n'
import { session } from '../../session'
import { amountText, dayText, kindIcon, leaveName, rqError, rqTitle, statusClass, statusText, swapWhat,
  type LeaveAsk, type LeaveBalance, type MyRequests, type OvertimeAsk, type PunchAsk, type RequestLeave, type RqKind, type StaffRequest,
  type SwapInput } from '../../requests'
import LeaveForm from '../request/LeaveForm.vue'
import OvertimeForm from '../request/OvertimeForm.vue'
import RequestBody from '../request/RequestBody.vue'
import SwapPick from './SwapPick.vue'
import { watermark } from './proofPhoto'
import '../request/strings'

const props = defineProps<{ openId?: number | null; desk?: boolean }>()
const emit = defineEmits<{ count: [todo: number] }>()
const bid = session.branchId!
const mine = ref<MyRequests | null>(null)
const balances = ref<LeaveBalance[]>([])
const error = ref('')
const busy = ref(false)

async function load() {
  try {
    mine.value = await get<MyRequests>(`/work/requests?branch=${bid}&lang=${locale.value}`)
    emit('count', mine.value.todo)
    error.value = ''
  } catch (e) { error.value = rqError(e) }
}
async function loadBalances() {
  try { balances.value = (await get<{ balances: LeaveBalance[] }>(`/work/leave-balance?branch=${bid}&lang=${locale.value}`)).balances } catch (e) { error.value = rqError(e) }
}
onMounted(async () => { await load(); if (props.openId) void openOne(props.openId) })
watch(() => props.openId, id => { if (id) void openOne(id) })

// ---- the sheets: my requests, a new one, one request ----
type View = 'list' | 'kinds' | 'form' | 'one'
const view = ref<View | null>(null)
const back = ref<View | null>(null)
const close = () => { view.value = null; one.value = null; void load() }
const filter = ref<'going' | 'done' | 'all'>('going')
const going = (r: StaffRequest) => r.status === 'peer' || r.status === 'pending' || r.status === 'returned' || (r.status === 'approved' && !!r.revoke)
const shown = computed(() => (mine.value?.items ?? []).filter(r => filter.value === 'all' || (filter.value === 'going') === going(r)))
const goingN = computed(() => (mine.value?.items ?? []).filter(going).length)
// todo is the sent back and the colleagues' asks; the asks show by themselves below
const returnedN = computed(() => (mine.value?.todo ?? 0) - (mine.value?.asks?.length ?? 0))
const latest = computed(() => mine.value?.items.find(going) ?? null)

// one request, with its steps and photos
const one = ref<StaffRequest | null>(null)
async function openOne(id: number) {
  error.value = ''
  try { one.value = await get<StaffRequest>(`/work/requests/${id}?lang=${locale.value}`); back.value = view.value === 'list' ? 'list' : null; view.value = 'one' }
  catch (e) { error.value = rqError(e) }
}
async function act(fn: () => Promise<unknown>, after?: () => Promise<void>) {
  busy.value = true; error.value = ''
  try { await fn(); await (after ? after() : one.value ? openOne(one.value.id) : load()) } catch (e) { error.value = rqError(e) }
  busy.value = false
}
// a colleague's swap: yes or no (§6.7)
const answer = (id: number, yes: boolean) => { if (yes || confirm(t('rq.w.ask_no_confirm'))) void act(() => post(`/work/requests/${id}/answer`, { yes }), view.value === 'one' ? () => openOne(id) : undefined) }
const withdraw = () => { if (one.value && confirm(t('rq.w.withdraw_confirm'))) void act(() => post(`/work/requests/${one.value!.id}/withdraw`)) }
const note = ref('')
const comment = () => { if (one.value && note.value.trim()) void act(() => post(`/work/requests/${one.value!.id}/comment`, { note: note.value }).then(() => { note.value = '' })) }
// call a leave off, or come back early: from the first day back
// (§6.6: a leave not started yet is called off whole; one started ends the
// day before the first day back, from tomorrow of its first day and from today on)
const revoking = ref(false), revokeFrom = ref(''), revokeNote = ref('')
const started = computed(() => !!one.value?.leave && !!mine.value && one.value.leave.from <= mine.value.today)
const revokeMin = computed(() => {
  const l = one.value?.leave
  if (!l || !mine.value) return ''
  const d = new Date(l.from + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() + 1)
  const next = d.toISOString().slice(0, 10)
  return next > mine.value.today ? next : mine.value.today
})
function startRevoke() {
  if (!one.value?.leave || !mine.value) return
  revokeFrom.value = started.value ? revokeMin.value : ''
  revokeNote.value = ''; revoking.value = true
}
const sendRevoke = () => { if (one.value) void act(() => post(`/work/requests/${one.value!.id}/revoke`, { from: started.value ? revokeFrom.value : '', note: revokeNote.value }).then(() => { revoking.value = false })) }
// a photo: a sick note, a receipt
async function shoot(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  const r = one.value
  if (!f || !r) return
  void act(async () => {
    const stamp = new Date().toLocaleString()
    const { photo } = await watermark(f, [`${r.branch_name} · ${session.user?.display_name ?? ''}`, `${stamp} · ${r.no}`])
    await sendFile(`/work/requests/${r.id}/files`, 'staff_proof', photo)
  })
}

// ---- a new request, or one sent back put right ----
const kind = ref<RqKind>('leave')
const editing = ref<number | null>(null)
const blankLeave = (): LeaveAsk => ({ type_id: balances.value.find(b => b.type.active)?.type.id ?? 0, unit: 'day', from: mine.value?.today ?? '', to: mine.value?.today ?? '', half: '', start: '', end: '', cover_id: null })
const leave = ref<LeaveAsk>({ type_id: 0, unit: 'day', from: '', to: '', half: '', start: '', end: '', cover_id: null })
const punch = ref<PunchAsk>({ day: '', which: 'off', on: '', off: '' })
const swap = ref<SwapInput>({ mode: 'swap', shift_id: 0, with_id: 0, to: 0 })
const overtime = ref<OvertimeAsk>({ day: '', start: '', end: '', pay: 'comp' })
const title = ref(''), body = ref('')
async function newOne() {
  editing.value = null; error.value = ''
  if (!balances.value.length) await loadBalances()
  view.value = 'kinds'
}
async function start(k: RqKind) {
  kind.value = k; title.value = ''; body.value = ''
  if (k === 'leave') { if (!balances.value.length) await loadBalances(); leave.value = blankLeave() }
  if (k === 'punch') punch.value = { day: mine.value?.today ?? '', which: 'off', on: '', off: '' }
  if (k === 'swap') swap.value = { mode: 'swap', shift_id: 0, with_id: 0, to: 0 }
  if (k === 'overtime') overtime.value = { day: mine.value?.today ?? '', start: '', end: '', pay: 'comp' }
  view.value = 'form'
}
async function edit() {
  const r = one.value
  if (!r) return
  if (!balances.value.length) await loadBalances()
  editing.value = r.id; kind.value = r.kind; title.value = r.title; body.value = r.body
  if (r.leave) leave.value = { type_id: r.leave.type_id, unit: r.leave.unit, from: r.leave.from, to: r.leave.to, half: (r.leave.half || '') as LeaveAsk['half'],
    start: r.leave.start ?? '', end: r.leave.end ?? '', cover_id: r.leave.cover_id }
  if (r.punch) punch.value = { ...r.punch }
  if (r.swap) swap.value = { mode: r.swap.mode, shift_id: r.swap.shift_id, with_id: r.swap.with_id ?? 0, to: r.swap.to ?? 0 }
  if (r.overtime) overtime.value = { day: r.overtime.day, start: r.overtime.start, end: r.overtime.end, pay: r.overtime.pay }
  view.value = 'form'
}
const preview = (a: LeaveAsk) => get<RequestLeave>(`/work/leave-preview?branch=${bid}&lang=${locale.value}&type=${a.type_id}&unit=${a.unit}&from=${a.from}&to=${a.to}&half=${a.half}&start=${a.start}&end=${a.end}`)
const canSend = computed(() => kind.value === 'leave' ? !!leave.value.type_id && !!leave.value.from
  : kind.value === 'punch' ? !!punch.value.day && (punch.value.which !== 'on' || !!punch.value.on) && (punch.value.which !== 'off' || !!punch.value.off) && (punch.value.which !== 'both' || (!!punch.value.on && !!punch.value.off))
  : kind.value === 'swap' ? !!swap.value.shift_id && (swap.value.mode !== 'swap' || !!swap.value.with_id)
  : kind.value === 'overtime' ? !!overtime.value.day && !!overtime.value.start && !!overtime.value.end
  : !!title.value.trim())
async function send() {
  const input = { branch_id: bid, kind: kind.value, title: title.value, body: body.value,
    leave: kind.value === 'leave' ? leave.value : undefined, punch: kind.value === 'punch' ? punch.value : undefined,
    swap: kind.value === 'swap' ? swap.value : undefined, overtime: kind.value === 'overtime' ? overtime.value : undefined }
  busy.value = true; error.value = ''
  try {
    const r = editing.value ? await put<StaffRequest>(`/work/requests/${editing.value}`, input) : await post<StaffRequest>('/work/requests', input)
    await load(); await openOne(r.id); back.value = 'list'
  } catch (e) { error.value = rqError(e) }
  busy.value = false
}
const who = computed(() => mine.value?.approvers.length ? mine.value.approvers.join('、') : t('rq.w.the_owner'))
const typeOf = (id: number) => balances.value.find(b => b.type.id === id)
const leftLine = computed(() => {
  const a = balances.value.find(b => b.type.code === 'annual' && b.left !== null)
  return a ? `${leaveName(a.type.code, a.type.name)} ${t('rq.f.left', { n: amountText(a.left!, a.type.unit) })}` : ''
})
onMounted(loadBalances)
</script>

<template>
  <div class="card stack wr" data-testid="my-requests">
    <div class="row between">
      <b class="wr-h">📄 {{ t('rq.w.title') }}</b>
      <button v-if="mine && !mine.owner && mine.kinds.length" class="btn primary small" data-testid="rq-new" @click="newOne">＋ {{ t('rq.w.new') }}</button>
    </div>
    <button v-if="mine?.on_leave" class="wr-leave" data-testid="rq-on-leave" @click="openOne(mine.on_leave.request_id)">
      🏖️ {{ t('rq.w.on_leave', { name: leaveName(mine.on_leave.type_code, mine.on_leave.type_name), day: dayText(mine.on_leave.last) }) }}</button>
    <button class="row between wr-row" data-testid="rq-mine" @click="view = 'list'; filter = goingN ? 'going' : 'all'">
      <span>{{ t('rq.w.mine') }}</span>
      <span class="muted"><span v-if="returnedN" class="wr-dot"></span>{{ returnedN ? t('rq.w.n_returned', { n: returnedN }) : mine?.open ? t('rq.w.n_open', { n: mine.open }) : leftLine || t('rq.w.none') }}
        <span class="rtl-flip">›</span></span>
    </button>
    <div v-for="a in mine?.asks ?? []" :key="a.id" class="wr-ask" data-testid="rq-ask" :data-no="a.no">
      <button class="wr-ask-t" @click="openOne(a.id)">🔁 {{ t('rq.w.ask_line', { name: a.user_name }) }} <b>{{ a.swap ? swapWhat(a.swap) : a.no }}</b></button>
      <div class="row"><button class="btn primary small" :disabled="busy" data-testid="rq-ask-yes" @click="answer(a.id, true)">{{ t('rq.w.ask_yes') }}</button>
        <button class="btn small" :disabled="busy" data-testid="rq-ask-no" @click="answer(a.id, false)">{{ t('rq.w.ask_no') }}</button></div>
    </div>
    <button v-if="latest && latest.status === 'returned'" class="wr-returned" data-testid="rq-returned" @click="openOne(latest.id)">
      {{ rqTitle(latest) }} · {{ statusText(latest) }} <span class="rtl-flip">›</span></button>
    <p v-if="mine?.owner" class="small muted">{{ t('rq.w.owner_hint') }}</p>
    <div v-if="error && !view" class="banner bad small">{{ error }}</div>
  </div>

  <div v-if="view" class="sheet-mask wr-mask" @click.self="close">
    <div class="sheet wr-sheet" data-testid="rq-sheet" :data-view="view">
      <div class="sheet-head row between">
        <button v-if="view !== 'list' && (view !== 'one' || back)" class="btn link wr-back" data-testid="rq-back"
          @click="view === 'form' ? (view = editing ? 'one' : 'kinds') : view === 'one' ? (view = 'list', void load()) : (view = 'list')">‹</button>
        <h2 class="grow">{{ view === 'list' ? t('rq.w.mine') : view === 'kinds' ? t('rq.w.new') : view === 'form' ? t('rq.kind.' + kind) : one?.no }}</h2>
        <button v-if="view === 'list' && mine && !mine.owner && mine.kinds.length" class="btn primary small" @click="newOne">＋ {{ t('rq.w.new') }}</button>
        <button class="btn link" :aria-label="t('close')" @click="close">×</button>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad small" data-testid="rq-error">{{ error }}</div>

        <!-- my requests -->
        <template v-if="view === 'list'">
          <div class="seg">
            <button :class="{ on: filter === 'going' }" data-filter="going" @click="filter = 'going'">{{ t('rq.w.going') }} {{ goingN || '' }}</button>
            <button :class="{ on: filter === 'done' }" data-filter="done" @click="filter = 'done'">{{ t('rq.w.done') }}</button>
            <button :class="{ on: filter === 'all' }" data-filter="all" @click="filter = 'all'">{{ t('rq.w.all') }}</button>
          </div>
          <button v-for="r in shown" :key="r.id" class="wr-item" :data-no="r.no" @click="openOne(r.id)">
            <span class="row between"><b>{{ kindIcon[r.kind] }} {{ rqTitle(r) }}</b><span class="ox-pill" :class="statusClass(r.status)">{{ statusText(r) }}</span></span>
            <span class="small muted">{{ r.no }}<template v-if="r.leave"> · {{ dayText(r.leave.from) }}</template><template v-if="r.decided_by"> · {{ r.decided_by }}</template></span>
          </button>
          <p v-if="!shown.length" class="muted small wr-empty">{{ t('rq.w.empty') }}</p>
        </template>

        <!-- which kind -->
        <template v-else-if="view === 'kinds' && mine">
          <div class="wr-kinds">
            <button v-for="k in mine.kinds" :key="k" class="wr-kind" :data-kind="k" @click="start(k)">
              <span class="ic">{{ kindIcon[k] }}</span><b>{{ t('rq.kind.' + k) }}</b>
              <span class="small muted">{{ k === 'leave' && leftLine ? leftLine : t('rq.kind_hint.' + k) }}</span>
            </button>
          </div>
          <p class="small muted center">{{ t('rq.w.kinds_hint') }}</p>
        </template>

        <!-- the form -->
        <template v-else-if="view === 'form' && mine">
          <LeaveForm v-if="kind === 'leave'" v-model="leave" :balances="balances" :mates="mine.mates" :today="mine.today" :preview="preview" />
          <template v-else-if="kind === 'punch'">
            <label class="wr-l">{{ t('rq.f.punch_day') }}<input v-model="punch.day" type="date" :max="mine.today" data-testid="pf-day" /></label>
            <div class="seg">
              <button v-for="w in ['on', 'off', 'both'] as const" :key="w" type="button" :class="{ on: punch.which === w }" :data-which="w" @click="punch.which = w">{{ t('rq.punch.' + w) }}</button>
            </div>
            <div class="row wr-times">
              <label v-if="punch.which !== 'off'" class="wr-l">{{ t('rq.f.on_at') }}<input v-model="punch.on" type="time" data-testid="pf-on" /></label>
              <label v-if="punch.which !== 'on'" class="wr-l">{{ t('rq.f.off_at') }}<input v-model="punch.off" type="time" data-testid="pf-off" /></label>
            </div>
            <p class="small muted">{{ t('rq.f.punch_hint') }}</p>
          </template>
          <SwapPick v-else-if="kind === 'swap'" v-model="swap" :mates="mine.mates" />
          <OvertimeForm v-else-if="kind === 'overtime'" v-model="overtime" :today="mine.today" />
          <label v-else class="wr-l">{{ t('rq.f.title') }}<input v-model="title" maxlength="60" data-testid="rq-title" :placeholder="t('rq.f.title_ph')" /></label>
          <label class="wr-l">{{ t(kind === 'other' ? 'rq.f.body_other' : 'rq.f.body') }}
            <textarea v-model="body" rows="3" maxlength="1000" data-testid="rq-body" :placeholder="t(kind === 'leave' ? 'rq.f.body_ph' : 'rq.f.body_ph2')"></textarea></label>
          <p v-if="kind === 'leave' && typeOf(leave.type_id)?.type.proof_over !== null" class="small muted">{{ t('rq.f.photo_after') }}</p>
          <button class="btn primary block big" :disabled="busy || !canSend" data-testid="rq-send" @click="send">{{ t(editing ? 'rq.w.send_again' : 'rq.w.send') }}</button>
          <p class="small muted center">{{ kind === 'swap' && swap.mode !== 'pickup' && (swap.mode === 'swap' || swap.to) ? t('rq.w.goes_peer', { who }) : t('rq.w.goes_to', { who }) }}</p>
        </template>

        <!-- one request -->
        <template v-else-if="view === 'one' && one">
          <RequestBody :r="one" side="work" />
          <div v-if="one.can_answer" class="row wr-answer" data-testid="rq-answer">
            <button class="btn primary" :disabled="busy" data-testid="rq-answer-yes" @click="answer(one.id, true)">{{ t('rq.w.ask_yes') }}</button>
            <button class="btn" :disabled="busy" data-testid="rq-answer-no" @click="answer(one.id, false)">{{ t('rq.w.ask_no') }}</button>
          </div>
          <div v-if="one.mine" class="wr-acts">
            <button v-if="one.can_edit" class="btn primary" data-testid="rq-edit" @click="edit">{{ t('rq.w.edit') }}</button>
            <label v-if="one.can_file" class="btn" data-testid="rq-photo">📷 {{ t('rq.w.photo') }}
              <input type="file" accept="image/*" capture="environment" hidden @change="shoot" /></label>
            <button v-if="one.can_revoke" class="btn" data-testid="rq-revoke-ask" @click="startRevoke">{{ t('rq.w.revoke') }}</button>
            <button v-if="one.can_withdraw" class="btn danger" data-testid="rq-withdraw" :disabled="busy" @click="withdraw">{{ t('rq.w.withdraw') }}</button>
          </div>
          <div v-if="revoking && one.leave" class="wr-revoke stack" data-testid="rq-revoke-form">
            <label v-if="started" class="wr-l">{{ t('rq.w.revoke_from') }}
              <input v-model="revokeFrom" type="date" :min="revokeMin" :max="one.leave.to" data-testid="rq-revoke-from" /></label>
            <p class="small muted">{{ started ? t('rq.w.revoke_early', { day: dayText(revokeFrom) }) : t('rq.w.revoke_all') }}</p>
            <input v-model="revokeNote" maxlength="500" :placeholder="t('rq.w.revoke_note')" />
            <div class="row"><button class="btn primary" :disabled="busy" data-testid="rq-revoke-send" @click="sendRevoke">{{ t('rq.w.revoke_send') }}</button>
              <button class="btn" @click="revoking = false">{{ t('cancel') }}</button></div>
          </div>
          <form v-if="one.mine" class="row wr-note" @submit.prevent="comment">
            <input v-model="note" maxlength="500" :placeholder="t('rq.w.note_ph')" data-testid="rq-note" />
            <button class="btn" :disabled="busy || !note.trim()" data-testid="rq-note-send">{{ t('rq.w.note_send') }}</button>
          </form>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wr { gap: 6px; }
.wr-h { font-size: 16px; }
.wr-row, .wr-item, .wr-kind, .wr-leave, .wr-returned { border: 0; background: none; font: inherit; text-align: start; cursor: pointer; color: inherit; width: 100%; }
.wr-row { padding: 10px 0 4px; border-top: 1px solid var(--line); }
.wr-dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--bad); margin-inline-end: 6px; }
.wr-leave { border: 1px solid #bfe0bb; background: #eef8ec; color: #2f7a2a; border-radius: 10px; padding: 8px 12px; font-weight: 600; }
.wr-returned { border: 1px solid #efb4ab; background: #fdecea; color: #b42318; border-radius: 10px; padding: 8px 12px; font-weight: 600; }
.wr-sheet { height: 92vh; max-height: 92vh; }
.wr-sheet .sheet-head { gap: 8px; }
.wr-sheet .sheet-head h2 { margin: 0; font-size: 17px; }
.wr-back { font-size: 22px; padding: 0 8px 0 0; }
.wr-item { display: grid; gap: 4px; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; background: #fff; }
.wr-empty, .center { text-align: center; }
.wr-kinds { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
.wr-kind { display: grid; justify-items: center; gap: 4px; border: 1px solid var(--line); border-radius: 14px; padding: 14px 6px; background: #fff; text-align: center; }
.wr-kind .ic { font-size: 28px; }
.wr-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.wr-l input, .wr-l textarea { color: var(--ink); }
.wr-times { gap: 10px; } .wr-times > * { flex: 1; }
.wr-acts { display: flex; flex-wrap: wrap; gap: 8px; }
.wr-revoke { border: 1px solid var(--line); border-radius: 12px; padding: 10px; background: #fffaf3; }
.wr-note { gap: 8px; } .wr-note input { flex: 1; min-width: 0; }
.wr-ask { display: grid; gap: 6px; border: 1px solid #f3cf8f; background: #fff7e6; border-radius: 10px; padding: 8px 12px; }
.wr-ask-t { border: 0; background: none; font: inherit; text-align: start; cursor: pointer; color: inherit; padding: 0; }
.wr-answer { gap: 8px; }
.seg { display: flex; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; padding: 0; background: #fff; }
.seg button { flex: 1; min-height: 38px; border: 0; border-radius: 0; padding: 6px 8px; background: #fff; color: var(--ink); font: inherit; cursor: pointer; }
.seg button + button { border-inline-start: 1px solid var(--line); }
.seg button.on { background: var(--brand-soft, #fff1ea); color: var(--brand); font-weight: 700; }
</style>
