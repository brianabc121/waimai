<script setup lang="ts">
// The rider bar on top of the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md): the store's riders in four lanes (on
// the road with the orders on their hands, to collect, free in turn, off duty with today's rota), the orders out
// with outside couriers last on the road, those written down and not here yet last in "to collect"
// (docs/COURIER_PICKUP_DESIGN.md §5.1). It only shows: a rider picked narrows the order list below, an order's
// tag opens the order. No money (§12).
import '../riderBarStrings'
import '../dispatch'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { intlTag, t } from '../i18n'
import { can } from '../session'
import ZoneTag from './ZoneTag.vue'
import { seqText } from '../seq'
import type { QueuedRider, RiderBarOrder, RiderLane } from '../types'
import { LANES, carried, chipOf, counts, couriersComing, couriersOut, hhmm, lanes, lines, riderColor, toCollect } from '../riderBar'
import type { Chip, Line } from '../riderBar'

const props = defineProps<{ riders: QueuedRider[]; couriers: RiderBarOrder[]; rotaKept: boolean; tz?: string; now: number
  // the rider the list is narrowed to: 0 none, -1 the outside couriers
  picked: number
  // the store checks each ticket before an order leaves; not one that says it does not
  checks?: boolean }>()
const emit = defineEmits<{ pick: [id: number]; open: [id: number, el: HTMLElement] }>()

// a phone: folded unless unfolded on this machine, one lane under another, off duty folded (§7)
const PHONE = '(max-width: 767px)'
const narrow = ref(typeof window !== 'undefined' && !!window.matchMedia?.(PHONE).matches)
let mq: MediaQueryList | null = null
const onMq = () => { narrow.value = !!mq?.matches }
onMounted(() => { mq = window.matchMedia?.(PHONE) ?? null; mq?.addEventListener('change', onMq) })
onBeforeUnmount(() => mq?.removeEventListener('change', onMq))
// folded or not is kept on this machine (Q7); storage the browser refuses keeps it for this visit
const saved = ref<boolean | null>((() => { try { const v = localStorage.getItem('orb-fold'); return v === '1' ? true : v === '0' ? false : null } catch { return null } })())
const folded = computed(() => saved.value ?? narrow.value)
function toggleFold() {
  saved.value = !folded.value
  try { localStorage.setItem('orb-fold', saved.value ? '1' : '0') } catch { /* this visit only */ }
}

// the lane of those who were given orders that have not left: to check, or to collect where nothing is checked
const laneText = (l: RiderLane) => l === 'wait' && props.checks === false ? 'collect' : l
const by = computed(() => lanes(props.riders, props.now))
const c = computed(() => counts(props.riders, props.couriers, props.now))
const out = computed(() => couriersOut(props.couriers))
const coming = computed(() => couriersComing(props.couriers))
// at most 4 riders a lane, the rest behind "还有 N 人" (§6), not kept
const MAX = 4
const more = ref<Partial<Record<RiderLane, boolean>>>({})
const rowsOf = (l: RiderLane) => more.value[l] ? by.value[l] : by.value[l].slice(0, MAX)
const offOpen = ref(false)
const laneShown = (l: RiderLane) => l !== 'off' || !narrow.value || offOpen.value

const dayText = (day: string) => new Date(day + 'T12:00:00Z').toLocaleDateString(intlTag(), { timeZone: 'UTC', month: 'short', day: 'numeric' })
function say(l: Line): string {
  const v = { ...(l.v ?? {}) }
  if (l.k === 'leave_day') v.day = dayText(String(v.day))
  return t('orb.l.' + l.k, v)
}
const linesOf = (r: QueuedRider) => lines(r, props.now, props.rotaKept, props.tz)
// the round mark: the first letter of the last word ("骑手 Juan" is J)
const initial = (name: string) => [...(name.trim().split(/\s+/).pop() ?? '')][0]?.toUpperCase() ?? '?'
const chipsOf = (os: RiderBarOrder[]) => os.map(o => chipOf(o, props.now))
const tagText = (x: Chip) => x.tag ? t('orb.c.' + x.tag, { n: x.n }) : ''
// on the road, the orders still to collect when back go on a line of their own (§3.4)
const onWay = (r: QueuedRider) => r.lane === 'out' ? carried(r) : (r.orders ?? [])
const later = (r: QueuedRider) => r.lane === 'out' ? toCollect(r) : []
const laneSub = (l: RiderLane) => {
  const n = t('orb.people', { n: by.value[l].length })
  const cr = l === 'out' ? out.value.length : l === 'wait' ? coming.value.length : 0
  return cr ? `${n} · ${t('orb.courier_n', { n: cr })}` : n
}
// the outside couriers' line: which services, since the first went
const courierLine = computed(() => {
  const names = [...new Set(out.value.map(o => o.courier ?? ''))].filter(Boolean).join(' · ')
  const first = Math.min(...out.value.map(o => o.picked_up_at ? new Date(o.picked_up_at).getTime() : Infinity))
  return first === Infinity ? names : t('orb.courier_line', { name: names, m: Math.max(0, Math.floor((props.now - first) / 60000)) })
})
// a courier coming: "#4 Lalamove · Rico", the rider's first word (the rest, the phone and the plate, on the card)
const comingText = (o: RiderBarOrder) => [seqText(o) ? '' : o.public_no, o.courier, (o.courier_rider ?? '').trim().split(/\s+/)[0]].filter(Boolean).join(' · ')
const tipWhen = (o: RiderBarOrder) => [o.promise ? t('orb.tip.promise', { time: hhmm(o.promise, props.tz) }) : '',
  o.picked_up_at ? t('orb.tip.left', { time: hhmm(o.picked_up_at, props.tz) }) : ''].filter(Boolean).join(' · ')
const grey = (r: QueuedRider) => r.lane === 'off' || r.state === 'lost' || r.state === 'elsewhere'
function pick(id: number) { emit('pick', props.picked === id ? 0 : id) }
</script>

<template>
  <section class="orb" :class="{ folded, narrow }" data-testid="orb" :aria-label="t('orb.title')">
    <header class="orb-h">
      <h2><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
        <circle cx="12" cy="7" r="3.5" /><path d="M5 21a7 7 0 0 1 14 0" /></svg>{{ t('orb.title') }}</h2>
      <template v-if="!narrow">
        <span class="orb-tot" data-testid="orb-total">{{ t('orb.total', { on: c.on, all: c.all }) }}</span>
        <span class="orb-cnt"><i class="out"></i>{{ t('orb.h.out', { n: c.out, m: c.outOrders }) }}</span>
        <span v-if="c.late" class="orb-cnt late" data-testid="orb-late">{{ t('orb.h.late', { n: c.late }) }}</span>
        <span class="orb-cnt"><i class="wait"></i><span data-testid="orb-h-wait">{{ t('orb.h.' + laneText('wait'), { n: c.wait, m: c.waitOrders }) }}</span></span>
        <span class="orb-cnt"><i class="free"></i>{{ t('orb.h.free', { n: c.free }) }}</span>
        <span class="orb-cnt"><i class="off"></i>{{ t('orb.h.off', { n: c.off }) }}</span>
      </template>
      <span v-else class="orb-cnt" data-testid="orb-short"><i class="out"></i>{{ t('orb.short', { a: c.out, b: c.wait, c: c.free, d: c.off }) }}<b v-if="c.late" class="orb-late-n">{{ t('orb.h.late', { n: c.late }) }}</b></span>
      <span class="orb-sp"></span>
      <button type="button" class="orb-fold" :aria-expanded="!folded" data-testid="orb-fold" @click="toggleFold">
        {{ folded ? t('orb.unfold') : t('orb.fold') }}
        <svg viewBox="0 0 24 24" width="11" height="11" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" aria-hidden="true">
          <path :d="folded ? 'm6 9 6 6 6-6' : 'm6 15 6-6 6 6'" /></svg>
      </button>
    </header>
    <template v-if="!folded">
      <div v-if="!riders.length && !couriers.length" class="orb-none" data-testid="orb-none">
        {{ t('orb.none') }} <router-link v-if="can('staff.view')" to="/merchant/staff">{{ t('orb.to_staff') }}</router-link>
      </div>
      <div v-else class="orb-lanes">
        <section v-for="l in LANES" :key="l" class="orb-lane" :class="l" :data-testid="'orb-lane-' + l">
          <h3 class="orb-lh">
            <button v-if="l === 'off' && narrow" type="button" class="orb-offbtn" :aria-expanded="offOpen" data-testid="orb-off-open" @click="offOpen = !offOpen">
              <span class="k"></span>{{ t('orb.lane.off') }}<small>{{ laneSub(l) }}</small>
              <svg viewBox="0 0 24 24" width="11" height="11" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" aria-hidden="true">
                <path :d="offOpen ? 'm6 15 6-6 6 6' : 'm6 9 6 6 6-6'" /></svg></button>
            <template v-else><span class="k"></span>{{ t('orb.lane.' + laneText(l)) }}<small>{{ laneSub(l) }}</small><span class="orb-hint">{{ t('orb.hint.' + laneText(l)) }}</span></template>
          </h3>
          <template v-if="laneShown(l)">
            <div v-for="r in rowsOf(l)" :key="r.id" class="orb-r" :class="{ on: picked === r.id, off: l === 'off' }" role="button" tabindex="0"
              :aria-pressed="picked === r.id" :title="t('orb.pick')" :data-rider="r.username" data-testid="orb-rider"
              @click="pick(r.id)" @keydown.enter.self.prevent="pick(r.id)" @keydown.space.self.prevent="pick(r.id)">
              <span class="orb-av" :class="{ g: grey(r) }" :style="{ background: riderColor(r.id) }" aria-hidden="true">{{ initial(r.display_name) }}</span>
              <div class="orb-tx">
                <div class="orb-nm"><b>{{ r.display_name }}</b>
                  <span v-if="l === 'free' && r.next" class="orb-next">{{ t('dsp.r.next') }}</span>
                  <span v-if="l === 'free' && r.state === 'lost'" class="orb-lost">{{ t('orb.lost_tag') }}</span>
                  <span v-for="(x, i) in linesOf(r)" :key="i" class="orb-ln" :class="{ bad: x.bad, mute: x.mute }">{{ say(x) }}</span>
                </div>
                <div v-if="onWay(r).length" class="orb-chips">
                  <button v-for="x in chipsOf(onWay(r))" :key="x.o.id" type="button" class="orb-oc" :class="[x.tag, { wait: x.o.status === 'assigned' }]"
                    :data-order="x.o.id" data-testid="orb-order" @click.stop="emit('open', x.o.id, $event.currentTarget as HTMLElement)">
                    <span v-if="seqText(x.o)" class="sq">{{ seqText(x.o) }}</span><i class="bd" :style="{ background: x.o.brand_color || '#9ca3af' }"></i>{{ x.o.public_no }}<em v-if="x.tag">{{ tagText(x) }}</em>
                    <span class="orb-tip" role="tooltip">
                      <b>{{ [seqText(x.o), x.o.public_no, tagText(x)].filter(Boolean).join(' · ') }}</b>
                      <span v-if="x.o.zone_name || x.o.address_line"><ZoneTag v-if="x.o.zone_name" :name="x.o.zone_name" :color="x.o.zone_color" /> {{ x.o.address_line }}</span>
                      <span v-if="x.o.customer_name" class="m">{{ x.o.customer_name }}</span>
                      <span v-if="tipWhen(x.o)" class="m">{{ tipWhen(x.o) }}</span>
                      <span class="go">{{ t('orb.tip.open') }}</span>
                    </span>
                  </button>
                </div>
                <div v-if="later(r).length" class="orb-chips then">
                  <span class="orb-ln">{{ t('orb.then', { n: later(r).length }) }}</span>
                  <button v-for="x in chipsOf(later(r))" :key="x.o.id" type="button" class="orb-oc wait" :class="x.tag" :data-order="x.o.id" data-testid="orb-order"
                    @click.stop="emit('open', x.o.id, $event.currentTarget as HTMLElement)">
                    <span v-if="seqText(x.o)" class="sq">{{ seqText(x.o) }}</span><i class="bd" :style="{ background: x.o.brand_color || '#9ca3af' }"></i>{{ x.o.public_no }}<em>{{ tagText(x) }}</em>
                  </button>
                </div>
              </div>
            </div>
            <div v-if="l === 'out' && out.length" class="orb-r" :class="{ on: picked === -1 }" role="button" tabindex="0" :aria-pressed="picked === -1"
              data-testid="orb-couriers" @click="pick(-1)" @keydown.enter.self.prevent="pick(-1)" @keydown.space.self.prevent="pick(-1)">
              <span class="orb-av cr" aria-hidden="true"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="6" cy="17" r="3" /><circle cx="18" cy="17" r="3" /><path d="M6 17 9 9h5l4 8M9 9 7 6H5M14 9l1-3h3" /></svg></span>
              <div class="orb-tx">
                <div class="orb-nm"><b>{{ t('orb.couriers') }}</b><span class="orb-ln">{{ courierLine }}</span></div>
                <div class="orb-chips">
                  <button v-for="x in chipsOf(out)" :key="x.o.id" type="button" class="orb-oc" :class="x.tag" :data-order="x.o.id" data-testid="orb-order"
                    @click.stop="emit('open', x.o.id, $event.currentTarget as HTMLElement)">
                    <span v-if="seqText(x.o)" class="sq">{{ seqText(x.o) }}</span><i class="bd" :style="{ background: x.o.brand_color || '#9ca3af' }"></i>{{ x.o.public_no }}<em v-if="x.tag">{{ tagText(x) }}</em>
                    <span class="orb-tip" role="tooltip">
                      <b>{{ [seqText(x.o), x.o.public_no, x.o.courier, tagText(x)].filter(Boolean).join(' · ') }}</b>
                      <span v-if="x.o.zone_name || x.o.address_line"><ZoneTag v-if="x.o.zone_name" :name="x.o.zone_name" :color="x.o.zone_color" /> {{ x.o.address_line }}</span>
                      <span v-if="tipWhen(x.o)" class="m">{{ tipWhen(x.o) }}</span>
                      <span class="go">{{ t('orb.tip.open') }}</span>
                    </span>
                  </button>
                </div>
              </div>
            </div>
            <div v-if="l === 'wait' && coming.length" class="orb-r" :class="{ on: picked === -1 }" role="button" tabindex="0" :aria-pressed="picked === -1"
              data-testid="orb-coming" @click="pick(-1)" @keydown.enter.self.prevent="pick(-1)" @keydown.space.self.prevent="pick(-1)">
              <span class="orb-av cr in" aria-hidden="true"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="6" cy="17" r="3" /><circle cx="18" cy="17" r="3" /><path d="M6 17 9 9h5l4 8M9 9 7 6H5M14 9l1-3h3" /></svg></span>
              <div class="orb-tx">
                <div class="orb-nm"><b>{{ t('dsp.cr.state.booked') }}</b></div>
                <div class="orb-chips">
                  <button v-for="x in chipsOf(coming)" :key="x.o.id" type="button" class="orb-oc wait" :class="x.tag" :data-order="x.o.id" data-testid="orb-order"
                    @click.stop="emit('open', x.o.id, $event.currentTarget as HTMLElement)">
                    <span v-if="seqText(x.o)" class="sq">{{ seqText(x.o) }}</span><i class="bd" :style="{ background: x.o.brand_color || '#9ca3af' }"></i>{{ comingText(x.o) }}<em>{{ tagText(x) }}</em>
                    <span class="orb-tip" role="tooltip">
                      <b>{{ [seqText(x.o), x.o.public_no, x.o.courier, tagText(x)].filter(Boolean).join(' · ') }}</b>
                      <span v-if="x.o.courier_rider" class="m">{{ x.o.courier_rider }}</span>
                      <span v-if="x.o.zone_name || x.o.address_line"><ZoneTag v-if="x.o.zone_name" :name="x.o.zone_name" :color="x.o.zone_color" /> {{ x.o.address_line }}</span>
                      <span v-if="x.o.promise" class="m">{{ t('orb.tip.promise', { time: hhmm(x.o.promise, tz) }) }}</span>
                      <span class="go">{{ t('orb.tip.open') }}</span>
                    </span>
                  </button>
                </div>
              </div>
            </div>
            <button v-if="by[l].length > MAX" type="button" class="orb-more" :data-testid="'orb-more-' + l" @click="more[l] = !more[l]">
              {{ more[l] ? t('orb.less') : t('orb.more', { n: by[l].length - MAX }) }}</button>
          </template>
        </section>
      </div>
    </template>
  </section>
</template>

<style scoped>
/* the four states' colours only mark the state; words always go with them (§3.2) */
.orb { --s-out: #2f6fbf; --s-out-bg: #eef4fc; --s-wait: #b26a00; --s-wait-bg: #fff6e4; --s-free: #18794e; --s-off: #8a8178;
  background: #fff; border: 1px solid #e5d7c6; border-radius: 10px; margin: 0 0 12px; }
.orb-h { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 14px; padding: 8px 12px; background: #fdf9f3; border-radius: 10px 10px 0 0;
  border-bottom: 1px solid #efe6da; font-size: 13px; }
.orb.folded .orb-h { border-bottom: 0; border-radius: 10px; }
.orb-h h2 { margin: 0; font-size: 15px; display: flex; align-items: center; gap: 6px; }
.orb-tot { color: var(--muted); font-size: 12.5px; }
.orb-cnt { display: inline-flex; align-items: center; gap: 5px; color: #4b3a30; white-space: nowrap; font-variant-numeric: tabular-nums; }
.orb-cnt i { width: 9px; height: 9px; border-radius: 50%; display: inline-block; flex: none; }
.orb-cnt i.out { background: var(--s-out); } .orb-cnt i.wait { background: var(--s-wait); } .orb-cnt i.free { background: var(--s-free); } .orb-cnt i.off { background: var(--s-off); }
.orb-cnt.late, .orb-late-n { color: var(--bad); font-weight: 700; }
.orb-late-n { margin-inline-start: 6px; }
.orb-sp { flex: 1; }
.orb-fold { border: 0; background: none; color: var(--muted); font: inherit; font-size: 12.5px; display: inline-flex; align-items: center; gap: 3px; cursor: pointer; padding: 2px 4px; }
.orb-none { padding: 10px 12px; color: var(--muted); font-size: 13px; }
.orb-none a { color: var(--brand); font-weight: 650; }
.orb-lanes { display: grid; grid-template-columns: 1.9fr 1.05fr 1fr 1fr; }
.orb-lane { border-inline-start: 1px solid #efe6da; min-width: 0; padding-bottom: 4px; }
.orb-lane:first-child { border-inline-start: 0; }
.orb-lh { display: flex; align-items: center; gap: 6px; margin: 0; padding: 6px 12px 4px; font-size: 12.5px; font-weight: 800; }
.orb-lh .k { width: 4px; height: 14px; border-radius: 2px; flex: none; }
.orb-lh small { color: var(--muted); font-weight: 500; font-size: 12px; }
.orb-hint { margin-inline-start: auto; color: var(--muted); font-weight: 400; font-size: 11.5px; text-align: end; }
.orb-lane.out .orb-lh { color: var(--s-out); } .orb-lane.out .k { background: var(--s-out); }
.orb-lane.wait .orb-lh { color: var(--s-wait); } .orb-lane.wait .k { background: var(--s-wait); }
.orb-lane.free .orb-lh { color: var(--s-free); } .orb-lane.free .k { background: var(--s-free); }
.orb-lane.off .orb-lh { color: var(--s-off); } .orb-lane.off .k { background: var(--s-off); }
.orb-offbtn { display: flex; align-items: center; gap: 6px; border: 0; background: none; color: inherit; font: inherit; padding: 0; cursor: pointer; }
.orb-r { display: flex; gap: 8px; padding: 6px 12px; align-items: flex-start; border-top: 1px dashed #f1e9de; cursor: pointer; }
.orb-lh + .orb-r { border-top: 0; }
.orb-r:hover { background: #faf7f2; }
.orb-r.on { background: var(--s-out-bg); box-shadow: inset 3px 0 0 var(--s-out); }
.orb-r:focus-visible { outline: 2px solid var(--s-out); outline-offset: -2px; }
.orb-r.off { padding-block: 5px; align-items: center; }
.orb-av { width: 26px; height: 26px; border-radius: 50%; color: #fff; font-weight: 800; font-size: 12px; display: grid; place-items: center; flex: none; margin-top: 1px; }
.orb-r.off .orb-av { width: 22px; height: 22px; font-size: 11px; margin: 0; }
.orb-av.g { filter: grayscale(1); opacity: .55; }
.orb-av.cr { background: #5b6470; }
.orb-av.cr.in { background: #2f6fb0; }
.orb-tx { min-width: 0; flex: 1; }
.orb-nm { display: flex; align-items: center; gap: 2px 6px; font-size: 13px; flex-wrap: wrap; }
.orb-nm b { font-weight: 750; }
.orb-r.off .orb-nm b { font-weight: 650; color: #4b4540; }
.orb-ln { font-size: 12px; color: #5f5850; }
.orb-ln + .orb-ln::before { content: '· '; color: #b8afa4; }
.orb-ln.bad { color: var(--bad); font-weight: 700; }
.orb-ln.mute, .orb-r.off .orb-ln { color: var(--muted); }
.orb-r.off .orb-ln.bad { color: var(--bad); }
.orb-next { font-size: 10.5px; font-weight: 800; background: var(--s-free); color: #fff; border-radius: 5px; padding: 0 5px; line-height: 16px; }
.orb-lost { font-size: 10.5px; font-weight: 700; background: #ecebe8; color: #6b645c; border-radius: 5px; padding: 0 5px; line-height: 16px; }
.orb-chips { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; margin-top: 4px; }
.orb-chips.then .orb-ln { margin-inline-end: 2px; }
.orb-oc { position: relative; display: inline-flex; align-items: center; gap: 4px; border: 1px solid #d4e0ef; background: #f6f9fd; border-radius: 6px;
  padding: 1px 7px 1px 5px; font: inherit; font-size: 12px; white-space: nowrap; color: #1f2f45; cursor: pointer; }
.orb-oc:hover, .orb-oc:focus-visible { box-shadow: 0 0 0 2px #9cc0ec; outline: 0; }
.orb-oc .sq { font-weight: 800; color: var(--ink); }
.orb-oc .bd { width: 7px; height: 7px; border-radius: 2px; display: inline-block; flex: none; }
.orb-oc em { font-style: normal; font-size: 11px; font-weight: 700; border-radius: 4px; padding: 0 4px; }
.orb-oc.door em { background: var(--ok-soft); color: var(--ok); }
.orb-oc.late em { background: var(--bad-soft); color: var(--bad); }
.orb-oc.verify em, .orb-oc.packed em, .orb-oc.repack em, .orb-oc.coming em { background: var(--s-wait-bg); color: var(--s-wait); }
.orb-oc.repack em { color: var(--bad); }
.orb-oc.wait { border-color: #efd9b0; background: #fffaf0; }
/* the card under an order's tag, with a mouse (§5); no money and no phone */
.orb-tip { display: none; position: absolute; top: calc(100% + 6px); inset-inline-start: 0; z-index: 20; width: 262px; white-space: normal; text-align: start;
  background: #fff; border: 1px solid #d4dbe4; border-radius: 10px; box-shadow: 0 10px 30px rgba(0, 0, 0, .16); padding: 9px 11px; font-size: 12.5px; color: #4b4540;
  flex-direction: column; gap: 2px; cursor: default; }
.orb-tip b { color: var(--ink); font-size: 13px; }
.orb-tip .m { color: var(--muted); font-size: 12px; }
.orb-tip .go { margin-top: 4px; color: var(--brand); font-weight: 700; }
@media (hover: hover) { .orb-oc:hover .orb-tip { display: flex; } }
.orb-more { display: block; border: 0; background: none; color: var(--info); font: inherit; font-size: 12px; font-weight: 650; padding: 4px 12px 2px; cursor: pointer; }

/* iPad: two lanes a row (§7) */
@media (max-width: 1199px) {
  .orb-lanes { grid-template-columns: 1fr 1fr; }
  .orb-lane:nth-child(3) { border-inline-start: 0; }
  .orb-lane:nth-child(n + 3) { border-top: 1px solid #efe6da; }
}
/* a phone: one lane under another, each rider a card (§7) */
@media (max-width: 767px) {
  .orb-lanes { grid-template-columns: 1fr; }
  .orb-lane { border-inline-start: 0; }
  .orb-lane + .orb-lane { border-top: 1px solid #efe6da; }
  .orb-hint { display: none; }
  .orb-r { margin: 4px 10px; border: 1px solid #efe6da; border-radius: 9px; padding: 7px 9px; }
  .orb-lh + .orb-r { border-top: 1px solid #efe6da; }
  .orb-r.on { border-color: var(--s-out); }
  .orb-oc { white-space: normal; }
}
</style>
