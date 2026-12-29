<script setup lang="ts">
// 用户 (docs/USER_LEVEL_DESIGN.md §11.4, §12): find a customer, see how their
// level came about line by line, and what the platform may do to one
// customer: add or take points, freeze, "没问题", "确认刷分", yes or no to a
// level it confirms. Each counts at once, for that customer alone.
import { computed, onMounted, ref, watch } from 'vue'
import { couponTitle } from '../../../coupons'
import { t } from '../../../i18n'
import { money } from '../../../moneyFmt'
import { latest, stableKey } from '../../../retry'
import { count, fmtDate, fmtDateTime } from '../util'
import {
  LV_CLASSES, adjustLevel, clearSuspect, confirmSpam, confirmTop, freezeLevel, levelRecords, levelUser, levelUsers, lv,
  type LvRecord, type LvUser, type LvUserRow,
} from './levels'

const props = defineProps<{ pick: number }>()
const emit = defineEmits<{ changed: [] }>()

const q = ref(''), filter = ref<'' | 'suspect' | 'top' | 'frozen'>('')
const users = ref<LvUserRow[]>([]), cur = ref<LvUser | null>(null)
const error = ref(''), busy = ref(false)
const say = (e: unknown) => { error.value = (e as Error).message }
const colorOf = (n: number) => lv.page?.rules.levels[n - 1]?.color ?? '#8a8a8a'

let seq = 0
async function load() {
  const mine = ++seq
  try {
    const out = await levelUsers(q.value.trim(), filter.value)
    if (mine === seq) users.value = out.users
  } catch (e) { say(e) }
}
let timer = 0
watch(q, () => { window.clearTimeout(timer); timer = window.setTimeout(load, 300) })
watch(filter, load)
// the customer on the page is the last one asked for, and while they are on
// their way nothing can be done to the one still shown (review d70f746 F23-1:
// points meant for one went to the next)
const turn = latest()
const opening = ref(0)
async function open(id: number) {
  const mine = turn.next()
  error.value = ''; mode.value = ''; picked.value = []; opening.value = id
  try {
    const u = await levelUser(id)
    if (mine()) cur.value = u
  } catch (e) { if (mine()) say(e) } finally { if (mine()) opening.value = 0 }
}
onMounted(() => { void load(); if (props.pick) void open(props.pick) })
watch(() => props.pick, id => { if (id) void open(id) })

// ---- what the platform does to this one ----
const mode = ref<'' | 'adjust' | 'freeze' | 'spam'>('')
const points = ref<number | null>(null), note = ref(''), shown = ref(''), days = ref(30), picked = ref<number[]>([])
function start(m: 'adjust' | 'freeze' | 'spam') {
  mode.value = m; error.value = ''
  points.value = null; note.value = ''; shown.value = ''; days.value = m === 'spam' ? 0 : 30
  if (m !== 'spam') picked.value = []
}
async function act(call: (id: number) => Promise<LvUser>) {
  const u = cur.value
  if (busy.value || opening.value || !u) return
  busy.value = true; error.value = ''
  const mine = turn.next()
  try {
    const after = await call(u.customer_id)
    if (mine()) { cur.value = after; mode.value = ''; picked.value = [] }
    void load()
    emit('changed')
  } catch (e) {
    // said of whom, when the next one is on the page by then (review bea0966 F20…F13-13: nothing was)
    if (mine()) say(e)
    else error.value = `${u.nickname || t('ad.lv.u_noname')}：${(e as Error).message}`
  } finally { busy.value = false }
}
// one key for one change: sent again after an answer that was lost, it is
// counted once (review d70f746 F23-6); done, the same points may be given again
const adjustKey = stableKey()
const doAdjust = () => act(async id => {
  const n = Math.round(Number(points.value) || 0)
  const u = await adjustLevel(id, n, note.value, shown.value, adjustKey.for([id, n, note.value, shown.value]))
  adjustKey.done()
  return u
})
const doFreeze = () => act(id => freezeLevel(id, days.value, note.value))
const doUnfreeze = () => act(id => freezeLevel(id, 0, ''))
const doSpam = () => act(id => confirmSpam(id, picked.value, note.value, shown.value, days.value))
function doOK() { if (window.confirm(t('ad.lv.sure_ok'))) void act(clearSuspect) }
function doTop(yes: boolean) { if (yes || window.confirm(t('ad.lv.sure_top_no'))) void act(id => confirmTop(id, yes)) }
const blocked = computed(() => busy.value || !!opening.value)
const curName = computed(() => cur.value?.nickname || t('ad.lv.u_noname'))

// ---- the older lines of the record ----
const reading = ref(false)
async function older() {
  const u = cur.value, last = u?.records[u.records.length - 1]
  if (!u || !last || reading.value) return
  reading.value = true
  try {
    const r = await levelRecords(u.customer_id, last.id)
    if (cur.value === u) { u.records.push(...r.records); u.more = r.more }
  } catch (e) { say(e) } finally { reading.value = false }
}

const frozen = computed(() => !!cur.value && (cur.value.forever || !!cur.value.frozen_until))
// the lines "确认刷分" may take out: live ones that earned by an act
const NOT_GAMED = 'adjust strike removed meetup_noshow'.split(' ')
const canPick = (x: LvRecord) => !x.struck && !x.void && !NOT_GAMED.includes(x.kind)
function toggle(x: LvRecord) {
  const i = picked.value.indexOf(x.id)
  if (i >= 0) picked.value.splice(i, 1); else picked.value.push(x.id)
}
const pickedPts = computed(() => (cur.value?.records ?? []).filter(x => picked.value.includes(x.id)).reduce((a, x) => a + x.pts, 0))

// ---- the record in words ----
function what(x: LvRecord): string {
  const k = x.kind === 'post' && x.flag ? 'post_order' : x.kind
  return t('ad.lv.k.' + k, { n: x.n })
}
function detail(x: LvRecord): string {
  const out: string[] = []
  if (x.title) out.push(x.title)
  if (x.kind === 'order') {
    out.push(money(x.amount, x.currency || 'PHP'))
    if (x.flag) out.push(t('ad.lv.k_staff'))
  }
  return out.join(' · ')
}
function notes(x: LvRecord): string[] {
  const out: string[] = []
  if (x.struck) out.push(t('ad.lv.v.struck'))
  else if (x.void) out.push(t('ad.lv.v.' + x.void))
  else if (x.why) out.push(t('ad.lv.w.' + x.why, { raw: x.raw }))
  if (x.note) out.push(x.note)
  if (x.shown) out.push(t('ad.lv.shown', { s: x.shown }))
  return out
}
const signed = (n: number) => (n > 0 ? '+' + count(n) : n < 0 ? '−' + count(-n) : '0')
const capOf = (c: string) => lv.page?.rules.caps[c] ?? 0
</script>

<template>
  <div class="cols users">
    <div class="card list">
      <input v-model="q" type="search" :placeholder="t('ad.lv.search')" data-testid="lv-q" />
      <div class="seg light">
        <button type="button" :class="{ on: filter === '' }" data-testid="lv-f-all" @click="filter = ''">{{ t('ad.lv.f_all') }}</button>
        <button type="button" :class="{ on: filter === 'suspect' }" data-testid="lv-f-suspect" @click="filter = 'suspect'">{{ t('ad.lv.f_suspect', { n: lv.page?.suspect ?? 0 }) }}</button>
        <button type="button" :class="{ on: filter === 'top' }" data-testid="lv-f-top" @click="filter = 'top'">{{ t('ad.lv.f_top', { n: lv.page?.top_wait ?? 0 }) }}</button>
        <button type="button" :class="{ on: filter === 'frozen' }" data-testid="lv-f-frozen" @click="filter = 'frozen'">{{ t('ad.lv.f_frozen', { n: lv.page?.frozen ?? 0 }) }}</button>
      </div>
      <p v-if="!users.length" class="muted small" data-testid="lv-users-none">{{ t('ad.lv.u_none') }}</p>
      <button v-for="u in users" :key="u.customer_id" type="button" class="urow" :class="{ on: cur?.customer_id === u.customer_id }" data-testid="lv-user" :data-id="u.customer_id" :data-level="u.level"
        :data-growth="u.growth" @click="open(u.customer_id)">
        <span class="lvb" :style="{ background: colorOf(u.level) }">Lv{{ u.level }}</span>
        <span class="grow who"><b>{{ u.nickname || t('ad.lv.u_noname') }}</b><small class="muted">{{ u.phone }}<template v-if="u.handle"> · @{{ u.handle }}</template></small></span>
        <span class="tags">
          <span v-if="u.suspect" class="tag warn">{{ t('ad.lv.t_suspect') }}</span>
          <span v-if="u.top_wait" class="tag brand">{{ t('ad.lv.t_top') }}</span>
          <span v-if="u.forever || u.frozen_until" class="tag info">{{ u.forever ? t('ad.lv.t_forever') : t('ad.lv.t_frozen', { d: fmtDate(u.frozen_until) }) }}</span>
        </span>
        <b class="g">{{ count(u.growth) }}</b>
      </button>
    </div>

    <div class="col">
      <div v-if="error" class="banner bad" data-testid="lv-user-error">{{ error }}</div>
      <div v-if="!cur" class="card muted small" data-testid="lv-user-pick">{{ t('ad.lv.u_pick') }}</div>
      <template v-else>
        <div class="card" data-testid="lv-detail" :data-id="cur.customer_id" :data-level="cur.level" :data-growth="cur.growth" :data-opening="opening || null">
          <div class="row wrap top">
            <span class="lvb big" :style="{ background: colorOf(cur.level) }" data-testid="lv-detail-level">Lv{{ cur.level }}</span>
            <div class="grow who"><b>{{ cur.nickname || t('ad.lv.u_noname') }}</b>
              <small class="muted">{{ cur.phone }}<template v-if="cur.handle"> · @{{ cur.handle }}</template><template v-if="cur.country"> · {{ cur.country }}</template> · {{ t('ad.lv.joined', { d: fmtDate(cur.joined_at) }) }}</small></div>
            <div class="total"><b data-testid="lv-detail-growth">{{ count(cur.growth) }}</b><small class="muted">{{ t('ad.lv.growth') }}</small></div>
          </div>
          <p class="small muted line">{{ cur.computed_at ? t('ad.lv.computed', { t: fmtDateTime(cur.computed_at) }) : t('ad.lv.not_computed') }}
            <template v-if="cur.reach !== cur.level"> · {{ t('ad.lv.reach', { n: cur.reach }) }}</template>
            <template v-if="cur.hold_until && new Date(cur.hold_until).getTime() > Date.now()"> · {{ t('ad.lv.hold_until', { d: fmtDate(cur.hold_until) }) }}</template>
            <template v-if="cur.warn_at"> · {{ t('ad.lv.warned', { d: fmtDate(cur.warn_at) }) }}</template></p>
          <p v-if="cur.waiting" class="note small" data-testid="lv-detail-waiting">{{ t('ad.lv.u_waiting') }}</p>
          <p v-if="cur.score.growth !== cur.growth" class="note small" data-testid="lv-detail-rules">{{ t('ad.lv.u_rules', { kept: count(cur.growth), now: count(cur.score.growth) }) }}</p>

          <div v-if="cur.suspect_at" class="box warn" data-testid="lv-detail-suspect">
            <b>{{ t('ad.lv.why') }}</b>
            <div v-if="cur.suspect_why?.gain" class="small">· {{ t('ad.lv.why_gain', { week: count(cur.suspect_why.week), avg: count(cur.suspect_why.average) }) }}</div>
            <div v-if="cur.suspect_why?.store" class="small">· {{ t('ad.lv.why_store', { share: cur.suspect_why.share ?? 0, name: cur.suspect_why.store_name ?? '', days: cur.suspect_why.store_days ?? 0 }) }}</div>
            <div v-if="cur.suspect_why?.crowd_new" class="small">· {{ t('ad.lv.why_crowd_new', { pts: count(cur.suspect_why.crowd_pts ?? 0), times: count(cur.suspect_why.crowd_times ?? 0), n: count(cur.suspect_why.crowd_by_new ?? 0) }) }}</div>
            <div v-if="cur.suspect_why?.crowd_same" class="small">· {{ t('ad.lv.why_crowd_same', { pts: count(cur.suspect_why.crowd_pts ?? 0), times: count(cur.suspect_why.crowd_times ?? 0), n: count(cur.suspect_why.crowd_by_top ?? 0), people: count(cur.suspect_why.crowd_people ?? 0) }) }}</div>
            <div class="small muted">{{ t('ad.lv.why_stop') }}</div>
          </div>
          <div v-if="cur.top_wait" class="box" data-testid="lv-detail-top">{{ t('ad.lv.top_why', { n: cur.reach }) }}</div>
          <div v-if="frozen" class="box cool" data-testid="lv-detail-frozen"><b>{{ cur.forever ? t('ad.lv.t_forever') : t('ad.lv.t_frozen', { d: fmtDate(cur.frozen_until) }) }}</b>
            <div v-if="cur.frozen_reason" class="small">{{ t('ad.lv.frozen_why', { r: cur.frozen_reason }) }}</div></div>

          <div class="row wrap acts">
            <template v-if="cur.suspect_at">
              <button type="button" class="btn small" :disabled="blocked" data-testid="lv-act-ok" @click="doOK">{{ t('ad.lv.act_ok') }}</button>
            </template>
            <template v-if="cur.top_wait">
              <button type="button" class="btn small primary" :disabled="blocked" data-testid="lv-act-top-yes" @click="doTop(true)">{{ t('ad.lv.act_top_yes', { n: cur.reach }) }}</button>
              <button type="button" class="btn small" :disabled="blocked" data-testid="lv-act-top-no" @click="doTop(false)">{{ t('ad.lv.act_top_no') }}</button>
            </template>
            <button type="button" class="btn small" :disabled="blocked" data-testid="lv-act-adjust" @click="start('adjust')">{{ t('ad.lv.act_adjust') }}</button>
            <button v-if="frozen" type="button" class="btn small" :disabled="blocked" data-testid="lv-act-unfreeze" @click="doUnfreeze">{{ t('ad.lv.act_unfreeze') }}</button>
            <button v-else type="button" class="btn small" :disabled="blocked" data-testid="lv-act-freeze" @click="start('freeze')">{{ t('ad.lv.act_freeze') }}</button>
            <button type="button" class="btn small" :class="{ primary: mode === 'spam' }" :disabled="blocked" data-testid="lv-act-spam" @click="mode === 'spam' ? (mode = '', picked = []) : start('spam')">{{ t('ad.lv.act_spam') }}</button>
          </div>
        </div>

        <div class="card">
          <h3>{{ t('ad.lv.scores') }} <small class="muted">{{ t(lv.page?.rules.window === 'total' ? 'ad.lv.scores_hint_total' : 'ad.lv.scores_hint') }}</small></h3>
          <div class="tiles">
            <div v-for="c in LV_CLASSES" :key="c" class="tile" data-testid="lv-score" :data-class="c" :data-pts="cur.score.classes[c] ?? 0">
              <small>{{ t('ad.lv.c.' + c) }}</small><b>{{ count(cur.score.classes[c] ?? 0) }}</b>
              <small class="muted">/ {{ capOf(c) ? count(capOf(c)) : t('ad.lv.no_cap') }}</small>
              <small v-if="cur.score.over[c]" class="muted">{{ t('ad.lv.over', { n: count(cur.score.over[c]) }) }}</small>
            </div>
            <div v-if="cur.score.minus" class="tile cool" data-testid="lv-score-minus" :data-pts="cur.score.minus"><small>{{ t('ad.lv.minus') }}</small><b>{{ signed(-Math.abs(cur.score.minus)) }}</b></div>
            <div v-if="cur.score.adjust" class="tile hot" data-testid="lv-score-adjust" :data-pts="cur.score.adjust"><small>{{ t('ad.lv.adjust') }}</small><b>{{ signed(cur.score.adjust) }}</b></div>
          </div>
          <p class="small muted line">{{ t('ad.lv.conds', { orders: count(cur.score.orders), reviews: count(cur.score.reviews) }) }}</p>
        </div>

        <div class="card">
          <h3>{{ t('ad.lv.changes') }}</h3>
          <p v-if="!cur.changes.length" class="muted small">{{ t('ad.lv.changes_none') }}</p>
          <div v-for="(c, i) in cur.changes" :key="i" class="logline small" data-testid="lv-change" :data-to="c.to" :data-reason="c.reason">
            <span class="muted">{{ fmtDateTime(c.at) }}</span>
            <span>Lv{{ c.from }} → <b>Lv{{ c.to }}</b> <span class="muted">· {{ t('ad.lv.ch.' + c.reason) }} · {{ t('ad.lv.ch_at', { n: count(c.growth) }) }}<template v-if="c.by"> · {{ c.by }}</template></span></span>
          </div>
        </div>

        <div class="card" data-testid="lv-user-coupons">
          <h3>{{ t('ad.lv.u_coupons') }}</h3>
          <p v-if="!cur.coupons.length" class="muted small">{{ t('ad.lv.u_coupons_none') }}</p>
          <div v-for="(g, i) in cur.coupons" :key="i" class="logline small" data-testid="lv-grant" :data-kind="g.kind" :data-level="g.level" :data-status="g.status" :data-value="g.value">
            <span class="muted">{{ fmtDate(g.at) }}</span>
            <span><b>{{ g.kind === 'up' ? t('ad.lv.g.up', { lv: g.level }) : t('ad.lv.g.month', { lv: g.level, month: (g.month ?? '').slice(0, 7) }) }}</b>
              · {{ couponTitle({ kind: 'platform_free', value: g.value, threshold: g.min }, g.currency) }}
              <span class="muted">· {{ t('ad.lv.gs.' + g.status) }}<template v-if="g.status === 'available'"> · {{ t('ad.lv.g_until', { d: fmtDate(g.expires_at) }) }}</template><template v-if="g.order_id"> · {{ t('ad.lv.g_order', { id: g.order_id }) }}</template></span></span>
          </div>
        </div>

        <div class="card">
          <h3>{{ t('ad.lv.records') }} <small class="muted">{{ t('ad.lv.records_hint') }}</small></h3>
          <div v-if="mode === 'spam'" class="box warn" data-testid="lv-spam-box">
            <b>{{ t('ad.lv.d_spam') }}</b>
            <div class="small" data-testid="lv-spam-picked" :data-n="picked.length" :data-pts="pickedPts">{{ t('ad.lv.d_spam_pick', { n: picked.length, pts: count(pickedPts) }) }}</div>
            <div class="small muted">{{ t('ad.lv.d_spam_hint') }}</div>
            <label class="small">{{ t('ad.lv.d_note') }}<textarea v-model="note" maxlength="500" data-testid="lv-spam-note"></textarea></label>
            <label class="small">{{ t('ad.lv.d_shown') }}<input v-model="shown" type="text" maxlength="200" data-testid="lv-spam-shown" /></label>
            <div class="row wrap">
              <label class="small inline">{{ t('ad.lv.d_then') }}
                <select v-model.number="days" data-testid="lv-spam-freeze"><option :value="0">{{ t('ad.lv.d_no_freeze') }}</option><option :value="30">{{ t('ad.lv.act_freeze') }} {{ t('ad.lv.d_30') }}</option>
                  <option :value="90">{{ t('ad.lv.act_freeze') }} {{ t('ad.lv.d_90') }}</option><option :value="-1">{{ t('ad.lv.t_forever') }}</option></select></label>
              <span class="grow"></span>
              <button type="button" class="btn small" @click="mode = ''; picked = []">{{ t('ad.lv.cancel') }}</button>
              <button type="button" class="btn small primary" :disabled="busy || !picked.length || !note.trim()" data-testid="lv-spam-ok" @click="doSpam">{{ t('ad.lv.ok') }}</button>
            </div>
          </div>
          <p v-if="!cur.records.length" class="muted small">{{ t('ad.lv.records_none') }}</p>
          <div v-else class="scroll">
            <table class="tbl" data-testid="lv-records">
              <thead><tr><th v-if="mode === 'spam'"></th><th>{{ t('ad.lv.h_time') }}</th><th>{{ t('ad.lv.h_class') }}</th><th>{{ t('ad.lv.h_what') }}</th><th>{{ t('ad.lv.h_note') }}</th><th class="num">{{ t('ad.lv.h_pts') }}</th></tr></thead>
              <tbody>
                <tr v-for="x in cur.records" :key="x.id" :class="{ gone: x.struck || !!x.void }" data-testid="lv-record" :data-id="x.id" :data-kind="x.kind" :data-pts="x.pts" :data-void="x.struck ? 'struck' : x.void">
                  <td v-if="mode === 'spam'"><input v-if="canPick(x)" type="checkbox" :checked="picked.includes(x.id)" :aria-label="what(x)" :data-testid="'lv-pick-' + x.kind" @change="toggle(x)" /></td>
                  <td class="muted">{{ fmtDateTime(x.at) }}</td>
                  <td>{{ t('ad.lv.c.' + x.class) }}</td>
                  <td class="wrap what"><b>{{ what(x) }}</b><small v-if="detail(x)" class="muted">{{ detail(x) }}</small></td>
                  <td class="wrap"><small v-for="(n, i) in notes(x)" :key="i" class="muted">{{ n }}</small></td>
                  <td class="num"><b :class="x.pts > 0 ? 'ok' : x.pts < 0 ? 'bad-t' : 'muted'">{{ signed(x.pts) }}</b></td>
                </tr>
              </tbody>
            </table>
          </div>
          <button v-if="cur.more" type="button" class="btn small" style="margin-top:8px" :disabled="reading" data-testid="lv-records-more" @click="older">{{ t('ad.lv.records_more') }}</button>
        </div>
      </template>
    </div>

    <!-- 手动加减分、冻结 -->
    <div v-if="cur && (mode === 'adjust' || mode === 'freeze')" class="shade" @click.self="mode = ''">
      <form class="dialog" :data-testid="'lv-dialog-' + mode" @submit.prevent="mode === 'adjust' ? doAdjust() : doFreeze()">
        <h3>{{ mode === 'adjust' ? t('ad.lv.d_adjust') : t('ad.lv.d_freeze') }}</h3>
        <p class="small" data-testid="lv-dialog-for">{{ t('ad.lv.d_for', { name: curName, id: cur.customer_id }) }}</p>
        <template v-if="mode === 'adjust'">
          <label>{{ t('ad.lv.d_points') }}<input v-model.number="points" type="number" min="-100000" max="100000" step="1" data-testid="lv-adjust-points" /></label>
          <label>{{ t('ad.lv.d_note') }}<textarea v-model="note" maxlength="500" data-testid="lv-adjust-note"></textarea></label>
          <label>{{ t('ad.lv.d_shown') }}<input v-model="shown" type="text" maxlength="200" :placeholder="t('ad.lv.d_shown_ph')" data-testid="lv-adjust-shown" /></label>
          <p class="small muted">{{ t('ad.lv.d_once') }}</p>
        </template>
        <template v-else>
          <p class="small muted">{{ t('ad.lv.d_freeze_hint') }}</p>
          <label>{{ t('ad.lv.d_days') }}
            <select v-model.number="days" data-testid="lv-freeze-days"><option :value="30">{{ t('ad.lv.d_30') }}</option><option :value="90">{{ t('ad.lv.d_90') }}</option><option :value="-1">{{ t('ad.lv.d_forever') }}</option></select></label>
          <label>{{ t('ad.lv.d_note') }}<textarea v-model="note" maxlength="500" data-testid="lv-freeze-note"></textarea></label>
        </template>
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div class="row wrap foot">
          <button type="button" class="btn" @click="mode = ''">{{ t('ad.lv.cancel') }}</button>
          <button type="submit" class="btn primary" :disabled="busy || !note.trim() || (mode === 'adjust' && !points)" data-testid="lv-dialog-ok">{{ t('ad.lv.ok') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.cols.users { grid-template-columns: minmax(300px, 380px) minmax(0, 1fr); }
.list { display: grid; gap: 8px; align-content: start; }
.list .seg { flex-wrap: wrap; border-radius: 12px; }
.list .seg button { padding: 4px 9px; font-size: 13px; }
.urow { display: flex; gap: 8px; align-items: center; width: 100%; text-align: start; font: inherit; background: none; border: 0; border-bottom: 1px solid var(--line); padding: 8px 4px; cursor: pointer; color: inherit; }
.urow.on { background: #f6f4ee; }
.urow .g { font-variant-numeric: tabular-nums; }
.who { display: grid; gap: 2px; min-width: 0; }
.who b, .who small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.who small { font-size: 12px; }
.tags { display: flex; gap: 4px; flex-wrap: wrap; justify-content: flex-end; }
.top { align-items: center; gap: 12px; }
.total { display: grid; justify-items: end; }
.total b { font-size: 24px; font-variant-numeric: tabular-nums; line-height: 1.1; }
.total small { font-size: 12px; }
.line { margin: 8px 0 0; }
.box { background: #f6f4ee; border-radius: 8px; padding: 8px 10px; margin-top: 10px; display: grid; gap: 4px; }
.box.warn { background: #fff4dc; }
.box.cool { background: #e9f0fb; }
.box label { display: grid; gap: 4px; }
.box label.inline { display: inline-flex; gap: 6px; }
.box textarea { min-height: 52px; resize: vertical; }
.acts { margin-top: 12px; }
.bad-t { color: var(--bad, #c0392b); }
.tiles .tile b { font-size: 18px; }
@media (max-width: 1100px) { .cols.users { grid-template-columns: minmax(0, 1fr); } }
</style>
