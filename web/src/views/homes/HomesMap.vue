<script setup lang="ts">
// The channel's map (docs/HOMES_DESIGN.md FY8, §23.8): a condominium's or an
// office tower's homes as one point on the building, "8 套 · ₱22k–45k"; a
// house's in a dashed circle of 500 m, never its door. Points crowding at
// this zoom merge into one with a number. A tap shows the building (to its
// page) or the home. Moved by hand, "搜这一片" asks for what this part of
// the map shows: the list follows.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { LatLng, Pt } from '../../geo'
import { cluster } from '../addresses/heat'
import MapCanvas from '../MapCanvas.vue'
import { rangeShort, rangeText, type HouseBox, type HouseMapPin } from '../../homesMap'

const props = defineProps<{ mapsKey: string; pins: HouseMapPin[]; currency: string; month: boolean; center?: LatLng | null; cut?: boolean; homes?: number; boxed?: boolean }>()
const emit = defineEmits<{ search: [box: HouseBox] }>()

const DEFAULT_CENTER: LatLng = [14.5547, 121.0244]
const map = ref<InstanceType<typeof MapCanvas>>()
const sel = ref<HouseMapPin | null>(null)
// moved by hand since the pins were fitted: "搜这一片" shows
const moved = ref(false)
let fitting = false

const points = computed(() => props.pins.filter(p => !p.area_m))
const areas = computed(() => props.pins.filter(p => p.area_m))
const all = computed<LatLng[]>(() => props.pins.map(p => [p.lat, p.lng] as LatLng))
const initial = computed(() => ({ center: all.value[0] ?? props.center ?? DEFAULT_CENTER, zoom: 13 }))

function fitAll() {
  fitting = true
  if (all.value.length > 1) map.value?.fit(all.value, 16)
  else if (all.value.length === 1) map.value?.setView({ center: all.value[0], zoom: 15 })
  else if (props.center) map.value?.setView({ center: props.center, zoom: 12 })
  setTimeout(() => { fitting = false; moved.value = false }, 400)
}
// a new list fits the map, unless it is what this part of the map asked for
watch(() => props.pins, () => { sel.value = null; if (!props.boxed) fitAll() })
watch(() => map.value?.view, () => { if (!fitting && map.value?.adapter) moved.value = true }, { deep: true })

type Dot = { x: number; y: number; n: number; p: HouseMapPin }
function dots(px: (l: LatLng) => Pt) {
  const ds: Dot[] = points.value.map(p => { const q = px([p.lat, p.lng]); return { x: q.x, y: q.y, n: p.n, p } })
  return cluster(ds, (map.value?.view.zoom ?? 0) >= 16 ? 1 : 56)
}
const areaR = (p: HouseMapPin) => Math.max(14, (p.area_m ?? 0) / (map.value?.mpp() ?? 1))
// homes by the month and homes for sale on one point have no range together: how many only
const label = (p: HouseMapPin) => [p.building && p.n > 1 || !p.max ? t('fy.map.n', { n: p.n }) : '', p.max ? rangeShort(p.min, p.max, props.currency) : ''].filter(Boolean).join(' · ')
const width = (s: string) => Math.max(44, [...s].reduce((w, c) => w + (c.charCodeAt(0) > 255 ? 13 : 7.2), 0) + 18)
const picked = (p: HouseMapPin) => sel.value === p
function tap(items: Dot[]) {
  if (items.length === 1) { sel.value = items[0].p; return }
  // several close: come closer to them
  map.value?.fit(items.map(d => [d.p.lat, d.p.lng] as LatLng), 17)
}
function here() {
  const m = map.value
  if (!m?.size.w) return
  const nw = m.at({ x: 0, y: 0 }), se = m.at({ x: m.size.w, y: m.size.h })
  moved.value = false
  emit('search', [Math.min(nw[0], se[0]), Math.min(nw[1], se[1]), Math.max(nw[0], se[0]), Math.max(nw[1], se[1])])
}
const price = (p: HouseMapPin) => !p.max ? '' : rangeText(p.min, p.max, props.currency) + (props.month ? t('fy.map.month') : '')

defineExpose({ fitAll })
</script>

<template>
  <div class="hm" data-testid="homes-map-box">
    <MapCanvas ref="map" :maps-key="mapsKey" :initial="initial" class="hm-canvas" data-testid="homes-map" @ready="fitAll" @click="sel = null">
      <template #default="{ px }">
        <g v-for="(p, i) in areas" :key="'a' + i" class="hit" data-testid="homes-map-area" :data-code="p.code" @click.stop="sel = p">
          <circle :cx="px([p.lat, p.lng]).x" :cy="px([p.lat, p.lng]).y" :r="areaR(p)" fill="#c0392b" :fill-opacity="picked(p) ? 0.22 : 0.1"
            stroke="#c0392b" :stroke-width="picked(p) ? 2.5 : 1.5" stroke-dasharray="5 4" />
          <g :transform="`translate(${px([p.lat, p.lng]).x} ${px([p.lat, p.lng]).y})`">
            <rect :x="-width(label(p)) / 2" y="-12" :width="width(label(p))" height="24" rx="12" fill="#fff" stroke="#c0392b" stroke-width="1.5" />
            <text y="5" text-anchor="middle" font-size="12.5" font-weight="700" fill="#9b1c1c">{{ label(p) }}</text>
          </g>
        </g>
        <g v-for="(c, i) in dots(px)" :key="'p' + i" class="hit" data-testid="homes-map-pin" :data-count="c.items.length"
          :data-building="c.items.length === 1 ? c.items[0].p.building ?? '' : ''" :data-code="c.items.length === 1 ? c.items[0].p.code ?? '' : ''"
          :transform="`translate(${c.x} ${c.y})`" @click.stop="tap(c.items)">
          <template v-if="c.items.length === 1">
            <rect :x="-width(label(c.items[0].p)) / 2" y="-34" :width="width(label(c.items[0].p))" height="26" rx="13"
              :fill="picked(c.items[0].p) ? '#9b1c1c' : '#c0392b'" stroke="#fff" stroke-width="2" />
            <path d="M-5 -9 L0 0 L5 -9 Z" :fill="picked(c.items[0].p) ? '#9b1c1c' : '#c0392b'" />
            <text y="-16" text-anchor="middle" font-size="12.5" font-weight="700" fill="#fff">{{ label(c.items[0].p) }}</text>
          </template>
          <template v-else>
            <circle r="19" fill="#9b1c1c" fill-opacity="0.92" stroke="#fff" stroke-width="3" />
            <text y="5" text-anchor="middle" font-size="13" font-weight="700" fill="#fff">{{ c.n }}</text>
          </template>
        </g>
      </template>
      <template #ui>
        <button v-if="moved" type="button" class="mapc-float hm-here" data-testid="homes-map-here" @click.stop="here">🔍 {{ t('fy.map.here') }}</button>
        <div v-if="areas.length" class="mapc-float hm-note" data-testid="homes-map-note">{{ t('fy.map.circle') }}</div>
        <div v-if="cut" class="mapc-float hm-cut" data-testid="homes-map-cut">{{ t('fy.map.cut', { n: homes ?? pins.length }) }}</div>
        <div v-if="!pins.length" class="mapc-float hm-none" data-testid="homes-map-none">{{ t('fy.map.none') }}</div>
        <div v-if="sel" class="mapc-float hm-card" data-testid="homes-map-card" @click.stop>
          <button type="button" class="hm-x" :aria-label="t('close')" @click="sel = null">✕</button>
          <template v-if="sel.building">
            <b class="hm-name">🏢 {{ sel.name }}</b>
            <p>{{ t('fy.map.n', { n: sel.n }) }} · {{ price(sel) }}</p>
            <router-link :to="`/homes/b/${sel.building}`" class="hm-go" data-testid="homes-map-building">{{ t('fy.map.see_b', { n: sel.n }) }}</router-link>
          </template>
          <template v-else>
            <b class="hm-name">{{ sel.title }}</b>
            <p>{{ price(sel) }}</p>
            <router-link :to="`/homes/${sel.code}`" class="hm-go" data-testid="homes-map-home">{{ t('fy.map.see') }}</router-link>
          </template>
        </div>
      </template>
    </MapCanvas>
  </div>
</template>

<style scoped>
.hm { position: relative; height: 100%; min-height: 320px; border-radius: 14px; overflow: hidden; box-shadow: 0 2px 10px rgba(90, 40, 15, .08); }
.hm-canvas { position: absolute; inset: 0; }
.hit { cursor: pointer; }
.hm-here { top: 10px; left: 50%; transform: translateX(-50%); border: 0; border-radius: 999px; padding: 7px 16px; font: inherit; font-size: 13.5px; font-weight: 700;
  background: #fff; color: var(--red); box-shadow: 0 2px 8px rgba(0, 0, 0, .18); cursor: pointer; min-height: 0; z-index: 3; }
.hm-note { bottom: 26px; inset-inline-start: 10px; max-width: calc(100% - 84px); padding: 5px 10px; font-size: 11.5px; color: #6f5a4b; background: rgba(255, 250, 242, .95); }
.hm-cut { top: 50px; left: 50%; transform: translateX(-50%); padding: 5px 12px; font-size: 12.5px; color: #8a5a24; background: #fff8e6; white-space: nowrap; }
.hm-none { top: 50%; left: 50%; transform: translate(-50%, -50%); padding: 10px 16px; font-size: 13.5px; color: var(--muted); }
.hm-card { inset-inline: 10px; bottom: 10px; z-index: 4; padding: 12px 14px; background: #fffaf2; display: grid; gap: 4px; }
.hm-card p { margin: 0; font-size: 13.5px; color: #6f5a4b; }
.hm-name { font-size: 15px; padding-inline-end: 28px; }
.hm-go { justify-self: start; color: var(--red); font-weight: 700; font-size: 14px; text-decoration: none; }
.hm-x { position: absolute; top: 6px; inset-inline-end: 6px; border: 0; background: none; font-size: 15px; color: var(--muted); cursor: pointer; width: 28px; height: 28px; padding: 0; min-height: 0; }
@media (min-width: 768px) { .hm-card { inset-inline: auto 12px; width: min(320px, calc(100% - 24px)); } }
</style>
