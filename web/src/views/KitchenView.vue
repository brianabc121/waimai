<script setup lang="ts">
import { useNow } from '../now'
import { colorOf, typeLabel } from '../orderTypes'
import { seqText } from '../seq'
import { runTag } from '../runTag'
import '../seqWords'
import './dine/strings'
import '../officeStrings'
import ItemRows from './ItemRows.vue'
import { savedRows } from '../itemRows'
import { kitchenWords } from '../itemWords'
import { computed, reactive, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { both, locale, minutesSince, t, whenText } from '../i18n'
import { useEvery, useLive } from '../live'
import { parts, screenState } from '../retry'
import { session } from '../session'
import type { Order, OrderItem, Station } from '../types'
import { timerClass } from '../progress'
import { addonNo, addons } from '../addon'
import '../voids'
import '../checklist'
import { orderNoteText } from '../notes'
import '../orderEdit'
import RecipeCard from './training/RecipeCard.vue'
import HandoffCheckSheet from './HandoffCheckSheet.vue'
import { useHandoffCheck } from '../handoffStaff'
import { backHint, backTag, madeBefore } from '../kitchenBack'
import './training/itemStrings'
import { tones } from '../tones'
import { keepJSON, keepSet } from '../keep'

// Voids (docs/VOID_ITEM_DESIGN.md §8.3): a dish already started stays on top
// in red until a cook taps "got it"; one not started shows struck for a minute.
const unacked = computed(() => orders.value.flatMap(o => (o.voids ?? []).filter(v => v.needs_ack && !v.ack_at).map(v => ({ o, v }))))
const hasUnacked = (o: Order) => (o.voids ?? []).some(v => v.needs_ack && !v.ack_at)
const recentVoids = (o: Order) => { void now.value; return (o.voids ?? []).filter(v => !v.needs_ack && Date.now() - new Date(v.at).getTime() < 60000) }
const ack = (id: number) => run(() => post(`/kitchen/voids/${id}/ack`))
let knownVoids = new Set<number>()
let firstLoad = true
function voidBeep() {
  tones([[660, 0, 0.45, 0.25], [440, 0.3, 0.45, 0.25]])
}

const bid = session.branchId!
const orders = ref<Order[]>([])
// the store's cooking target colours the timers (docs/COOKING_PROGRESS_DESIGN.md §8)
const target = ref(15)
const stations = ref<Station[]>([])
// Station filter for the cooking tab: 'all', 'none' (unassigned) or a station id.
// Remembered per device, since a screen usually sits at one station.
// a station kept unreadable, or storage off, is "all" (review 5b80f72 F02-26)
const keptStation = keepJSON<unknown>(`kds-station-${bid}`, 'all')
const station = ref<'all' | 'none' | number>(keptStation === 'none' || typeof keptStation === 'number' ? keptStation : 'all')
function setStation(v: 'all' | 'none' | number) { station.value = v; keepSet(`kds-station-${bid}`, JSON.stringify(v)) }
const tab = ref<'cook' | 'pack' | 'serve'>('cook')
const error = ref('')
const now = useNow(30000)

// Per-order packing check state: which lines the packer ticked, and bag count.
// It is tied to the manifest version, so any change to the order clears it.
const checks = reactive<Record<number, { manifest: number; ticked: Set<number>; bags: number }>>({})
function check(o: Order) {
  const c = checks[o.id]
  if (!c || c.manifest !== o.manifest_version) checks[o.id] = { manifest: o.manifest_version, ticked: new Set(), bags: 1 }
  return checks[o.id]
}

// The board and the stations are read on their own: a failed stations read
// must not keep new tickets off the screen, and a failed board read is shown,
// never passed off as "no orders" (docs/CODE_REVIEW_FIX_PLAN.md M12).
// the daily checklists' items for the kitchen, due soon or late (docs/CHECKLIST_DESIGN.md §7.6):
// read on their own, a failure leaves the line as it was; nothing is done here
interface KitchenCk { name: string; list: string; post: string; clock: string; state: 'soon' | 'late' }
const ckItems = ref<KitchenCk[]>([])
const ckTip = ref(false)
async function readCk() {
  const r = await get<{ items: KitchenCk[] }>(`/kitchen/branches/${bid}/checklists?lang=${locale.value}`).catch(() => null)
  if (r) ckItems.value = r.items
}
const { online, lastSync, error: syncError, refreshNow } = useLive(() => `/merchant/branches/${bid}/events`, async () => {
  void readCk()
  const r = await parts({
    board: () => get<{ orders: Order[]; target_minutes?: number }>(`/kitchen/branches/${bid}/board`),
    stations: () => get<{ stations: Station[] }>(`/merchant/branches/${bid}/stations`),
  })
  const s = r.values.stations
  if (s) {
    stations.value = s.stations
    if (typeof station.value === 'number' && !s.stations.some(x => x.id === station.value)) setStation('all')
  }
  const b = r.values.board
  if (!b) throw r.errors.board ?? new Error('board')
  orders.value = b.orders
  if (b.target_minutes) target.value = b.target_minutes
  // ticks of orders that left the screen are forgotten
  const here = new Set(b.orders.map(o => o.id))
  for (const id of Object.keys(checks)) if (!here.has(Number(id))) delete checks[Number(id)]
  const ids = new Set(unacked.value.map(x => x.v.id))
  if (!firstLoad && [...ids].some(id => !knownVoids.has(id))) voidBeep()
  knownVoids = ids; firstLoad = false
  // a minute after a void not started, its struck line goes
  if (orders.value.some(o => recentVoids(o).length)) setTimeout(() => (now.value = Date.now()), 61000)
}, { told: true })
useEvery(60000, readCk) // soon turns late with the clock, which nobody tells of

// A table's bill stays open for the whole meal: dishes already at the table drop off the screen.
const live = (o: Order) => o.items.filter(i => i.prep_status !== 'cancelled' && !i.served_at)
const dine = (o: Order) => o.service_type === 'dine_in'
// An order with dishes added in the last 3 minutes has an orange edge (docs/ADD_ON_ORDER_DESIGN.md §7.1).
const addedTo = (o: Order) => !dine(o) && addons(o).length > 0
const freshAdd = (o: Order) => { void now.value; const list = addons(o), b = list[list.length - 1]; return !dine(o) && !!b && Date.now() - new Date(b.at).getTime() < 180000 }
// Orders split into baskets show which basket each dish goes in.
const baskets = (o: Order) => o.items.some(i => i.basket > 1)
const cancelled = computed(() => orders.value.filter(o => o.acceptance_status === 'cancelled'))
const open = (i: OrderItem) => i.needs_prep && (i.prep_status === 'pending' || i.prep_status === 'preparing')
const cooking = computed(() => orders.value.filter(o => o.acceptance_status === 'accepted' && (dine(o) ? live(o).some(open) : o.packing_status === 'waiting_items')))
const packing = computed(() => orders.value.filter(o => o.acceptance_status === 'accepted' && !dine(o) && o.packing_status !== 'none'))
// Dine-in dishes that are ready and waiting to be carried to the table.
const toServe = (o: Order) => live(o).filter(i => i.prep_status === 'ready')
const serving = computed(() => orders.value.filter(o => o.acceptance_status === 'accepted' && dine(o) && toServe(o).length > 0))
const serveCount = computed(() => serving.value.reduce((n, o) => n + toServe(o).length, 0))
const atStation = (i: OrderItem) => station.value === 'all' || (station.value === 'none' ? i.needs_prep && i.station_id === null : i.station_id === station.value)
// Lines shown on a ticket for the chosen station; the "all" view shows every line.
const lines = (o: Order) => live(o).filter(atStation)
const shown = computed(() => station.value === 'all' ? cooking.value : cooking.value.filter(o => lines(o).some(open)))
const openCount = (v: 'none' | number) => cooking.value.reduce((n, o) => n + live(o).filter(i => open(i) && (v === 'none' ? i.station_id === null : i.station_id === v)).length, 0)
// Stations to show as tabs: active ones, plus disabled ones that still hold work.
const tabs = computed(() => stations.value.filter(s => s.active || openCount(s.id) > 0))
const unassigned = computed(() => stations.value.length ? openCount('none') : 0)
function move(it: OrderItem, e: Event) {
  const el = e.target as HTMLSelectElement, v = el.value
  // the list shows where the line is until the server moves it (review 5b80f72 F02-28)
  el.value = String(it.station_id ?? '')
  void run(() => post(`/kitchen/items/${it.id}/station`, { station_id: v === '' ? null : Number(v), reason: 'kitchen screen' }))
}
const missing = (o: Order) => live(o).filter(i => i.prep_status !== 'ready')
// what the screen may claim about its data: see screenState
const screen = computed(() => screenState(lastSync.value ? lastSync.value.getTime() : null, !!syncError.value, now.value, 90000))
const waited = (o: Order) => { void now.value; return minutesSince(o.release_at ?? o.created_at) }

async function run(fn: () => Promise<unknown>) {
  error.value = ''
  try { await fn() } catch (e) {
    error.value = e instanceof ApiError && e.code === 'MANIFEST_CHANGED' ? t('conflict') : (e as Error).message
  }
  await refreshNow()
}
const itemAction = (it: OrderItem, action: string) => run(() => post(`/kitchen/items/${it.id}/${action}?via=board`))
const pack = (o: Order) => run(() => post(`/kitchen/orders/${o.id}/pack?via=board`, { bags: check(o).bags, manifest_version: o.manifest_version }))
const serve = (it: OrderItem) => run(() => post(`/merchant/bill-items/${it.id}/serve`))
// a delivery to its rider: the bag's ticket first (docs/HANDOFF_CHECK_DESIGN.md §6.1)
const hc = useHandoffCheck()
const handoff = (o: Order) => run(() => hc.withCheck({ title: t('hc.sh.hand_t', { name: o.delivery?.rider_name ?? '' }), go: t('handoff_rider') },
  d => post(`/merchant/orders/${o.id}/handoff`, d[o.id] ? { check_digits: d[o.id] } : {})))

function tick(o: Order, it: OrderItem) {
  const c = check(o)
  c.ticked.has(it.id) ? c.ticked.delete(it.id) : c.ticked.add(it.id)
}
const allTicked = (o: Order) => live(o).every(i => check(o).ticked.has(i.id))

// Tapping a good with a manual opens its recipe card in large type
// (docs/TRAINING_DESIGN.md §7.3, Q19), the line's size marked.
const manuals = ref<Record<number, { id: number; template: string }[]>>({})
get<{ items: typeof manuals.value }>(`/work/training-items?branch=${bid}`).then(r => { manuals.value = r.items ?? {} }).catch(() => { /* the screen works without */ })
const howTo = (it: OrderItem) => manuals.value[it.item_id]?.[0]?.template
const card = ref<OrderItem | null>(null)
// a line's choices as every page writes them (itemRows.ts), both names, no prices
const kRows = (it: OrderItem) => savedRows(it, kitchenWords())
const extrasOf = (it: OrderItem) => [...it.options.map(o => both(o.name, o.name_en)), ...(it.note_tags ?? []).map(x => x.name), it.note].filter(Boolean).join(' · ')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page kpage">
    <div class="ox-head">
      <div><h1>{{ t('kitchen') }}</h1><p class="ox-sub">{{ t('ox.kt.sub') }}</p></div>
      <span v-if="lastSync" class="ksync"><i :class="{ off: !online }"></i>{{ t('synced') }} {{ lastSync.toLocaleTimeString() }}</span>
    </div>
    <nav class="ox-tabs seg">
      <button :class="{ on: tab === 'cook' }" @click="tab = 'cook'">{{ t('to_cook') }} <span class="kn">{{ cooking.length }}</span></button>
      <button :class="{ on: tab === 'pack' }" data-test="tab-pack" @click="tab = 'pack'">{{ t('to_pack') }} <span class="kn">{{ packing.length }}</span></button>
      <button :class="{ on: tab === 'serve' }" data-test="tab-serve" @click="tab = 'serve'">{{ t('to_serve') }} <span class="kn">{{ serveCount }}</span></button>
    </nav>
    <div v-if="screen === 'never' || screen === 'stale' || screen === 'failing'" class="banner bad" data-testid="k-sync-bad">
      <b>{{ screen === 'never' ? t('kt.never') : screen === 'stale' ? t('kt.stale', { t: lastSync?.toLocaleTimeString() ?? '' }) : t('kt.failing') }}</b>
      <button class="btn small" @click="refreshNow()">{{ t('kt.retry') }}</button>
    </div>
    <div v-else-if="!online" class="banner warn">{{ t('offline') }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <button v-if="ckItems.length" class="kck" :class="{ late: ckItems.some(x => x.state === 'late') }" data-testid="k-checklist" @click="ckTip = !ckTip">
      <span class="kck-i">⏰</span>
      <span v-for="(x, i) in ckItems" :key="i" class="kck-x" :class="x.state" :data-state="x.state">
        <template v-if="x.state === 'late'">{{ t('dk.k.late') }}：</template>{{ x.clock }} {{ x.name }}<span v-if="x.post" class="kck-p">（{{ x.post }}）</span></span>
      <span v-if="ckTip" class="kck-tip">{{ t('dk.k.on_phone') }}</span>
    </button>

    <div v-if="unacked.length" class="stack" data-testid="k-voids">
      <div v-for="x in unacked" :key="x.v.id" class="kvoidalert" data-testid="k-void-alert">
        <span class="grow"><b>{{ t('vd.k.alert', { n: x.v.qty, name: x.v.name, r: x.v.reason }) }}</b>
          <span class="small"> · {{ [seqText(x.o), dine(x.o) ? t('table') + ' ' + x.o.table_name : x.o.public_no].filter(Boolean).join(' · ') }} · {{ whenText(x.v.at, x.o.timezone).split(' ').pop() }}</span></span>
        <button class="btn" data-testid="k-void-ack" @click="ack(x.v.id)">{{ t('vd.k.ack') }}</button>
      </div>
    </div>

    <div class="cols" v-if="cancelled.length">
      <div v-for="o in cancelled" :key="o.id" class="card" style="border-color:var(--bad);background:var(--bad-soft)">
        <h2><b v-if="o.day_seq" class="kseq" data-testid="k-seq">{{ seqText(o) }}</b>{{ o.public_no }}</h2>
        <p class="bold" style="color:var(--bad)">{{ t('cancelled_notice') }}</p>
        <div v-for="it in o.items" :key="it.id" class="strike">{{ it.qty }} × {{ both(it.name, it.name_en) }}</div>
      </div>
    </div>

    <!-- cooking: per-item progress, grouped by order (K01) -->
    <div v-if="tab === 'cook'" class="ox-body" :class="{ nostations: !stations.length }">
      <aside v-if="stations.length" class="ox-rail">
        <div class="ox-rail-h">{{ t('ox.kt.stations') }}</div>
        <div class="ox-rail-list">
          <button class="ox-cat" :class="{ on: station === 'all' }" @click="setStation('all')"><span class="nm">{{ t('all_stations') }}</span><span class="n">{{ cooking.length }}</span></button>
          <button v-for="s in tabs" :key="s.id" class="ox-cat" :class="{ on: station === s.id }" @click="setStation(s.id)">
            <span class="nm">{{ both(s.name, s.name_en) }}<span v-if="!s.active"> ({{ t('disabled') }})</span></span><span class="n">{{ openCount(s.id) }}</span></button>
          <button class="ox-cat" :class="{ on: station === 'none', warnc: unassigned > 0 }" @click="setStation('none')"><span class="nm">{{ t('unassigned') }}</span><span class="n">{{ unassigned }}</span></button>
        </div>
        <p class="ox-rail-tip">{{ t('ox.kt.tip') }}</p>
      </aside>
      <section class="kmain">
      <div v-if="unassigned > 0" class="banner warn">{{ t('unassigned_warn', { n: unassigned }) }}</div>
      <div v-if="shown.length === 0 && screen !== 'never'" class="card muted ox-empty">{{ t('kitchen_empty') }}</div>
      <div class="cols">
        <div v-for="o in shown" :key="o.id" class="card stack" :class="{ kfresh: freshAdd(o), kback: !!o.sent_back, kvoid: hasUnacked(o) }">
          <div class="row between">
            <h2><template v-if="dine(o)"><span v-if="o.day_seq" data-testid="k-seq">{{ seqText(o) }} · </span>{{ t('table') }} {{ o.table_name }}<span v-for="g in o.table_tags ?? []" :key="g" class="tag warn" style="margin-inline-start:4px">{{ g }}</span></template><template v-else><b v-if="o.day_seq" class="kseq" data-testid="k-seq">{{ seqText(o) }}</b><span :class="{ ksub: o.day_seq }">{{ o.public_no }}</span> <span class="tag" style="color:#fff;border:0" :style="{ background: colorOf(o) }">{{ typeLabel(o) }}</span> <span v-if="runTag(o)" class="tag warn" data-testid="k-run">{{ runTag(o) }}</span></template>
              <span class="tag brand" style="margin-inline-start:4px">{{ t(o.service_type) }}</span>
              <span v-if="addedTo(o)" class="tag kaddtag" style="margin-inline-start:4px" data-testid="k-addon">{{ t('ao.tag') }}</span>
              <span v-if="o.sent_back" class="tag kbacktag" data-testid="k-back">↩ {{ backTag(o) }}</span>
              <span v-if="o.swap?.mode === 'remake'" class="tag bad" style="margin-inline-start:4px" data-testid="k-remake">{{ t('jj.k.remake_hint') }}</span>
              <span class="tag info" v-if="o.scheduled_for" style="margin-inline-start:4px">{{ t('scheduled') }} {{ whenText(o.scheduled_for, o.timezone) }}</span></h2>
            <span v-if="!dine(o)" class="tag" :class="timerClass(waited(o), target)">{{ waited(o) }} {{ t('min') }}</span>
            <span v-else class="small muted">{{ o.public_no }}</span>
          </div>
          <div v-if="o.sent_back" class="kbackhint" data-testid="k-back-hint">{{ backHint(o) }}</div>
          <div v-if="orderNoteText(o) || o.note_change" class="banner warn small" data-testid="kds-order-note">{{ t('order_note') }}: {{ orderNoteText(o) || t('oe.k.note_none') }}<template v-if="o.note_change"> <span class="tag bad" data-testid="kds-note-changed">{{ t('oe.k.note_changed') }}</span><span v-if="o.note_change.from" class="kwas"> {{ t('oe.k.note_was') }}: <s>{{ o.note_change.from }}</s></span></template></div>
          <div v-for="it in lines(o)" :key="it.id" class="kline" :class="[it.prep_status, { made: madeBefore(o, it) }]">
            <div class="grow">
              <div class="kname"><span v-if="baskets(o)" class="tag info" style="margin-inline-end:4px;vertical-align:middle">{{ t('basket_short', { n: it.basket }) }}</span><span v-if="madeBefore(o, it)" class="tag kbacktag krush" data-testid="k-made">{{ t('kb.made') }}</span><span v-if="it.rush_at && it.prep_status !== 'ready'" class="tag bad krush" data-testid="k-rush">{{ t('dd.k.rush') }}</span>{{ it.qty }} × {{ both(it.name, it.name_en) }}<span v-if="it.base_name" class="small muted" style="font-weight:400" data-testid="k-base-name">（{{ it.base_name }}）</span><button v-if="howTo(it)" class="khowto" data-act="how-to" @click="card = it">📖 {{ t('trn.card.' + (howTo(it) === 'none' ? 'recipe' : howTo(it))) }}</button><span v-if="dine(o)" class="small muted" style="font-weight:400"> · {{ t('batch_n', { n: it.batch_seq }) }}</span><span v-else-if="it.batch_seq > 1" class="small kadd" data-testid="k-addon-line"> · {{ t('ao.k', { n: addonNo(it.batch_seq) }) }}</span></div>
              <div v-if="it.round_tags?.length" class="small kround" data-testid="k-round">※ {{ it.round_tags.join(' · ') }}</div>
              <div class="small" v-if="stations.length && it.needs_prep">
                <span class="tag" :class="it.station_id === null ? 'warn' : 'info'">{{ it.station_name || t('unassigned') }}</span>
                <select v-if="open(it)" class="mv" :value="it.station_id ?? ''" :title="t('move_to')" :aria-label="t('move_to')" @change="move(it, $event)">
                  <option value="">{{ t('unassigned') }}</option>
                  <option v-for="s in stations.filter(s => s.active || s.id === it.station_id)" :key="s.id" :value="s.id">{{ t('move_to') }} {{ s.name }}</option>
                </select>
              </div>
              <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
              <ItemRows :rows="kRows(it)" size="lg" data-testid="line-notes" />
            </div>
            <span v-if="!it.needs_prep" class="tag">{{ t('no_prep') }}</span>
            <template v-else>
              <button v-if="it.prep_status === 'pending'" class="btn small" @click="itemAction(it, 'start')">{{ t('start') }}</button>
              <button v-if="it.prep_status !== 'ready'" class="btn small ok" @click="itemAction(it, 'ready')">{{ t('ready') }}</button>
              <button v-else class="btn small" @click="itemAction(it, 'undo')">{{ t('undo') }}</button>
            </template>
          </div>
          <div v-for="v in recentVoids(o)" :key="'v' + v.id" class="kline" data-testid="k-voided"><span class="grow kname strike">{{ v.qty }} × {{ v.name }}</span><span class="tag bad">{{ t('vd.k.voided') }}</span></div>
        </div>
      </div>
      </section>
    </div>

    <!-- serving: dine-in dishes ready for the table -->
    <template v-else-if="tab === 'serve'">
      <div v-if="serving.length === 0 && screen !== 'never'" class="card muted ox-empty">{{ t('kitchen_empty') }}</div>
      <div class="cols">
        <div v-for="o in serving" :key="o.id" class="card stack">
          <div class="row between"><h2><span v-if="o.day_seq" data-testid="k-seq">{{ seqText(o) }} · </span>{{ t('table') }} {{ o.table_name }}</h2><span class="small muted">{{ o.public_no }}</span></div>
          <div v-for="it in toServe(o)" :key="it.id" class="kline ready">
            <div class="grow">
              <div class="kname"><span v-if="it.rush_at" class="tag bad krush">{{ t('dd.k.rush') }}</span>{{ it.qty }} × {{ both(it.name, it.name_en) }}<span v-if="it.base_name" class="small muted" style="font-weight:400">（{{ it.base_name }}）</span></div>
              <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
              <ItemRows :rows="kRows(it)" size="lg" data-testid="line-notes" />
            </div>
            <button class="btn small ok" @click="serve(it)">{{ t('serve') }}</button>
          </div>
        </div>
      </div>
    </template>

    <!-- packing: whole-order check and handoff (K03/K04) -->
    <template v-else>
      <div v-if="packing.length === 0 && screen !== 'never'" class="card muted ox-empty">{{ t('kitchen_empty') }}</div>
      <div class="cols">
        <div v-for="o in packing" :key="o.id" class="card stack" :class="{ kback: !!o.sent_back }" :data-k-order="o.public_no">
          <div class="row between">
            <h2><b v-if="o.day_seq" class="kseq" data-testid="k-seq">{{ seqText(o) }}</b><span :class="{ ksub: o.day_seq }">{{ o.public_no }}</span> <span class="tag brand">{{ t(o.service_type) }}</span> <span v-if="runTag(o)" class="tag warn" data-testid="k-run">{{ runTag(o) }}</span>
              <span v-if="o.sent_back" class="tag kbacktag" data-testid="k-back">↩ {{ backTag(o) }}</span>
              <span v-if="o.swap?.mode === 'remake'" class="tag bad" style="margin-inline-start:4px" data-testid="k-remake">{{ t('jj.k.remake') }}</span>
              <span class="tag info" v-if="o.scheduled_for" style="margin-inline-start:4px">{{ t('scheduled') }} {{ whenText(o.scheduled_for, o.timezone) }}</span></h2>
            <span class="tag" :class="{ ok: o.packing_status === 'packed', warn: o.packing_status === 'ready_to_pack' }">{{ t('p.' + o.packing_status) }}</span>
          </div>
          <div v-if="o.sent_back" class="kbackhint" data-testid="k-back-hint">{{ backHint(o) }}</div>
          <div v-if="orderNoteText(o) || o.note_change" class="banner warn small" data-testid="kds-order-note">{{ t('order_note') }}: {{ orderNoteText(o) || t('oe.k.note_none') }}<template v-if="o.note_change"> <span class="tag bad" data-testid="kds-note-changed">{{ t('oe.k.note_changed') }}</span><span v-if="o.note_change.from" class="kwas"> {{ t('oe.k.note_was') }}: <s>{{ o.note_change.from }}</s></span></template></div>

          <div v-if="addedTo(o) && o.bags && o.packing_status !== 'packed'" class="banner warn small" data-testid="k-repack">{{ t('ao.p.repack') }} · {{ t('bags') }} {{ o.bags }}</div>
          <template v-if="o.packing_status === 'waiting_items'">
            <div v-for="it in live(o)" :key="it.id" class="row between" :class="{ muted: it.prep_status === 'ready' }">
              <span>{{ it.qty }} × {{ both(it.name, it.name_en) }}</span>
              <span class="tag" :class="it.prep_status === 'ready' ? 'ok' : 'bad'">{{ it.prep_status === 'ready' ? t('i.ready') : madeBefore(o, it) ? t('kb.made') : t('missing') }}</span>
            </div>
            <div class="banner warn small">{{ t('missing') }}: {{ missing(o).map(i => i.name).join('、') }}</div>
          </template>

          <template v-else-if="o.packing_status === 'ready_to_pack'">
            <label v-for="it in live(o)" :key="it.id" class="check top">
              <input type="checkbox" :checked="check(o).ticked.has(it.id)" @change="tick(o, it)" />
              <div><b>{{ it.qty }} × {{ both(it.name, it.name_en) }}</b> <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
                <ItemRows :rows="kRows(it)" size="lg" data-testid="line-notes" /></div>
            </label>
            <div class="row between"><span>{{ t('bags') }}</span>
              <span class="stepper"><button @click="check(o).bags = Math.max(1, check(o).bags - 1)">−</button><b>{{ check(o).bags }}</b><button class="fill" @click="check(o).bags++">+</button></span></div>
            <button class="btn primary block" :disabled="!allTicked(o)" @click="pack(o)">{{ allTicked(o) ? t('confirm_pack') : t('check_all') }}</button>
          </template>

          <template v-else>
            <div class="row between"><span class="muted">{{ t('bags') }}</span><b>{{ o.bags }}</b></div>
            <template v-if="o.service_type === 'pickup'">
              <div class="row between"><span class="muted">{{ t('sq.seq') }}</span><b style="font-size:22px" data-testid="k-pickup-seq">{{ seqText(o) || '—' }}</b></div>
              <button class="btn primary block" @click="handoff(o)">{{ t('handoff_customer') }}</button>
            </template>
            <template v-else>
              <div class="row between"><span class="muted">{{ t('rider') }}</span><b>{{ o.delivery?.rider_name ?? '—' }}</b></div>
              <button class="btn primary block" :disabled="!o.delivery" data-testid="k-handoff" @click="handoff(o)">{{ t('handoff_rider') }}</button>
            </template>
          </template>
        </div>
      </div>
    </template>
    <RecipeCard v-if="card" big :item-id="card.item_id" :name="both(card.name, card.name_en)" :mark="card.options.map(o => o.name)"
      :extras="extrasOf(card)" :read-to="id => `/merchant/training/read/${id}`" @close="card = null" />
    <HandoffCheckSheet v-if="hc.sheet.value" :sheet="hc.sheet.value" @go="hc.go" @close="hc.close" />
  </div>
  </div>
</template>

<style scoped>
/* the store's number of the day leads every card (docs/ORDER_SEQ_DESIGN.md §5.1) */
.kseq { font-size: 1.45em; margin-inline-end: 8px; }
.ksub { font-size: .8em; font-weight: 600; opacity: .85; }
.kck { display: flex; flex-wrap: wrap; gap: 6px 16px; align-items: center; width: 100%; margin: 0 0 10px; padding: 9px 14px; border-radius: 10px; border: 1px solid #f1c3a6;
  background: #fff4ec; color: #a23d0b; font: inherit; font-weight: 700; text-align: start; cursor: pointer; }
.kck.late { border-color: #efb4ab; background: #fdecea; }
.kck-x.late { color: #b42318; } .kck-p { font-weight: 500; opacity: .8; }
.kck-tip { flex-basis: 100%; font-weight: 500; color: #6f5a4b; font-size: 13px; }
.khowto { margin-inline-start: 8px; border: 1px solid var(--brand); color: var(--brand); background: #fff; border-radius: 999px; padding: 1px 10px;
  font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; vertical-align: middle; }
.kvoidalert { display: flex; align-items: center; gap: 10px; background: #fde8e6; color: #9b1c12; border: 2px solid #d92d20; border-radius: 10px; padding: 10px 12px; font-size: 16px; }
.kvoidalert .btn { background: #d92d20; color: #fff; border-color: #d92d20; min-height: 44px; }
.kvoid { border: 2px solid #d92d20 !important; }

.kfresh { border: 2px solid #f59e0b; }
.kaddtag { background: #fff1e0; color: #b45309; border-color: #f5c48a; }
.kadd { color: #b45309; font-weight: 600; }
.kpage .cols > .card { background: #fff; }
.kpage .cols > .card h2 { font-size: 18px; color: #2f1810; }
.kline { display: flex; align-items: center; gap: 8px; padding: 8px 10px; border-radius: 8px; background: #f7f1e7; border-inline-start: 5px solid var(--line); }
.kpage .ox-tabs.seg { display: flex; background: none; border-radius: 0; padding: 0; }
.kpage .ox-tabs.seg button { border-radius: 0; color: #5b4636; padding: 10px 18px; }
.kpage .ox-tabs.seg button.on { background: none; box-shadow: none; color: var(--brand); }
.kmain { display: grid; gap: 12px; min-width: 0; }
.ox-body.nostations { grid-template-columns: minmax(0, 1fr); }
.ox-cat.warnc:not(.on) .n { color: var(--bad); font-weight: 700; }
.kn { display: inline-grid; place-items: center; min-width: 22px; height: 22px; padding: 0 6px; border-radius: 11px; background: #efe5d6; font-size: 13px; color: #5b4636; }
.ox-tabs > .on .kn { background: var(--brand); color: #fff; }
.ksync { display: inline-flex; align-items: center; gap: 6px; color: var(--muted); font-size: 13px; align-self: center; }
.ksync i { width: 8px; height: 8px; border-radius: 50%; background: #2f7a2a; } .ksync i.off { background: var(--bad); }
.kline.preparing { border-inline-start-color: var(--warn); background: var(--warn-soft); }
.kline.ready { border-inline-start-color: var(--ok); background: var(--ok-soft); }
/* sent back: a colour nothing else on the screen has, and what was made once is hatched */
.kpage .cols > .card.kback { border: 3px solid #6d28d9; }
.tag.kbacktag { background: #6d28d9; border-color: #6d28d9; color: #fff; font-weight: 700; }
.kbackhint { padding: 9px 12px; border-radius: 8px; background: #f1eafd; color: #4c1d95; font-size: 14.5px; font-weight: 650; line-height: 1.45; }
.kline.made { border-inline-start-color: #6d28d9; background: repeating-linear-gradient(135deg, #f6f1fe 0 12px, #ebe1fc 12px 24px); }
.kname { font-size: 17px; font-weight: 700; }
.mv { width: auto; padding: 2px 6px; font-size: 12px; margin-inline-start: 6px; }
.check.top { align-items: flex-start; }
.krush { margin-inline-end: 4px; vertical-align: middle; }
.kround { color: var(--warn, #b26a00); font-weight: 700; }
</style>
