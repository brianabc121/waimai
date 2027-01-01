<script setup lang="ts">
// The opening guide's tips on the page it sent the owner to (?guide=<step>,
// docs/MERCHANT_SIGNUP_DESIGN.md §7.6): one place at a time is lit up with a
// line beside it (a card at the bottom on a phone). Each page's tips come up
// once per account; "show the tips again" on the guide adds ?again=1. A pill
// leads back to the guide for as long as the page was opened from it.
// The places and their lines are how-tos of the helper's catalog (guide.ts),
// lit up with the helper's own HelpSpot.
import './startStrings'
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { post } from '../../api'
import { anchorsOf, boxOf, TIPS, type TipSet } from '../../guide'
import { catalog, stepWords, type Catalog } from '../../help/catalog'
import HelpSpot from '../../help/HelpSpot.vue'
import { shown, t } from '../../i18n'
import { guide, loadGuide } from '../../onboarding'
import { session } from '../../session'

const route = useRoute()
const key = computed(() => typeof route.query.guide === 'string' ? route.query.guide : '')
const again = computed(() => route.query.again === '1')
const sets = computed<TipSet[]>(() => TIPS[key.value] ?? [])

// a set's tips: its how-to's steps, each place with its line
interface Tip { anchor: string; text: string }
const cat = shallowRef<Catalog | null>(null)
function tipsOf(set: TipSet): Tip[] {
  const e = cat.value?.entries.find(x => x.id === set.entry)
  return (e?.steps ?? []).slice(set.from ?? 0, set.to).map(st => ({
    anchor: st.anchor, text: set.say?.[st.anchor] ? t(set.say[st.anchor]) : stepWords(cat.value, st) }))
}

const run = ref<{ set: TipSet; tips: Tip[]; i: number } | null>(null)
const box = ref<{ left: number; top: number; width: number; height: number } | null>(null)
let handled = new Set<string>(), since = 0, timer = 0, frame = 0

const seen = (page: string) => !again.value && !!guide.info?.seen.includes(page)

function reset() {
  run.value = null; box.value = null; handled = new Set(); since = Date.now()
  clearInterval(timer)
  if (!key.value) return
  if (session.branchId && guide.branch !== session.branchId) void loadGuide(session.branchId)
  if (!cat.value) readCat()
  timer = window.setInterval(look, 400)
}
// The catalog may not come, with none kept on this device: asked for again
// while the page is open, or its tips never came up (review bea0966
// F02+F03+F04-13). The wait for the first place counts from when it is here.
const CAT_AGAIN = 5000
let asked = 0
function readCat() {
  asked = Date.now()
  // one that comes after the language was changed again is not kept (review 1184f67 F02-8)
  const lang = shown.value
  void catalog('merchant').then(c => { if (c && lang === shown.value) { cat.value = c; since = Date.now() } })
}
watch([key, () => route.path], reset, { immediate: true })
watch(shown, () => { if (cat.value) readCat() }) // its texts are of one language
onBeforeUnmount(() => { clearInterval(timer); cancelAnimationFrame(frame) })

// look starts the next set once one of its places is on the screen: the first
// set straight away (or never, after a few seconds without its places)
function look() {
  if (!cat.value && Date.now() - asked > CAT_AGAIN) readCat()
  if (run.value || !guide.info || !cat.value) return
  sets.value.forEach((s, n) => {
    if (run.value || handled.has(s.page)) return
    if (seen(s.page)) { handled.add(s.page); return }
    if (n === 0 && s.scroll && !handled.has('scroll:' + s.page)) {
      handled.add('scroll:' + s.page)
      document.getElementById(s.scroll)?.scrollIntoView({ block: 'start' })
    }
    const tips = tipsOf(s)
    const first = tips.findIndex(x => anchorsOf(x.anchor).length)
    if (n === 0 && first < 0 && Date.now() - since > 6000) { handled.add(s.page); return }
    if (first >= 0) show(s, tips, first)
  })
}

function show(set: TipSet, tips: Tip[], i: number) {
  run.value = { set, tips, i }
  anchorsOf(tips[i].anchor)[0]?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  track()
}
// track follows the place as the page scrolls or changes
function track() {
  cancelAnimationFrame(frame)
  const r = run.value
  if (!r) { box.value = null; return }
  box.value = boxOf(anchorsOf(r.tips[r.i].anchor))
  frame = requestAnimationFrame(track)
}

function next() {
  const r = run.value
  if (!r) return
  for (let i = r.i + 1; i < r.tips.length; i++) {
    if (anchorsOf(r.tips[i].anchor).length) { show(r.set, r.tips, i); return }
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

const current = computed(() => run.value ? run.value.tips[run.value.i] : null)
const count = computed(() => run.value ? t('gt.n', { a: run.value.i + 1, b: run.value.tips.length }) : '')
const last = computed(() => !!run.value && run.value.i === run.value.tips.length - 1)
const back = computed(() => !!key.value && route.path !== '/merchant/start' && !!guide.info)
</script>

<template>
  <!-- under the page's own dialogs (a reason to cancel is asked over it) -->
  <HelpSpot v-if="current" :box="box" :count="count" :text="current.text" dim :label="t('gt.title')" testid="guide-tip" :z="60">
    <button type="button" class="btn link" data-testid="guide-tip-skip" @click="finish(true)">{{ t('gt.skip') }}</button>
    <button type="button" class="btn primary small" data-testid="guide-tip-next" @click="next">{{ last ? t('gt.done') : t('gt.next') }}</button>
  </HelpSpot>
  <router-link v-if="back && !current" class="gt-back no-print" to="/merchant/start" data-testid="guide-back">
    ← {{ t('og.nav') }} <b>{{ guide.info!.done }}/{{ guide.info!.total }}</b></router-link>
</template>

<style scoped>
.gt-back { position: fixed; z-index: 30; right: 16px; bottom: calc(16px + env(safe-area-inset-bottom)); background: #7a1f12; color: #fff; border-radius: 999px;
  padding: 9px 16px; font-size: 14px; box-shadow: 0 4px 14px rgba(0, 0, 0, .25); text-decoration: none; }
.gt-back b { margin-left: 4px; color: #f8d27a; }
</style>
