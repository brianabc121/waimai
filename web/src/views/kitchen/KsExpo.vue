<script setup lang="ts">
// The pass (出餐屏, docs/KITCHEN_SCREEN_DESIGN.md §10): three columns from
// left to right. 等齐: the deliveries and pickups still waiting for goods, a
// line each with a dot a station and what is missing (KS23), only to look at.
// 打包核对: those with everything, each line ticked and the bags counted
// before 确认打包 (KS24, K03). 交出: the packed ones to hand to the customer
// or the rider (whether the rider is at the store, Q14; the bag's ticket
// typed first, docs/HANDOFF_CHECK_DESIGN.md), and the tables' goods to carry
// out (KS25). Nothing is marked made here. An outside courier written down
// for it (docs/COURIER_PICKUP_DESIGN.md §6): blue, the rider as typed, large,
// when it was called and, cash on delivery, that the courier pays first (the
// board carries no money: the amount is on the sheet), and "交给跑腿" with the
// desk's sheet on the order read again with its money, for whoever may handle
// orders and read them.
import { computed, defineAsyncComponent, inject, ref, type Ref } from 'vue'
import { both, pick, t, whenText } from '../../i18n'
import { can } from '../../session'
import { seqText } from '../../seq'
import { bagText, runTag } from '../../runTag'
import { addons } from '../../addon'
import { backHint, backTag } from '../../kitchenBack'
import { orderNoteText } from '../../notes'
import { get, post } from '../../api'
import { useHandoffCheck } from '../../handoffStaff'
import HandoffCheckSheet from '../HandoffCheckSheet.vue'
import type { Order, OrderItem, Station } from '../../types'
import { clock, expoColumns, isOpen, lineBits, liveLines, stationDots, timerStart, tone, type Checks } from '../../kitchenScreen'
import KsText from './KsText.vue'
import './ksStrings'

const props = defineProps<{
  orders: Order[]
  run: (fn: () => Promise<unknown>) => Promise<void>
  // nothing was read yet: an empty column is not "none"
  never: boolean
  // the packer's ticks and bags: the screen's, which outlives the switch to 制作
  checks: Checks
  target: number
  stations: Station[]
  ridersIn: number[]
  stationMark: (id: number | null) => { short: string; color: string } | null
  names: 'one' | 'two'
}>()

const sec = inject<Ref<number>>('ks-sec', ref(Date.now()))
const cols = computed(() => expoColumns(props.orders))
defineExpose({ counts: computed(() => ({ wait: cols.value.wait.length, pack: cols.value.pack.length, hand: cols.value.hand.length + cols.value.serve.length })) })

const icon: Record<string, string> = { pickup: '🥡', delivery: '🛵', dine_in: '🍽' }
// what a bag is called: its number in the 商家拼单, as large on its label,
// else the day's (bagText, as the hand-over sheet calls it; review 1184f67
// F32-13); under it the day's number when it is not the name, and the order's
const no = (o: Order) => o.service_type === 'dine_in' ? `${t('table')} ${o.table_name}` : bagText(o) || o.public_no
const sub = (o: Order) => [runTag(o) ? seqText(o) : '', bagText(o) ? o.public_no : ''].filter(Boolean).join(' · ')
const due = (o: Order) => o.scheduled_for ? t('ks.sched', { t: whenText(o.scheduled_for, o.timezone).split(' ').pop() ?? '' }) : ''
// an order in several baskets: each line says whose bag it goes in (F32-14)
const baskets = (o: Order) => liveLines(o).some(i => i.basket > 1)
const name = (x: { name: string; name_en: string }) => props.names === 'two' ? both(x.name, x.name_en) : pick(x.name, x.name_en)
const bitWords = computed(() => ({ option: name, extra: (x: string) => t('ks.extra', { x }) }))
const bits = (it: OrderItem) => lineBits(it, bitWords.value)
const elapsed = (o: Order) => sec.value - timerStart(o, liveLines(o))
const tn = (o: Order) => tone(elapsed(o), props.target)

// 等齐: a dot a station, what is missing
const ids = computed(() => props.stations.map(s => s.id))
const legend = computed(() => props.stations.filter(s => s.active).map(s => props.stationMark(s.id)?.short ?? '').join(' · '))
const dots = (o: Order) => stationDots(o, ids.value)
const dotTitle = (id: number | null) => id === null ? t('ks.none') : (s => s ? pick(s.name, s.name_en) : '')(props.stations.find(s => s.id === id))
const missing = (o: Order) => liveLines(o).filter(isOpen)
  .map(i => `${name(i)}${i.qty > 1 ? ` ×${i.qty}` : ''}${i.prep_status === 'preparing' ? `（${t('ks.x.doing')}）` : ''}`).join('、')
const rushed = (o: Order) => liveLines(o).some(i => isOpen(i) && i.rush_at)

// 打包核对: the packer's ticks and bags, tied to the manifest version: any change to the order clears them
function check(o: Order) {
  const checks = props.checks, c = checks[o.id]
  if (!c || c.manifest !== o.manifest_version) checks[o.id] = { manifest: o.manifest_version, ticked: new Set(), bags: Math.max(1, o.bags ?? 1) }
  return checks[o.id]
}
function tick(o: Order, it: OrderItem) {
  const c = check(o)
  if (c.ticked.has(it.id)) c.ticked.delete(it.id); else c.ticked.add(it.id)
}
const ticked = (o: Order) => liveLines(o).filter(i => check(o).ticked.has(i.id)).length
const allTicked = (o: Order) => ticked(o) === liveLines(o).length
const addedTo = (o: Order) => addons(o).length > 0 && !!o.bags
const pack = (o: Order) => props.run(() => post(`/kitchen/orders/${o.id}/pack?via=board`, { bags: check(o).bags, manifest_version: o.manifest_version }))

// 交出 and 上桌
const hc = useHandoffCheck()
const handoff = (o: Order) => props.run(() => hc.withCheck({ title: t('hc.sh.hand_t', { name: o.delivery?.rider_name ?? '' }), go: t('handoff_rider') },
  d => post(`/merchant/orders/${o.id}/handoff`, d[o.id] ? { check_digits: d[o.id] } : {})))
const riderIn = (o: Order) => !!o.delivery && props.ridersIn.includes(o.delivery.rider_id)
// the courier coming for it: the desk's hand-over sheet, loaded when first opened
const CourierHandSheet = defineAsyncComponent(() => import('../CourierHandSheet.vue'))
const crHand = computed(() => can('order.handle') && can('order.read'))
// the order as the desk reads it, its money with it: what the courier hands over is on the sheet
const handing = ref<Order | null>(null)
const handOpen = (o: Order) => props.run(async () => {
  const now = await get<Order>(`/merchant/orders/${o.id}`), was = handing.value?.id === o.id ? handing.value.courier : undefined
  // read again with the sheet open and that courier called off: the sheet stays, and says so (review 1184f67 F14-2)
  handing.value = was && now.courier?.id !== was.id ? { ...now, courier: { ...was, status: 'cancelled' } } : now
})
const coming = (o: Order) => o.service_type === 'delivery' && !o.delivery && o.courier?.status === 'booked' ? o.courier : null
const hm = (iso: string, tz?: string) => new Date(iso).toLocaleTimeString('en-GB', { timeZone: tz, hour: '2-digit', minute: '2-digit' })
// "12:31 叫车 · 等了 9 分钟 · 货到付款，跑腿先交钱"
function crMeta(o: Order) {
  const j = o.courier!
  return [t('ks.x.cr_meta', { time: hm(j.created_at, o.timezone), n: Math.max(0, Math.floor((sec.value - new Date(j.created_at).getTime()) / 60000)) }),
    o.payment_status === 'paid' ? '' : t('ks.x.cr_pay')].filter(Boolean).join(' · ')
}
const toServe = (o: Order) => liveLines(o).filter(i => i.prep_status === 'ready')
const serve = (it: OrderItem) => props.run(() => post(`/merchant/bill-items/${it.id}/serve`))
</script>

<template>
  <div class="ks-x">
    <section class="ks-xc" data-testid="ks-x-wait">
      <h3>{{ t('ks.x.wait') }} <i>{{ cols.wait.length }}</i><small v-if="legend" class="ks-legend">{{ t('ks.x.dots', { s: legend }) }}</small></h3>
      <div class="ks-xl">
        <div v-if="!cols.wait.length && !never" class="ks-xe">{{ t('ks.x.empty') }}</div>
        <div v-for="o in cols.wait" :key="o.id" class="ks-wr" :class="'t-' + tn(o)" data-testid="ks-wait-row" :data-no="o.public_no" :data-k-order="o.public_no">
          <b class="ks-wno">{{ no(o) }}</b>
          <span class="ks-wsvc">{{ t(o.service_type) }}</span>
          <span class="ks-dots"><i v-for="d in dots(o)" :key="String(d.station)" :class="d.dot" :title="dotTitle(d.station)"></i></span>
          <span class="ks-wmiss"><b v-if="rushed(o)" class="red">{{ t('ks.rush_s') }}</b>
            <span v-if="o.sent_back" class="mk purple" data-testid="k-back">↩ {{ backTag(o) }}</span>
            <span v-if="o.swap?.mode === 'remake'" class="mk red" data-testid="k-remake">{{ t('jj.k.remake_hint') }}</span>
            <span v-if="due(o)" class="mk blue" data-testid="ks-sched">{{ due(o) }}</span>
            {{ t('ks.x.missing', { list: missing(o) }) }}</span>
          <span class="ks-wt">{{ clock(elapsed(o)) }}</span>
        </div>
      </div>
    </section>

    <section class="ks-xc" data-testid="ks-x-pack">
      <h3>{{ t('ks.x.pack') }} <i>{{ cols.pack.length }}</i></h3>
      <div class="ks-xl">
        <div v-if="!cols.pack.length && !never" class="ks-xe">{{ t('ks.x.empty') }}</div>
        <div v-for="o in cols.pack" :key="o.id" class="ks-xk" :class="{ redo: addedTo(o), back: !!o.sent_back }" data-testid="ks-pack-card" :data-k-order="o.public_no">
          <header class="ks-xh ok"><b>{{ no(o) }}</b><span>{{ icon[o.service_type] }} {{ t(o.service_type) }}</span><span class="grow"></span><span class="ks-xt">{{ clock(elapsed(o)) }}</span></header>
          <div class="ks-xm">
            <span v-if="due(o)" class="mk blue" data-testid="ks-sched">{{ due(o) }}</span>
            <span v-if="sub(o)" class="ks-xsub" data-testid="ks-x-no">{{ sub(o) }}</span>
            <span v-if="o.sent_back" class="mk purple" data-testid="k-back">↩ {{ backTag(o) }}</span>
            <span v-if="o.swap?.mode === 'remake'" class="mk red" data-testid="k-remake">{{ t('jj.k.remake_hint') }}</span>
          </div>
          <div v-if="o.sent_back" class="ks-xhint" data-testid="k-back-hint">{{ backHint(o) }}</div>
          <div v-if="addedTo(o)" class="ks-xwarn" data-testid="k-repack">{{ t('ks.x.repack', { n: o.bags ?? 1 }) }}</div>
          <div v-if="orderNoteText(o) || o.note_change" class="ks-xnote" data-testid="kds-order-note">{{ t('order_note') }}: <KsText :text="orderNoteText(o) || t('oe.k.note_none')" /><span v-if="o.note_change" class="mk red" data-testid="kds-note-changed">{{ t('oe.k.note_changed') }}</span></div>
          <label v-for="it in liveLines(o)" :key="it.id" class="ks-xck" :data-name="it.name">
            <input type="checkbox" :checked="check(o).ticked.has(it.id)" @change="tick(o, it)" />
            <span class="ks-xq">{{ it.qty }}</span>
            <span class="ks-xn"><b><span v-if="baskets(o)" class="mk" data-testid="ks-basket">{{ t('basket_short', { n: it.basket }) }}</span>{{ name(it) }}</b> <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
              <small v-if="it.round_tags?.length" class="red" data-testid="k-round">※ <KsText :text="it.round_tags.join(' · ')" /></small>
              <small v-if="bits(it).length" data-testid="line-notes"><span v-for="(b, i) in bits(it)" :key="i" :class="{ red: b.red }">{{ b.note && !b.allergy ? '✎ ' : '' }}<KsText :text="b.text" /> </span></small></span>
          </label>
          <div class="ks-xbags"><span>{{ t('bags') }}</span>
            <button :aria-label="'−'" @click="check(o).bags = Math.max(1, check(o).bags - 1)">−</button><b data-testid="ks-bags">{{ check(o).bags }}</b><button class="fill" :aria-label="'+'" @click="check(o).bags++">+</button></div>
          <button class="ks-xgo" :class="{ on: allTicked(o) }" :disabled="!allTicked(o)" data-act="pack" @click="pack(o)">
            {{ allTicked(o) ? t('ks.x.pack_n', { n: check(o).bags }) : t('ks.x.check_n', { a: ticked(o), b: liveLines(o).length }) }}</button>
        </div>
      </div>
    </section>

    <section class="ks-xc" data-testid="ks-x-hand">
      <h3>{{ t('ks.x.hand') }} <i>{{ cols.hand.length + cols.serve.length }}</i></h3>
      <div class="ks-xl">
        <div v-if="!cols.hand.length && !cols.serve.length && !never" class="ks-xe">{{ t('ks.x.empty') }}</div>
        <div v-for="o in cols.hand" :key="o.id" class="ks-xk" data-testid="ks-hand-card" :data-k-order="o.public_no">
          <header class="ks-xh" :class="coming(o) ? 'cr' : o.service_type === 'delivery' && !o.delivery ? 'gray' : 'ok'">
            <b>{{ no(o) }}</b><span>{{ icon[o.service_type] }} {{ t(o.service_type) }} · {{ t('ks.x.bags', { n: o.bags ?? 1 }) }}</span><span class="grow"></span>
            <span class="ks-xwho">{{ o.service_type === 'pickup' ? o.customer_name : o.delivery ? `${t('rider')} ${o.delivery.rider_name}`
              : coming(o) ? t('ks.x.courier', { s: coming(o)!.service }) : t('ks.x.norider') }}</span>
          </header>
          <div v-if="due(o) || sub(o)" class="ks-xm"><span v-if="due(o)" class="mk blue" data-testid="ks-sched">{{ due(o) }}</span><span v-if="sub(o)" class="ks-xsub" data-testid="ks-x-no">{{ sub(o) }}</span></div>
          <template v-if="o.service_type === 'pickup'">
            <div class="ks-xb"><span class="subc">{{ t('sq.seq') }}</span> <b data-testid="k-pickup-seq">{{ seqText(o) || '—' }}</b></div>
            <button class="ks-xgo on" data-act="handoff" @click="handoff(o)">{{ t('handoff_customer') }}</button>
          </template>
          <template v-else-if="o.delivery">
            <div class="ks-xb">{{ o.delivery.rider_name }} <b :class="riderIn(o) ? 'okc' : 'subc'" data-testid="ks-rider-in" :data-in="riderIn(o) ? '1' : '0'">{{ riderIn(o) ? t('ks.x.in') : t('ks.x.away') }}</b></div>
            <button class="ks-xgo on" data-testid="k-handoff" @click="handoff(o)">{{ t('handoff_rider') }}</button>
          </template>
          <template v-else-if="coming(o)">
            <div class="ks-xb ks-xcr" data-testid="ks-courier"><b v-if="coming(o)!.rider">{{ coming(o)!.rider }}</b><span v-else class="subc">{{ t('ks.x.cr_none') }}</span></div>
            <div class="ks-xb ks-xcm subc" data-testid="ks-courier-meta">{{ crMeta(o) }}</div>
            <button v-if="crHand" class="ks-xgo on cr" data-testid="k-courier-hand" @click="handOpen(o)">{{ t('ks.x.cr_hand') }}</button>
            <div v-else class="ks-xb subc">{{ t('ks.x.cr_desk') }}</div>
          </template>
          <div v-else class="ks-xb subc">{{ t('ks.x.dispatch') }}</div>
        </div>
        <div v-for="o in cols.serve" :key="o.id" class="ks-xk" data-testid="ks-serve-card" :data-table="o.table_name">
          <header class="ks-xh blue"><b>{{ no(o) }}</b><span>🍽 {{ t('ks.x.serve') }}</span></header>
          <div v-for="it in toServe(o)" :key="it.id" class="ks-xs" :data-name="it.name">
            <span class="ks-xq">{{ it.qty }}</span>
            <span class="ks-xn"><b><span v-if="it.rush_at" class="mk red" data-testid="k-rush">{{ t('ks.rush_s') }}</span>{{ name(it) }}<small v-if="it.base_name" data-testid="k-base-name">（{{ it.base_name }}）</small></b> <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
              <small v-if="it.round_tags?.length" class="red">※ <KsText :text="it.round_tags.join(' · ')" /></small>
              <small v-if="bits(it).length" data-testid="line-notes"><span v-for="(b, i) in bits(it)" :key="i" :class="{ red: b.red }">{{ b.note && !b.allergy ? '✎ ' : '' }}<KsText :text="b.text" /> </span></small></span>
            <button class="ks-xserve" data-act="serve" @click="serve(it)">{{ t('ks.x.serve') }}</button>
          </div>
        </div>
      </div>
    </section>
    <HandoffCheckSheet v-if="hc.sheet.value" :sheet="hc.sheet.value" @go="hc.go" @close="hc.close" />
    <CourierHandSheet v-if="handing?.courier" :key="'kh' + handing.courier.id" :order="handing" :job="handing.courier" fresh
      @close="handing = null" @done="handing = null; run(async () => {})" @refresh="handOpen(handing!)" />
  </div>
</template>

<style scoped>
.ks-x { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; height: 100%; padding: 12px; }
.ks-xc { display: flex; flex-direction: column; min-height: 0; background: var(--col); border-radius: 10px; }
.ks-xc h3 { display: flex; align-items: center; gap: .5em; margin: 0; padding: .55em .8em; font-size: 1.05em; color: var(--fg); }
.ks-xc h3 i { font-style: normal; font-size: .8em; background: var(--fg); color: var(--bg); border-radius: 99px; padding: 0 .55em; }
.ks-legend { margin-inline-start: auto; color: var(--sub); font-weight: 500; font-size: .78em; }
.ks-xl { flex: 1 1 auto; min-height: 0; overflow-y: auto; padding: 0 8px 8px; display: flex; flex-direction: column; gap: 8px; }
.ks-xl > * { flex: none; }
.ks-xe { color: var(--sub); padding: 1em; text-align: center; }
.ks-wr { display: grid; grid-template-columns: auto auto 1fr auto; grid-template-areas: "no svc dots time" "miss miss miss miss"; align-items: center; gap: .25em .6em; padding: .55em .7em; background: var(--tk); color: var(--fg); border-radius: 8px; }
.ks-wno { grid-area: no; } .ks-wsvc { grid-area: svc; } .ks-dots { grid-area: dots; } .ks-wt { grid-area: time; } .ks-wmiss { grid-area: miss; }
.ks-wr.t-late { background: #fde2e1; color: #3d0b07; }
.ks-wr.t-warn { background: #fff4d6; color: #3d2c00; }
.ks-wno { font-size: 1.3em; }
.ks-wsvc { color: var(--sub); font-size: .9em; }
.ks-wr.t-late .ks-wsvc, .ks-wr.t-warn .ks-wsvc { color: inherit; opacity: .75; }
.ks-dots { display: inline-flex; gap: 3px; }
.ks-dots i { width: 13px; height: 13px; border-radius: 50%; background: #c9c3ba; }
.ks-dots i.doing { background: #f59e0b; }
.ks-dots i.done { background: #1e8e4e; }
.ks-wmiss { font-size: .92em; line-height: 1.35; }
.ks-wt { font-family: ui-monospace, Menlo, monospace; font-weight: 700; }
.ks-wr.t-late .ks-wt { color: #b42318; }
.red { color: #d92d20; }
.ks-xk { background: var(--tk); color: var(--fg); border-radius: 10px; overflow: hidden; border: 2px solid transparent; }
.ks-xk.redo { border-color: #f59e0b; }
.ks-xk.back { border-color: #6d28d9; }
.ks-xh { display: flex; align-items: center; gap: .5em; padding: .45em .7em; color: #fff; }
.ks-xh b { font-size: 1.35em; }
.ks-xh.ok { background: #1e8e4e; }
.ks-xh.gray { background: #6b7280; }
.ks-xh.blue { background: #1d5fbf; }
.ks-xh.cr { background: #1f5a7e; }
.ks-xcr b { font-size: 1.25em; margin: 0; overflow-wrap: anywhere; white-space: pre-line; }
.ks-xcm { padding-top: .15em; font-size: .9em; }
.ks-xh.cr ~ .ks-xgo.on { background: #1f5a7e; }
.ks-xt { font-family: ui-monospace, Menlo, monospace; font-weight: 700; font-size: 1.15em; }
.ks-xwho { font-size: .9em; }
.ks-xm { display: flex; align-items: center; gap: 4px; flex-wrap: wrap; padding: .4em .7em 0; }
.ks-xsub { color: var(--sub); font-size: .85em; overflow-wrap: anywhere; }
.ks-xhint { margin: .4em .7em 0; padding: .4em .6em; border-radius: 6px; background: #f1eafd; color: #4c1d95; font-size: .85em; font-weight: 650; }
.ks-xwarn { margin: .45em .7em 0; padding: .35em .6em; border-radius: 6px; background: #fff1d6; color: #b45309; font-weight: 700; font-size: .9em; }
.ks-xnote { margin: .45em .7em 0; padding: .35em .6em; border-radius: 6px; background: #fff2c4; color: #6b4a00; font-weight: 700; font-size: .9em; }
.ks-xck, .ks-xs { display: flex; align-items: flex-start; gap: .55em; padding: .5em .7em; border-bottom: 1px solid var(--line); cursor: pointer; }
.ks-xck input { width: 26px; height: 26px; margin: 0; flex: none; accent-color: #1e8e4e; }
.ks-xq { font-weight: 800; min-width: 1.2em; font-size: 1.1em; }
.ks-xn { flex: 1 1 auto; display: flex; flex-direction: column; gap: .15em; font-size: 1.05em; line-height: 1.3; }
.ks-xn small { font-size: .82em; color: var(--sub); }
.ks-xn small .red, .ks-xn small.red { color: #d92d20; }
.ks-xbags { display: flex; align-items: center; gap: .6em; padding: .5em .7em; }
.ks-xbags span { flex: 1; color: var(--sub); }
.ks-xbags button { width: 34px; height: 34px; border-radius: 50%; border: 2px solid #a32a1e; background: transparent; color: #a32a1e; font-size: 1.2em; }
.ks-xbags button.fill { background: #a32a1e; color: #fff; }
.ks-xgo { display: block; width: calc(100% - 1.4em); margin: .3em .7em .7em; padding: .65em; border: 0; border-radius: 8px; background: #d8cfc2; color: #6f6458; font-weight: 800; font-size: 1.05em; }
.ks-xgo.on { background: #a32a1e; color: #fff; }
.ks-xh.ok ~ .ks-xgo.on { background: #1e8e4e; }
.ks-xk[data-testid=ks-pack-card] .ks-xgo.on { background: #a32a1e; }
.ks-xb { padding: .6em .7em .2em; font-size: 1em; }
.ks-xb b { font-size: 1.1em; margin-inline-start: .2em; }
.okc { color: #1e8e4e; }
.subc { color: var(--sub); }
.ks-xserve { flex: none; padding: .45em .9em; border: 0; border-radius: 8px; background: #1d5fbf; color: #fff; font-weight: 800; }
.mk { display: inline-block; padding: 0 .4em; line-height: 1.6; border-radius: 4px; font-size: .78em; font-weight: 800; color: #fff; background: #6b7280; margin-inline-end: .3em; }
.mk.purple { background: #6d28d9; }
.mk.red { background: #d92d20; }
.mk.blue { background: #1d5fbf; }
.gift-tag { font-size: .75em; }
@media (max-width: 899px) {
  .ks-x { grid-template-columns: 1fr; height: auto; overflow: visible; }
  .ks-xl { overflow: visible; }
}
</style>
