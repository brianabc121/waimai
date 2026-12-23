<script setup lang="ts">
// One request as the person and the approver read it (docs/STAFF_REQUEST_DESIGN.md
// §5, §6.4, §6.8, effect pictures 01, 04): when, what is left, notice, the
// person's bookings on those days, the clocking it puts right, the photos and
// what happened to it. The buttons are the page's own.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob } from '../../api'
import { money, t, whenText } from '../../i18n'
import { amountText, dayText, kindIcon, leaveName, leaveWhen, postsText, rqTitle, statusClass, statusText, swapShiftText,
  type ReceiptCall, type StaffMove, type StaffRequest, type SupplierPay } from '../../requests'
import { spanLabel, spanTimes, trimHours, type LeaveShift, type ShiftChoice } from '../../rota'
import MoneyBlock from './MoneyBlock.vue'
import './strings'
import '../rota/strings'

// choices: what the approver does with each shift of a leave (§6.4), keyed
// by the shift; calls: the word on each receipt of a claim (§7.2); the page
// sends them with "批准". The money's moves are the page's (MoneyBlock).
const props = defineProps<{ r: StaffRequest; side: 'office' | 'work'; choices?: Record<number, ShiftChoice>; calls?: Record<number, ReceiptCall>; busy?: boolean }>()
const emit = defineEmits<{ pay: []; cancel: [move: StaffMove]; answer: [move: StaffMove, got: boolean]; shoot: [receipt: number, file: File, sent: () => void]
  supplier: []; unsupplier: [pay: SupplierPay] }>()
const office = computed(() => props.side === 'office')
const l = computed(() => props.r.leave)
const look = computed(() => props.r.leave?.look)
const unit = computed(() => l.value?.quota_unit ?? 'day')
const trim = (n: number) => String(Math.round(n * 100) / 100)

// the photos: fetched with the session, shown as object URLs
const urls = ref<Record<number, string>>({})
async function loadFiles() {
  for (const f of props.r.files ?? []) {
    if (f.purged || urls.value[f.id]) continue
    const path = office.value ? `/merchant/branches/${props.r.branch_id}/request-files/${f.id}` : `/work/request-files/${f.id}`
    try { urls.value[f.id] = await blob(path) } catch { /* gone */ }
  }
}
watch(() => props.r.files, loadFiles, { immediate: true })
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) URL.revokeObjectURL(u) })
const big = ref<string | null>(null)

const punchTime = (iso: string | null) => iso ? whenText(iso) : t('rq.b.none')

// the leave's shifts: undecided ones take a choice (open by default)
const shifts = computed(() => look.value?.shifts ?? [])
const deciding = computed(() => office.value && !!props.choices && props.r.status === 'pending' && props.r.can_decide)
function choiceOf(s: LeaveShift): ShiftChoice {
  const c = props.choices!
  if (!c[s.id]) c[s.id] = { how: 'open', who: '' }
  return c[s.id]
}
const thin = (s: LeaveShift) => s.min > 0 && s.others < s.min
const howText = (s: LeaveShift) => s.how === 'assign' ? t('ro.l.given', { name: s.to ?? '' }) : t('ro.l.did_' + s.how)
// leaving (§7.7): the account now, and when they were taken off
const rs = computed(() => props.r.resign)
const dueText = (v: number, cur: string) => v < 0 ? t('jc.b.owes', { n: money(-v, cur) }) : v > 0 ? t('jc.b.owed', { n: money(v, cur) }) : t('jc.b.even')
</script>

<template>
  <div class="rq-body" :data-request="r.no">
    <div class="rq-h">
      <span class="rq-ic">{{ kindIcon[r.kind] }}</span>
      <h2>{{ rqTitle(r) }}</h2>
      <span class="rq-no">{{ r.no }}</span>
      <span class="ox-pill" :class="statusClass(r.status)" data-testid="rq-status">{{ statusText(r) }}</span>
    </div>
    <div v-if="office" class="rq-who small">
      <b>{{ r.user_name }}</b>
      <span v-if="postsText(r)" class="ox-tag">{{ postsText(r) }}</span>
      <span v-else class="ox-tag">{{ t('role.' + r.role) }}</span>
      <span v-if="r.hired_on" class="muted">{{ t('rq.b.hired', { day: r.hired_on }) }}</span>
      <span class="muted">· {{ whenText(r.submitted_at) }}</span>
      <span v-if="r.filed_by" class="muted">· {{ t('rq.b.filed_by', { name: r.filed_by }) }}</span>
    </div>

    <!-- a leave: when, what is left, notice, how often lately -->
    <div v-if="l" class="rq-tiles" data-testid="rq-leave">
      <div class="rq-tile">
        <span class="k">{{ t('rq.b.when') }}</span>
        <b>{{ leaveWhen(l) }}</b>
        <span class="s">{{ amountText(l.amount, unit) }}<template v-if="look && look.scheduled"> · {{ t('rq.b.work_days', { n: look.work_days.length }) }}</template></span>
      </div>
      <div class="rq-tile" data-testid="rq-balance">
        <span class="k">{{ leaveName(l.type_code, l.type_name) }}<template v-if="!l.paid"> · {{ t('rq.b.unpaid') }}</template></span>
        <b v-if="look && look.left !== null">{{ t('rq.b.left_to', { from: trim(look.left), to: trim(look.left_after ?? look.left) }) }}</b>
        <b v-else>{{ t('rq.b.no_limit') }}</b>
        <span v-if="look && look.over > 0" class="s bad" data-testid="rq-over">{{ t('rq.b.over', { n: amountText(look.over, unit) }) }}</span>
        <span v-else-if="look && !look.eligible" class="s bad">{{ t('rq.b.not_yet', { day: look.eligible_on ?? '' }) }}</span>
        <span v-else-if="look && look.left !== null" class="s ok">{{ t('rq.b.enough') }}</span>
      </div>
      <div v-if="look" class="rq-tile">
        <span class="k">{{ t('rq.b.ahead') }}</span>
        <b>{{ t('rq.n_days', { n: look.ahead }) }}</b>
        <span class="s" :class="look.notice_short ? 'bad' : 'ok'">{{ t(look.notice_short ? 'rq.b.notice_short' : 'rq.b.notice_ok', { n: look.notice_days }) }}</span>
      </div>
      <div v-if="look && office" class="rq-tile">
        <span class="k">{{ t('rq.b.recent') }}</span>
        <b>{{ t('rq.b.recent_n', { n: look.recent }) }}</b>
      </div>
    </div>
    <div v-if="l && l.cover_name" class="small">{{ t('rq.b.cover', { name: l.cover_name }) }}</div>
    <div v-if="l && l.back_on" class="small ok" data-testid="rq-back-on">{{ t('rq.b.back_on', { day: dayText(l.back_on) }) }}</div>

    <div v-if="r.title && r.kind !== 'other' && r.kind !== 'purchase'" class="rq-text"><b>{{ r.title }}</b></div>
    <div v-if="r.body" class="rq-text">{{ r.kind === 'other' ? '' : t('rq.b.reason') }}{{ r.body }}</div>

    <!-- what to watch for -->
    <div v-if="look && look.blackout.length" class="rq-warn bad" data-testid="rq-blackout">
      {{ t('rq.b.blackout') }} <span v-for="b in look.blackout" :key="b.from">{{ dayText(b.from) }}–{{ dayText(b.to) }} {{ b.note }}；</span></div>
    <div v-if="look && look.proof_needed" class="rq-warn" data-testid="rq-proof">
      {{ t('rq.b.proof', { due: look.proof_due ? whenText(look.proof_due) : '' }) }}</div>
    <div v-if="look && office && look.bookings.length" class="rq-warn" data-testid="rq-bookings">
      <b>{{ t('rq.b.bookings', { n: look.bookings.length }) }}</b>
      <div v-for="b in look.bookings" :key="b.order_id" class="small">{{ whenText(b.starts_at) }} · {{ b.service }} · {{ b.customer }} · {{ b.no }}</div>
      <div class="small muted">{{ t('rq.b.bookings_hint') }}</div>
    </div>
    <div v-if="look && office && !look.scheduled && !look.bookings.length" class="small muted">{{ t('rq.b.no_rota') }}</div>

    <!-- the shifts the leave takes, and what becomes of them (§6.4) -->
    <div v-if="shifts.length" class="rq-shifts" data-testid="rq-shifts">
      <b>{{ t(office ? 'ro.l.title' : 'ro.l.title_mine', { n: shifts.length }) }}</b>
      <div v-for="s in shifts" :key="s.id + s.day + s.start" class="rq-shift" :data-shift="s.id" :data-day="s.day">
        <div class="row between">
          <span><b>{{ dayText(s.day) }}</b> {{ spanLabel(s) }} {{ spanTimes(s) }}</span>
          <span v-if="office" class="small" :class="thin(s) ? 'bad' : 'muted'">{{ s.min ? t('ro.l.left_min', { n: s.others, min: s.min }) : t('ro.l.left', { n: s.others }) }}</span>
        </div>
        <div v-if="s.how" class="small" :class="s.how === 'keep' ? 'bad' : 'ok'" data-testid="rq-shift-how">{{ howText(s) }}</div>
        <div v-else-if="deciding && s.id" class="rq-how">
          <label class="chk"><input type="radio" value="open" :name="'how' + s.id" :checked="choiceOf(s).how === 'open'" data-how="open" @change="choiceOf(s).how = 'open'" /> {{ t('ro.l.open') }}</label>
          <label class="chk"><input type="radio" value="assign" :name="'how' + s.id" :checked="choiceOf(s).how === 'assign'" :disabled="!s.candidates?.length" data-how="assign"
            @change="choiceOf(s).how = 'assign'; choiceOf(s).who ||= s.candidates?.[0]?.who ?? ''" /> {{ t('ro.l.assign') }}</label>
          <select v-if="choiceOf(s).how === 'assign'" v-model="choiceOf(s).who" data-testid="rq-shift-who">
            <option v-for="c in s.candidates ?? []" :key="c.who" :value="c.who">{{ c.name }} · {{ t('ro.n_hours', { n: trimHours(c.hours) }) }}{{ c.over ? ' · ' + t('ro.l.over') : '' }}</option></select>
          <span v-if="!s.candidates?.length" class="small muted">{{ t('ro.l.nobody') }}</span>
          <label class="chk"><input type="radio" value="keep" :name="'how' + s.id" :checked="choiceOf(s).how === 'keep'" data-how="keep" @change="choiceOf(s).how = 'keep'" /> {{ t('ro.l.keep') }}</label>
        </div>
      </div>
    </div>

    <!-- a missed clocking: the shift it puts right -->
    <div v-if="r.punch" class="rq-tiles" data-testid="rq-punch">
      <div class="rq-tile">
        <span class="k">{{ t('rq.b.punch_day') }}</span>
        <b>{{ dayText(r.punch.day) }} · {{ t('rq.punch.' + r.punch.which) }}</b>
        <span class="s">{{ [r.punch.on && t('rq.b.on_at', { at: r.punch.on }), r.punch.off && t('rq.b.off_at', { at: r.punch.off })].filter(Boolean).join(' · ') }}</span>
      </div>
      <div v-if="r.punch_look" class="rq-tile">
        <span class="k">{{ t(r.punch_look.change === 'add' ? 'rq.b.punch_add' : 'rq.b.punch_edit') }}</span>
        <b v-if="r.punch_look.change === 'edit'">{{ punchTime(r.punch_look.started_at) }} – {{ punchTime(r.punch_look.ended_at) }}</b>
        <b v-else>{{ t('rq.b.punch_new') }}</b>
        <span v-if="r.punch_look.problem" class="s bad">{{ t('rq.e.PUNCH_' + r.punch_look.problem.toUpperCase()) }}</span>
      </div>
      <div v-if="r.punch_look && office" class="rq-tile">
        <span class="k">{{ t('rq.b.punch_month') }}</span>
        <b :class="{ bad: r.punch_look.flag }">{{ t('rq.b.times', { n: r.punch_look.month }) }}</b>
        <span v-if="r.punch_look.flag" class="s bad">{{ t('rq.b.punch_flag') }}</span>
      </div>
    </div>

    <!-- a swap: the shifts and who takes them (§6.7) -->
    <div v-if="r.swap" class="rq-tiles" data-testid="rq-swap">
      <div v-if="r.swap.shift" class="rq-tile">
        <span class="k">{{ r.swap.mode === 'pickup' ? t('rq.b.sw_open') : t('rq.b.sw_of', { name: r.user_name }) }}</span>
        <b>{{ swapShiftText(r.swap.shift) }}</b>
        <span class="s">{{ r.swap.mode === 'pickup' ? t('rq.b.sw_to', { name: r.user_name }) : r.swap.mode === 'swap' ? t('rq.b.sw_to', { name: r.swap.peer_name })
          : r.swap.to ? t('rq.b.sw_to', { name: r.swap.to_name }) : t('rq.b.sw_up') }}</span>
      </div>
      <div v-if="r.swap.with" class="rq-tile">
        <span class="k">{{ t('rq.b.sw_of', { name: r.swap.peer_name }) }}</span>
        <b>{{ swapShiftText(r.swap.with) }}</b>
        <span class="s">{{ t('rq.b.sw_to', { name: r.user_name }) }}</span>
      </div>
      <div v-if="office" class="rq-tile">
        <span class="k">{{ t('rq.b.sw_post') }}</span>
        <b :class="{ bad: !r.swap.same_post }" data-testid="rq-same-post">{{ t(r.swap.same_post ? 'rq.b.sw_same' : 'rq.b.sw_other') }}</b>
      </div>
    </div>
    <!-- overtime (§6.8) -->
    <div v-if="r.overtime" class="rq-tiles" data-testid="rq-overtime">
      <div class="rq-tile">
        <span class="k">{{ t('rq.b.when') }}</span>
        <b>{{ dayText(r.overtime.day) }} {{ r.overtime.start }}–{{ r.overtime.end }}</b>
        <span class="s">{{ amountText(r.overtime.hours ?? 0, 'hour') }}<template v-if="r.overtime.end <= r.overtime.start"> {{ t('rq.ot.next_day') }}</template></span>
      </div>
      <div class="rq-tile">
        <span class="k">{{ t('rq.b.ot_how') }}</span>
        <b>{{ t('rq.ot.' + r.overtime.pay + '_long') }}</b>
        <span class="s">{{ t('rq.ot.' + r.overtime.pay + '_hint') }}</span>
      </div>
    </div>

    <!-- borrowing, claims and purchases (§7) -->
    <MoneyBlock v-if="r.kind === 'advance' || r.kind === 'expense' || r.kind === 'purchase'" :r="r" :side="side" :calls="calls" :busy="busy"
      @pay="emit('pay')" @cancel="x => emit('cancel', x)" @answer="(x, got) => emit('answer', x, got)" @shoot="(id, f, sent) => emit('shoot', id, f, sent)"
      @supplier="emit('supplier')" @unsupplier="x => emit('unsupplier', x)" />

    <!-- leaving (§7.7) -->
    <div v-if="rs" class="rq-tiles" data-testid="rq-resign">
      <div class="rq-tile">
        <span class="k">{{ t('jc.z.last_day') }}</span>
        <b>{{ dayText(rs.last_day) }}</b>
        <span v-if="rs.done_at" class="s ok" data-testid="rq-resign-done">{{ t('jc.z.done', { at: whenText(rs.done_at) }) }}</span>
        <span v-else-if="r.status === 'approved'" class="s">{{ t('jc.z.pending') }}</span>
      </div>
      <div class="rq-tile">
        <span class="k">{{ t('jc.b.account') }}</span>
        <b :class="{ bad: rs.due !== 0 }" data-testid="rq-resign-due">{{ dueText(rs.due, rs.currency) }}</b>
        <span v-if="rs.unsettled" class="s bad">{{ t('jc.z.unsettled', { n: dueText(rs.unsettled, rs.currency) }) }}</span>
        <span v-else-if="rs.due !== 0 && !rs.done_at" class="s">{{ t('jc.z.square_first') }}</span>
      </div>
      <div v-if="!rs.done_at" class="rq-tile">
        <span class="k">{{ t('jc.z.shifts') }}</span>
        <b>{{ t('jc.z.shifts_n', { n: rs.shifts }) }}</b>
        <span class="s">{{ t('jc.z.shifts_hint') }}</span>
      </div>
    </div>

    <div v-if="r.revoke" class="rq-warn" data-testid="rq-revoke">
      <b>{{ t(r.revoke.from && l && r.revoke.from > l.from ? 'rq.b.back_early' : 'rq.b.call_off', { day: dayText(r.revoke.from) }) }}</b>
      <span v-if="r.revoke.note"> · {{ r.revoke.note }}</span>
    </div>

    <div v-if="r.files && r.files.length" class="rq-files" data-testid="rq-files">
      <template v-for="f in r.files" :key="f.id">
        <span v-if="f.purged" class="rq-gone small muted">{{ t('rq.b.purged') }}</span>
        <button v-else-if="urls[f.id]" class="rq-thumb" :data-file="f.id" @click="big = urls[f.id]"><img :src="urls[f.id]" alt="" /></button>
        <slot name="file" :file="f" />
      </template>
    </div>

    <ol v-if="r.steps && r.steps.length" class="rq-steps" data-testid="rq-steps">
      <li v-for="(s, i) in r.steps" :key="i" :data-step="s.action">
        <b>{{ s.by }} {{ t('rq.step.' + s.action) }}</b> <span class="small muted">{{ whenText(s.at) }}</span>
        <div v-if="s.note" class="small">{{ s.note }}</div>
      </li>
    </ol>

    <div v-if="big" class="sheet-mask" @click="big = null"><img class="rq-big" :src="big" alt="" /></div>
  </div>
</template>

<style scoped>
.rq-body { display: grid; gap: 10px; min-width: 0; }
.rq-h { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.rq-h h2 { font-size: 18px; margin: 0; color: #2f1810; }
.rq-ic { font-size: 20px; }
.rq-no { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
.rq-who { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.rq-tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 8px; }
.rq-tile { display: grid; gap: 2px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; min-width: 0; }
.rq-tile .k { font-size: 12.5px; color: var(--muted); }
.rq-tile b { font-size: 15px; overflow-wrap: anywhere; }
.rq-tile .s { font-size: 12.5px; color: var(--muted); }
.rq-tile .s.ok, .ok { color: var(--ok); } .rq-tile .s.bad, b.bad { color: var(--bad); }
.rq-text { border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; white-space: pre-wrap; overflow-wrap: anywhere; }
.rq-warn { border: 1px solid #f1d9a6; background: #fdf3df; color: #6b4a12; border-radius: 10px; padding: 8px 10px; font-size: 13.5px; }
.rq-warn.bad { border-color: #efb4ab; background: #fdecea; color: #b42318; }
.rq-files { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
.rq-thumb { width: 72px; height: 72px; border-radius: 8px; overflow: hidden; border: 1px solid var(--line); padding: 0; cursor: zoom-in; background: #f4ede3; }
.rq-thumb img { width: 100%; height: 100%; object-fit: cover; display: block; }
.rq-gone { width: 72px; height: 72px; border-radius: 8px; border: 1px dashed var(--line); display: grid; place-items: center; text-align: center; padding: 4px; }
.rq-steps { list-style: none; margin: 0; padding: 0 0 0 14px; border-inline-start: 2px solid var(--line); display: grid; gap: 8px; }
.rq-steps li { position: relative; }
.rq-steps li::before { content: ''; position: absolute; inset-inline-start: -21px; top: 5px; width: 10px; height: 10px; border-radius: 50%; background: var(--ok); }
.rq-shifts { display: grid; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; }
.rq-shift { display: grid; gap: 4px; padding: 6px 0; border-top: 1px solid #f0e6d8; }
.rq-how { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; font-size: 13.5px; }
.rq-how select { width: auto; max-width: 100%; }
.rq-big { max-width: 94vw; max-height: 88vh; margin: auto; border-radius: 8px; }
</style>
