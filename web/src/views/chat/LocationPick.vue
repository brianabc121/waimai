<script setup lang="ts">
// Sending a location (docs/CARD_MESSAGE_DESIGN.md §9.2): a map with a pin in
// the middle; under it "my location" from the phone, then the places around
// the pin. Moving the map moves the pin; picking a place takes the map there.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { mapsKey, metresBetween, type Place } from '../../maps'
import { myPosition, tell, told, type ChatLoc } from '../../locations'
import type { LatLng, View } from '../../geo'
import MapCanvas from '../MapCanvas.vue'

const props = defineProps<{
  // where to start when the phone does not say: the order's address, the store
  start?: LatLng | null
  // privacy: what the customer is told the first time (a key of lc.*); '' tells nothing
  privacy?: string
  busy?: boolean; error?: string
}>()
const emit = defineEmits<{ send: [l: ChatLoc]; close: [] }>()

const key = ref<string | null>(null)
const map = ref<InstanceType<typeof MapCanvas>>()
const initial = ref<View>({ center: props.start ?? [14.5547, 121.0244], zoom: 17 })
const me = ref<{ at: LatLng; acc: number } | null>(null)
const locating = ref(false), denied = ref(false)
const asking = ref(!!props.privacy && !told())
const note = ref('')

// what the list offers: my position, the pin itself, the places around it
interface Row { kind: 'me' | 'pin' | 'place'; label: string; detail?: string; at: LatLng; distance_m?: number }
// looking: for what is around the pin; finding: for what was typed. One flag
// each: an answer to the one must not leave the other "looking" (below)
const rows = ref<Row[]>([]), chosen = ref<Row | null>(null), looking = ref(false), finding = ref(false)
const q = ref(''), typing = ref(false), found = ref<Place[]>([])
// seq for the places around the pin, typeSeq for the search: one does not
// throw away the other's answer (review 5b80f72 F10a-14)
let settle = 0, typeTimer = 0, seq = 0, typeSeq = 0

onMounted(async () => {
  key.value = await mapsKey()
  if (!asking.value) void locate()
})
onBeforeUnmount(() => { clearTimeout(settle); clearTimeout(typeTimer) })

function understood() { tell(); asking.value = false; void locate() }
async function locate() {
  locating.value = true
  try {
    me.value = await myPosition(); denied.value = false
    // before the map is there, it opens at my position
    if (map.value?.adapter) map.value.setView({ center: me.value.at, zoom: 17 })
    else initial.value = { center: me.value.at, zoom: 17 }
  } catch { denied.value = true }
  locating.value = false
  if (map.value?.adapter) moved(true)
}
function mapReady() {
  if (me.value) map.value?.setView({ center: me.value.at, zoom: 17 })
  moved(true)
}

const near = (a: LatLng, b: LatLng) => metresBetween(a, b) < 3
function moved(force = false) {
  const c = map.value?.view.center
  if (!c) return
  clearTimeout(settle)
  settle = window.setTimeout(() => void around([c[0], c[1]], force), 450)
}
watch(() => map.value?.view, () => moved())

async function around(at: LatLng, force: boolean) {
  const n = ++seq
  looking.value = true
  const places = await (map.value?.nearby(at) ?? Promise.resolve([] as Place[])).catch(() => [] as Place[])
  if (n !== seq) return
  looking.value = false
  const street = places.find(p => p.distance_m === 0)
  const out: Row[] = []
  if (me.value) out.push({ kind: 'me', label: t('lc.me'), detail: t('lc.acc', { n: me.value.acc }), at: me.value.at })
  out.push({ kind: 'pin', label: t('lc.pin'), detail: street?.label ?? `${at[0].toFixed(5)}, ${at[1].toFixed(5)}`, at })
  for (const p of places) if (p.at && p.distance_m !== 0) out.push({ kind: 'place', label: p.label, detail: p.detail, at: p.at, distance_m: p.distance_m })
  const was = chosen.value
  rows.value = out
  // the map was taken to a place: it stays chosen; at my position, "my location"
  const keep = !force && was?.kind === 'place' ? out.find(r => r.kind === 'place' && r.label === was.label) : undefined
  chosen.value = keep ?? (me.value && near(me.value.at, at) ? out[0] : out.find(r => r.kind === 'pin')!)
}
function pick(r: Row) {
  chosen.value = r
  map.value?.setView({ center: r.at, zoom: Math.max(17, map.value.view.zoom) })
}

function onType() {
  clearTimeout(typeTimer)
  const text = q.value.trim()
  typing.value = text.length >= 2
  // (the search on its way is dropped, and with it its "looking": that line
  // stayed under the map until the map was moved; review 21f1e0c F10a-6)
  if (!typing.value) { typeSeq++; finding.value = false; found.value = []; return }
  typeTimer = window.setTimeout(async () => {
    const n = ++typeSeq
    finding.value = true
    const list = await (map.value?.suggest(text) ?? Promise.resolve([] as Place[])).catch(() => [] as Place[])
    if (n !== typeSeq) return
    finding.value = false; found.value = list
  }, 300)
}
async function choose(p: Place) {
  const at = p.at ?? await p.locate?.() ?? null
  if (!at) return
  clearTimeout(typeTimer); typeSeq++
  typing.value = false; finding.value = false; q.value = ''; found.value = []
  chosen.value = { kind: 'place', label: p.label, detail: p.detail, at }
  map.value?.setView({ center: at, zoom: Math.max(17, map.value.view.zoom) })
}

const ready = computed(() => !!chosen.value && !typing.value && !props.busy)
function send() {
  const c = chosen.value
  if (!c || !ready.value) return
  const words = (s?: string) => (s ?? '').trim()
  const l: ChatLoc = { lat: c.at[0], lng: c.at[1], note: note.value.trim() }
  if (c.kind === 'me') { l.acc = me.value?.acc ?? 0; l.addr = words(rows.value.find(r => r.kind === 'pin' && near(r.at, c.at))?.detail) }
  else if (c.kind === 'pin') l.addr = words(c.detail)
  else { l.name = words(c.label); l.addr = words(c.detail) }
  emit('send', l)
}
</script>

<template>
  <div class="lcpick" data-testid="loc-pick">
    <header class="lc-head">
      <button type="button" class="lc-x" :aria-label="t('back')" data-testid="loc-pick-close" @click="emit('close')"><span class="rtl-flip">‹</span></button>
      <b>{{ t('lc.title') }}</b>
      <button type="button" class="btn primary small" :disabled="!ready" data-testid="loc-send" @click="send">{{ t('ch.send') }}</button>
    </header>
    <MapCanvas v-if="key" ref="map" class="lc-map" :maps-key="key" :initial="initial" data-testid="loc-pick-map" @ready="mapReady">
      <template #default="{ px }">
        <g v-if="me" :transform="`translate(${px(me.at).x} ${px(me.at).y})`">
          <circle r="8" fill="#1d6fe0" stroke="#fff" stroke-width="3" />
        </g>
      </template>
      <template #ui>
        <svg class="pinmap-pin" width="34" height="44" viewBox="-17 -40 34 44">
          <ellipse cx="0" cy="1" rx="9" ry="3" fill="#000" opacity="0.25" />
          <path d="M0 0C-4 -12 -15 -17 -15 -26A15 15 0 1 1 15 -26C15 -17 4 -12 0 0Z" fill="#d9480f" stroke="#fff" stroke-width="2" /><circle cy="-26" r="5" fill="#fff" />
        </svg>
        <div class="lc-tip">{{ t('lc.drag') }}</div>
        <button type="button" class="mapc-float lc-me" :title="t('lc.me')" :aria-label="t('lc.me')" data-testid="loc-me" @click="locate">◎</button>
      </template>
    </MapCanvas>
    <div v-else class="lc-map muted" style="display:grid;place-items:center">{{ t('loading') }}</div>

    <div class="lc-body">
      <form class="lc-search" @submit.prevent="found[0] && choose(found[0])">
        <span>🔍</span><input v-model="q" :placeholder="t('lc.search')" data-testid="loc-search" enterkeyhint="search" @input="onType" />
        <button v-if="q" type="button" class="lc-clear" @click="q = ''; onType()">×</button>
      </form>
      <div v-if="error" class="banner bad small" data-testid="loc-error">{{ error }}</div>
      <div v-else-if="locating" class="small muted">{{ t('lc.locating') }}</div>
      <div v-else-if="denied" class="banner warn small" data-testid="loc-denied">{{ t('lc.denied') }}</div>
      <div class="lc-list" data-testid="loc-list">
        <template v-if="typing">
          <div v-if="finding && !found.length" class="muted lc-empty">{{ t('lc.looking') }}</div>
          <div v-else-if="!found.length" class="muted lc-empty">{{ t('lc.none') }}</div>
          <button v-for="(p, i) in found" :key="'f' + i" type="button" class="lc-row" data-testid="loc-found" @click="choose(p)">
            <span class="grow"><span class="n">{{ p.label }}</span><span v-if="p.detail" class="d">{{ p.detail }}</span></span>
          </button>
        </template>
        <template v-else>
          <button v-for="(r, i) in rows" :key="i" type="button" class="lc-row" :class="{ on: chosen === r, me: r.kind === 'me' }" data-testid="loc-row" :data-kind="r.kind" @click="pick(r)">
            <span class="grow">
              <span class="n">{{ r.label }}</span>
              <span v-if="r.detail || r.distance_m" class="d">{{ r.detail }}<template v-if="r.distance_m"><template v-if="r.detail"> · </template>{{ t('lc.m', { n: r.distance_m }) }}</template></span>
            </span>
            <span v-if="chosen === r" class="tick">✓</span>
          </button>
          <div v-if="looking" class="muted lc-empty">{{ t('lc.looking') }}</div>
        </template>
      </div>
      <input v-model="note" class="lc-note" maxlength="100" :placeholder="t('lc.note_ph')" data-testid="loc-note" @keydown.enter.prevent="send" />
    </div>

    <div v-if="asking" class="lc-ask" data-testid="loc-privacy">
      <div class="lc-ask-box">
        <p>{{ t(privacy!) }}</p>
        <button type="button" class="btn primary" data-testid="loc-privacy-ok" @click="understood">{{ t('lc.ok') }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.lcpick { position: fixed; inset: 0; z-index: 60; display: flex; flex-direction: column; background: #fff; max-width: 560px; margin: 0 auto; box-shadow: 0 0 0 100vmax rgba(0, 0, 0, .45); }
.lc-head { display: flex; align-items: center; gap: 8px; padding: 10px 12px; border-bottom: 1px solid var(--line); flex: none; }
.lc-head b { flex: 1; text-align: center; font-size: 17px; }
.lc-head .btn { min-height: 34px; padding: 0 16px; }
.lc-x { border: 0; background: none; font-size: 28px; line-height: 1; width: 34px; cursor: pointer; color: var(--ink); }
.lc-map { height: 42vh; min-height: 220px; flex: none; position: relative; }
.lc-tip { position: absolute; left: 50%; top: 12px; transform: translateX(-50%); background: rgba(31, 35, 40, .88); color: #fff; font-size: 12.5px; padding: 5px 12px; border-radius: 16px; white-space: nowrap; pointer-events: none; z-index: 2; max-width: calc(100% - 24px); overflow: hidden; text-overflow: ellipsis; }
.lc-me { inset-inline-end: 12px; bottom: 30px; width: 40px; height: 40px; border-radius: 50%; border: 0; cursor: pointer; font-size: 18px; color: #1d6fe0; }
.lc-body { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 8px; padding: 10px 12px 12px; }
.lc-search { display: flex; align-items: center; gap: 8px; background: #f1f2f4; border-radius: 22px; height: 42px; padding: 0 14px; flex: none; }
.lc-search:focus-within { background: #fff; outline: 2px solid var(--brand); }
.lc-search input { border: 0; outline: 0 !important; background: none; flex: 1; min-width: 0; padding: 0; font-size: 15px; height: 100%; }
.lc-clear { border: 0; background: none; color: #9aa1ab; font-size: 22px; cursor: pointer; }
.lc-list { flex: 1; min-height: 80px; overflow-y: auto; margin: 0 -12px; }
.lc-empty { padding: 12px 16px; font-size: 14px; }
.lc-row { display: flex; align-items: center; gap: 10px; width: 100%; text-align: start; border: 0; border-top: 1px solid #f0f1f3; background: #fff; padding: 10px 16px; cursor: pointer; font: inherit; color: inherit; }
.lc-row .grow { flex: 1; min-width: 0; display: block; }
.lc-row .n { display: block; font-size: 15px; font-weight: 600; }
.lc-row .d { display: block; font-size: 13px; color: #7b828c; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lc-row.me .n { color: #1d6fe0; }
.lc-row .tick { color: var(--brand); font-size: 18px; font-weight: 700; }
.lc-row.on { background: var(--brand-soft); }
.lc-note { flex: none; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; font: inherit; font-size: 15px; }
.lc-ask { position: absolute; inset: 0; background: rgba(0, 0, 0, .45); display: grid; place-items: center; padding: 24px; z-index: 5; }
.lc-ask-box { background: #fff; border-radius: 14px; padding: 20px; max-width: 340px; display: flex; flex-direction: column; gap: 14px; font-size: 15px; line-height: 1.5; }
.lc-ask-box p { margin: 0; }
</style>
