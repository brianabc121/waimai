<script setup lang="ts">
// The channel's map (docs/MEETUP_DESIGN.md HZ29, §20.5): the meetups in
// the city's circle, each a pin of its kind's colour and sign. A private
// place is never a point (HZ58): only an area round a point some hundred
// metres off, as its page gives it. Pins crowding at this zoom merge into
// one with a number; a tap asks for the meetup's card and shows it over the
// map (several, for those merged). On a computer the list beside it lights its pin.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { LatLng, Pt } from '../../geo'
import { catLook, catTint, type MeetupCard, type MeetupDot } from '../../meetups'
import { plazaError } from '../../plaza'
import { cluster } from '../addresses/heat'
import MapCanvas from '../MapCanvas.vue'
import MeetupItem from './MeetupItem.vue'

const props = defineProps<{ mapsKey: string; list: MeetupDot[]; cards: (codes: string[]) => Promise<MeetupCard[]>; center?: LatLng | null; hot?: number }>()

const DEFAULT_CENTER: LatLng = [14.5547, 121.0244]
const map = ref<InstanceType<typeof MapCanvas>>()
// the pins tapped, and their cards once there; until then, and when they do
// not come, it says so (review 1184f67 F20…-8: the pin only went small again)
const sel = ref<MeetupDot[] | null>(null), shown = ref<MeetupCard[]>([]), said = ref(''), failed = ref(false)
let seq = 0
async function pick(ms: MeetupDot[]) {
  const n = ++seq
  sel.value = ms; shown.value = []; failed.value = false; said.value = ''
  const slow = window.setTimeout(() => { if (n === seq) said.value = t('loading') }, 300)
  try {
    const got = await props.cards(ms.map(m => m.code))
    if (n !== seq) return
    shown.value = got
    said.value = got.length ? '' : t('hz.ended') // over, or called off, since the pins were read
  } catch (e) {
    if (n === seq) { failed.value = true; said.value = plazaError(e) }
  } finally { window.clearTimeout(slow) }
}
function close() { seq++; sel.value = null }

const points = computed(() => props.list.filter(m => !m.pin.area_m))
const areas = computed(() => props.list.filter(m => m.pin.area_m))
const all = computed<LatLng[]>(() => props.list.flatMap(m => {
  const { lat, lng, area_m: r = 0 } = m.pin
  if (!r) return [[lat, lng] as LatLng]
  // an area: its whole circle in view, not only its middle
  const dLat = r / 111320, dLng = r / (111320 * Math.max(Math.cos(lat * Math.PI / 180), 0.2))
  return [[lat + dLat, lng], [lat - dLat, lng], [lat, lng + dLng], [lat, lng - dLng]] as LatLng[]
}))
const initial = computed(() => ({ center: all.value[0] ?? props.center ?? DEFAULT_CENTER, zoom: 13 }))

function fitAll() {
  if (all.value.length > 1) map.value?.fit(all.value, 15)
  else if (all.value.length === 1) map.value?.setView({ center: all.value[0], zoom: 14 })
  else if (props.center) map.value?.setView({ center: props.center, zoom: 12 })
}
watch(() => props.list, () => { close(); fitAll() })

type Dot = { x: number; y: number; n: number; m: MeetupDot }
function dots(px: (l: LatLng) => Pt) {
  const ds: Dot[] = points.value.map(m => { const q = px([m.pin.lat, m.pin.lng]); return { x: q.x, y: q.y, n: 1, m } })
  return cluster(ds, (map.value?.view.zoom ?? 0) >= 18 ? 1 : 44)
}
// an area's radius in pixels; never so small it cannot be tapped
function areaR(m: MeetupDot) { return Math.max(14, (m.pin.area_m ?? 0) / (map.value?.mpp() ?? 1)) }
const lit = (ms: MeetupDot[]) => !!props.hot && ms.some(m => m.id === props.hot)
const picked = (ms: MeetupDot[]) => !!sel.value && ms.some(m => sel.value!.includes(m))
const stopped = (m: MeetupDot) => ['done', 'cancelled', 'removed', 'folded'].includes(m.phase)
const hasArea = computed(() => areas.value.length > 0)

defineExpose({ fitAll })
</script>

<template>
  <div class="mm">
    <MapCanvas ref="map" :maps-key="mapsKey" :initial="initial" class="mm-canvas" data-testid="meetups-map" @ready="fitAll" @click="close">
      <template #default="{ px }">
        <g v-for="m in areas" :key="'a' + m.id" class="hit" data-testid="meetup-area" :data-code="m.code" @click.stop="pick([m])">
          <circle :cx="px([m.pin.lat, m.pin.lng]).x" :cy="px([m.pin.lat, m.pin.lng]).y" :r="areaR(m)"
            :fill="catTint(m.category)" :fill-opacity="lit([m]) || picked([m]) ? 0.34 : 0.2" :stroke="catTint(m.category)"
            :stroke-width="lit([m]) || picked([m]) ? 3 : 2" stroke-dasharray="5 4" />
          <text :x="px([m.pin.lat, m.pin.lng]).x" :y="px([m.pin.lat, m.pin.lng]).y + 6" text-anchor="middle" font-size="17">{{ catLook(m.category).icon }}</text>
        </g>
        <g v-for="(c, i) in dots(px)" :key="'p' + i" class="hit" data-testid="meetup-pin" :data-count="c.items.length" :data-code="c.items.length === 1 ? c.items[0].m.code : ''"
          :class="{ dim: c.items.every(d => stopped(d.m)) }" :transform="`translate(${c.x} ${c.y}) scale(${lit(c.items.map(d => d.m)) || picked(c.items.map(d => d.m)) ? 1.22 : 1})`"
          @click.stop="pick(c.items.map(d => d.m))">
          <template v-if="c.items.length === 1">
            <path d="M0 0C-4 -11 -15 -16 -15 -28A15 15 0 1 1 15 -28C15 -16 4 -11 0 0Z" :fill="catTint(c.items[0].m.category)" stroke="#fff" stroke-width="2" />
            <text y="-22" text-anchor="middle" font-size="15">{{ catLook(c.items[0].m.category).icon }}</text>
          </template>
          <template v-else>
            <circle r="17" fill="#9b1c1c" fill-opacity="0.9" stroke="#fff" stroke-width="3" />
            <text y="5" text-anchor="middle" font-size="13" font-weight="700" fill="#fff">{{ c.items.length }}</text>
          </template>
        </g>
      </template>
      <template #ui>
        <div v-if="hasArea" class="mapc-float mm-note" data-testid="meetups-map-area-note">{{ t('hz.map.area') }}</div>
        <div v-if="!list.length" class="mapc-float mm-none" data-testid="meetups-map-none">{{ t('hz.map.none') }}</div>
        <div v-if="sel && said" class="mapc-float mm-card mm-said" role="status" data-testid="meetups-map-said" @click.stop>
          <span>{{ said }}</span><button v-if="failed" type="button" class="btn small" data-testid="meetups-map-retry" @click="pick(sel)">{{ t('retry') }}</button>
          <button type="button" class="mm-x" :aria-label="t('close')" @click="close">✕</button>
        </div>
        <div v-else-if="sel && shown.length" class="mapc-float mm-card" data-testid="meetups-map-card" @click.stop>
          <div class="mm-head" :class="{ one: shown.length === 1 }"><b v-if="shown.length > 1">{{ t('hz.map.here', { n: shown.length }) }}</b>
            <button type="button" class="mm-x" :aria-label="t('close')" data-testid="meetups-map-close" @click="close">✕</button></div>
          <div class="mm-list"><MeetupItem v-for="m in shown" :key="m.id" :m="m" /></div>
        </div>
      </template>
    </MapCanvas>
  </div>
</template>

<style scoped>
.mm { position: relative; height: 100%; min-height: 360px; border-radius: 14px; overflow: hidden; box-shadow: 0 2px 10px rgba(90, 40, 15, .08); }
.mm-canvas { position: absolute; inset: 0; }
.hit { cursor: pointer; }
.dim { opacity: .55; }
.mm-note { top: 10px; inset-inline-start: 10px; max-width: calc(100% - 70px); padding: 5px 10px; font-size: 12px; color: #6f5a4b; background: rgba(255, 250, 242, .95); }
.mm-none { top: 50%; left: 50%; transform: translate(-50%, -50%); padding: 10px 16px; font-size: 13.5px; color: var(--muted); }
.mm-card { inset-inline: 10px; bottom: 10px; z-index: 4; padding: 6px; background: #fffaf2; max-height: 58%; display: flex; flex-direction: column; }
.mm-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 0 4px 4px; font-size: 13.5px; }
/* one: only its ✕, over the card's corner */
.mm-head.one { position: absolute; top: 4px; inset-inline-end: 4px; z-index: 1; padding: 0; }
.mm-x { border: 0; background: rgba(255, 250, 242, .9); border-radius: 50%; font-size: 15px; color: var(--muted); cursor: pointer; width: 28px; height: 28px; padding: 0; }
.mm-said { flex-direction: row; align-items: center; gap: 10px; padding: 8px 8px 8px 14px; font-size: 13.5px; }
.mm-said span { flex: 1; min-width: 0; }
.mm-list { display: grid; gap: 8px; overflow-y: auto; }
@media (min-width: 768px) { .mm-card { inset-inline: auto 12px; width: min(380px, calc(100% - 24px)); } }
</style>
