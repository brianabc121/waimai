<script setup lang="ts">
// The jobs on the map (docs/JOBS_RESEARCH_DESIGN.md §3), as the homes'
// (HomesMap): a store is one pin with the pay of its best job for the reader
// and how many more; a person's job a circle of 500 m, never its door. Green
// matches all of one's job card, red is the rest. Pins crowding at this zoom
// merge into a number. A pin, or a job picked in the list (focus), opens its
// card; moved by hand, "搜这一片" asks for what this part of the map shows.
import { computed, nextTick, ref, watch } from 'vue'
import '../../homesMap' // the words of a map's buttons, and a short price
import { t } from '../../i18n'
import { fromScreen, toScreen, type LatLng, type Pt } from '../../geo'
import { shortMoney } from '../../homesMap'
import { jobCards, payRange, type JobCard, type JobMapOut, type JobPin } from '../../jobs'
import { mall } from '../../mall'
import { wide } from '../../wide'
import { cluster } from '../addresses/heat'
import MapCanvas from '../MapCanvas.vue'
import JobItem from './JobItem.vue'

const props = defineProps<{ mapsKey: string; out: JobMapOut | null; center?: LatLng | null; boxed?: boolean; focus?: JobCard | null; applied: Set<number>; card?: boolean }>()
const emit = defineEmits<{ search: [box: string]; apply: [job: JobCard]; open: [id: number]; say: [words: string] }>()

const DEFAULT_CENTER: LatLng = [14.5547, 121.0244]
const map = ref<InstanceType<typeof MapCanvas>>()
const pins = computed(() => props.out?.pins ?? [])
// the pin whose card shows, its jobs, and which of them
const sel = ref<JobPin | null>(null), cards = ref<JobCard[]>([]), at = ref(0)
const shown = computed(() => cards.value[at.value] ?? null)
// moved by hand since the pins were fitted: "搜这一片" shows
const moved = ref(false)
let fitting = 0

const all = computed<LatLng[]>(() => pins.value.map(p => [p.lat, p.lng] as LatLng))
const initial = computed(() => ({ center: all.value[0] ?? props.center ?? DEFAULT_CENTER, zoom: 13 }))
// moves the map without it counting as moved by hand; keep: what was moved by hand before stays so
function still(run: () => void, keep = false) {
  const n = ++fitting, was = keep && moved.value
  run()
  setTimeout(() => { if (n === fitting) { fitting = 0; moved.value = was } }, 400)
}
function fitAll() {
  still(() => {
    if (all.value.length > 1) map.value?.fit(all.value, 16)
    else if (all.value.length === 1) map.value?.setView({ center: all.value[0], zoom: 15 })
    else if (props.center) map.value?.setView({ center: props.center, zoom: 12 })
  })
}
function close() { sel.value = null; cards.value = []; at.value = 0 }
// the pins read anew: the map fits them, unless they are what this part of it asked for
watch(pins, () => {
  const id = shown.value?.id
  if (id && pins.value.some(p => p.ids.includes(id))) { sel.value = pins.value.find(p => p.ids.includes(id))!; return }
  close()
  if (!props.boxed) fitAll()
})
watch(() => map.value?.view, () => { if (!fitting && map.value?.adapter) moved.value = true }, { deep: true })

let seq = 0
async function pickPin(p: JobPin, id = p.ids[0]) {
  const n = ++seq
  sel.value = p
  if (!cards.value.some(c => c.id === id)) { cards.value = []; at.value = 0 }
  try {
    const list = await jobCards(p.ids, mall.loc?.lat, mall.loc?.lng)
    if (n !== seq) return
    cards.value = list
    at.value = Math.max(0, list.findIndex(c => c.id === id))
    void lift(p)
  } catch { /* the pin stays picked, without its card */ }
}
// the pin picked stands clear of its card: one the card would cover, or at the
// very edge, is brought to the middle of what is left above it
const pop = ref<HTMLElement>()
async function lift(p: { lat: number; lng: number }, always = false) {
  await nextTick()
  const m = map.value
  if (!m?.adapter || !m.size.h) return
  const free = pop.value ? pop.value.offsetTop : m.size.h, q = toScreen([p.lat, p.lng], m.view, m.size)
  if (!always && q.y > 50 && q.y < free - 6 && q.x > 50 && q.x < m.size.w - 50) return
  const to = { x: always ? m.size.w / 2 : Math.min(Math.max(q.x, 90), m.size.w - 90), y: Math.max(56, free / 2 + 14) }
  const center = fromScreen({ x: m.size.w / 2 + q.x - to.x, y: m.size.h / 2 + q.y - to.y }, m.view, m.size)
  still(() => m.setView({ center, zoom: m.view.zoom }), !always)
}
// a job picked in the list: its card at once, the map over its pin
function toJob(j: JobCard) {
  const p = pins.value.find(x => x.ids.includes(j.id)) ?? null
  ++seq
  sel.value = p; cards.value = [j]; at.value = 0
  const lat = p?.lat ?? j.store.lat, lng = p?.lng ?? j.store.lng
  if (lat == null || lng == null) return
  const zoom = Math.max(map.value?.view.zoom ?? 0, 15)
  still(() => map.value?.setView({ center: [lat, lng], zoom }))
  void lift({ lat, lng }, true)
  if (p && p.n > 1) void pickPin(p, j.id)
}
watch(() => props.focus, j => { if (j) toJob(j) })
function ready() { fitAll(); if (props.focus) toJob(props.focus) }

type Dot = { x: number; y: number; n: number; p: JobPin }
const same = (a: JobPin | null, b: JobPin) => !!a && a.ids[0] === b.ids[0]
function dots(px: (l: LatLng) => Pt) {
  const ds: Dot[] = pins.value.map(p => { const q = px([p.lat, p.lng]); return { x: q.x, y: q.y, n: p.n, p } })
  const on = ds.filter(d => same(sel.value, d.p)), rest = ds.filter(d => !same(sel.value, d.p))
  // the one picked stands apart and over the others
  return [...cluster(rest, (map.value?.view.zoom ?? 0) >= 16 ? 1 : 72), ...on.map(d => ({ x: d.x, y: d.y, n: d.n, items: [d] }))]
}
const areas = computed(() => pins.value.filter(p => p.area_m))
const areaR = (p: JobPin) => Math.max(14, (p.area_m ?? 0) / (map.value?.mpp() ?? 1))
// "₱19k–24k/月 · 共 8 个"; on a phone "₱19k/月起 · 8 个"
function label(p: JobPin): string {
  const short = (n: number) => p.pay_min < 1e6 ? payRange(n, n, p.currency) : shortMoney(n, p.currency), per = t('jb.per.' + p.pay_unit)
  const more = p.pay_max > p.pay_min
  const pay = !wide.value && more ? t('jb.map.from', { pay: short(p.pay_min) + per })
    : short(p.pay_min) + (more ? '–' + short(p.pay_max).replace(/^[^\d]+/, '') : '') + per
  return p.n > 1 ? pay + ' · ' + t('jb.cal.n', { n: p.n }) : pay
}
const width = (s: string) => Math.max(44, [...s].reduce((w, c) => w + (c.charCodeAt(0) > 255 && c !== '₱' ? 13.5 : 7.6), 0) + 22)
const color = (fit?: boolean) => fit ? '#1f7a4a' : '#a02c20'
function tap(items: Dot[]) {
  if (items.length === 1) { void pickPin(items[0].p); return }
  map.value?.fit(items.map(d => [d.p.lat, d.p.lng] as LatLng), 17) // several close: come closer to them
}
function here() {
  const m = map.value
  if (!m?.size.w) return
  const nw = m.at({ x: 0, y: 0 }), se = m.at({ x: m.size.w, y: m.size.h })
  moved.value = false
  emit('search', [Math.min(nw[0], se[0]), Math.min(nw[1], se[1]), Math.max(nw[0], se[0]), Math.max(nw[1], se[1])].map(x => x.toFixed(5)).join(','))
}
function turn(by: number) { at.value = (at.value + by + cards.value.length) % cards.value.length }
</script>

<template>
  <div class="jmap" data-testid="jobs-map-box">
    <MapCanvas ref="map" :maps-key="mapsKey" :initial="initial" class="jmap-c" data-testid="jobs-map" @ready="ready" @click="close">
      <template #default="{ px }">
        <circle v-for="p in areas" :key="'a' + p.ids[0]" class="hit" :cx="px([p.lat, p.lng]).x" :cy="px([p.lat, p.lng]).y" :r="areaR(p)" :fill="color(p.fit)" :fill-opacity="same(sel, p) ? .2 : .1"
          :stroke="color(p.fit)" stroke-opacity=".4" stroke-width="1.5" data-testid="jobs-map-area" @click.stop="pickPin(p)" />
        <g v-for="c in dots(px)" :key="'p' + c.items[0].p.ids[0]" class="hit" data-testid="jobs-map-pin" :data-count="c.items.length" :data-id="c.items.length === 1 ? c.items[0].p.ids[0] : undefined"
          :data-fit="c.items.length === 1 && c.items[0].p.fit ? '1' : undefined" :transform="`translate(${c.x} ${c.y})${c.items.length === 1 && same(sel, c.items[0].p) ? ' scale(1.14)' : ''}`" @click.stop="tap(c.items)">
          <template v-if="c.items.length === 1">
            <rect v-if="same(sel, c.items[0].p)" :x="-width(label(c.items[0].p)) / 2 - 4" y="-40" :width="width(label(c.items[0].p)) + 8" height="36" rx="18" :fill="color(c.items[0].p.fit)" fill-opacity=".28" />
            <rect :x="-width(label(c.items[0].p)) / 2" y="-36" :width="width(label(c.items[0].p))" height="28" rx="14" :fill="color(c.items[0].p.fit)" stroke="#fff" stroke-width="2" />
            <path d="M-6 -9 L0 0 L6 -9 Z" :fill="color(c.items[0].p.fit)" />
            <text y="-17" text-anchor="middle" font-size="13" font-weight="700" fill="#fff">{{ label(c.items[0].p) }}</text>
          </template>
          <template v-else>
            <circle r="19" :fill="color(c.items.some(d => d.p.fit))" fill-opacity=".94" stroke="#fff" stroke-width="3" />
            <text y="5" text-anchor="middle" font-size="13" font-weight="700" fill="#fff">{{ c.n }}</text>
          </template>
        </g>
      </template>
      <template #ui>
        <button v-if="moved" type="button" class="mapc-float here" data-testid="jobs-map-here" @click.stop="here">{{ t('fy.map.here') }}</button>
        <div v-if="out?.cut" class="mapc-float cut" data-testid="jobs-map-cut">{{ t('jb.map.cut', { n: out.jobs }) }}</div>
        <div v-if="out && !pins.length" class="mapc-float none" data-testid="jobs-map-none">{{ t('jb.map.none') }}</div>
        <div v-if="wide && pins.length" class="mapc-float leg">
          <span v-if="card"><i style="background: #1f7a4a"></i>{{ t('jb.fit.all') }}</span><span v-if="card"><i style="background: #a02c20"></i>{{ t('jb.map.other') }}</span>
          <span v-if="areas.length"><i class="ring"></i>{{ t('jb.map.circle') }}</span>
        </div>
        <div v-if="shown" ref="pop" class="pop" data-testid="jobs-map-card" :data-id="shown.id" @click.stop>
          <JobItem :key="shown.id" :job="shown" act pick :applied="applied.has(shown.id)" @pick="emit('open', shown.id)" @apply="emit('apply', shown)" @say="w => emit('say', w)" />
          <div v-if="cards.length > 1 || wide" class="foot">
            <span v-if="cards.length > 1" class="turn"><button type="button" :aria-label="t('jb.map.prev')" data-testid="jobs-map-prev" @click="turn(-1)">‹</button>{{ at + 1 }}/{{ cards.length }}<button type="button" :aria-label="t('jb.map.next')" data-testid="jobs-map-next" @click="turn(1)">›</button></span>
            <template v-if="wide"><button type="button" class="btn" data-testid="jobs-map-see" @click="emit('open', shown.id)">{{ t('jb.map.see') }}</button>
              <button v-if="!applied.has(shown.id)" type="button" class="btn primary" data-testid="jobs-map-apply" @click="emit('apply', shown)">{{ t('jb.apply') }}</button></template>
          </div>
        </div>
      </template>
    </MapCanvas>
  </div>
</template>

<style scoped>
.jmap { position: relative; height: 100%; min-height: 320px; border-radius: 16px; overflow: hidden; box-shadow: 0 3px 14px rgba(90, 40, 15, .08); }
.jmap-c { position: absolute; inset: 0; }
.hit { cursor: pointer; }
.here { top: 14px; left: 50%; transform: translateX(-50%); min-height: 0; padding: 8px 17px; border: 0; border-radius: 999px; background: var(--paper); color: var(--red); font: inherit; font-size: 14px; font-weight: 700; box-shadow: 0 3px 10px rgba(60, 20, 10, .25); cursor: pointer; z-index: 3; }
.cut { top: 58px; left: 50%; transform: translateX(-50%); max-width: calc(100% - 24px); padding: 5px 12px; font-size: 12.5px; color: #8a5a24; background: #fff8e6; }
.none { top: 50%; left: 50%; transform: translate(-50%, -50%); padding: 10px 16px; font-size: 13.5px; color: var(--muted); }
.leg { inset-inline-start: 12px; bottom: 28px; display: flex; flex-wrap: wrap; gap: 4px 14px; max-width: calc(100% - 90px); padding: 7px 12px; border-radius: 10px; background: rgba(255, 250, 242, .95); color: #5b4636; font-size: 12.5px; box-shadow: 0 2px 8px rgba(60, 20, 10, .2); z-index: 2; }
.leg span { display: flex; align-items: center; gap: 5px; }
.leg i { width: 10px; height: 10px; border-radius: 50%; }
.leg .ring { box-sizing: border-box; border: 1.5px solid rgba(160, 44, 32, .5); background: rgba(160, 44, 32, .15); }
.pop { position: absolute; inset-inline: 12px; bottom: 12px; z-index: 4; border-radius: 16px; background: var(--paper); box-shadow: 0 10px 34px rgba(60, 20, 10, .3); }
.pop :deep(.jitem), .pop :deep(.jitem:not(.on):hover) { border-color: transparent; background: none; box-shadow: none; }
.foot { display: flex; align-items: center; gap: 10px; padding: 0 14px 12px; }
.foot .btn { flex: 1; min-height: 40px; border-color: var(--red); color: var(--red); font-weight: 700; }
.foot .btn.primary { color: #fff; }
.turn { display: flex; align-items: center; gap: 2px; color: var(--muted); font-size: 13px; white-space: nowrap; }
.turn button { width: 30px; height: 30px; min-height: 0; padding: 0; border: 0; border-radius: 50%; background: #f5eada; color: #5b4636; font-size: 18px; line-height: 1; cursor: pointer; }
.turn button:first-child { margin-inline-end: 5px; }
.turn button:last-child { margin-inline-start: 5px; }
@media (min-width: 1024px) { .pop { inset-inline: 0; margin-inline: auto; bottom: 74px; width: min(400px, calc(100% - 24px)); } .pop :deep(.jitem) { gap: 6px; padding: 14px 16px 12px; } .foot { padding: 0 16px 14px; } }
</style>
