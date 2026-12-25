<script setup lang="ts">
// The helper on every page that has one (docs/HELPER_DESIGN.md §5–§8): the
// floating button (the hippo, or a plain one), its panel, the close question
// and the line after it, and the ring of 带我去 / 看看在哪. HelperStub loads
// it the first time it is needed; until then the stub draws the button.
import './helpStrings'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { t } from '../i18n'
import { calls } from '../riderCall'
import { covered, free, lift } from '../dock'
import { closeAs, closePanel, helper, hidden, isDesk, look, openPanel, place, platformOn, setSide, sideOf, undoClose, wantCat } from './helper'
import { txt } from './catalog'
import { endWalk, goOn, next, walk } from './walk'
import HelperPanel from './HelperPanel.vue'
import HippoPet from './HippoPet.vue'

const route = useRoute()
watch(() => route.path, p => setSide(sideOf(p)), { immediate: true })
// leaving the page ends a walk that is not going there (ZS17)
watch(() => route.path, (p, old) => { if (walk.entry && old && walk.entry.page !== p && walk.on !== 'step') endWalk() })

const root = ref<HTMLElement | null>(null)
const rtl = ref(document.documentElement.dir === 'rtl')
const at = computed<'left' | 'right'>(() => helper.prefs.side || (rtl.value ? 'left' : 'right'))
const narrow = ref(window.innerWidth < 720)

// what is around it, looked at twice a second while the page is in view
const near = reactive({ covered: false, lift: 0, up: 0, from: 0 })
let poll = 0
function looked() {
  if (document.visibilityState !== 'visible') return
  rtl.value = document.documentElement.dir === 'rtl'
  narrow.value = window.innerWidth < 720
  const x = at.value === 'left' ? 16 + 26 : window.innerWidth - 16 - 26
  near.covered = covered(root.value)
  if (near.covered) return
  near.lift = lift(x, root.value)
  // and above what can be pressed there (dock.ts free), unless it is being dragged
  if (drag.on) return
  near.from = base()
  near.up = free(x, near.from, 52, root.value) - near.from
}

const showButton = computed(() => !!helper.side && platformOn() && helper.known && !hidden() && !isDesk(route.path) &&
  !(calls.call && !calls.small) && !near.covered && !helper.panel)
const base = () => Math.round(Math.max(helper.prefs.y !== null ? helper.prefs.y * window.innerHeight : 16, near.lift ? near.lift + 12 : 16))
// a new place of its own (dragged there) waits for the next look before it climbs
const bottom = computed(() => base() + (base() === near.from ? near.up : 0))

// on a phone it slips half behind the edge after 4 seconds untouched (ZS6)
const half = ref(false)
let halfTimer = 0
function wake() {
  half.value = false
  clearTimeout(halfTimer)
  if (narrow.value) halfTimer = window.setTimeout(() => { if (!drag.on) half.value = true }, 4000)
}

// dragging: up and down, to the other side, or down to the × (ZS3, ZS5)
const drag = reactive({ on: false, moved: false, x: 0, y: 0, sx: 0, sy: 0, over: false })
function down(e: PointerEvent) {
  if (e.button !== 0) return
  drag.on = true; drag.moved = false; drag.sx = e.clientX; drag.sy = e.clientY; drag.x = e.clientX; drag.y = e.clientY
  ;(e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId)
}
const dropAt = () => ({ x: window.innerWidth / 2, y: window.innerHeight - 56 })
function move(e: PointerEvent) {
  if (!drag.on) return
  drag.x = e.clientX; drag.y = e.clientY
  if (!drag.moved && Math.hypot(e.clientX - drag.sx, e.clientY - drag.sy) > 8) drag.moved = true
  const d = dropAt()
  drag.over = drag.moved && Math.hypot(e.clientX - d.x, e.clientY - d.y) < 48
}
function up() {
  if (!drag.on) return
  drag.on = false
  wake()
  if (!drag.moved) { if (walk.entry) { endWalk(); openPanel() } else openPanel(); return }
  if (drag.over) { drag.over = false; helper.asking = true; return }
  const side = drag.x < window.innerWidth / 2 ? 'left' : 'right'
  const y = Math.min(0.85, Math.max(0.02, (window.innerHeight - drag.y - 26) / window.innerHeight))
  place(side, Math.round(y * 1000) / 1000)
}
const dragStyle = computed(() => drag.on && drag.moved ? { left: drag.x - 26 + 'px', top: drag.y - 26 + 'px', right: 'auto', bottom: 'auto' } : null)
const fabStyle = computed(() => dragStyle.value ?? { [at.value]: '16px', bottom: `calc(${bottom.value}px + env(safe-area-inset-bottom))` })

// the hippo's face: blinks now and then, a flag while it shows the way, a smile once found
const blink = ref(false)
let blinkTimer = 0
function blinkSoon() {
  blinkTimer = window.setTimeout(() => {
    if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches) { blink.value = true; setTimeout(() => { blink.value = false }, 200) }
    blinkSoon()
  }, 8000 + Math.random() * 6000)
}
const happy = ref(false)
watch(() => walk.found, v => { if (v) { happy.value = true; setTimeout(() => { happy.value = false }, 3000) } })
const steps = computed(() => walk.entry?.steps?.length ?? 0)
const badge = computed(() => walk.entry && walk.on === 'step' && steps.value ? `${walk.i + 1}/${steps.value}` : '')

// the ring and the line beside it
const pad = 6
const ring = computed(() => walk.box && {
  left: walk.box.left - pad + 'px', top: walk.box.top - pad + 'px', width: walk.box.width + pad * 2 + 'px', height: walk.box.height + pad * 2 + 'px' })
const step = computed(() => walk.on === 'step' ? walk.entry?.steps?.[walk.i] ?? null : null)
const tip = computed(() => {
  const b = walk.box
  if (!b || narrow.value) return {}
  const w = 300, below = b.top + b.height + pad + 12
  // beside the side menu, not over its other items
  if (b.left + b.width < window.innerWidth * 0.3) return { left: b.left + b.width + pad + 14 + 'px', top: Math.max(12, Math.min(b.top - 8, window.innerHeight - 150)) + 'px' }
  const left = Math.min(Math.max(12, b.left), window.innerWidth - w - 12)
  return below + 150 < window.innerHeight ? { left: left + 'px', top: below + 'px' } : { left: left + 'px', bottom: window.innerHeight - b.top + pad + 12 + 'px' }
})
const tipTop = computed(() => !!walk.box && narrow.value && walk.box.top + walk.box.height > window.innerHeight - 220)
const stepText = computed(() => {
  const s = step.value
  if (!s) return ''
  const x = txt(s.text)
  return x.includes('{b}') ? x.replace('{b}', s.label ? `「${t(s.label)}」` : '') : x
})

// the close question and the line after it (ZS3)
const staffSide = computed(() => helper.side === 'merchant' || helper.side === 'hq' || helper.side === 'work')
let toastTimer = 0
function closeTo(state: 'today_off' | 'off') {
  closeAs(state)
  clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { helper.closed = '' }, 6000)
}
watch(() => helper.side, () => { helper.closed = ''; helper.asking = false })

// Ctrl/⌘ K opens it on any page that has it (ZS35), even with the button put
// away; Esc closes the panel and ends a walk
function key(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k' && helper.side && platformOn()) {
    e.preventDefault()
    if (helper.panel) closePanel(); else { endWalk(); openPanel() }
  } else if (e.key === 'Escape') {
    if (helper.asking) helper.asking = false
    else if (helper.panel) closePanel()
    else if (walk.entry) endWalk()
  }
}

onMounted(() => {
  wantCat()
  poll = window.setInterval(looked, 500)
  looked(); wake(); blinkSoon()
  window.addEventListener('keydown', key)
  window.addEventListener('resize', looked)
})
onBeforeUnmount(() => {
  // gone from the page (a side the platform has off): so is its side, or the
  // 搜功能 box of the back office would open the side before (ZS2)
  setSide('')
  clearInterval(poll); clearTimeout(halfTimer); clearTimeout(blinkTimer); clearTimeout(toastTimer)
  window.removeEventListener('keydown', key)
  window.removeEventListener('resize', looked)
})
watch(() => helper.panel, o => { if (!o) wake() })
</script>

<template>
  <div v-if="helper.side" ref="root" class="fh-root no-print">
    <button v-if="showButton" type="button" class="fh-fab" :class="[at, { pet: look() === 'pet', half: half && !drag.on, drag: drag.on && drag.moved }]"
      :style="fabStyle" :aria-label="t('fh.name')" :title="narrow ? undefined : t('fh.name') + ' (Ctrl K)'" data-testid="helper-fab"
      @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="drag.on = false" @keydown.enter.prevent="openPanel()" @keydown.space.prevent="openPanel()">
      <HippoPet v-if="look() === 'pet'" :eyes="happy ? 'happy' : blink ? 'blink' : 'open'" :mouth="happy ? 'talk' : 'smile'" :flag="!!walk.entry" :spark="happy" />
      <svg v-else viewBox="0 0 24 24" class="fh-icon" fill="none" stroke="#fff" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M12 3.6c4.7 0 8.5 3.3 8.5 7.4s-3.8 7.4-8.5 7.4c-1 0-1.9-.13-2.8-.37L5 19.9l1.05-3.55C4.5 15 3.5 13.1 3.5 11c0-4.1 3.8-7.4 8.5-7.4z" />
        <path d="M9.9 9.2a2.15 2.15 0 1 1 3.1 1.95c-.62.33-1 .76-1 1.45" /><path d="M12 14.9h.01" stroke-width="2.4" />
      </svg>
      <span v-if="badge" class="fh-badge" data-testid="helper-badge">{{ badge }}</span>
      <span v-if="!narrow && !drag.on" class="fh-x" role="presentation" :title="t('fh.m.off')" data-testid="helper-fab-x" @pointerdown.stop @click.stop="helper.asking = true">×</span>
    </button>
    <div v-if="happy && showButton" class="fh-found" :class="at" :style="{ bottom: `calc(${bottom + 60}px + env(safe-area-inset-bottom))` }" role="status" data-testid="helper-found">{{ t('fh.found') }} ✓</div>
    <div v-if="drag.on && drag.moved" class="fh-drop" :class="{ over: drag.over }" aria-hidden="true">×<small>{{ t('fh.drop') }}</small></div>

    <HelperPanel v-if="helper.panel" :class="{ left: at === 'left' }" @close-ask="helper.asking = true" @move="s => place(s, helper.prefs.y)" />

    <!-- 带我去 / 看看在哪 -->
    <template v-if="walk.entry && (walk.on || walk.waiting)">
      <div v-if="ring" class="fh-ring" :style="ring" aria-hidden="true"></div>
      <div class="fh-tip" :class="{ sheet: narrow || !walk.box, top: tipTop }" :style="tip" role="dialog" aria-live="polite" data-testid="helper-tip">
        <template v-if="walk.on === 'step' && step">
          <div class="fh-n">{{ t('fh.step', { a: walk.i + 1, b: steps }) }}</div>
          <p>{{ walk.waiting ? t('fh.wait') : stepText }}</p>
        </template>
        <p v-else>{{ t('fh.menu_here') }}</p>
        <div class="fh-tacts">
          <button type="button" class="btn link small" data-testid="helper-walk-end" @click="endWalk()">{{ t('fh.end') }}</button>
          <button v-if="walk.on === 'step' && walk.waiting" type="button" class="btn small" @click="goOn()">{{ t('fh.go_on') }}</button>
          <button v-else-if="walk.on === 'step'" type="button" class="btn primary small" data-testid="helper-walk-next" @click="next()">{{ walk.i + 1 >= steps ? t('fh.end') : t('fh.next') }}</button>
        </div>
      </div>
    </template>

    <!-- the close question -->
    <div v-if="helper.asking" class="fh-askmask" @click.self="helper.asking = false">
      <div class="fh-ask" role="dialog" aria-modal="true" :aria-label="t('fh.ask.title')" data-testid="helper-ask">
        <b>{{ t('fh.ask.title') }}</b>
        <button type="button" class="fh-opt" data-testid="helper-today" @click="closeTo('today_off')">{{ t('fh.ask.today') }}<small>{{ t('fh.ask.today_hint') }}</small></button>
        <button type="button" class="fh-opt" data-testid="helper-close" @click="closeTo('off')">{{ t('fh.ask.off') }}<small>{{ t(staffSide ? 'fh.ask.off_s' : 'fh.ask.off_c') }}</small></button>
        <button type="button" class="btn link" @click="helper.asking = false">{{ t('fh.ask.cancel') }}</button>
      </div>
    </div>
    <div v-if="helper.closed" class="fh-toast" role="status" data-testid="helper-toast">
      <span>{{ helper.closed === 'today_off' ? t('fh.t.today') : t(staffSide ? 'fh.t.off_s' : 'fh.t.off_c') }}</span>
      <button type="button" class="btn link small" data-testid="helper-undo" @click="undoClose()">{{ t('fh.undo') }}</button>
    </div>
  </div>
</template>

<style scoped>
.fh-fab { position: fixed; z-index: 90; width: 52px; height: 52px; border-radius: 50%; padding: 0; background: #a02c20; border: 2.5px solid #f0c25e;
  box-shadow: 0 6px 18px #5a1d1055; display: grid; place-items: center; cursor: pointer; touch-action: none; transition: transform .25s, opacity .25s; }
.fh-fab:focus-visible { outline: 3px solid #f0c25e; outline-offset: 3px; }
.fh-fab .fh-icon { width: 27px; height: 27px; }
.fh-fab.pet :deep(.hippo) { width: 50px; height: 50px; }
.fh-fab.half.right { transform: translateX(60%); opacity: .7; }
.fh-fab.half.left { transform: translateX(-60%); opacity: .7; }
.fh-fab.drag { transition: none; opacity: .9; }
.fh-badge { position: absolute; top: -6px; inset-inline-end: -8px; background: #f0c25e; color: #2f1810; border-radius: 10px; font-size: 11px; padding: 0 6px; line-height: 18px; border: 1.5px solid #fff; font-weight: 600; }
.fh-x { position: absolute; top: -7px; inset-inline-start: -7px; width: 20px; height: 20px; border-radius: 50%; background: #fff; color: #6b4a3a; font-size: 14px; line-height: 20px;
  box-shadow: 0 1px 4px rgba(0, 0, 0, .25); opacity: 0; transition: opacity .15s; }
.fh-fab:hover .fh-x { opacity: 1; }
.fh-found { position: fixed; z-index: 90; background: #fff; border: 1.5px solid #f0c25e; color: #2f1810; border-radius: 14px; padding: 5px 12px; font-size: 13px; box-shadow: 0 4px 12px #0002; }
.fh-found.right { right: 16px; } .fh-found.left { left: 16px; }
.fh-drop { position: fixed; z-index: 89; left: 50%; bottom: 24px; transform: translateX(-50%); width: 64px; height: 64px; border-radius: 50%; background: rgba(40, 20, 14, .55);
  color: #fff; font-size: 28px; display: grid; place-items: center; line-height: 1; }
.fh-drop small { position: absolute; top: 70px; font-size: 12px; white-space: nowrap; color: #4a2c20; background: #fff; padding: 2px 8px; border-radius: 8px; }
.fh-drop.over { background: #b3261e; transform: translateX(-50%) scale(1.12); }
.fh-ring { position: fixed; z-index: 92; border: 2.5px solid #f59f00; border-radius: 10px; box-shadow: 0 0 0 4px rgba(245, 159, 0, .25); pointer-events: none; transition: all .15s; }
.fh-tip { position: fixed; z-index: 93; width: 300px; background: #fff; border-radius: 12px; box-shadow: 0 10px 30px rgba(0, 0, 0, .25); padding: 12px 14px 8px; }
.fh-tip.sheet { left: 12px !important; right: 12px; bottom: calc(12px + env(safe-area-inset-bottom)) !important; top: auto !important; width: auto; }
.fh-tip.sheet.top { top: calc(12px + env(safe-area-inset-top)) !important; bottom: auto !important; }
.fh-tip p { margin: 4px 0 8px; line-height: 1.6; font-size: 14.5px; color: #2f1810; }
.fh-n { font-size: 12px; color: #b45309; font-weight: 600; }
.fh-tacts { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.fh-askmask { position: fixed; inset: 0; z-index: 96; background: rgba(20, 12, 8, .35); display: flex; align-items: flex-end; justify-content: center; }
.fh-ask { background: #fff; width: 100%; max-width: 420px; border-radius: 16px 16px 0 0; padding: 16px 16px calc(12px + env(safe-area-inset-bottom)); display: flex; flex-direction: column; gap: 8px; }
@media (min-width: 720px) { .fh-askmask { align-items: center; } .fh-ask { border-radius: 14px; } }
.fh-opt { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: start; border: 1.5px solid #ecd9bf; background: #fffaf2; border-radius: 12px; padding: 11px 14px; font-size: 15px; cursor: pointer; color: #2f1810; }
.fh-opt small { color: #8b6f5f; font-size: 12.5px; }
.fh-toast { position: fixed; z-index: 94; left: 50%; transform: translateX(-50%); bottom: calc(20px + env(safe-area-inset-bottom)); background: #2f1810; color: #fff; border-radius: 10px;
  padding: 8px 8px 8px 14px; display: flex; align-items: center; gap: 8px; font-size: 13.5px; max-width: calc(100vw - 24px); box-shadow: 0 6px 18px rgba(0, 0, 0, .3); }
.fh-toast .btn { color: #f8d27a; }
@media (prefers-reduced-motion: reduce) { .fh-fab, .fh-ring { transition: none; } }
</style>
