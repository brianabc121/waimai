<script setup lang="ts">
// The rider sent to take bags over on the road (docs/RIDER_SWAP_DESIGN.md
// §4.4, mockup 04): one orange card per rider who broke down, with the
// meeting point, where that rider was last, and a row per bag. Typing the
// last 3 digits on a bag's ticket (or "已拿到" where the store does not
// check) makes that order this rider's at once; the change that comes with
// a bag is ticked as taken (JJ3). A bag not there stays the other rider's.
import { computed, reactive } from 'vue'
import { ApiError, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { telHref } from '../../dial'
import HandoffDigits from '../HandoffDigits.vue'
import { maskedNo, waitLeft } from '../../handoffCheck'
import '../../handoffWords'
import { mapsAt, mapsTo, minsSince, type SwapLine } from '../../riderSwap'
import { takeGroups } from '../../takeover'

const props = defineProps<{ swaps: SwapLine[]; currency: string; timezone?: string; now: number }>()
const emit = defineEmits<{ changed: [] }>()

// by the rider who broke down
const groups = computed(() => takeGroups(props.swaps))
const hm = (at: string | null | undefined) => at ? whenText(at, props.timezone).split(' ').pop() ?? '' : ''

// per bag: the change ticked, a message, the wait after wrong digits
// held: the digits typed (or "已拿到" tapped) before the change was ticked, sent once it is
const st = reactive<Record<number, { float: boolean; msg: string; bad: boolean; wait: string; busy: boolean; held?: string }>>({})
const of = (s: SwapLine) => (st[s.id] ??= { float: false, msg: '', bad: false, wait: '', busy: false })
// no signal says so in the rider's language, not "network error" (review R11 F03-11)
const errWords = (e: unknown) => e instanceof ApiError && e.code === 'NETWORK' ? t('offline') : (e as Error).message
const waiting = (s: SwapLine) => !!of(s).wait && new Date(of(s).wait).getTime() > props.now
// the digit boxes, emptied after a refusal so the rider can type again
const boxes: Record<number, { clear: () => void } | undefined> = {}
const keepBox = (id: number, el: unknown) => { boxes[id] = (el ?? undefined) as { clear: () => void } | undefined }
async function take(s: SwapLine, digits = '') {
  const x = of(s)
  // the digits stay as typed and go once the change is ticked: the boxes only send on a key, so ticking after the
  // hint did nothing (review R11 F03-10)
  if (s.float_with && s.float && !x.float) { x.msg = t('jj.t.float_need'); x.bad = true; x.held = digits; return }
  x.held = undefined
  x.busy = true; x.msg = ''; x.bad = false
  try {
    await post(`/rider/swaps/${s.id}/take`, { digits, float_taken: x.float })
    emit('changed')
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    const d = e instanceof ApiError ? e.details as { wait_until?: string } | undefined : undefined
    x.bad = true
    if (d?.wait_until) x.wait = d.wait_until
    x.msg = code === 'CHECK_WRONG' ? t('hc.bad.plain') : code === 'CHECK_REQUIRED' ? t('hc.required')
      : code === 'CHECK_WAIT' ? t('hc.wait', { time: waitLeft(d?.wait_until, props.now) })
      : code === 'FLOAT_CONFIRM' ? t('jj.t.float_need') : code === 'SWAP_GONE' ? t('jj.t.gone')
      : code === 'NOT_ASSIGNED' ? t('wk.reassigned') : errWords(e)
    if (code === 'SWAP_GONE' || code === 'NOT_ASSIGNED') emit('changed')
    boxes[s.id]?.clear()
  }
  x.busy = false
}
async function missed(s: SwapLine, why: 'bag' | 'nobody') {
  if (why === 'bag' && !confirm(t('jj.t.missed_q', { name: s.from_name }))) return
  const x = of(s)
  x.busy = true
  try {
    await post(`/rider/swaps/${s.id}/missed`, { why })
    emit('changed')
  } catch (e) { x.msg = errWords(e); x.bad = true }
  x.busy = false
}
// the change ticked after the hint: what was typed goes now
function ticked(s: SwapLine) {
  const x = of(s)
  if (x.float && x.held !== undefined && !x.busy) void take(s, x.held)
}
</script>

<template>
  <div v-for="g in groups" :key="g.id" class="card stack jj-take" data-testid="rider-takeover" :data-from="g.first.from_name">
    <div class="row between"><b>{{ t('jj.t.title', { name: g.first.from_name, n: g.n }) }}</b>
      <span v-if="g.going.length && g.first.eta_meet" class="small" data-testid="rider-takeover-eta">{{ t('jj.t.eta', { time: hm(g.first.eta_meet) }) }}</span></div>
    <template v-if="g.going.length">
      <div class="small"><span class="muted">{{ t('jj.t.meet') }}</span> <b>{{ g.first.meet_note || '—' }}</b></div>
      <div v-if="g.first.from_lat != null && g.first.from_lng != null" class="small">
        <a :href="mapsAt(g.first.from_lat, g.first.from_lng)" target="_blank" rel="noopener" data-testid="rider-takeover-where">{{ t('jj.t.where_now', { name: g.first.from_name, n: minsSince(g.first.from_at, now) }) }} ›</a></div>
      <div class="row">
        <a v-if="g.first.meet_lat != null && g.first.meet_lng != null" class="btn grow" :href="mapsTo(g.first.meet_lat, g.first.meet_lng)" target="_blank" rel="noopener" data-act="takeover-nav">{{ t('navigate') }}</a>
        <a v-if="g.first.from_phone" class="btn grow" :href="telHref(g.first.from_phone)">{{ t('jj.r.call', { name: g.first.from_name }) }}</a>
      </div>
      <div class="small muted">{{ t('jj.t.type') }}</div>
    </template>
    <div v-for="s in g.lines" :key="s.id" class="stack jj-row" data-testid="rider-takeover-bag" :data-order="s.public_no" :data-status="s.status">
      <div class="row between"><span><b>{{ s.public_no }}</b> <span class="small muted">· {{ s.bags }} {{ t('bags') }}</span></span>
        <span v-if="s.status === 'done'" class="tag ok" data-testid="rider-takeover-done">{{ t('jj.t.taken') }}</span>
        <span v-else-if="s.status === 'cancelled'" class="tag">{{ t('jj.t.off') }}</span>
        <span v-else-if="s.status === 'missed'" class="tag bad">{{ t('jj.t.missed_done') }}</span></div>
      <template v-if="s.status === 'going'">
        <div v-if="s.no_head" class="small hc-no">{{ maskedNo(s.no_head) }}</div>
        <label v-if="s.float_with && s.float" class="small jj-float"><input v-model="of(s).float" type="checkbox" data-testid="rider-takeover-float" @change="ticked(s)">
          {{ t('jj.t.float', { s: money(s.float, s.currency || currency) }) }}</label>
        <HandoffDigits v-if="s.check_on" :ref="el => keepBox(s.id, el)" :state="of(s).bad ? 'bad' : ''" :disabled="of(s).busy || waiting(s)" :label="s.public_no" @done="d => take(s, d)" />
        <button v-else class="btn primary block" :disabled="of(s).busy" data-testid="rider-takeover-got" @click="take(s)">{{ t('jj.t.got') }}</button>
        <div v-if="of(s).msg" class="banner small" :class="of(s).bad ? 'bad' : 'ok'" data-testid="rider-takeover-msg">{{ of(s).msg }}</div>
        <button class="btn link small" style="color: var(--bad)" :disabled="of(s).busy" data-testid="rider-takeover-missed" @click="missed(s, 'bag')">{{ t('jj.t.missed') }}</button>
      </template>
    </div>
    <template v-if="g.going.length">
      <div v-if="g.lost" class="banner warn small" data-testid="rider-takeover-lost">{{ t('jj.t.lost_sent', { name: g.first.from_name }) }}</div>
      <button v-else class="btn block" data-testid="rider-takeover-nobody" @click="missed(g.going[0], 'nobody')">{{ t('jj.t.lost', { name: g.first.from_name }) }}</button>
    </template>
    <b v-else-if="g.allTaken" class="jj-all" data-testid="rider-takeover-all">{{ t('jj.t.all') }}</b>
  </div>
</template>

<style scoped>
.jj-take { border: 2px solid #f0b46a; background: #fff7ea; }
.jj-row { padding: 8px 0 4px; border-top: 1px dashed #eed2a8; gap: 6px; }
.jj-float { display: flex; gap: 6px; align-items: center; font-weight: 700; color: #8a4b00; }
.jj-all { color: var(--ok); }
.hc-no { font-variant-numeric: tabular-nums; letter-spacing: .02em; }
</style>
