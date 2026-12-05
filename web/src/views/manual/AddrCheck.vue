<script setup lang="ts">
// The check card under the address at the order desk
// (docs/MANUAL_ADDRESS_DESIGN.md §9): a small map with the store and the pin,
// how far it is, which area and fee, and who put the pin there, so a pin in
// the wrong place (or the wrong town) is seen before the order is placed.
import { computed } from 'vue'
import { t } from '../../i18n'
import { fmtDist, plane, type LatLng } from '../../geo'
import { pinTag } from '../../manualAddress'
import './strings'

const props = defineProps<{
  at: LatLng; shop: LatLng | null; mapKey: string
  // the place's name (when the address is one), and the street under it
  placeName: string; title: string; street: string
  fromShop: number | null; zoneName: string; fee: string
  // out: outside every area (the fee is set by hand); far: probably the wrong town
  out: boolean; far: boolean
  pin: string; view: string
  // unsure: "位置待确认" ticked or not (§10); null where it is not offered (a confirmed pin)
  unsure?: boolean | null
}>()
const emit = defineEmits<{ move: []; unsure: [v: boolean] }>()

const W = 128, H = 96
// Google's static map with both on it when there is a key; a sketch otherwise.
const staticMap = computed(() => {
  if (!props.mapKey || props.mapKey === 'stub') return ''
  const p = `${props.at[0].toFixed(6)},${props.at[1].toFixed(6)}`
  const s = props.shop ? `&markers=size:small%7Ccolor:0xd9480f%7C${props.shop[0].toFixed(6)},${props.shop[1].toFixed(6)}` : '&zoom=16'
  return `https://maps.googleapis.com/maps/api/staticmap?size=${W}x${H}&scale=2${s}&markers=color:0x8f251b%7C${p}&key=${encodeURIComponent(props.mapKey)}`
})
// The sketch keeps the pin's head (27 px above its tip) and the store's dot inside.
const sketch = computed(() => {
  if (!props.shop) return { s: null, p: { x: W / 2, y: H / 2 + 12 } }
  const d = plane(props.shop).to(props.at)
  const k = Math.min((W - 24) / Math.max(Math.abs(d.x), 1), (H - 36) / Math.max(Math.abs(d.y), 1), 1)
  const vx = d.x * k, vy = -d.y * k
  // the middle of the two, in the band where both fit: a pin above the store needs room on top
  const my = vy < 0 ? (30 + H - 6) / 2 : (6 + H - 6) / 2 + 6
  return { s: { x: W / 2 - vx / 2, y: my - vy / 2 }, p: { x: W / 2 + vx / 2, y: my + vy / 2 } }
})
const tag = computed(() => pinTag(props.pin) ?? (['mine', 'book', 'store'].includes(props.pin) ? { key: 'mad.pin.used', tone: 'ok' as const } : null))
</script>

<template>
  <div class="ac" :class="{ warn: tag?.tone === 'warn' || far || out }" data-testid="mo-check" :data-pin="pin">
    <div class="ac-map">
      <img v-if="staticMap" :src="staticMap" alt="" :width="W" :height="H" />
      <svg v-else :viewBox="`0 0 ${W} ${H}`" :width="W" :height="H" aria-hidden="true">
        <rect :width="W" :height="H" fill="#eee6d8" />
        <path d="M0 30H128M0 66H128M40 0V96M88 0V96" stroke="#fff" stroke-width="5" />
        <line v-if="sketch.s" :x1="sketch.s.x" :y1="sketch.s.y" :x2="sketch.p.x" :y2="sketch.p.y" stroke="#8f251b" stroke-width="1.5" stroke-dasharray="4 3" />
        <circle v-if="sketch.s" :cx="sketch.s.x" :cy="sketch.s.y" r="5" fill="#d9480f" stroke="#fff" stroke-width="2" />
        <g :transform="`translate(${sketch.p.x} ${sketch.p.y})`">
          <path d="M0 0C-3 -8 -9 -11 -9 -18A9 9 0 1 1 9 -18C9 -11 3 -8 0 0Z" :fill="tag?.tone === 'warn' ? '#b7791f' : '#8f251b'" stroke="#fff" stroke-width="1.5" />
          <circle cy="-18" r="3.2" fill="#fff" />
        </g>
      </svg>
    </div>
    <div class="ac-txt">
      <div v-if="placeName" class="t1" data-testid="mo-place-name"><b>{{ placeName }}</b><span v-if="street" class="t2">{{ street }}</span></div>
      <template v-else><b class="t1">{{ title }}</b><span v-if="street" class="t2">{{ street }}</span></template>
      <span class="t3" data-testid="mo-check-meta"><template v-if="fromShop != null">{{ t('mad.from_store', { d: fmtDist(fromShop) }) }}</template>
        <template v-if="zoneName"> · <b>{{ zoneName }}</b></template><template v-if="fee"> · {{ t('vo.delivery_fee') }} <b>{{ fee }}</b></template></span>
      <span v-if="out" class="t3 bad" data-testid="mo-check-out">{{ t('mad.out_fee') }}</span>
      <span v-if="far && fromShop != null" class="t3 bad" data-testid="mo-check-far">⚠ {{ t('mad.far', { d: fmtDist(fromShop) }) }}</span>
    </div>
    <div class="ac-acts">
      <span v-if="tag" class="tag" :class="tag.tone" data-testid="mo-check-tag">{{ tag.tone === 'ok' ? '✓' : '⚠' }} {{ t(tag.key) }}</span>
      <span class="grow"></span>
      <a class="btn small" :href="view" target="_blank" rel="noopener" data-testid="mo-check-view">{{ t('vo.view_short') }}</a>
      <button type="button" class="btn small" data-testid="mo-check-move" @click="emit('move')">{{ t('mad.move') }}</button>
    </div>
    <label v-if="unsure != null" class="ac-unsure" data-testid="mo-unsure">
      <input type="checkbox" :checked="unsure" @change="emit('unsure', ($event.target as HTMLInputElement).checked)" />
      <b>{{ t('mad.unsure') }}</b><span class="muted">{{ t('mad.unsure_hint') }}</span>
    </label>
  </div>
</template>

<style scoped>
.ac { display: grid; grid-template-columns: 128px minmax(0, 1fr); gap: 8px 12px; border: 1px solid #b9dcc6; background: #f3fbf6; border-radius: 10px; padding: 8px; }
.ac.warn { border-color: #ecc96b; background: #fff8e6; }
.ac-map { width: 128px; height: 96px; border-radius: 8px; overflow: hidden; background: #eee6d8; }
.ac-map img, .ac-map svg { display: block; }
.ac-txt { display: flex; flex-direction: column; gap: 2px; min-width: 0; justify-content: center; }
.t1 { font-size: 14px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; display: flex; flex-direction: column; }
.t1 b { overflow: hidden; text-overflow: ellipsis; }
.t2 { font-size: 12px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 400; }
.t3 { font-size: 12.5px; color: #4a3a2e; }
.t3.bad { color: #b42318; font-weight: 600; }
.ac-acts { grid-column: 1 / -1; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.ac-acts .tag { font-size: 12px; font-weight: 700; padding: 2px 8px; border-radius: 999px; }
.ac-acts .tag.ok { background: #dff3e7; color: #18794e; }
.ac-acts .tag.warn { background: #fdecc8; color: #8a5a00; }
.ac-acts .btn { text-decoration: none; }
.ac-unsure { grid-column: 1 / -1; display: flex; align-items: center; gap: 6px; font-size: 13px; cursor: pointer; }
.ac-unsure input { accent-color: #b7791f; width: 16px; height: 16px; margin: 0; }
.ac-unsure b { color: #7a4a00; }
</style>
