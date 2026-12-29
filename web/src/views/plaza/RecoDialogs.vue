<script setup lang="ts">
// What opens over the cards of "推荐" (docs/PLAZA_RECO_DESIGN.md §10.3, §10.5,
// 效果图 04): the menu of a card's "…" (不感兴趣 in its three kinds, 为什么推荐
// 这条, 举报, 屏蔽), the sheet that says why in plain words, and the sheet
// that asks once what the reader likes. The cards and the page speak to it
// through rx (recoMine.ts).
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { pick, t } from '../../i18n'
import { blockPerson, kmName, plazaError } from '../../plaza'
import { postFeedback, postWhy, recoMine, recoPick, rx, writerOf, type FeedbackKind, type PostWhy, type RecoTagName, type WhyLine } from '../../recoMine'
import type { FeedPost } from '../../posts'
import { blocked, note, reportIt, signedIn } from '../feed/feed'

const router = useRouter()

// ---- the menu ----
// what is known of the post it is open on: the kind "少看…" would be said of.
// It is asked anew each time a menu or a sheet opens: what the reader said
// of it, or changed in 推荐设置, may have changed the answer (review bea0966 F30a-20)
const known = ref<{ id: number; why: PostWhy } | null>(null)
const box = ref<HTMLElement | null>(null)
const place = ref({ top: '0px', left: '0px' })
// failed says why it could not be read, for the sheet that asked
let failed = ''
async function ask(p: FeedPost) {
  if (known.value?.id === p.id) return known.value.why
  try {
    const why = await postWhy(p.id, rx.city)
    known.value = { id: p.id, why }
    return why
  } catch (e) { failed = plazaError(e); return null }
}
watch(() => rx.menu, async m => {
  if (!m) return
  known.value = null
  void ask(m.post).then(put)
  await put()
})
// under the button, its right edge on the button's; over it where there is no room below
async function put() {
  const m = rx.menu
  await nextTick()
  const el = box.value
  if (!m || !el) return
  const w = el.offsetWidth, h = el.offsetHeight
  const left = Math.min(Math.max(8, m.x - w), window.innerWidth - w - 8)
  const top = m.y + 6 + h > window.innerHeight - 8 ? Math.max(8, m.y - h - 34) : m.y + 6
  place.value = { top: top + 'px', left: left + 'px' }
}
const shut = () => { rx.menu = null }
const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') { rx.menu = null; rx.why = null } }
onMounted(() => { window.addEventListener('scroll', shut, { passive: true }); window.addEventListener('keydown', esc) })
onBeforeUnmount(() => { window.removeEventListener('scroll', shut); window.removeEventListener('keydown', esc); rx.menu = null; rx.why = null })

const kindTag = computed(() => rx.menu && known.value?.id === rx.menu.post.id ? known.value.why.tag : undefined)
async function say(p: FeedPost, kind: FeedbackKind, tag?: RecoTagName) {
  rx.menu = null
  if (!(await signedIn(router))) return
  try {
    await postFeedback(p.id, kind, kind === 'tag' ? tag?.id : 0)
    rx.said[p.id] = { kind, tag: tag?.name, who: writerOf(p) }
  } catch (e) { note(plazaError(e)) }
}
function report(p: FeedPost) {
  rx.menu = null
  void reportIt(router, 'post', p.id, '', p.author.kind === 'customer' ? p.author.handle : '', p.media.length > 0)
}
async function block(p: FeedPost) {
  rx.menu = null
  const h = p.author.handle
  if (!h || !(await signedIn(router)) || !confirm(t('pz.block_confirm'))) return
  try { await blockPerson(h, true); note(t('pz.blocked')); blocked(h) } catch (e) { note(plazaError(e)) }
}

// ---- 为什么推荐这条 ----
const why = ref<PostWhy | null>(null)
function openWhy(p: FeedPost) { rx.menu = null; rx.why = p }
watch(() => rx.why, async p => {
  why.value = null
  if (!p) { known.value = null; return }
  const w = await ask(p)
  if (rx.why !== p) return
  if (!w) { rx.why = null; note(failed); return }
  why.value = w
})
const whose = computed(() => {
  const p = rx.why
  if (!p) return ''
  const name = p.author.kind === 'brand' ? pick(p.author.name, p.author.name_en || p.author.name) : p.author.name
  const body = [...p.body.replace(/\s+/g, ' ').trim()].slice(0, 24).join('')
  return body ? t('rcm.w.of', { body, name }) : name
})
// each reason in two lines: what it is, and what that means
function line(l: WhyLine): [string, string] {
  switch (l.k) {
    case 'tag': return [t('rcm.w.tag', { tag: l.tag ?? '' }), l.n ? t('rcm.w.tag_n', { n: l.n }) : t('rcm.w.tag_s')]
    case 'word': return [t('rcm.w.word', { word: l.word ?? '' }), t('rcm.w.word_s')]
    case 'liked': return [l.city ? t('rcm.w.liked', { city: l.city }) : t('rcm.w.liked0'), t('rcm.w.liked_s', { pct: l.pct ?? 0 })]
    case 'hot': return [l.city ? t('rcm.w.hot', { city: l.city }) : t('rcm.w.hot0'), t('rcm.w.hot_s', { n: l.n ?? 0 })]
    case 'near': return [l.city ? t('rcm.w.near', { city: l.city }) : t('rcm.w.near0'), l.km != null ? t('rcm.w.near_km', { km: kmName(l.km) }) : t('rcm.w.near_s')]
    case 'fresh': return [t('rcm.w.fresh', { tag: l.tag ?? '' }), t('rcm.w.fresh_s')]
    // like a post they just did something with: which one, in its first words (RC79)
    case 'like': return [t('rcm.w.like_' + (l.tag === 'like' || l.tag === 'save' ? l.tag : 'read')), l.word ? t('rcm.w.like_of', { body: l.word }) : t('rcm.w.like_s')]
    case 'alike': return [l.word ? t('rcm.w.alike', { word: l.word }) : t('rcm.w.alike0'), t('rcm.w.alike_s')]
    case 'follow': case 'store': case 'travel': case 'new': return [t(`rcm.w.${l.k}`), t(`rcm.w.${l.k}_s`)]
  }
  return [t('rcm.w.plain'), t('rcm.w.plain_s')]
}
async function less() {
  const p = rx.why, tag = why.value?.tag
  rx.why = null
  if (p && tag) await say(p, 'tag', tag)
}
async function toSettings() {
  rx.why = null; rx.pick = false
  if (await signedIn(router)) void router.push('/me/reco')
}

// ---- 选几个你感兴趣的 ----
const offer = ref<RecoTagName[]>([])
const chosen = ref<number[]>([])
const picking = ref(false), busy = ref(false)
watch(() => rx.pick, async on => {
  picking.value = false
  if (!on) return
  try {
    const m = await recoMine()
    if (!rx.pick) return
    offer.value = m.picks.map(id => m.all.find(x => x.id === id)).filter((x): x is RecoTagName => !!x)
    chosen.value = []
    picking.value = offer.value.length > 0
    if (!picking.value) rx.pick = false
  } catch (e) { rx.pick = false; note(plazaError(e)) }
})
const toggle = (id: number) => { chosen.value = chosen.value.includes(id) ? chosen.value.filter(x => x !== id) : [...chosen.value, id] }
// picked: with none it is "跳过", which asks no more either
async function picked(ids: number[]) {
  if (busy.value) return
  busy.value = true
  try {
    await recoPick(ids)
    rx.pick = false
    rx.ask = false
    if (ids.length) rx.again++
  } catch (e) { note(plazaError(e)) }
  busy.value = false
}
</script>

<template>
  <!-- the menu of a card's "…" -->
  <div v-if="rx.menu" class="rmask" data-testid="reco-menu-mask" @click="rx.menu = null" @contextmenu.prevent="rx.menu = null">
    <div ref="box" class="rmenu" role="menu" data-testid="reco-menu" :data-id="rx.menu.post.id" :style="place" @click.stop>
      <div class="rhead">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="8.5" /><path d="m6 6 12 12" /></svg>{{ t('rcm.no') }}</div>
      <button type="button" role="menuitem" class="sub" data-testid="reco-no-post" @click="say(rx.menu.post, 'post')">{{ t('rcm.no.post') }}</button>
      <button type="button" role="menuitem" class="sub" data-testid="reco-no-author" @click="say(rx.menu.post, 'author')">{{ t('rcm.no.author') }}</button>
      <button v-if="kindTag" type="button" role="menuitem" class="sub" data-testid="reco-no-tag" @click="say(rx.menu.post, 'tag', kindTag)">{{ t('rcm.no.tag', { tag: kindTag.name }) }}</button>
      <button type="button" role="menuitem" class="line" data-testid="reco-why" @click="openWhy(rx.menu.post)">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="8.5" /><path d="M12 11v5M12 8h.01" /></svg>{{ t('rcm.why') }}<i aria-hidden="true">›</i></button>
      <button type="button" role="menuitem" class="line" data-testid="reco-report" @click="report(rx.menu.post)">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 21V4h11l-2 4 2 4H6" /></svg>{{ t('fd.report') }}</button>
      <button v-if="rx.menu.post.author.kind === 'customer' && rx.menu.post.author.handle" type="button" role="menuitem" class="line red" data-testid="reco-block" @click="block(rx.menu.post)">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" aria-hidden="true"><path d="m7 7 10 10M17 7 7 17" /></svg>{{ t('pz.block') }}</button>
    </div>
  </div>

  <!-- 为什么推荐这条 -->
  <div v-if="rx.why && why" class="sheet-mask rdlg" @click.self="rx.why = null">
    <div class="sheet" role="dialog" data-testid="reco-why-sheet" :data-id="rx.why.id">
      <div class="sheet-body">
        <h3>{{ t('rcm.why') }}</h3>
        <p class="whose">{{ whose }}</p>
        <ol class="whys">
          <li v-for="(l, i) in why.reasons" :key="i" :data-k="l.k"><b>{{ i + 1 }}</b><span><strong>{{ line(l)[0] }}</strong><small>{{ line(l)[1] }}</small></span></li>
        </ol>
        <p v-if="!why.on" class="off" data-testid="reco-why-off">{{ t('rcm.w.off') }}</p>
        <div class="wacts">
          <button v-if="why.tag" type="button" class="btn" data-testid="reco-why-less" @click="less">{{ t('rcm.w.less') }}</button>
          <button type="button" class="btn" data-testid="reco-why-settings" @click="toSettings">{{ t('rcm.w.to_set') }} ›</button>
        </div>
      </div>
    </div>
  </div>

  <!-- 选几个你感兴趣的 -->
  <div v-if="rx.pick && picking" class="sheet-mask rdlg" @click.self="rx.pick = false">
    <div class="sheet" role="dialog" data-testid="reco-pick-sheet">
      <div class="sheet-body">
        <h3>{{ t('rcm.p.title') }}</h3>
        <p class="whose">{{ t('rcm.p.sub') }}</p>
        <div class="chips">
          <button v-for="x in offer" :key="x.id" type="button" :class="{ on: chosen.includes(x.id) }" :aria-pressed="chosen.includes(x.id)" :data-tag="x.id" @click="toggle(x.id)">
            <svg v-if="chosen.includes(x.id)" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5" /></svg>{{ x.name }}</button>
        </div>
        <div class="pacts">
          <button type="button" class="btn" :disabled="busy" data-testid="reco-pick-skip" @click="picked([])">{{ t('rcm.p.skip') }}</button>
          <button type="button" class="btn primary" :disabled="busy || !chosen.length" data-testid="reco-pick-ok" @click="picked(chosen)">{{ chosen.length ? t('rcm.p.ok', { n: chosen.length }) : t('rcm.p.ok0') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.rmask { position: fixed; inset: 0; z-index: 70; }
.rmenu { position: fixed; min-width: 216px; max-width: min(300px, calc(100vw - 16px)); background: #fff; border-radius: 12px; box-shadow: 0 10px 34px rgba(60, 30, 10, .24); padding: 6px 0; display: grid; }
.rhead { display: flex; align-items: center; gap: 8px; padding: 9px 14px 4px; font-size: 14px; font-weight: 700; color: var(--ink); }
.rmenu button { display: flex; align-items: center; gap: 8px; border: 0; background: none; min-height: 0; padding: 10px 14px; font-size: 14px; color: var(--ink); text-align: start; cursor: pointer; border-radius: 0; }
.rmenu button.sub { padding-inline-start: 38px; }
.rmenu button.line { border-top: 1px solid #f0e6d6; }
.rmenu button i { margin-inline-start: auto; font-style: normal; color: #a8957f; }
.rmenu button.red { color: var(--red); }
@media (hover: hover) { .rmenu button:hover { background: #fbf4e8; } }
.rdlg { z-index: 80; }
.rdlg h3 { margin: 2px 0 4px; font-size: 17px; }
.whose { margin: 0 0 12px; color: #8a6d4f; font-size: 12.5px; line-height: 1.55; overflow-wrap: anywhere; }
.whys { list-style: none; margin: 0; padding: 0; display: grid; gap: 12px; }
.whys li { display: flex; gap: 10px; align-items: flex-start; }
.whys b { flex: none; width: 22px; height: 22px; border-radius: 50%; background: #fbe9c9; color: #a4561d; font-size: 12px; display: grid; place-items: center; }
.whys span { display: grid; gap: 2px; min-width: 0; }
.whys strong { font-size: 14.5px; font-weight: 600; overflow-wrap: anywhere; }
.whys small { font-size: 12.5px; color: #8a6d4f; line-height: 1.5; }
.off { margin: 12px 0 0; font-size: 12.5px; color: #8a6d4f; }
.wacts, .pacts { display: flex; gap: 10px; margin-top: 16px; padding-bottom: env(safe-area-inset-bottom); }
.wacts .btn { flex: 1 1 0; border-radius: 999px; }
.wacts .btn:first-child:not(:last-child) { border-color: var(--red); color: var(--red); }
.pacts .btn { border-radius: 999px; flex: 1 1 0; }
.pacts .btn.primary { flex: 2 1 0; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { display: inline-flex; align-items: center; gap: 4px; border: 1px solid #e3d2b8; background: #fffaf2; border-radius: 999px; min-height: 0; padding: 6px 14px; font-size: 14px; color: #5a4636; cursor: pointer; }
.chips button.on { border-color: var(--red); background: #fdeeea; color: var(--red); font-weight: 600; }
</style>
