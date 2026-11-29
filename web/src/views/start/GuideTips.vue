<script setup lang="ts">
// The opening guide's tips on the page it sent the owner to (?guide=<step>,
// docs/MERCHANT_SIGNUP_DESIGN.md §7.6): one place at a time is lit up with a
// line beside it (a card at the bottom on a phone). Each page's tips come up
// once per account; "show the tips again" on the guide adds ?again=1. A pill
// leads back to the guide for as long as the page was opened from it.
import './startStrings'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { post } from '../../api'
import { anchorsOf, boxOf, TIPS, type TipSet } from '../../guide'
import { t } from '../../i18n'
import { guide, loadGuide } from '../../onboarding'
import { session } from '../../session'

const route = useRoute()
const key = computed(() => typeof route.query.guide === 'string' ? route.query.guide : '')
const again = computed(() => route.query.again === '1')
const sets = computed<TipSet[]>(() => TIPS[key.value] ?? [])

const run = ref<{ set: TipSet; i: number } | null>(null)
const box = ref<{ left: number; top: number; width: number; height: number } | null>(null)
const narrow = ref(window.innerWidth < 720)
let handled = new Set<string>(), since = 0, timer = 0, frame = 0

const seen = (page: string) => !again.value && !!guide.info?.seen.includes(page)

function reset() {
  run.value = null; box.value = null; handled = new Set(); since = Date.now()
  clearInterval(timer)
  if (!key.value) return
  if (session.branchId && guide.branch !== session.branchId) void loadGuide(session.branchId)
  timer = window.setInterval(look, 400)
}
watch([key, () => route.path], reset, { immediate: true })
onBeforeUnmount(() => { clearInterval(timer); cancelAnimationFrame(frame) })

// look starts the next set once one of its places is on the screen: the first
// set straight away (or never, after a few seconds without its places)
function look() {
  if (run.value || !guide.info) return
  sets.value.forEach((s, n) => {
    if (run.value || handled.has(s.page)) return
    if (seen(s.page)) { handled.add(s.page); return }
    if (n === 0 && s.scroll && !handled.has('scroll:' + s.page)) {
      handled.add('scroll:' + s.page)
      document.getElementById(s.scroll)?.scrollIntoView({ block: 'start' })
    }
    const first = s.tips.findIndex(x => anchorsOf(x.anchor).length)
    if (n === 0 && first < 0 && Date.now() - since > 6000) { handled.add(s.page); return }
    if (first >= 0) show(s, first)
  })
}

function show(set: TipSet, i: number) {
  run.value = { set, i }
  anchorsOf(set.tips[i].anchor)[0]?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  track()
}
// track follows the place as the page scrolls or changes
function track() {
  cancelAnimationFrame(frame)
  const r = run.value
  if (!r) { box.value = null; return }
  box.value = boxOf(anchorsOf(r.set.tips[r.i].anchor))
  narrow.value = window.innerWidth < 720
  frame = requestAnimationFrame(track)
}

function next() {
  const r = run.value
  if (!r) return
  for (let i = r.i + 1; i < r.set.tips.length; i++) {
    if (anchorsOf(r.set.tips[i].anchor).length) { show(r.set, i); return }
  }
  finish()
}
function finish(all = false) {
  const r = run.value
  if (r) { handled.add(r.set.page); void markSeen(r.set.page) }
  if (all) for (const s of sets.value) { if (!handled.has(s.page)) { handled.add(s.page); void markSeen(s.page) } }
  run.value = null; box.value = null; cancelAnimationFrame(frame)
}
async function markSeen(page: string) {
  if (guide.info && !guide.info.seen.includes(page)) guide.info.seen.push(page)
  await post('/auth/guide-seen', { page }).catch(() => null)
}

const current = computed(() => run.value ? run.value.set.tips[run.value.i] : null)
const count = computed(() => run.value ? t('gt.n', { a: run.value.i + 1, b: run.value.set.tips.length }) : '')
const last = computed(() => !!run.value && run.value.i === run.value.set.tips.length - 1)
const pad = 6
const ring = computed(() => box.value && {
  left: box.value.left - pad + 'px', top: box.value.top - pad + 'px', width: box.value.width + pad * 2 + 'px', height: box.value.height + pad * 2 + 'px' })
const bubble = computed(() => {
  const b = box.value
  if (!b || narrow.value) return {}
  const w = 320, below = b.top + b.height + pad + 12
  const left = Math.min(Math.max(12, b.left), window.innerWidth - w - 12)
  return below + 170 < window.innerHeight ? { left: left + 'px', top: below + 'px' } : { left: left + 'px', bottom: window.innerHeight - b.top + pad + 12 + 'px' }
})
// on a phone the card sits at the bottom, or at the top when the place is
// down there (an order's buttons, a form's save)
const atTop = computed(() => !!box.value && narrow.value && box.value.top + box.value.height > window.innerHeight - 220)
const back = computed(() => !!key.value && route.path !== '/merchant/start' && !!guide.info)
</script>

<template>
  <template v-if="current">
    <div v-if="ring" class="gt-ring" :style="ring" aria-hidden="true"></div>
    <div v-else class="gt-dim" aria-hidden="true"></div>
    <div class="gt-tip" :class="{ sheet: narrow || !box, top: atTop }" :style="bubble" role="dialog" :aria-label="t('gt.title')" data-testid="guide-tip">
      <div class="gt-n">{{ count }}</div>
      <p>{{ t(current.text) }}</p>
      <div class="gt-acts">
        <button type="button" class="btn link" data-testid="guide-tip-skip" @click="finish(true)">{{ t('gt.skip') }}</button>
        <button type="button" class="btn primary small" data-testid="guide-tip-next" @click="next">{{ last ? t('gt.done') : t('gt.next') }}</button>
      </div>
    </div>
  </template>
  <router-link v-if="back && !current" class="gt-back no-print" to="/merchant/start" data-testid="guide-back">
    ← {{ t('og.nav') }} <b>{{ guide.info!.done }}/{{ guide.info!.total }}</b></router-link>
</template>

<style scoped>
.gt-ring { position: fixed; z-index: 60; border: 2px solid #f59f00; border-radius: 10px; box-shadow: 0 0 0 9999px rgba(20, 12, 8, .45); pointer-events: none; transition: all .15s; }
.gt-dim { position: fixed; inset: 0; z-index: 60; background: rgba(20, 12, 8, .35); pointer-events: none; }
.gt-tip { position: fixed; z-index: 61; width: 320px; background: #fff; border-radius: 12px; box-shadow: 0 10px 30px rgba(0, 0, 0, .25); padding: 14px 16px 10px; }
.gt-tip.sheet { left: 12px !important; right: 12px; bottom: calc(12px + env(safe-area-inset-bottom)) !important; top: auto !important; width: auto; }
.gt-tip.sheet.top { top: calc(12px + env(safe-area-inset-top)) !important; bottom: auto !important; }
.gt-tip p { margin: 4px 0 10px; line-height: 1.6; font-size: 14.5px; color: #2f1810; }
.gt-n { font-size: 12px; color: #b45309; font-weight: 600; }
.gt-acts { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.gt-back { position: fixed; z-index: 30; right: 16px; bottom: calc(16px + env(safe-area-inset-bottom)); background: #7a1f12; color: #fff; border-radius: 999px;
  padding: 9px 16px; font-size: 14px; box-shadow: 0 4px 14px rgba(0, 0, 0, .25); text-decoration: none; }
.gt-back b { margin-left: 4px; color: #f8d27a; }
</style>
