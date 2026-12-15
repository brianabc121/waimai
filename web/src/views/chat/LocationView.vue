<script setup lang="ts">
// A location opened full screen (docs/CARD_MESSAGE_DESIGN.md §9.4): the red
// pin where it was sent from, my own position in blue, the order's address,
// and for the customer the rider where they are now. Underneath, how far it
// is on foot and the links that take you there.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { mapsKey, metresBetween } from '../../maps'
import {
  appleLink, distanceWords, inexactM, locWords, navLink, onApple, walkMinutes, watchMe, type ChatLoc,
} from '../../locations'
import type { LatLng, View } from '../../geo'
import type { Tracking } from '../../types'
import MapCanvas from '../MapCanvas.vue'

const props = defineProps<{
  loc: ChatLoc; title: string; when?: string
  dest?: ChatLoc | null
  // the customer walks to it, the rider rides
  mode: 'walking' | 'driving'
  // the order's page token: the customer also sees the rider now
  track?: string
}>()
const emit = defineEmits<{ close: [] }>()

const key = ref('')
const map = ref<InstanceType<typeof MapCanvas>>()
const point = computed<LatLng>(() => [props.loc.lat, props.loc.lng])
const initial: View = { center: [props.loc.lat, props.loc.lng], zoom: 16 }
const me = ref<{ at: LatLng; acc: number } | null>(null), lost = ref(false)
const ready = ref(false), fitted = ref(false), copied = ref(false)
const rider = ref<LatLng | null>(null)
// gone: closed while the map's key was being read, nothing is started after
// (review 5b80f72 F10a-8)
let stop = () => undefined as void, timer = 0, gone = false

onMounted(async () => {
  key.value = await mapsKey()
  if (gone) return
  stop = watchMe((at, acc) => { me.value = { at, acc }; lost.value = false }, () => { if (!me.value) lost.value = true })
  if (props.track) { void follow(); timer = window.setInterval(follow, 15000) }
})
onBeforeUnmount(() => { gone = true; stop(); clearInterval(timer) })

// the rider now, from the order's own tracking (asked every 15 seconds, as on the order page)
async function follow() {
  try {
    const tr = await get<Tracking>(`/customer/orders/${props.track}/tracking`)
    rider.value = tr.active && tr.lat != null && tr.lng != null ? [tr.lat, tr.lng] : null
  } catch { /* keep the last one */ }
}

// opened, the map shows the pin and me together
function fit() {
  if (!ready.value) return
  if (me.value) { map.value?.fit([point.value, me.value.at], 17); fitted.value = true }
  else map.value?.setView({ center: point.value, zoom: 16 })
}
watch([ready, () => !!me.value], () => { if (!fitted.value) fit() })
function backToMe() { if (me.value) map.value?.setView({ center: me.value.at, zoom: Math.max(16, map.value.view.zoom) }) }

const away = computed(() => me.value ? metresBetween(me.value.at, point.value) : null)
const ring = (acc: number) => { const m = map.value?.mpp() ?? 0; return m > 0 ? Math.min(400, acc / m) : 0 }
const words = computed(() => locWords(props.loc) || `${props.loc.lat.toFixed(6)}, ${props.loc.lng.toFixed(6)}`)
async function copy() {
  try { await navigator.clipboard.writeText(words.value); copied.value = true; window.setTimeout(() => (copied.value = false), 1500) } catch { /* not allowed here */ }
}
</script>

<template>
  <div class="lcview" data-testid="loc-view">
    <MapCanvas v-if="key" ref="map" class="lv-map" :maps-key="key" :initial="initial" data-testid="loc-view-map" @ready="ready = true">
      <template #default="{ px }">
        <g v-if="dest" :transform="`translate(${px([dest.lat, dest.lng]).x} ${px([dest.lat, dest.lng]).y})`" data-testid="loc-house">
          <circle r="14" fill="#fff" stroke="#8a5a00" stroke-width="2.5" />
          <path d="M-7 1 0 -6 7 1M-5 -1v7h10v-7" fill="none" stroke="#8a5a00" stroke-width="2" stroke-linejoin="round" />
        </g>
        <g v-if="me" :transform="`translate(${px(me.at).x} ${px(me.at).y})`" data-testid="loc-me-dot">
          <circle :r="ring(me.acc)" fill="#1d6fe0" fill-opacity="0.12" stroke="#1d6fe0" stroke-opacity="0.3" />
          <circle r="8" fill="#1d6fe0" stroke="#fff" stroke-width="3" />
        </g>
        <g v-if="rider" :transform="`translate(${px(rider).x} ${px(rider).y})`" data-testid="loc-rider">
          <circle r="15" fill="#d9480f" stroke="#fff" stroke-width="2.5" /><text y="5" text-anchor="middle" font-size="13" font-weight="700" fill="#fff">{{ t('ic.rider') }}</text>
        </g>
        <g :transform="`translate(${px(point).x} ${px(point).y})`" data-testid="loc-pin">
          <ellipse cx="0" cy="1" rx="9" ry="3" fill="#000" opacity="0.25" />
          <path d="M0 0C-4 -12 -15 -17 -15 -26A15 15 0 1 1 15 -26C15 -17 4 -12 0 0Z" fill="#d9480f" stroke="#fff" stroke-width="2" /><circle cy="-26" r="5" fill="#fff" />
          <text v-if="loc.note" y="-50" text-anchor="middle" font-size="13" font-weight="600" fill="#1f2328" stroke="#fff" stroke-width="4" paint-order="stroke">{{ loc.note }}</text>
        </g>
      </template>
      <template #ui>
        <button type="button" class="mapc-float lv-close" :aria-label="t('back')" data-testid="loc-view-close" @click="emit('close')"><span class="rtl-flip">‹</span></button>
      </template>
    </MapCanvas>
    <div v-else class="lv-map muted" style="display:grid;place-items:center">{{ t('loading') }}</div>

    <div class="lv-card">
      <button v-if="!key" type="button" class="lc-x" :aria-label="t('back')" @click="emit('close')"><span class="rtl-flip">‹</span></button>
      <b class="lv-name" data-testid="loc-view-name">{{ title }}</b>
      <div v-if="loc.addr" class="lv-addr">{{ loc.addr }}</div>
      <div v-if="loc.note" class="lv-note">“{{ loc.note }}”</div>
      <div v-if="(loc.acc ?? 0) > inexactM" class="lv-warn">{{ t('lc.inexact', { n: loc.acc ?? 0 }) }}</div>
      <div v-if="when" class="lv-when">{{ when }}</div>
      <div v-if="away != null" class="lv-away" data-testid="loc-away">{{ t('lc.away', { d: distanceWords(away), n: walkMinutes(away) }) }}</div>
      <div v-else-if="lost" class="lv-hint" data-testid="loc-turn-on">{{ t('lc.turn_on') }}</div>
      <div v-if="rider" class="lv-hint">● {{ t('lc.rider_now') }}</div>
      <div class="lv-btns">
        <a class="btn primary" :href="navLink(loc, mode)" target="_blank" rel="noopener" data-testid="loc-nav">{{ t('lc.nav') }}</a>
        <a v-if="onApple()" class="btn" :href="appleLink(loc, mode)" target="_blank" rel="noopener">{{ t('lc.apple') }}</a>
        <button v-if="me" type="button" class="btn" data-testid="loc-back-me" @click="backToMe">{{ t('lc.back_me') }}</button>
        <button type="button" class="btn" data-testid="loc-copy" @click="copy">{{ copied ? t('lc.copied') : t('lc.copy') }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.lcview { position: fixed; inset: 0; z-index: 60; display: flex; flex-direction: column; background: #fff; max-width: 560px; margin: 0 auto; box-shadow: 0 0 0 100vmax rgba(0, 0, 0, .45); }
.lv-map { flex: 1; min-height: 240px; position: relative; }
.lv-close { inset-inline-start: 12px; top: 12px; width: 40px; height: 40px; border-radius: 50%; border: 0; cursor: pointer; font-size: 26px; line-height: 1; color: var(--ink); }
.lv-card { flex: none; display: flex; flex-direction: column; gap: 4px; padding: 14px 16px calc(14px + env(safe-area-inset-bottom)); border-top: 1px solid var(--line); box-shadow: 0 -4px 16px rgba(0, 0, 0, .06); }
.lv-name { font-size: 17px; }
.lv-addr, .lv-when { font-size: 13.5px; color: var(--muted); }
.lv-note { font-size: 14.5px; }
.lv-warn { font-size: 13px; color: #b54708; }
.lv-away { font-size: 15px; font-weight: 600; margin-top: 4px; }
.lv-hint { font-size: 13px; color: var(--muted); margin-top: 4px; }
.lv-btns { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 10px; }
.lv-btns .btn { flex: 1 1 auto; min-width: 96px; justify-content: center; text-align: center; }
</style>
