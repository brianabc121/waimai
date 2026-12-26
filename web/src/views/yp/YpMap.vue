<script setup lang="ts">
// The list's map on a computer (docs/YELLOW_PAGES_DESIGN.md 效果图 02, §22.8):
// it follows the list, each entry its number on the line beside it. A shop
// is a pin at its address; one who goes to people only the round they go,
// about where they start, never their door (§15); one online is not on it.
// Pins crowding at this zoom merge into one with a number, tapped to look
// closer; a pin tapped lights its line, a line pointed at lights its pin.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { LatLng, Pt } from '../../geo'
import { ypTone, type YpCard } from '../../yp'
import { cluster } from '../addresses/heat'
import MapCanvas from '../MapCanvas.vue'

const props = defineProps<{ mapsKey: string; list: YpCard[]; center?: LatLng | null; hot?: string }>()
const emit = defineEmits<{ pick: [code: string] }>()

const DEFAULT_CENTER: LatLng = [14.5547, 121.0244]
const map = ref<InstanceType<typeof MapCanvas>>()

// each entry on the map, with its number in the list
const pinned = computed(() => props.list.map((e, i) => ({ e, n: i + 1 })).filter(x => x.e.pin))
const points = computed(() => pinned.value.filter(x => !x.e.pin!.area_m))
const areas = computed(() => pinned.value.filter(x => x.e.pin!.area_m))
// what the map takes in: the shops, and the middle of each round
const all = computed<LatLng[]>(() => pinned.value.map(x => [x.e.pin!.lat, x.e.pin!.lng] as LatLng))
const initial = computed(() => ({ center: all.value[0] ?? props.center ?? DEFAULT_CENTER, zoom: 13 }))

function fitAll() {
  if (all.value.length > 1) map.value?.fit(all.value, 15)
  else if (all.value.length === 1) map.value?.setView({ center: all.value[0], zoom: 14 })
  else if (props.center) map.value?.setView({ center: props.center, zoom: 12 })
}
watch(() => props.list.map(e => e.code).join(','), () => fitAll())

type Dot = { x: number; y: number; n: number; e: YpCard; no: number }
function dots(px: (l: LatLng) => Pt) {
  const ds: Dot[] = points.value.map(x => { const q = px([x.e.pin!.lat, x.e.pin!.lng]); return { x: q.x, y: q.y, n: 1, e: x.e, no: x.n } })
  return cluster(ds, (map.value?.view.zoom ?? 0) >= 18 ? 1 : 34)
}
// a round's radius in pixels; never so small it cannot be tapped, and one
// wider than the map only tints it lightly
const areaR = (e: YpCard) => Math.max(14, (e.pin!.area_m ?? 0) / (map.value?.mpp() ?? 1))
const lit = (codes: string[]) => !!props.hot && codes.includes(props.hot)
function tapped(ds: Dot[]) {
  if (ds.length === 1) { emit('pick', ds[0].e.code); return }
  map.value?.fit(ds.map(d => [d.e.pin!.lat, d.e.pin!.lng] as LatLng), 18)
}

defineExpose({ fitAll })
</script>

<template>
  <div class="ypm">
    <MapCanvas ref="map" :maps-key="mapsKey" :initial="initial" class="ypm-canvas" data-testid="yp-map" @ready="fitAll">
      <template #default="{ px }">
        <g v-for="x in areas" :key="'a' + x.e.code" class="hit" data-testid="yp-map-area" :data-code="x.e.code" @click.stop="emit('pick', x.e.code)">
          <circle :cx="px([x.e.pin!.lat, x.e.pin!.lng]).x" :cy="px([x.e.pin!.lat, x.e.pin!.lng]).y" :r="areaR(x.e)"
            :fill="ypTone(x.e.category)" :fill-opacity="lit([x.e.code]) ? 0.3 : areaR(x.e) > 300 ? 0.06 : 0.14" :stroke="ypTone(x.e.category)"
            :stroke-width="lit([x.e.code]) ? 3 : 1.5" stroke-dasharray="5 4" />
          <g :transform="`translate(${px([x.e.pin!.lat, x.e.pin!.lng]).x} ${px([x.e.pin!.lat, x.e.pin!.lng]).y})`">
            <rect x="-13" y="-11" width="26" height="22" rx="11" fill="#fffaf2" :stroke="ypTone(x.e.category)" stroke-width="1.5" />
            <text y="4.5" text-anchor="middle" font-size="12" font-weight="700" :fill="ypTone(x.e.category)">{{ x.n }}</text>
          </g>
        </g>
        <g v-for="(c, i) in dots(px)" :key="'p' + i" class="hit" data-testid="yp-map-pin" :data-count="c.items.length"
          :data-code="c.items.length === 1 ? c.items[0].e.code : ''"
          :transform="`translate(${c.x} ${c.y}) scale(${lit(c.items.map(d => d.e.code)) ? 1.25 : 1})`" @click.stop="tapped(c.items)">
          <template v-if="c.items.length === 1">
            <path d="M0 0C-4 -10 -13 -14 -13 -25A13 13 0 1 1 13 -25C13 -14 4 -10 0 0Z" :fill="lit([c.items[0].e.code]) ? 'var(--red, #9b1c1c)' : ypTone(c.items[0].e.category)" stroke="#fff" stroke-width="2" />
            <text y="-20.5" text-anchor="middle" font-size="12" font-weight="700" fill="#fff">{{ c.items[0].no }}</text>
          </template>
          <template v-else>
            <circle r="15" fill="#9b1c1c" fill-opacity="0.9" stroke="#fff" stroke-width="3" />
            <text y="4.5" text-anchor="middle" font-size="12" font-weight="700" fill="#fff">{{ c.items.length }}</text>
          </template>
        </g>
      </template>
      <template #ui>
        <div class="mapc-float ypm-note">🗺 {{ t('yp.map_follows') }}</div>
        <div v-if="areas.length" class="mapc-float ypm-area" data-testid="yp-map-area-note">{{ t('yp.map_area') }}</div>
        <div v-if="!pinned.length" class="mapc-float ypm-none" data-testid="yp-map-none">{{ t('yp.map_none') }}</div>
      </template>
    </MapCanvas>
  </div>
</template>

<style scoped>
.ypm { position: relative; height: 100%; min-height: 360px; border-radius: 14px; overflow: hidden; box-shadow: 0 2px 10px rgba(90, 40, 15, .08); }
.ypm-canvas { position: absolute; inset: 0; }
.hit { cursor: pointer; }
.ypm-note { top: 10px; inset-inline-start: 10px; padding: 5px 10px; font-size: 12.5px; color: #4a3a2e; background: rgba(255, 250, 242, .95); }
.ypm-area { bottom: 10px; inset-inline-start: 10px; max-width: calc(100% - 20px); padding: 5px 10px; font-size: 12px; color: #6f5a4b; background: rgba(255, 250, 242, .95); }
.ypm-none { top: 50%; left: 50%; transform: translate(-50%, -50%); padding: 10px 16px; font-size: 13.5px; color: var(--muted); }
</style>
