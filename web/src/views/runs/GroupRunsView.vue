<script setup lang="ts">
// 商家拼单 in the back office (docs/MERCHANT_GROUP_ORDER_DESIGN.md §5, §8,
// §8.1, mockup 02): the store's group orders by where they stand, and one of
// them: what it is, the buttons to close it now, postpone it, change it,
// share it or call it off, how it stands, its orders by their numbers with
// what each pays and how, the transfers to check, and what the kitchen makes
// in all. The numbers are the server's; nothing here works money out.
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { blob } from '../../api'
import { money, t } from '../../i18n'
import { session } from '../../session'
import { multiBrand } from '../../brands'
import { useLive } from '../../live'
import { latest } from '../../retry'
import { claimWaits } from '../../runCore'
import { addDays, atZone, dayOf, hm } from '../../service'
import { cancelRun, closeRun, codeName, decidePay, listRuns, liveOrder, payCodes, payFilePath, postponeRun, runError, runNeeds, runPrep, runPrintPath,
  runOrders, runState, runTitle, runWhen, type GroupRun, type PayCode, type RunOrder, type RunStatus } from '../../groupRuns'
import '../../officeStrings'
import '../../runPlaces'
import RunShare from './RunShare.vue'

const bid = session.branchId!
const route = useRoute(), router = useRouter()
type Tab = 'open' | 'closed' | 'done' | 'cancelled'
const TABS: Tab[] = ['open', 'closed', 'done', 'cancelled']
const tabOf = (s: RunStatus): Tab => s === 'failed' ? 'cancelled' : s

const runs = ref<GroupRun[]>([])
const tab = ref<Tab>('open')
const picked = ref(Number(route.query.id) || 0)
const run = computed(() => runs.value.find(r => r.id === picked.value) ?? null)
const orders = ref<RunOrder[]>([])
const codes = ref<PayCode[]>([])
const error = ref(''), note = ref(''), busy = ref(false), loaded = ref(false)
const shown = computed(() => runs.value.filter(r => tabOf(r.status) === tab.value))
const count = (k: Tab) => runs.value.filter(r => tabOf(r.status) === k).length

// the clock the deadlines count down on
const now = ref(Date.now())
const tick = window.setInterval(() => { now.value = Date.now() }, 20000)
onBeforeUnmount(() => window.clearInterval(tick))

const sharing = ref(false)
let first = true
async function load() {
  const list = await listRuns(bid)
  runs.value = list
  if (picked.value && !list.some(r => r.id === picked.value)) picked.value = 0
  if (first) {
    // the run asked for, else the first open one, else the first there is
    first = false
    const r = run.value ?? list.find(x => x.status === 'open') ?? list[0]
    if (r) { picked.value = r.id; tab.value = tabOf(r.status) }
    // just started: its link and poster at once
    if (r && route.query.share === '1') { sharing.value = true; void router.replace({ query: { id: String(r.id) } }) }
  } else if (run.value && tabOf(run.value.status) !== tab.value) {
    // the run looked at closed or ended: its tab follows it
    tab.value = tabOf(run.value.status)
  }
  // another may be picked while the answer is on its way (review d70f746 F19-4)
  const id = picked.value
  const o = id ? await runOrders(bid, id) : []
  if (picked.value === id) orders.value = o
  loaded.value = true
}
const live = useLive(() => `/merchant/branches/${bid}/events`, load, { quiet: true, told: true })
// what the latest read failed with: gone again with the next good one
const stale = live.error
void payCodes(bid).then(c => { codes.value = c }).catch(() => null)

function pick(r: GroupRun) {
  if (picked.value === r.id) return
  picked.value = r.id; orders.value = []; note.value = ''
  void router.replace({ query: { id: String(r.id) } })
  void runOrders(bid, r.id).then(o => { if (picked.value === r.id) orders.value = o }).catch(e => { error.value = runError(e) })
}
function pickTab(k: Tab) {
  tab.value = k
  const r = runs.value.find(x => tabOf(x.status) === k)
  if (r) pick(r)
  else { picked.value = 0; orders.value = [] }
}

// ---- one run ----
const tz = computed(() => run.value?.timezone ?? 'Asia/Manila')
const cur = computed(() => run.value?.currency ?? '')
const live2 = computed(() => orders.value.filter(liveOrder))
function leftText(iso: string): string {
  const m = Math.max(0, Math.floor((new Date(iso).getTime() - now.value) / 60000))
  return m < 60 ? t('gr.left_min', { n: m }) : t('gr.left_h', { h: Math.floor(m / 60), m: m % 60 })
}
const meta = computed(() => {
  const r = run.value
  if (!r) return [] as string[]
  const out = [t('gr.m.' + r.mode)]
  if (r.mode === 'drop') out.push(t('gr.fee_each', { s: money(r.fee, r.currency) }))
  if (r.mode !== 'own') out.push(t('gr.min_each', { s: money(r.min_order, r.currency) }))
  if (r.need_orders != null) out.push(t('gr.need_orders', { n: r.need_orders }))
  if (r.need_amount != null) out.push(t('gr.need_total', { s: money(r.need_amount, r.currency) }))
  if (r.max_orders != null) out.push(t('gr.max', { n: r.max_orders }))
  if (r.place_shelf) out.push(t('gr.shelf', { s: r.place_shelf }))
  return out
})
// called off or not gone ahead: nothing left to make or collect
const gone = computed(() => !!run.value && (run.value.status === 'cancelled' || run.value.status === 'failed'))
const stats = computed(() => {
  const r = run.value!
  const lv = live2.value
  const due = lv.filter(o => !o.paid && o.due > 0)
  return {
    room: r.max_orders != null ? String(Math.max(0, r.max_orders - r.orders)) : '',
    cash: due.reduce((s, o) => s + o.due, 0),
    waiting: lv.filter(o => o.claim?.status === 'submitted').length,
    unpaid: lv.filter(o => !o.paid && o.claim?.status !== 'submitted').length,
  }
})
// the bar: how full it is, and where it goes ahead
const bar = computed(() => {
  const r = run.value
  if (!r) return null
  // against what it needs to go ahead, the orders that count for that
  const n = r.need_orders ? r.counted : r.orders
  const top = r.max_orders ?? (r.need_orders ? Math.max(r.need_orders, n) : 0)
  if (!top) return null
  return { fill: Math.min(100, n / top * 100), mark: r.need_orders ? Math.min(100, r.need_orders / top * 100) : null }
})
const itemsLine = computed(() => (run.value?.items ?? []).map(it => it.cap != null
  ? t('gr.items_left', { name: it.name, n: Math.max(0, it.cap - it.taken) }) : t('gr.items_taken', { name: it.name, n: it.taken })))

// what the kitchen makes in all, of the orders still on (SJ25)
const prep = computed(() => runPrep(orders.value))
const view = ref<'list' | 'prep'>('list')

const goodsLines = (o: RunOrder) => o.goods.map(g => `${g.name}${g.opts ? ' ' + g.opts : ''} ×${g.qty}${g.note ? ' · ' + g.note : ''}`)
const way = (id: number) => { const c = codes.value.find(x => x.channel_id === id); return c ? codeName(c) : '' }
// how an order stands with paying
function payCell(o: RunOrder): { text: string; tone: string } {
  if (!liveOrder(o)) return { text: t('gr.o.' + (o.status === 'rejected' ? 'rejected' : 'cancelled'))
    + (o.owed_back ? ' · ' + t('gr.p.back', { s: money(o.owed_back, run.value!.currency) }) : ''), tone: 'bad' }
  const r = run.value!
  if (r.pay === 'first') {
    if (o.paid) return { text: o.claim?.status === 'confirmed' ? `${t('gr.p.paid')} · ${o.claim.method}` : t('gr.p.balance'), tone: 'ok' }
    if (o.claim?.status === 'submitted') return { text: t('gr.p.waiting'), tone: 'warn' }
    if (o.claim?.status === 'refused') return { text: t('gr.p.refused'), tone: 'bad' }
    return { text: t('gr.p.due', { s: money(o.due, r.currency) }), tone: '' }
  }
  return o.paid ? { text: t('gr.p.balance'), tone: 'ok' } : { text: t('gr.p.cash', { s: money(o.due, r.currency) }), tone: '' }
}
const tipText = computed(() => {
  const r = run.value!
  return t('gr.tip', { t: hm(r.closes_at, tz.value), rule: t(r.pay === 'first' ? 'gr.close_rule_first' : 'gr.close_rule') })
})

async function act(fn: () => Promise<unknown>, done = '') {
  if (busy.value) return
  busy.value = true; error.value = ''; note.value = ''
  try { await fn(); note.value = done; await load() } catch (e) { error.value = runError(e); await load().catch(() => null) } finally { busy.value = false }
}
function closeNow() {
  const r = run.value!
  const short = runNeeds(r)
  if (!confirm(short ? t('gr.close_short', { s: short }) : t('gr.close_ask', { rule: t(r.pay === 'first' ? 'gr.close_rule_first' : 'gr.close_rule') }))) return
  void act(() => closeRun(bid, r.id))
}

// postponing: a later day and time on the store's clock
const pp = reactive({ on: false, day: '', time: '' })
function openPostpone() {
  const r = run.value!
  error.value = ''
  const later = new Date(new Date(r.serve_at).getTime() + 30 * 60000).toISOString()
  Object.assign(pp, { on: true, day: dayOf(later, tz.value), time: hm(later, tz.value) })
}
const ppDays = computed(() => {
  const r = run.value
  if (!r) return [] as string[]
  const d0 = dayOf(r.serve_at, tz.value)
  return Array.from({ length: 7 }, (_, i) => addDays(d0, i))
})
function postpone() {
  const r = run.value!
  void act(async () => { await postponeRun(bid, r.id, atZone(pp.day, pp.time, tz.value)); pp.on = false })
}

// calling it off, with the reason everyone is told
const cc = reactive({ on: false, reason: '' })
function openCancel() { error.value = ''; cc.on = true }
// what a window said goes with it: closed, it stood on the page (review bea0966 F18+F19-9)
function shutWin(w: { on: boolean }) { w.on = false; error.value = '' }
// an answer to what is done in a window is said in it, not on the page behind
const inWindow = computed(() => !!run.value && (pp.on || cc.on || !!pc.order))
function cancel() {
  const r = run.value!
  void act(async () => { await cancelRun(bid, r.id, cc.reason.trim()); cc.on = false; cc.reason = '' })
}

// a transfer to check: the screenshot beside what is owed. The picture that
// comes back is this order's or nobody's: one opened before and closed may
// come after it (review d70f746 F19-2).
const pc = reactive({ order: null as RunOrder | null, url: '', loading: false })
const pic = latest()
async function openClaim(o: RunOrder) {
  if (!o.claim) return
  closeClaim()
  error.value = ''
  const mine = pic.next()
  pc.order = o; pc.loading = true
  try {
    const url = await blob(payFilePath(bid, o.claim.file_id))
    if (mine()) pc.url = url
    else URL.revokeObjectURL(url)
  } catch (e) { if (mine()) error.value = runError(e) } finally { if (mine()) pc.loading = false }
}
function closeClaim() {
  pic.next()
  if (pc.url) URL.revokeObjectURL(pc.url)
  pc.order = null; pc.url = ''; pc.loading = false
}
function shutClaim() { closeClaim(); error.value = '' }
onBeforeUnmount(closeClaim)
// answered by someone else, or another sent since: what is on the screen is
// no longer what the order waits on (review d70f746 F19-3)
watch(orders, list => {
  const o = pc.order
  if (o && !busy.value && !claimWaits(list, o.order_id, o.claim!.id)) { closeClaim(); note.value = t('gr.pc.moved') }
})
function decide(ok: boolean) {
  const o = pc.order, r = run.value
  if (!o || !r || pc.loading) return
  if (!ok && !confirm(t(liveOrder(o) ? 'gr.pc.no_ask' : 'gr.pc.gone_no_ask'))) return
  void act(async () => {
    try { orders.value = await decidePay(bid, r.id, o.order_id, o.claim!.id, ok) } finally { closeClaim() }
  })
}
// transfers nobody looked at of orders that are off: money that came goes back
const goneClaims = computed(() => orders.value.filter(o => !liveOrder(o) && o.claim?.status === 'submitted').length)
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page grv" data-testid="group-runs">
    <div class="ox-head">
      <div><h1>{{ t('gr.nav') }} <small class="grv-n">{{ t('gr.head_n', { n: count('open') }) }}</small></h1><p class="ox-sub">{{ t('gr.sub') }}</p></div>
      <div class="ox-acts">
        <router-link class="btn" to="/merchant/group-runs/places" data-testid="gr-to-places">{{ t('gp.title') }}</router-link>
        <router-link class="btn" to="/merchant/settings#set-paycodes" data-testid="gr-to-codes">{{ t('gr.pay_codes') }}</router-link>
        <router-link data-help="gr-new" class="btn primary" to="/merchant/group-runs/new" data-testid="gr-new">+ {{ t('gr.new') }}</router-link>
      </div>
    </div>
    <div v-if="error && !inWindow" class="banner bad" data-testid="gr-error" @click="error = ''">{{ error }}</div>
    <div v-else-if="stale" class="banner bad" data-testid="gr-stale">{{ stale }}</div>
    <div v-if="note" class="banner ok" @click="note = ''">{{ note }}</div>

    <div v-if="loaded && !runs.length" class="ox-panel ox-empty" data-testid="gr-none">{{ t('gr.none') }}</div>
    <div v-else class="grv-cols">
      <!-- the runs -->
      <section class="ox-panel flush grv-list">
        <div class="ox-tabs grv-tabs">
          <button v-for="k in TABS" :key="k" type="button" :class="{ on: tab === k }" :data-testid="'gr-tab-' + k" @click="pickTab(k)">
            {{ t('gr.t.' + k) }}<span v-if="count(k)" class="grv-c">{{ count(k) }}</span></button>
        </div>
        <div v-if="!shown.length" class="ox-empty">{{ t('gr.none_tab') }}</div>
        <button v-for="r in shown" :key="r.id" type="button" class="grv-row" :class="{ on: r.id === picked }" data-testid="gr-row" :data-id="r.id" :data-status="r.status" @click="pick(r)">
          <span class="grv-row-t">{{ runTitle(r) }}<span v-if="multiBrand()" class="ox-tag">{{ r.brand_name }}</span></span>
          <span class="grv-row-n">{{ r.max_orders != null ? `${r.orders} / ${r.max_orders}` : r.orders }}</span>
          <span class="grv-row-s small muted">{{ t('gr.m.' + r.mode) }} · {{ t('gr.closes', { t: runWhen(r.closes_at, r.timezone) }) }}<template v-if="r.mode === 'drop'"> · {{ t('gr.fee_each', { s: money(r.fee, r.currency) }) }}</template><template v-if="r.pay === 'first'"> · {{ t('gr.pay_first_tag') }}</template></span>
          <span class="ox-pill" :class="runState(r).tone">{{ runState(r).text }}</span>
        </button>
        <p class="grv-rule small muted">{{ t('gr.rule') }}</p>
      </section>

      <!-- one run -->
      <section v-if="run" class="ox-panel grv-one" data-testid="gr-run" :data-id="run.id" :data-status="run.status">
        <div class="grv-h">
          <h2>{{ runTitle(run) }} <span class="ox-pill" :class="runState(run).tone" data-testid="gr-state">{{ runState(run).text }}</span></h2>
          <div class="grv-acts">
            <button v-if="run.status === 'open'" type="button" class="btn primary small" :disabled="busy" data-testid="gr-close" @click="closeNow">{{ t('gr.a.close') }}</button>
            <button v-if="run.status === 'open' || run.status === 'closed'" type="button" class="btn small" :disabled="busy" data-testid="gr-postpone" @click="openPostpone">{{ t('gr.a.postpone') }}</button>
            <router-link v-if="run.status === 'open'" class="btn small" :to="`/merchant/group-runs/${run.id}/edit`" data-testid="gr-edit">{{ t('gr.a.edit') }}</router-link>
            <button v-if="run.status === 'open' || run.status === 'closed'" type="button" class="btn small" data-testid="gr-share" @click="sharing = true">{{ t('gr.a.share') }}</button>
            <button v-if="run.status === 'open' || run.status === 'closed'" type="button" class="btn small grv-cancel" :disabled="busy" data-testid="gr-cancel" @click="openCancel">{{ t('gr.a.cancel') }}</button>
          </div>
        </div>
        <p class="grv-meta small">
          <span v-if="run.status === 'open'" class="grv-left">⏱ {{ t('gr.closes', { t: hm(run.closes_at, tz) }) }} · {{ leftText(run.closes_at) }}</span>
          <span v-for="m in meta" :key="m">{{ m }}</span>
          <span v-if="run.plan_day" class="ox-tag" data-testid="gr-by-plan">{{ t('gp.col.plan') }}</span>
          <span class="ox-tag" :class="run.pay === 'first' ? 'gold' : ''" data-testid="gr-pay">{{ t(run.pay === 'first' ? 'gr.pay_first_tag' : 'gr.pay_any_tag') }}</span>
        </p>
        <p v-if="run.end_reason" class="small bad" data-testid="gr-why">{{ t('gr.end_why', { s: run.end_reason }) }}</p>
        <p v-if="goneClaims" class="banner warn" data-testid="gr-gone-claims">{{ t('gr.pc.gone_n', { n: goneClaims }) }}</p>
        <p v-if="run.note" class="small muted grv-note">“{{ run.note }}”</p>
        <p v-if="itemsLine.length" class="small grv-items">{{ itemsLine.join(' · ') }}</p>

        <div class="ox-stats grv-stats">
          <div class="ox-stat"><span class="v" :class="{ red: !!runNeeds(run) }" data-testid="gr-orders">{{ run.orders }}</span>
            <span class="l">{{ runNeeds(run) ? t('gr.s.orders_need', { s: runNeeds(run) }) : t('gr.s.orders') }}</span></div>
          <div class="ox-stat"><span class="v">{{ stats.room || '—' }}</span><span class="l">{{ stats.room ? t('gr.s.room') : t('gr.s.room_any') }}</span></div>
          <div class="ox-stat"><span class="v">{{ money(run.goods, cur) }}</span><span class="l">{{ t('gr.s.goods') }}</span></div>
          <div v-if="!gone && run.pay === 'first'" class="ox-stat"><span class="v" :class="{ red: stats.waiting > 0 }" data-testid="gr-waiting">{{ t('gr.s.wait', { n: stats.waiting }) }}</span>
            <span class="l">{{ t('gr.s.wait_h') }}</span><span v-if="stats.unpaid" class="l">{{ t('gr.s.unpaid_h') }} {{ stats.unpaid }}</span></div>
          <div v-else-if="!gone" class="ox-stat"><span class="v" data-testid="gr-cash">{{ money(stats.cash, cur) }}</span><span class="l">{{ t('gr.s.cash_h') }}</span></div>
        </div>
        <div v-if="bar" class="grv-bar"><i :style="{ width: bar.fill + '%' }"></i><b v-if="bar.mark != null" :style="{ insetInlineStart: bar.mark + '%' }"></b></div>

        <div class="grv-cols2">
          <div>
            <div class="ox-tabs grv-sub">
              <button type="button" :class="{ on: view === 'list' }" data-testid="gr-v-list" @click="view = 'list'">{{ t('gr.tab.list') }} <span class="grv-c">{{ live2.length }}</span></button>
              <button type="button" class="grv-prep-tab" :class="{ on: view === 'prep' }" data-testid="gr-v-prep" @click="view = 'prep'">{{ t('gr.tab.prep') }}</button>
            </div>
            <div v-if="view === 'list'" class="ox-scroll">
              <table class="data grv-table" data-testid="gr-orders-list">
                <thead><tr><th>{{ t('gr.c.no') }}</th><th>{{ t('gr.c.who') }}</th><th>{{ t('gr.c.goods') }}</th><th class="r">{{ t('gr.c.total') }}</th><th>{{ t('gr.c.pay') }}</th></tr></thead>
                <tbody>
                  <tr v-for="o in orders" :key="o.order_id" :class="{ gone: !liveOrder(o) }" data-testid="gr-order" :data-no="o.run_no" :data-status="o.status" :data-paid="o.paid">
                    <td><span class="grv-no">{{ String(o.run_no).padStart(2, '0') }}</span></td>
                    <td><b>{{ o.name || '—' }}</b><div class="small muted">{{ o.unit || '—' }}</div></td>
                    <td class="small"><div v-for="(g, i) in goodsLines(o)" :key="i">{{ g }}</div></td>
                    <td class="r">{{ money(o.total, cur) }}</td>
                    <td><span class="ox-pill" :class="payCell(o).tone" data-testid="gr-order-pay">{{ payCell(o).text }}</span>
                      <button v-if="o.claim?.status === 'submitted'" type="button" class="btn small primary grv-look" data-testid="gr-look" @click="openClaim(o)">{{ t('gr.p.look') }}</button></td>
                  </tr>
                  <tr v-if="!orders.length"><td colspan="5" class="ox-empty">{{ t('gr.list_none') }}</td></tr>
                </tbody>
              </table>
              <p v-if="orders.length" class="small muted grv-foot">{{ t('gr.list_foot') }}</p>
            </div>
            <div v-else class="grv-prep-wide">
              <div v-for="p in prep" :key="p.name + p.opts" class="grv-prep-row"><span>{{ p.name }} <small class="muted">{{ p.opts }}</small><small v-if="p.notes" class="grv-prep-n">{{ p.notes }}</small></span><b>×{{ p.qty }}</b></div>
              <div v-if="!prep.length" class="ox-empty">{{ t('gr.prep_none') }}</div>
              <div v-else class="grv-print">
                <a class="btn small" :href="runPrintPath(bid, run.id, 'prep')" target="_blank" rel="noopener" data-testid="gr-print-prep">{{ t('gr.print.prep') }}</a>
                <a class="btn small" :href="runPrintPath(bid, run.id, 'labels')" target="_blank" rel="noopener" data-testid="gr-print-labels">{{ t('gr.print.labels') }}</a>
              </div>
            </div>
          </div>
          <aside class="grv-side">
            <div v-if="!gone" class="grv-prep" data-testid="gr-prep">
              <div class="grv-prep-h"><b>{{ t('gr.tab.prep') }}</b> <small class="muted">{{ t('gr.prep_h', { n: live2.length }) }}</small></div>
              <div v-for="p in prep" :key="p.name + p.opts" class="grv-prep-row" data-testid="gr-prep-row"><span>{{ p.name }} <small class="muted">{{ p.opts }}</small><small v-if="p.notes" class="grv-prep-n" data-testid="gr-prep-notes">{{ p.notes }}</small></span><b>×{{ p.qty }}</b></div>
              <div v-if="!prep.length" class="small muted">{{ t('gr.prep_none') }}</div>
              <div v-else class="grv-print">
                <a class="btn small" :href="runPrintPath(bid, run.id, 'prep')" target="_blank" rel="noopener" data-testid="gr-side-prep">{{ t('gr.print.prep') }}</a>
                <a class="btn small" :href="runPrintPath(bid, run.id, 'labels')" target="_blank" rel="noopener" :title="t('gr.print.labels_h')" data-testid="gr-side-labels">{{ t('gr.print.labels') }}</a>
              </div>
            </div>
            <div v-if="run.status === 'open'" class="ox-tip small">ⓘ {{ tipText }}</div>
          </aside>
        </div>
      </section>
      <section v-else-if="loaded" class="ox-panel ox-empty">{{ t('gr.pick') }}</section>
    </div>

    <RunShare v-if="sharing && run" :run="run" @close="sharing = false" />

    <!-- postpone -->
    <div v-if="pp.on && run" class="sheet-mask" @click.self="shutWin(pp)">
      <form class="sheet grv-dlg" data-testid="gr-pp" @submit.prevent="postpone">
        <div class="sheet-head row between"><b>{{ t('gr.pp.title') }}</b><button type="button" class="btn link" @click="shutWin(pp)">{{ t('close') }}</button></div>
        <div class="grv-dlg-b">
          <p class="small muted">{{ t('gr.pp.h') }}</p>
          <div class="row" style="gap:8px">
            <select v-model="pp.day" data-testid="gr-pp-day"><option v-for="d in ppDays" :key="d" :value="d">{{ d }}</option></select>
            <input v-model="pp.time" type="time" required data-testid="gr-pp-time" />
          </div>
          <div v-if="error" class="banner bad small" data-testid="gr-dlg-error">{{ error }}</div>
          <button class="btn primary" :disabled="busy" data-testid="gr-pp-go">{{ t('gr.pp.go') }}</button>
        </div>
      </form>
    </div>

    <!-- cancel -->
    <div v-if="cc.on && run" class="sheet-mask" @click.self="shutWin(cc)">
      <form class="sheet grv-dlg" data-testid="gr-cc" @submit.prevent="cancel">
        <div class="sheet-head row between"><b>{{ t('gr.cc.title') }}</b><button type="button" class="btn link" @click="shutWin(cc)">{{ t('close') }}</button></div>
        <div class="grv-dlg-b">
          <p class="small muted">{{ t('gr.cc.h') }}</p>
          <label class="field"><span>{{ t('gr.cc.reason') }}</span><textarea v-model="cc.reason" rows="2" maxlength="200" required data-testid="gr-cc-reason"></textarea></label>
          <div v-if="error" class="banner bad small" data-testid="gr-dlg-error">{{ error }}</div>
          <button class="btn primary grv-cancel-go" :disabled="busy || !cc.reason.trim()" data-testid="gr-cc-go">{{ t('gr.cc.go') }}</button>
        </div>
      </form>
    </div>

    <!-- a transfer to check -->
    <div v-if="pc.order && run" class="sheet-mask" @click.self="shutClaim">
      <div class="sheet grv-dlg grv-pc" role="dialog" aria-modal="true" data-testid="gr-claim">
        <div class="sheet-head row between"><b>{{ t('gr.pc.title', { no: String(pc.order.run_no).padStart(2, '0'), name: pc.order.name }) }}</b>
          <button type="button" class="btn link" @click="shutClaim">{{ t('close') }}</button></div>
        <div class="grv-dlg-b">
          <div class="grv-pc-pic">
            <img v-if="pc.url" :src="pc.url" alt="" data-testid="gr-claim-img" />
            <span v-else class="muted small">{{ t('gr.pc.loading') }}</span>
          </div>
          <dl class="ox-kv">
            <dt>{{ t('gr.c.total') }}</dt><dd><b class="grv-pc-amt" data-testid="gr-claim-amount">{{ money(pc.order.claim!.amount, cur) }}</b></dd>
            <dt>{{ t('gr.c.pay') }}</dt><dd>{{ t('gr.pc.way', { s: way(pc.order.claim!.channel_id) || pc.order.claim!.method }) }}</dd>
            <template v-if="pc.order.claim!.ref"><dt>#</dt><dd>{{ t('gr.pc.ref', { s: pc.order.claim!.ref }) }}</dd></template>
            <dt>⏱</dt><dd>{{ t('gr.pc.at', { t: runWhen(pc.order.claim!.created_at, tz) }) }}</dd>
          </dl>
          <div v-if="error" class="banner bad small" data-testid="gr-dlg-error">{{ error }}</div>
          <p class="small muted" data-testid="gr-claim-h">{{ t(liveOrder(pc.order) ? 'gr.pc.h' : 'gr.pc.gone_h') }}</p>
          <div class="row" style="gap:8px">
            <button type="button" class="btn grow" :disabled="busy || pc.loading" data-testid="gr-claim-no" @click="decide(false)">{{ t('gr.pc.no') }}</button>
            <button type="button" class="btn primary grow" :disabled="busy || pc.loading" data-testid="gr-claim-ok" @click="decide(true)">{{ t('gr.pc.ok') }}</button>
          </div>
        </div>
      </div>
    </div>
  </div>
  </div>
</template>

<style scoped>
.grv-n { font-size: 14px; font-weight: 500; color: var(--muted); margin-inline-start: 8px; }
.grv-cols { display: grid; grid-template-columns: minmax(280px, 0.9fr) minmax(0, 2fr); gap: 14px; align-items: start; }
.grv-tabs { padding: 0 6px; gap: 2px; }
.grv-tabs > button { padding: 10px 10px; font-size: 15px; white-space: nowrap; }
.grv-c { display: inline-block; min-width: 18px; padding: 0 5px; border-radius: 9px; background: #efe6da; color: #6f5a4b; font-size: 12px; line-height: 18px; text-align: center; }
.grv-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 2px 10px; width: 100%; text-align: start; border: 0; border-bottom: 1px solid var(--line);
  border-inline-start: 3px solid transparent; background: none; padding: 11px 12px; font: inherit; cursor: pointer; }
.grv-row:hover { background: #fbf5ec; }
.grv-row.on { background: #fdf0ea; border-inline-start-color: var(--brand); }
.grv-row-t { font-weight: 600; color: #2f1810; overflow-wrap: anywhere; }
.grv-row-t .ox-tag { margin-inline-start: 6px; }
.grv-row-n { font-variant-numeric: tabular-nums; font-weight: 600; text-align: end; }
.grv-row-s { grid-column: 1; }
.grv-row .ox-pill { grid-column: 2; grid-row: 2; justify-self: end; font-size: 12px; }
.grv-rule { padding: 12px; margin: 0; }
.grv-h { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; justify-content: space-between; }
.grv-h h2 { margin: 0; font-size: 19px; color: #2f1810; display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.grv-acts { display: flex; flex-wrap: wrap; gap: 6px; }
.grv-cancel { color: var(--brand); border-color: #e7b9ad; }
.grv-meta { display: flex; flex-wrap: wrap; gap: 4px 14px; margin: 10px 0 6px; color: #6f5a4b; }
.grv-left { color: var(--brand); font-weight: 600; }
.grv-note, .grv-items { margin: 0 0 6px; }
.grv-stats { margin: 10px 0 8px; }
.grv-bar { position: relative; height: 8px; background: #efe6da; border-radius: 4px; margin: 0 0 14px; }
.grv-bar i { position: absolute; inset-block: 0; inset-inline-start: 0; background: var(--brand); border-radius: 4px; }
.grv-bar b { position: absolute; top: -3px; width: 2px; height: 14px; background: #2f1810; }
.grv-cols2 { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 14px; align-items: start; }
.grv-sub button { font-size: 15px; padding: 8px 12px; }
.grv-prep-tab { display: none !important; }
.grv-table { margin-top: 6px; }
.grv-table tr.gone td { opacity: .5; }
.grv-table td { vertical-align: top; }
.grv-no { display: inline-block; min-width: 34px; padding: 3px 6px; border-radius: 8px; background: #2f1810; color: #fff; font-weight: 700; text-align: center; font-variant-numeric: tabular-nums; }
.grv-look { margin-top: 4px; display: block; }
.grv-foot { text-align: center; margin: 8px 0 0; }
.grv-side { display: grid; gap: 12px; }
.grv-prep { border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; background: #fff; }
.grv-prep-h { margin-bottom: 6px; }
.grv-prep-row { display: flex; justify-content: space-between; gap: 10px; padding: 7px 0; border-bottom: 1px dashed var(--line); }
.grv-prep-row:last-of-type { border-bottom: 0; }
.grv-prep-row > span { min-width: 0; }
.grv-prep-n { display: block; color: var(--brand); }
.grv-print { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 10px; }
.grv-prep-wide { padding: 6px 4px; }
.grv-dlg { max-width: 420px; }
.grv-dlg-b { padding: 12px 16px 16px; display: grid; gap: 12px; overflow-y: auto; }
.grv-dlg-b p { margin: 0; }
.grv-cancel-go { background: var(--brand); }
.grv-pc { max-width: 480px; }
.grv-pc-pic { display: grid; place-items: center; min-height: 200px; background: #f6efe4; border-radius: 12px; padding: 8px; }
.grv-pc-pic img { max-width: 100%; max-height: 52vh; border-radius: 8px; }
.grv-pc-amt { font-size: 17px; color: var(--brand); }
@media (max-width: 1180px) {
  .grv-cols2 { grid-template-columns: 1fr; }
  .grv-side .grv-prep { display: none; }
  .grv-prep-tab { display: inline-flex !important; }
}
@media (max-width: 900px) {
  .grv-cols { grid-template-columns: 1fr; }
}
</style>
