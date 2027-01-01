<script setup lang="ts">
// One ticket on the kitchen screen (docs/KITCHEN_SCREEN_DESIGN.md §5, §6):
// the header coloured by how long it waited, the marks, the lines (tap one
// for done, hold it or tap ⋯ for the rest), 做好 for all of it at the foot.
import { computed, inject, ref, type Ref } from 'vue'
import { both, pick, t, whenText } from '../../i18n'
import { seqText } from '../../seq'
import { typeLabel } from '../../orderTypes'
import { runTag } from '../../runTag'
import { addonNo, addons } from '../../addon'
import { backHint, backTag, madeBefore } from '../../kitchenBack'
import { orderNoteText } from '../../notes'
import type { Order, OrderItem, OrderVoid } from '../../types'
import { clock, hasAllergy, isOpen, lineBits, rushedAt, timerStart, tone } from '../../kitchenScreen'
import KsText from './KsText.vue'
import './ksStrings'

const props = defineProps<{
  o: Order
  lines: OrderItem[]
  target: number
  // the screen shows every station: each line says whose it is
  showStations: boolean
  hasStations: boolean
  stationMark: (id: number | null) => { short: string; color: string } | null
  names: 'one' | 'two'
  taps: 1 | 2
  done: boolean
  cancelled: boolean
  voids: OrderVoid[]
  voidAlert: boolean
  // on a screen of some stations: the rest of the order, in a line (KS13 同单还有)
  also?: string
  // a good lit up in the bottom bar: on (it has some), dim (it has none) (KS19)
  lit?: 'on' | 'dim' | ''
  // just jumped to from the summary view
  flash?: boolean
  // what was just changed and takes no tap for a moment: 'i' + a line, 'o' + this ticket (KitchenScreen's rest)
  still: Set<string>
}>()
const emit = defineEmits<{ tap: [it: OrderItem]; more: [it: OrderItem]; readyAll: []; undoAll: []; dismiss: [] }>()

const sec = inject<Ref<number>>('ks-sec', ref(Date.now()))
const dine = computed(() => props.o.service_type === 'dine_in')
const start = computed(() => timerStart(props.o, props.lines))
const elapsed = computed(() => sec.value - start.value)
const tn = computed(() => props.cancelled ? 'off' : props.done ? 'done' : tone(elapsed.value, props.target))
const rush = computed(() => rushedAt(props.lines))
const icon: Record<string, string> = { pickup: '🥡', delivery: '🛵', dine_in: '🍽' }

// an add-on of the last 3 minutes edges the ticket in orange (docs/ADD_ON_ORDER_DESIGN.md §7.1)
const addedTo = computed(() => !dine.value && addons(props.o).length > 0)
const fresh = computed(() => {
  const list = addons(props.o), b = list[list.length - 1]
  return !dine.value && !!b && sec.value - new Date(b.at).getTime() < 180000
})
const baskets = computed(() => props.o.items.some(i => i.basket > 1))
const hhmm = (s: string) => whenText(s, props.o.timezone).split(' ').pop() ?? ''

const name = (x: { name: string; name_en: string }) => pick(x.name, x.name_en)
const second = (x: { name: string; name_en: string }) => {
  if (props.names !== 'two') return ''
  const a = pick(x.name, x.name_en), b = a === x.name ? x.name_en : x.name
  return b && b !== a ? b : ''
}
const bitWords = computed(() => ({
  option: (o: { name: string; name_en: string }) => props.names === 'two' ? both(o.name, o.name_en) : pick(o.name, o.name_en),
  extra: (x: string) => t('ks.extra', { x }),
}))
const bits = (it: OrderItem) => lineBits(it, bitWords.value)

// a table's lines by round, each with its time and its notes for the whole round
const groups = computed(() => {
  if (!dine.value) return [{ seq: 0, at: '', tags: [] as string[], lines: props.lines }]
  const out: { seq: number; at: string; tags: string[]; lines: OrderItem[] }[] = []
  for (const it of props.lines) {
    let g = out.find(x => x.seq === it.batch_seq)
    if (!g) out.push(g = { seq: it.batch_seq, at: it.batch_at ?? it.kitchen_at ?? '', tags: it.round_tags ?? [], lines: [] })
    g.lines.push(it)
  }
  return out.sort((a, b) => a.seq - b.seq)
})

const head = computed(() => dine.value ? `${t('table')} ${props.o.table_name}` : seqText(props.o) || props.o.public_no)
const label = computed(() => dine.value ? head.value : seqText(props.o) || props.o.public_no)
const meta = computed(() => [dine.value ? seqText(props.o) : typeLabel(props.o), props.o.customer_name, props.o.public_no,
  props.o.delivery?.rider_name].filter(Boolean).join(' · '))
const anyOpen = computed(() => props.lines.some(isOpen))
const marks = computed(() => !!(rush.value || addedTo.value || props.o.scheduled_for || runTag(props.o) || props.o.sent_back
  || props.o.swap?.mode === 'remake' || props.o.platform || props.o.table_tags?.length))

// hold a line (or the right button) for its menu; a tap after a hold is not a tap
let timer = 0, held = false
function down(it: OrderItem, e: PointerEvent) {
  if (e.button > 0) return
  held = false
  clearTimeout(timer)
  timer = window.setTimeout(() => { held = true; emit('more', it) }, 550)
}
const up = () => clearTimeout(timer)
function click(it: OrderItem) {
  clearTimeout(timer)
  if (held) { held = false; return }
  emit('tap', it)
}
</script>

<template>
  <article class="ks-tk" data-testid="ks-ticket" :data-no="o.public_no" :data-id="o.id" :data-tone="tn"
    :class="['t-' + tn, lit ? 'lit-' + lit : '', { fresh, back: !!o.sent_back, voidc: voidAlert, cancelled, flash }]">
    <header class="ks-hd">
      <b class="ks-no"><template v-if="dine">{{ head }}</template><span v-else-if="o.day_seq" data-testid="k-seq">{{ head }}</span><template v-else>{{ head }}</template></b>
      <span class="ks-svc">{{ icon[o.service_type] ?? '' }} {{ t(o.service_type) }}</span>
      <span class="ks-time" data-testid="ks-timer">{{ cancelled ? '' : clock(elapsed) }}</span>
    </header>
    <div v-if="cancelled" class="ks-stamp">{{ t('ks.cancelled') }}</div>
    <div v-if="marks && !cancelled" class="ks-marks">
      <span v-if="rush" class="mk red" data-testid="ks-rush-flag">{{ t('ks.rush') }}</span>
      <span v-if="addedTo" class="mk orange" data-testid="k-addon">{{ t('ao.tag') }}</span>
      <span v-if="o.scheduled_for" class="mk blue" data-testid="ks-sched">{{ t('ks.sched', { t: hhmm(o.scheduled_for) }) }}</span>
      <span v-if="runTag(o)" class="mk gold" data-testid="k-run">{{ runTag(o) }}</span>
      <span v-if="o.sent_back" class="mk purple" data-testid="k-back">↩ {{ backTag(o) }}</span>
      <span v-if="o.swap?.mode === 'remake'" class="mk red" data-testid="k-remake">{{ t('jj.k.remake_hint') }}</span>
      <span v-if="o.platform" class="mk plat" :style="{ color: o.platform.color || undefined }">{{ typeLabel(o) }}</span>
      <span v-for="g in o.table_tags ?? []" :key="g" class="mk" :class="{ red: hasAllergy(g) }">{{ hasAllergy(g) ? '⚠ ' : '' }}{{ g }}</span>
    </div>
    <div v-if="o.sent_back && !cancelled" class="ks-backhint" data-testid="k-back-hint">{{ backHint(o) }}</div>
    <div v-if="orderNoteText(o) || o.note_change" class="ks-note" data-testid="kds-order-note">{{ t('order_note') }}: <KsText :text="orderNoteText(o) || t('oe.k.note_none')" /><template v-if="o.note_change">
      <span class="mk red" data-testid="kds-note-changed">{{ t('oe.k.note_changed') }}</span><s v-if="o.note_change.from" class="ks-was">{{ o.note_change.from }}</s></template></div>
    <template v-for="g in groups" :key="g.seq">
      <div v-if="dine" class="ks-round" data-line :data-cont-label="t('ks.cont', { no: label })">{{ t('ks.batch', { n: g.seq, t: g.at ? hhmm(g.at) : '' }) }}<span v-if="g.tags.length" class="ks-roundtags" data-testid="k-round"> · ※ <KsText :text="g.tags.join(' · ')" /></span></div>
      <div v-for="it in g.lines" :key="it.id" class="ks-line" data-line :data-item="it.id" :data-name="it.name" :data-status="it.prep_status" :data-still="still.has('i' + it.id) ? '' : undefined"
        :data-cont-label="t('ks.cont', { no: label })"
        :class="[it.prep_status, { made: madeBefore(o, it), noprep: !it.needs_prep, started: taps === 2 && it.prep_status === 'preparing' }]"
        @pointerdown="down(it, $event)" @pointerup="up" @pointerleave="up" @pointercancel="up" @click="click(it)" @contextmenu.prevent="up(); emit('more', it)">
        <span class="ks-q" :class="{ many: it.qty > 1 }">{{ it.needs_prep && it.prep_status === 'ready' ? '✓' : it.qty }}</span>
        <div class="ks-main">
          <div class="ks-nm"><span class="ks-name">{{ it.needs_prep && it.prep_status === 'ready' ? `${it.qty} ` : '' }}{{ name(it) }}</span><small v-if="second(it)" class="ks-second">{{ second(it) }}</small><small v-if="it.base_name" class="ks-base" data-testid="k-base-name">（{{ it.base_name }}）</small></div>
          <div v-if="!dine && it.round_tags?.length" class="ks-rt" data-testid="k-round">※ <KsText :text="it.round_tags.join(' · ')" /></div>
          <div v-if="bits(it).length" class="ks-bits" data-testid="line-notes">
            <span v-for="(b, i) in bits(it)" :key="i" class="ks-bit" :class="{ red: b.red, note: b.note, alg: b.allergy }">{{ b.note && !b.allergy ? '✎ ' : '' }}<KsText :text="b.text" /></span></div>
        </div>
        <span class="ks-tags">
          <span v-if="madeBefore(o, it)" class="tg purple" data-testid="k-made">{{ t('kb.made') }}</span>
          <span v-if="it.rush_at && isOpen(it)" class="tg red" data-testid="k-rush">{{ t('ks.rush_s') }}</span>
          <span v-if="!dine && it.batch_seq > 1" class="tg orange" data-testid="k-addon-line">{{ t('ao.k', { n: addonNo(it.batch_seq) }) }}</span>
          <span v-if="baskets" class="tg">{{ t('basket_short', { n: it.basket }) }}</span>
          <span v-if="it.gift" class="tg" data-testid="gift-tag">{{ t('gf.tag') }}</span>
          <span v-if="!it.needs_prep" class="tg">{{ t('ks.noprep') }}</span>
          <span v-else-if="hasStations && it.station_id === null" class="tg yellow" data-testid="ks-nostation">{{ t('ks.none') }}</span>
          <span v-else-if="showStations && stationMark(it.station_id)" class="tg st" :style="{ background: stationMark(it.station_id)!.color }"
            :title="it.station_name">{{ stationMark(it.station_id)!.short }}</span>
        </span>
        <button v-if="!cancelled" class="ks-more" data-act="line-more" :aria-label="t('ks.m.more')" @pointerdown.stop @click.stop="emit('more', it)">···</button>
      </div>
    </template>
    <div v-for="v in voids" :key="'v' + v.id" class="ks-line voided" data-line data-testid="k-voided" :data-cont-label="t('ks.cont', { no: label })">
      <span class="ks-q">{{ v.qty }}</span><div class="ks-main"><s class="ks-name">{{ v.name }}</s></div><span class="ks-tags"><span class="tg red">{{ t('ks.void', { n: v.qty }) }}</span></span>
    </div>
    <div v-if="also && !cancelled" class="ks-also" data-line data-testid="ks-also" :data-cont-label="t('ks.cont', { no: label })">{{ also }}</div>
    <footer class="ks-ft">
      <span class="ks-meta">{{ meta }}</span>
      <button v-if="cancelled" class="ks-btn" data-act="cancel-ok" @click="emit('dismiss')">{{ t('ks.ok') }}</button>
      <button v-else-if="anyOpen" class="ks-btn ok" data-act="ticket-ready" :disabled="still.has('o' + o.id)" @click="emit('readyAll')">✓ {{ t('ks.done') }}</button>
      <button v-else class="ks-btn" data-act="ticket-undo" :disabled="still.has('o' + o.id)" @click="emit('undoAll')">↶ {{ t('ks.undo') }}</button>
    </footer>
  </article>
</template>

<style scoped>
.ks-tk { break-inside: avoid; display: block; margin: 0 0 12px; background: var(--tk); color: var(--fg); border-radius: 10px; overflow: hidden;
  box-shadow: 0 1px 3px rgba(0, 0, 0, .12); border: 2px solid transparent; -webkit-box-decoration-break: clone; box-decoration-break: clone; }
.ks-tk.fresh { border-color: #f59e0b; }
.ks-tk.back { border-color: #6d28d9; }
.ks-tk.voidc { border-color: #d92d20; }
.ks-tk.lit-on { border-color: #facc15; box-shadow: 0 0 0 2px #facc15; }
.ks-tk.lit-dim { opacity: .38; }
.ks-tk.flash { animation: ks-flash 1s ease 2; }
@keyframes ks-flash { 50% { box-shadow: 0 0 0 5px #facc15; } }
.ks-also { position: relative; padding: .4em .7em; border-top: 1px solid var(--line); color: var(--sub); font-size: .82em; line-height: 1.4; break-inside: avoid; }
.ks-hd { display: flex; align-items: center; gap: .5em; padding: .45em .7em; background: var(--ok); color: #fff; break-after: avoid; break-inside: avoid; }
.t-warn .ks-hd { background: var(--warn); color: #2b1a00; }
.t-late .ks-hd { background: var(--late); color: #fff; }
.t-done .ks-hd { background: var(--green); color: #fff; }
.t-off .ks-hd { background: #8b8680; color: #fff; }
.ks-no { font-size: 1.5em; line-height: 1.1; white-space: nowrap; }
.ks-svc { font-size: .85em; font-weight: 600; white-space: nowrap; }
.ks-time { margin-inline-start: auto; font-size: 1.4em; font-weight: 800; font-variant-numeric: tabular-nums; font-family: ui-monospace, "SF Mono", Menlo, Consolas, monospace; }
.ks-stamp { margin: .5em .7em 0; padding: .35em .6em; border: 2px dashed #b42318; color: #b42318; font-weight: 800; text-align: center; border-radius: 8px; }
.cancelled .ks-line { opacity: .55; text-decoration: line-through; }
.ks-marks { display: flex; flex-wrap: wrap; gap: .3em; padding: .45em .7em 0; break-inside: avoid; }
.mk { display: inline-block; padding: .1em .5em; border-radius: 6px; font-size: .8em; font-weight: 700; background: var(--line); color: var(--fg); }
.mk.red { background: #d92d20; color: #fff; } .mk.orange { background: #fde7c8; color: #9a4a00; } .mk.blue { background: #e0ecfd; color: #1e4b8f; }
.mk.gold { background: #f8e7b0; color: #6d4c00; } .mk.purple { background: #6d28d9; color: #fff; } .mk.plat { background: #e8f0fb; }
.ks-backhint { margin: .4em .7em 0; padding: .4em .6em; border-radius: 8px; background: #f1eafd; color: #4c1d95; font-size: .82em; font-weight: 650; line-height: 1.4; }
.ks-note { margin: .45em .7em 0; padding: .4em .6em; border-radius: 8px; background: #fff2c4; color: #6b4a00; font-weight: 700; font-size: .92em; break-inside: avoid; }
.ks-note .mk { margin-inline-start: .3em; }
.ks-was { margin-inline-start: .4em; font-weight: 500; opacity: .75; }
.ks-round { padding: .35em .7em; margin-top: .3em; background: var(--line); color: var(--sub); font-size: .82em; font-weight: 600; break-inside: avoid; break-after: avoid; }
.ks-roundtags, .ks-rt { color: #b45309; font-weight: 700; }
.ks-rt { font-size: .85em; }
.ks-line { position: relative; display: flex; align-items: flex-start; gap: .55em; padding: .5em .4em .5em .7em; border-top: 1px solid var(--line); break-inside: avoid;
  cursor: pointer; -webkit-touch-callout: none; touch-action: manipulation; }
.ks-line[data-cont]::before, .ks-round[data-cont]::before, .ks-also[data-cont]::before { content: attr(data-cont-label); position: absolute; inset-inline: 0; top: 0; transform: translateY(-100%);
  padding: .2em .7em; background: var(--ok); color: #fff; font-size: .75em; font-weight: 700; }
.ks-line[data-cont], .ks-round[data-cont], .ks-also[data-cont] { margin-top: 1.6em; }
.ks-q { flex: none; display: inline-grid; place-items: center; min-width: 1.7em; height: 1.7em; padding: 0 .3em; border-radius: 6px; background: var(--line); color: var(--fg);
  font-weight: 800; font-size: 1.05em; }
.ks-q.many { background: #241a14; color: #fff; }
.dark .ks-q.many { background: #f4efe6; color: #1d232b; }
.started .ks-q { box-shadow: 0 0 0 3px var(--warn); }
.ks-main { flex: 1 1 auto; min-width: 0; }
.ks-nm { font-size: 1.12em; font-weight: 700; line-height: 1.3; overflow-wrap: anywhere; }
.ks-second, .ks-base { display: block; font-size: .72em; font-weight: 500; color: var(--sub); }
.ks-base { display: inline; }
.ks-bits { display: flex; flex-wrap: wrap; gap: 0 .6em; margin-top: .1em; font-size: .92em; color: var(--sub); font-weight: 600; }
.ks-bit.red { color: #d92d20; }
.dark .ks-bit.red { color: #ff6b5e; }
.ks-bit.note { flex-basis: 100%; }
.ks-tags { flex: none; display: flex; flex-wrap: wrap; justify-content: flex-end; gap: .25em; max-width: 40%; }
.tg { display: inline-block; padding: .05em .4em; border-radius: 5px; font-size: .75em; font-weight: 700; background: var(--line); color: var(--sub); white-space: nowrap; }
.tg.red { background: #d92d20; color: #fff; } .tg.orange { background: #fde7c8; color: #9a4a00; } .tg.yellow { background: #fde68a; color: #6b4a00; }
.tg.purple { background: #6d28d9; color: #fff; } .tg.st { color: #fff; }
.ks-more { flex: none; align-self: center; border: 0; background: none; color: var(--sub); font-size: 1.4em; font-weight: 800; line-height: 1; padding: .1em .3em; border-radius: 6px; cursor: pointer; }
.ks-more:hover { background: var(--line); }
.ks-line.ready { background: var(--done-bg); }
.ks-line.ready .ks-q { background: var(--green); color: #fff; }
.ks-line.ready .ks-name { text-decoration: line-through; color: var(--sub); font-weight: 600; }
.ks-line.ready .ks-bits { display: none; }
.ks-line.made { background: repeating-linear-gradient(135deg, #f6f1fe 0 12px, #ebe1fc 12px 24px); }
.dark .ks-line.made { background: repeating-linear-gradient(135deg, #2a2340 0 12px, #231c36 12px 24px); }
.ks-line.noprep { cursor: default; }
.ks-line.voided { cursor: default; color: #b42318; }
.ks-ft { display: flex; align-items: center; gap: .5em; padding: .5em .7em; border-top: 1px solid var(--line); break-inside: avoid; break-before: avoid; }
.ks-meta { flex: 1 1 auto; min-width: 0; font-size: .75em; color: var(--sub); overflow-wrap: anywhere; }
.ks-btn { flex: none; border: 1px solid var(--line); background: var(--line); color: var(--fg); border-radius: 10px; padding: .45em .9em; font: inherit; font-weight: 800; cursor: pointer; min-height: 2.4em; }
.ks-btn.ok { background: var(--green); border-color: var(--green); color: #fff; }
.ks-btn:disabled { opacity: .5; cursor: default; }
</style>
