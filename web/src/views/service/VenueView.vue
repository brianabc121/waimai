<script setup lang="ts">
// The tables page (场地状态, docs/SERVICE_DESIGN.md §5.10, effect picture 09):
// every table charged by the time, free, timed or paused; opening one starts
// its clock (a walk-in service order); the table's card shows the time so far
// cut into blocks as the bill would be, and its buttons: move, pause or go on,
// opened by mistake; the order itself (drinks, the bill) is the usual service
// order panel. Nothing here works out money: the blocks, the lines and the
// amount to pay come from the server.
import { computed, onMounted, ref } from 'vue'
import { useLive } from '../../live'
import { ApiError, get, post } from '../../api'
import { money, pick, t } from '../../i18n'
import { currentRole, session, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { hm, type VenueBoard, type VenueKind, type VenueTable } from '../../service'
import type { Order } from '../../types'
import { useDesk } from './desk'
import ServiceOrderPanel from './ServiceOrderPanel.vue'
import { venueErr } from './venue'
import './svcStrings2'

const desk = useDesk()
const base = computed(() => `/merchant/branches/${session.branchId}`)
const cur = computed(() => currentRole()?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const board = ref<VenueBoard | null>(null), error = ref(''), busy = ref(false)
// times and today's peak hours in the store's time zone
const tz = computed(() => board.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
async function load() {
  if (!session.branchId) return
  try { board.value = await get<VenueBoard>(`${base.value}/venues`); error.value = '' } catch (e) { error.value = venueErr(e) }
}
onMounted(() => void desk.load())
// a table opened, moved or paid is told of; the time so far goes by the clock
useLive(() => `${base.value}/events`, load, { quiet: true })

const sel = ref(0)
const allTables = computed(() => (board.value?.kinds ?? []).flatMap(k => k.tables.map(x => ({ ...x, kind: k }))))
const selected = computed(() => allTables.value.find(x => x.id === sel.value) ?? null)
const kindOf = (x: VenueTable) => board.value?.kinds.find(k => k.tables.some(y => y.id === x.id))
// "1:44": the time the table has been timed so far
const clock = (min: number) => `${Math.floor(min / 60)}:${String(min % 60).padStart(2, '0')}`
const DAY = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
const peakToday = (k: VenueKind) => {
  const d = DAY.indexOf(new Intl.DateTimeFormat('en-US', { weekday: 'short', timeZone: tz.value }).format(new Date()))
  const s = k.plan.peaks.find(p => p.days.includes(d))
  return s ? t('vn.peak_from', { time: s.from }) : ''
}

async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  let ok = true
  try { await fn() } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else error.value = venueErr(e)
    ok = false
  }
  busy.value = false
  await load()
  void panel.value?.load()
  return ok
}

// ---- opening a free table (开台) ----
const opening = ref<VenueTable | null>(null)
const form = ref({ phone: '', name: '', guests: 2 })
function tap(x: VenueTable) {
  sel.value = x.id
  panelId.value = x.order?.id ?? 0
  if (x.state === 'free') { opening.value = x; form.value = { phone: '', name: '', guests: 2 } } else opening.value = null
}
const keyOf = () => `venue-${Date.now()}-${Math.random().toString(36).slice(2)}`
// the guest's number (optional), checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
function open() {
  const x = opening.value
  if (!x) return
  if (form.value.phone && phoneBox.value && !phoneBox.value.check()) return
  void run(async () => {
    const f = form.value
    const member = f.phone ? { phone: f.phone, name: f.name.trim(), source: 'other' } : { name: f.name.trim() }
    const b = await post<{ order_id: number }>(`${base.value}/venues/open`, { resource_id: x.id, guests: f.guests, member }, { 'Idempotency-Key': keyOf() })
    opening.value = null
    panelId.value = b.order_id
  })
}
// the booked guest is here: their booking opens on this table
function openBooking(x: VenueTable) {
  if (!x.next) return
  const id = x.next.order_id
  void run(async () => {
    const o = await get<Order>(`/merchant/orders/${id}`)
    await post(`/merchant/service-orders/${id}/timed`, { action: 'start', resource_id: x.id, expected_version: o.version })
    opening.value = null
    panelId.value = id
  })
}

// ---- a table in use ----
const order = computed(() => selected.value?.order ?? null)
const switching = ref(false), switchTo = ref(0)
const freeTables = computed(() => allTables.value.filter(x => x.state === 'free' && x.id !== sel.value))
// the table chosen goes with every step, so a guest on two tables has the
// one meant paused, moved or undone (review 5b80f72 B14-7)
function timed(action: string, extra: Record<string, unknown> = {}) {
  const o = order.value
  if (!o) return Promise.resolve(false)
  return run(() => post(`/merchant/service-orders/${o.id}/timed`, { action, table_id: sel.value, expected_version: o.version, ...extra }))
}
// the table chosen moves only once the switch went through (review 5b80f72 F08-24)
async function doSwitch() {
  if (!switchTo.value) return
  const to = switchTo.value
  if (await timed('switch', { resource_id: to })) { switching.value = false; switchTo.value = 0; sel.value = to }
}
function undo() { if (confirm(t('vn.undo_ask'))) void timed('undo') }
const blockHint = computed(() => {
  const x = selected.value, k = x && kindOf(x)
  if (!k) return ''
  const v = { plain: m(k.plan.price), peak: m(k.plan.peak_price), grace: k.plan.grace_min }
  // a stretch that goes on after a pause or a move has no grace: the grace is given once a visit (G6)
  if ((order.value?.segments.length || 0) > 1) return k.plan.peaks.length ? t('vn.blocks_hint_on', v) : t('vn.blocks_hint_on_flat', v)
  return k.plan.peaks.length ? t('vn.blocks_hint', v) : t('vn.blocks_hint_flat', v)
})
const withinGrace = computed(() => {
  const x = selected.value, k = x && kindOf(x)
  return !!k && !!order.value && x?.state === 'running' && order.value.segments.length === 1 && order.value.minutes <= k.plan.grace_min && !order.value.goods
})
// the order panel stays on its order once the table is let go (stopped for
// the bill, the bill paid), until another table is tapped or it is closed
const panel = ref<InstanceType<typeof ServiceOrderPanel> | null>(null)
const panelId = ref(0)
function changed() { void load() }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page venue" data-testid="venue-page">
    <div class="ox-head">
      <div><h1>{{ t('vn.title') }}</h1><p class="muted small">{{ t('vn.sub') }}</p></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="venue-error" @click="error = ''">{{ error }}</div>
    <div v-if="board && !board.kinds.length" class="ox-panel" data-testid="venue-none">
      <p>{{ t('vn.none') }}</p>
      <router-link class="btn primary" to="/merchant/schedule?tab=rooms">{{ t('vn.setup') }}</router-link>
    </div>
    <div class="wrap">
      <div class="left">
        <section v-for="k in board?.kinds ?? []" :key="k.id" class="kind">
          <h2>{{ pick(k.name, k.name_en) }} <span class="muted small">{{ peakToday(k) }}</span></h2>
          <div class="tiles">
            <button v-for="x in k.tables" :key="x.id" class="tile" :class="[x.state, { on: sel === x.id }]" data-testid="venue-table"
              :data-state="x.state" :data-name="x.name" @click="tap(x)">
              <b class="nm">{{ x.name }}</b>
              <template v-if="x.order">
                <span class="tm" data-testid="venue-clock">{{ x.state === 'paused' ? t('vn.paused') : clock(x.order.minutes) }}</span>
                <span class="small">{{ t('vn.opened', { time: hm(x.order.since, tz) }) }}<template v-if="x.order.guests"> · {{ t('vn.guests_n', { n: x.order.guests }) }}</template></span>
                <span class="small">{{ x.order.customer || t('vn.walkin') }}<template v-if="x.order.goods"> · {{ t('vn.goods_n', { n: x.order.goods }) }}</template></span>
              </template>
              <template v-else>
                <span class="small">{{ t('vn.free') }}</span>
                <span v-if="x.next" class="small nx" data-testid="venue-next">{{ t('vn.next', { time: hm(x.next.start, tz), name: x.next.customer, n: x.next.guests }) }}</span>
              </template>
            </button>
          </div>
        </section>
      </div>

      <div class="side">
        <!-- open a free table -->
        <div v-if="opening" class="ox-panel" data-testid="venue-open">
          <h3>{{ t('vn.open_title', { name: opening.name }) }}</h3>
          <div v-if="opening.next" class="ox-tip small">{{ t('vn.next', { time: hm(opening.next.start, tz), name: opening.next.customer, n: opening.next.guests }) }}
            <button class="btn small" :disabled="busy" data-testid="venue-open-booking" @click="openBooking(opening)">{{ t('vn.open_booking') }}</button></div>
          <div class="pf">{{ t('vn.open_phone') }}<PhoneInput ref="phoneBox" v-model="form.phone" :country="storeCountry()" :label="t('vn.open_phone')" testid="venue-phone" /></div>
          <label>{{ t('vn.open_name') }}<input v-model="form.name" maxlength="40" /></label>
          <label>{{ t('vn.open_guests') }}<input v-model.number="form.guests" type="number" min="1" max="9" /></label>
          <button class="btn primary block" :disabled="busy" data-testid="venue-open-go" @click="open">▷ {{ t('vn.open_go') }}</button>
        </div>

        <!-- a table in use: its clock -->
        <div v-else-if="selected && order" class="ox-panel clockcard" data-testid="venue-card">
          <div class="h"><b>{{ selected.name }}</b><span class="ox-pill" :class="selected.state === 'running' ? 'brand' : ''">{{ selected.state === 'running' ? t('vn.running') : t('vn.paused') }}</span></div>
          <div class="muted small">{{ t('vn.minutes', { n: order.minutes }) }}</div>
          <div v-if="order.blocks.length" class="blocks" data-testid="venue-blocks">
            <span v-for="(b, i) in order.blocks" :key="i" class="blk" :class="{ peak: b.peak }">{{ hm(b.start, tz) }}</span>
          </div>
          <p class="muted small">{{ blockHint }}</p>
          <table v-if="order.live.length" class="ox-table lines" data-testid="venue-live">
            <caption class="muted small">{{ t('vn.live_lines') }}</caption>
            <tr v-for="(l, i) in order.live" :key="i"><td>{{ pick(l.name, l.name_en) }}</td><td>{{ l.qty }}</td><td>{{ m(l.unit_price) }}</td><td class="r">{{ m(l.line_total) }}</td></tr>
          </table>
          <div class="kv big"><span>{{ t('vn.if_now') }} · {{ t('vn.payable') }}</span><b data-testid="venue-total">{{ m(order.totals.total) }}</b></div>
          <div v-if="order.totals.tax_amount" class="muted small r">{{ t('vn.tax_in', { amount: m(order.totals.tax_amount) }) }}</div>
          <details v-if="order.segments.length > 1 || selected.state === 'paused'" class="segs">
            <summary class="small">{{ t('vn.segments') }}</summary>
            <div v-for="(s, i) in order.segments" :key="i" class="small">
              <template v-if="s.end">{{ t('vn.seg_row', { table: s.table, from: hm(s.start, tz), to: hm(s.end, tz), n: s.minutes }) }} · {{ s.reason ? t('vn.reason.' + s.reason) : '' }}</template>
              <template v-else>{{ t('vn.seg_running', { table: s.table, from: hm(s.start, tz) }) }}</template>
            </div>
          </details>
          <p v-if="selected.state === 'running'" class="muted small">{{ t('vn.pause_hint') }}</p>
          <div class="acts">
            <button class="btn" :disabled="busy" data-testid="venue-switch" @click="switching = !switching">{{ t('vn.switch') }}</button>
            <button v-if="selected.state === 'running'" class="btn" :disabled="busy" data-testid="venue-pause" @click="timed('pause')">{{ t('vn.pause') }}</button>
            <button v-else class="btn primary" :disabled="busy" data-testid="venue-resume" @click="timed('resume')">{{ t('vn.resume') }}</button>
            <button v-if="withinGrace" class="btn danger" :disabled="busy" data-testid="venue-undo" @click="undo">{{ t('vn.undo') }}</button>
          </div>
          <div v-if="switching" class="pickrow">
            <select v-model.number="switchTo" data-testid="venue-switch-to"><option :value="0">{{ t('vn.switch_to') }}</option>
              <option v-for="x in freeTables" :key="x.id" :value="x.id">{{ x.name }}</option></select>
            <button class="btn small primary" :disabled="!switchTo || busy" data-testid="venue-switch-go" @click="doSwitch">{{ t('bk.ok') }}</button>
          </div>
          <p v-if="switching" class="muted small">{{ t('vn.switch_hint') }}</p>
        </div>
        <!-- the order on the table: drinks, the bill -->
        <ServiceOrderPanel v-if="panelId" ref="panel" :id="panelId" :key="panelId" :desk="desk" :tz="tz"
          @changed="changed" @close="panelId = 0; sel = 0" />
      </div>
    </div>
  </div>
  </div>
</template>

<style scoped>
.wrap { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 14px; align-items: start; }
@media (max-width: 980px) { .wrap { grid-template-columns: 1fr; } }
.kind h2 { font-size: 16px; margin: 6px 0 8px; }
.tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 10px; margin-bottom: 14px; }
.tile { text-align: start; display: grid; gap: 4px; align-content: start; min-height: 110px; padding: 12px; border-radius: 12px; border: 1px solid #cfe7d8;
  background: #eef8f1; color: inherit; font: inherit; cursor: pointer; }
.tile.running { background: var(--brand); border-color: var(--brand); color: #fff; }
.tile.paused { background: #fbf1dc; border-color: #ecd6a6; }
.tile.on { outline: 3px solid #222; outline-offset: 1px; }
.tile .nm { font-size: 16px; }
.tile .tm { font-size: 26px; font-weight: 800; letter-spacing: .5px; }
.tile .nx { color: #8a5a00; }
.side { display: grid; gap: 12px; }
.side label, .side .pf { display: grid; gap: 4px; margin-bottom: 8px; }
.clockcard { display: grid; gap: 8px; }
.h { display: flex; gap: 8px; align-items: center; justify-content: space-between; font-size: 17px; }
.blocks { display: grid; grid-template-columns: repeat(auto-fill, minmax(64px, 1fr)); gap: 4px; }
.blk { text-align: center; padding: 5px 0; border-radius: 6px; background: #e3f1ea; font-weight: 700; font-size: 13px; }
.blk.peak { background: #fbe3bd; color: #7a4a00; }
.lines td { padding: 4px 6px; } .r { text-align: end; }
.lines caption { text-align: start; }
.kv { display: flex; justify-content: space-between; } .kv.big { font-size: 17px; } .kv.big b { color: var(--brand); }
.acts { display: flex; gap: 8px; flex-wrap: wrap; justify-content: flex-end; }
.pickrow { display: flex; gap: 6px; align-items: center; }
.pickrow select { width: auto; }
.segs summary { cursor: pointer; }
</style>
