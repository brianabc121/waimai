<script setup lang="ts">
// The helper as a page first gets it (docs/HELPER_DESIGN.md §5, 18.1): only
// the floating button. The rest (the panel and its search, the catalog, 带我去,
// the close question) is HelperRoot, loaded the first time it is needed: a
// finger or the mouse on the button, Ctrl/⌘ K, anything that opens the
// panel or the close question (the back office's 搜功能 box, 我的 → 帮助, the
// workbench's "?"), or a stop on the page: the hippo's tips (§12) are
// HelperRoot's, so it comes once the person has done nothing for 10 seconds,
// before a stop is long enough for a tip (ZS39: 20 seconds and more), and
// goes on counting the same stop (helper.ts stir); in the back office also
// at the first menu group or tab pressed (找什么, ZS29). From then on HelperRoot
// draws the button, in the same place.
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch, type Component } from 'vue'
import { useRoute } from 'vue-router'
import { extend, t } from '../i18n'
import { calls } from '../riderCall'
import { covered, free, lift } from '../dock'
import { helper, hidden, isDesk, look, lookOf, openPanel, platformOn, setSide, sideOf, stir } from './helper'
import { STILL } from './hippoArt'

// the button's name is here, not in helpStrings.ts: the rest of the texts come with HelperRoot
extend({ 'fh.name': ['功能助手', 'Feature helper'] })

const props = defineProps<{ on: Record<string, boolean>; look?: string }>()
watch(() => [props.on, props.look] as const, ([o, l]) => { helper.on = o; helper.look = l ?? '' }, { immediate: true })
const route = useRoute()
watch(() => route.path, p => { setSide(sideOf(p)); stir.looks = [] }, { immediate: true })
watch(() => route.fullPath, () => { stir.page = stir.act = Date.now() })

const Root = shallowRef<Component | null>(null)
let loading = false
// come: HelperRoot is here. held: a finger is on the button: it is not taken
// away from under it, or the press would open nothing (review bea0966 F31-8).
let come: Component | null = null, held = false
function put() { if (come && !held) Root.value = come }
function load() {
  if (loading) return
  loading = true
  void import('./rootLoad').then(m => m.loadRoot()).then(m => { come = m.default; put() },
    // the button back, for another try (F31-7)
    () => { loading = false; helper.panel = false; helper.asking = false })
}
function hold() { held = true; load() }
// the click comes right after the finger is up
function letGo() { if (held) setTimeout(() => { held = false; put() }, 50) }
watch(() => helper.panel || helper.asking, v => { if (v) load() })

// the button, where HelperRoot will put it
const root = ref<HTMLElement | null>(null)
const near = reactive({ covered: false, lift: 0, up: 0, rtl: false, narrow: false })
const at = computed(() => helper.prefs.side || (near.rtl ? 'left' : 'right'))
function looked() {
  if (document.visibilityState !== 'visible') return
  near.rtl = document.documentElement.dir === 'rtl'
  near.narrow = window.innerWidth < 720
  near.covered = covered(root.value)
  // a stop: HelperRoot, for the tips (only with the button out and the tab in front;
  // the platform's back office has no tips)
  const now = Date.now()
  if (show.value && helper.side !== 'admin' && document.hasFocus() && now - stir.act >= STOP && now - stir.page >= 5000) load()
  if (near.covered) return
  const x = at.value === 'left' ? 42 : window.innerWidth - 42
  near.lift = lift(x, root.value)
  const b = base()
  near.up = free(x, b, 52, root.value) - b
}
const base = () => Math.round(Math.max(helper.prefs.y !== null ? helper.prefs.y * window.innerHeight : 16, near.lift ? near.lift + 12 : 16))
const show = computed(() => !Root.value && !!helper.side && platformOn() && helper.known && !hidden() && !isDesk(route.path) &&
  !(calls.call && !calls.small) && !near.covered && !helper.panel)
const style = computed(() => ({ [at.value]: '16px', bottom: `calc(${base() + near.up}px + env(safe-area-inset-bottom))` }))
// on a phone it slips half behind the edge after 4 seconds (ZS6), as HelperRoot's does
const half = ref(false)
const halfTimer = window.setTimeout(() => { half.value = near.narrow }, 4000)
watch(() => helper.tuck, v => { if (v) half.value = window.innerWidth < 720 }, { immediate: true })

// what the person does on the page ends a stop, as in HelperRoot (tips.ts acted)
const STOP = 10_000
const ACTS = ['pointerdown', 'keydown', 'wheel', 'touchmove', 'input', 'pointermove'] as const
function stirred(e: Event) {
  if (e.type === 'pointermove' && (e as PointerEvent).pointerType !== 'mouse') return
  stir.act = Date.now()
  // 找什么 (ZS29, the back office): the first menu group or tab pressed loads HelperRoot, which counts on
  if (e.type !== 'pointerdown' || helper.side === 'customer' || helper.side === 'admin' || Root.value) return
  const k = lookOf(e.target as Element | null)
  if (k) { stir.looks.push({ k, at: stir.act }); load() } else if (k === null) stir.looks = []
}

function key(e: KeyboardEvent) {
  if (!Root.value && (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k' && helper.side && platformOn()) {
    e.preventDefault()
    openPanel()
  }
}
let poll = 0
onMounted(() => {
  poll = window.setInterval(looked, 500)
  looked()
  window.addEventListener('keydown', key)
  window.addEventListener('pointerup', letGo)
  window.addEventListener('pointercancel', letGo)
  for (const a of ACTS) window.addEventListener(a, stirred, { capture: true, passive: true })
})
onBeforeUnmount(() => {
  if (!Root.value) setSide('')
  clearInterval(poll); clearTimeout(halfTimer)
  window.removeEventListener('keydown', key)
  window.removeEventListener('pointerup', letGo)
  window.removeEventListener('pointercancel', letGo)
  for (const a of ACTS) window.removeEventListener(a, stirred, { capture: true })
})
</script>

<template>
  <component :is="Root" v-if="Root" />
  <div v-else-if="helper.side" ref="root" class="fh-root no-print">
    <button v-if="show" type="button" class="fh-fab" :class="[at, { pet: look() === 'pet', half, tuck: helper.tuck }]" :style="style"
      :aria-label="t('fh.name')" data-testid="helper-fab" @pointerenter="load" @pointerdown="hold" @focus="load" @click="openPanel()">
      <svg v-if="look() === 'pet'" viewBox="0 0 64 64" class="hippo" aria-hidden="true" focusable="false" v-html="STILL" />
      <svg v-else viewBox="0 0 24 24" class="fh-icon" fill="none" stroke="#fff" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M12 3.6c4.7 0 8.5 3.3 8.5 7.4s-3.8 7.4-8.5 7.4c-1 0-1.9-.13-2.8-.37L5 19.9l1.05-3.55C4.5 15 3.5 13.1 3.5 11c0-4.1 3.8-7.4 8.5-7.4z" />
        <path d="M9.9 9.2a2.15 2.15 0 1 1 3.1 1.95c-.62.33-1 .76-1 1.45" /><path d="M12 14.9h.01" stroke-width="2.4" />
      </svg>
      <span v-if="!near.narrow" class="fh-x" role="presentation" data-testid="helper-fab-x" @click.stop="helper.asking = true">×</span>
    </button>
  </div>
</template>

<style scoped>
/* as HelperRoot's button */
.fh-fab { position: fixed; z-index: 90; width: 52px; height: 52px; border-radius: 50%; padding: 0; background: #a02c20; border: 2.5px solid #f0c25e;
  box-shadow: 0 6px 18px #5a1d1055; display: grid; place-items: center; cursor: pointer; touch-action: none; transition: transform .25s, opacity .25s; }
.fh-fab .fh-icon { width: 27px; height: 27px; }
.fh-fab.pet .hippo { width: 50px; height: 50px; overflow: visible; display: block; }
.fh-fab.half.right { transform: translateX(60%); opacity: .7; }
.fh-fab.half.left { transform: translateX(-60%); opacity: .7; }
/* clear of the buttons at the end of a service's card (FD10) */
.fh-fab.half.tuck.right { transform: translateX(94%); } .fh-fab.half.tuck.left { transform: translateX(-94%); }
.fh-x { position: absolute; top: -7px; inset-inline-start: -7px; width: 20px; height: 20px; border-radius: 50%; background: #fff; color: #6b4a3a; font-size: 14px; line-height: 20px;
  box-shadow: 0 1px 4px rgba(0, 0, 0, .25); opacity: 0; transition: opacity .15s; }
.fh-fab:hover .fh-x { opacity: 1; }
</style>
