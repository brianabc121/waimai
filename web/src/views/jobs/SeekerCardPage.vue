<script setup lang="ts">
// The job card as a card ("我的 → 我的求职 → 求职名片",
// docs/SEEKER_CARD_DESIGN.md §4): on top what a store sees first (the name,
// full or part time, "can start now") and how far the card is filled in;
// below four groups, each line opening a sheet for that part alone, which
// saves when "完成" is pressed. No card yet: three steps first (§6). On a
// computer the card a store gets stays on the right (§8).
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { catName, dayDot, jobError, langName, mySeekerCard, saveSeekerCard, startText, weekText, partsText, type SeekerCard } from '../../jobs'
import { mall, regionName, shortPlace } from '../../mall'
import { cardDone, startsNow, type SeekerField } from '../../seekerCard'
import PlazaPage from '../plaza/PlazaPage.vue'
import { me } from '../me/me'
import SeekerCardFace from './SeekerCardFace.vue'
import SeekerEditSheet from './SeekerEditSheet.vue'
import SeekerQuickStart from './SeekerQuickStart.vue'

const route = useRoute(), router = useRouter()
const card = ref<SeekerCard | null | undefined>(undefined)
const error = ref('')
const first = ref(false)
const sheet = ref<{ field: SeekerField; exp?: number } | null>(null)
const preview = ref(false)
const toast = ref('')
let toastTimer = 0

onMounted(async () => {
  try {
    card.value = (await mySeekerCard()).card
    first.value = !card.value
  } catch (e) { error.value = jobError(e) }
})

// where the customer came from (applying), to go back to
const back = computed(() => {
  const b = route.query.back
  return typeof b === 'string' && b.startsWith('/') && !b.startsWith('//') ? b : ''
})
const backApply = computed(() => back.value.includes('apply=1'))

const done = computed(() => card.value ? cardDone(card.value) : null)
const nextTip = computed(() => {
  const m = done.value?.missing ?? []
  const name = (p: string) => t('jb.sc.m.' + p)
  return m.length >= 2 ? t('jb.sc.next2', { a: name(m[0]), b: name(m[1]) }) : m.length ? t('jb.sc.next1', { a: name(m[0]) }) : ''
})
const initial = computed(() => [...(card.value?.name.trim() ?? '')][0] ?? '')
const now = computed(() => !!card.value && startsNow(card.value.start_on))
const country = computed(() => mall.loc?.region?.country_code ?? '')
const nick = computed(() => me.profile?.nickname ?? '')
// the area the marketplace has the customer in: a district or a town, never a street
const here = computed(() => {
  const l = mall.loc
  if (!l) return ''
  if (l.region) return regionName(l.region)
  const parts = shortPlace(l.name || '').split(',').map(s => s.trim()).filter(Boolean)
  return parts.length >= 2 ? parts[1] : ''
})

function say(s: string) {
  toast.value = s
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toast.value = '' }, 2200)
}
async function save(c: SeekerCard) {
  card.value = (await saveSeekerCard(c)).card
  say(t('jb.sc.saved'))
}
const open = (field: SeekerField, exp?: number) => { sheet.value = { field, exp } }
function made(c: SeekerCard) { card.value = c }
function goBack() { if (back.value) void router.push(back.value) }
</script>

<template>
  <PlazaPage channel="jobs" :title="t('jb.card')" back="/me/jobs" :open="false" narrow tab="me">
    <template v-if="card" #right>
      <!-- the eye alone: a word does not fit the bar in every language; "看看店家收到的样子" below says it in words -->
      <button type="button" class="pv" :aria-label="t('jb.sc.pv_title')" :title="t('jb.sc.pv_title')" data-testid="seeker-preview-open" @click="preview = true">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z" /></svg></button>
    </template>
    <div v-if="error" class="banner bad" data-testid="seeker-error">{{ error }}</div>
    <div v-if="card === undefined && !error" class="muted">{{ t('loading') }}</div>

    <div v-else-if="card === null" class="card sk-none" data-testid="seeker-none">
      <p>{{ t('jb.card_none') }}</p>
      <button type="button" class="btn primary" data-testid="seeker-start-qs" @click="first = true">{{ t('jb.card_go') }}</button>
    </div>

    <div v-else-if="card" class="sk" :class="{ backbar: !!back }" data-testid="seeker-page">
      <div class="sk-main">
        <!-- the head: the red of the bar runs on under it, as on "我的评价" (MeIntro) -->
        <div class="sk-hero">
          <div class="nc">
            <button type="button" class="nc-top" data-testid="seeker-row-name" @click="open('name')">
              <span class="av">{{ initial }}</span>
              <span class="nm"><b data-testid="seeker-head-name">{{ card.name }}</b>
                <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4L19 9l-4-4L4 16zM14 6l4 4" /></svg>
                <span class="tags"><span v-for="k in card.kinds" :key="k" class="tg">{{ t('jb.kind.' + k) }}</span><span v-if="now" class="tg go" data-testid="seeker-now">{{ t('jb.sc.now') }}</span></span></span>
            </button>
            <div v-if="done && done.missing.length" class="meter" data-testid="seeker-meter" :data-n="done.n">
              <div class="mt"><span>{{ t('jb.sc.done_n', { n: done.n, total: done.total }) }}</span></div>
              <div class="trk"><i :style="{ width: (done.n / done.total * 100) + '%' }"></i></div>
              <div class="tip">{{ nextTip }}</div>
            </div>
          </div>
        </div>

        <section class="sec">
          <h2><span class="ic"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 8h16v11H4zM9 8V6a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M4 13h16" /></svg></span>{{ t('jb.sc.sec_want') }}</h2>
          <button type="button" class="fr" data-testid="seeker-row-wants" @click="open('wants')">
            <span class="k">{{ t('jb.sc.want') }}<em>*</em></span>
            <span class="v"><span v-if="card.wants.length" class="pills"><span v-for="w in card.wants" :key="w" class="pl">{{ catName(w) }}</span></span>
              <span v-else class="add">+ {{ t('jb.sc.e.wants') }}</span></span><i class="chev">›</i></button>
          <button type="button" class="fr" data-testid="seeker-row-area" @click="open('area')">
            <span class="k">{{ t('jb.c.area') }}</span>
            <span class="v"><template v-if="card.area">{{ card.area }}<small class="hint">{{ t('jb.sc.area_hint') }}</small></template>
              <span v-else class="add">+ {{ here ? t('jb.sc.use_here', { place: here }) : t('jb.sc.e.area') }}<small v-if="here" class="hint">{{ t('jb.sc.use_here_hint') }}</small></span></span><i class="chev">›</i></button>
        </section>

        <section class="sec">
          <h2><span class="ic"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7v5l3 2" /></svg></span>{{ t('jb.sc.sec_time') }}</h2>
          <template v-if="card.days.length || card.parts.length || card.kinds.length || card.start_on">
            <button type="button" class="fr" data-testid="seeker-row-time" @click="open('time')">
              <span class="k">{{ t('jb.sc.days') }}</span>
              <span class="v"><span class="week"><i v-for="d in 7" :key="d" :class="{ on: card.days.includes(d) }" :title="t('jb.sc.dn.' + d)">{{ dayDot(d) }}</i></span>
                <span class="sub">{{ [weekText(card.days), partsText(card.parts)].filter(Boolean).join(' · ') || '—' }}</span></span><i class="chev">›</i></button>
            <button type="button" class="fr" @click="open('time')">
              <span class="k">{{ t('jb.sc.from') }}</span>
              <span class="v" :class="{ go: now }">{{ startText(card.start_on) || '—' }}</span><i class="chev">›</i></button>
          </template>
          <button v-else type="button" class="dash" data-testid="seeker-row-time" @click="open('time')">+ {{ t('jb.sc.e.time') }}<span class="why">{{ t('jb.sc.first') }}</span></button>
        </section>

        <section class="sec">
          <h2><span class="ic"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l2.6 5.6 6 .7-4.5 4.1 1.2 6L12 16.5 6.7 19.4l1.2-6L3.4 9.3l6-.7z" /></svg></span>{{ t('jb.sc.sec_skill') }}</h2>
          <button v-if="card.langs.length" type="button" class="fr" data-testid="seeker-row-langs" @click="open('langs')">
            <span class="k">{{ t('jb.sc.langs') }}</span>
            <span class="v langs"><span v-for="l in card.langs" :key="l.code" class="lang">{{ langName(l.code) }}<small :class="{ n: l.level !== 'fluent' }">{{ t('jb.level.' + l.level) }}</small></span></span><i class="chev">›</i></button>
          <button v-else type="button" class="dash" data-testid="seeker-row-langs" @click="open('langs')">+ {{ t('jb.sc.e.langs') }}<span class="why">{{ t('jb.sc.often') }}</span></button>
          <div v-if="card.experience.length" class="fr exp">
            <span class="k">{{ t('jb.sc.exp') }}</span>
            <span class="v"><span class="tl">
              <button v-for="(e, i) in card.experience" :key="i" type="button" data-testid="seeker-exp" @click="open('exp', i)">
                <i class="dot"></i><span><b>{{ catName(e.cat) }}</b><small v-if="e.note">{{ e.note }}</small></span><span class="yr">{{ t('jb.span.' + e.span) }}</span></button></span>
              <button v-if="card.experience.length < 5" type="button" class="add" data-testid="seeker-add-exp" @click="open('exp')">+ {{ t('jb.sc.add_exp') }}</button></span></div>
          <button v-else type="button" class="dash" data-testid="seeker-add-exp" @click="open('exp')">+ {{ t('jb.sc.e.exp') }}</button>
        </section>

        <section class="sec">
          <h2><span class="ic"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M7 7h4v4c0 3-2 5-4 5M14 7h4v4c0 3-2 5-4 5" /></svg></span>{{ t('jb.c.intro') }}</h2>
          <button v-if="card.intro" type="button" class="fr" data-testid="seeker-row-intro" @click="open('intro')"><span class="v quote">{{ card.intro }}</span><i class="chev">›</i></button>
          <button v-else type="button" class="dash" data-testid="seeker-row-intro" @click="open('intro')">+ {{ t('jb.sc.e.intro') }}</button>
        </section>

        <p class="privacy">
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M6 11h12v9H6zM8 11V8a4 4 0 0 1 8 0v3" /></svg>
          <span>{{ t('jb.sc.privacy') }} <button type="button" class="lnk" data-testid="seeker-see-store" @click="preview = true">{{ t('jb.sc.see_store') }} ›</button></span></p>
      </div>

      <!-- a computer: the card a store gets stays in sight -->
      <aside class="sk-side">
        <div class="cap">{{ t('jb.sc.pv_title') }}</div>
        <SeekerCardFace :card="card" />
        <p class="note">{{ t('jb.sc.pv_sub') }}</p>
      </aside>

      <div v-if="back" class="sk-back"><button type="button" class="btn primary block big" data-testid="seeker-back" @click="goBack">{{ backApply ? t('jb.sc.back_apply') : t('back') }}</button></div>
    </div>

    <SeekerEditSheet v-if="sheet && card" :card="card" :field="sheet.field" :exp="sheet.exp" :country="country" :here="here" :nick="nick" :save="save" @close="sheet = null" />
    <SeekerQuickStart v-if="first" :country="country" :nick="nick" @made="made" @close="first = false" @more="first = false" />

    <div v-if="preview && card" class="sheet-mask scs-pv" @click.self="preview = false">
      <div class="sheet pvs" data-testid="seeker-preview">
        <div class="hd"><b>{{ t('jb.sc.pv_title') }}</b><p>{{ t('jb.sc.pv_sub') }}</p></div>
        <div class="bd"><SeekerCardFace :card="card" /><p class="who">{{ t('jb.sc.pv_who') }}</p></div>
        <div class="ft"><button type="button" class="btn block big" @click="preview = false">{{ t('jb.sc.got_it') }}</button></div>
      </div>
    </div>
    <div v-if="toast" class="me-toast sk-toast" data-testid="seeker-saved">{{ toast }}</div>
  </PlazaPage>
</template>

<style scoped>
.pv { display: grid; place-items: center; width: 40px; height: 40px; border: 0; background: none; padding: 0; color: #fff6e3; cursor: pointer; }
@media (min-width: 768px) { .pv { color: var(--red); } }
.sk-none { text-align: center; display: grid; gap: 12px; justify-items: center; padding: 28px 16px; }
.sk-none p { margin: 0; color: var(--muted); }
.sk { display: grid; gap: 10px; align-content: start; }
.sk.backbar { padding-bottom: 72px; }
.sk-main { display: grid; gap: 10px; min-width: 0; }
.sk-side { display: none; }

/* the head, on the red that runs on from the bar (as MeIntro) */
.sk-hero { margin: -12px -12px 0; padding: 6px 12px 0; position: relative; }
.sk-hero::before { content: ""; position: absolute; inset-inline: 0; top: 0; height: 58px; --motif-y: -52px; background: var(--red-bg); border-radius: 0 0 50% 50% / 0 0 18px 18px; }
.nc { position: relative; background: var(--paper); border-radius: 16px; box-shadow: 0 8px 22px rgba(90, 40, 15, .14); overflow: hidden; }
.nc-top { display: flex; gap: 12px; align-items: center; width: 100%; padding: 14px; border: 0; background: none; font: inherit; color: var(--ink); text-align: start; cursor: pointer; }
.av { width: 54px; height: 54px; border-radius: 50%; flex: none; display: grid; place-items: center; font-size: 23px; font-weight: 700; color: var(--red-deep);
  background: linear-gradient(150deg, #fff1cc, #f4cf73); border: 2px solid #fff; box-shadow: 0 2px 8px rgba(154, 106, 18, .28); }
.nm { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; }
.nm b { font-size: 19px; font-weight: 700; overflow-wrap: anywhere; }
.nm svg { color: var(--faint, #a8968a); }
.tags { flex-basis: 100%; display: flex; flex-wrap: wrap; gap: 5px; }
.tg { font-size: 11.5px; line-height: 19px; padding: 0 7px; border-radius: 5px; background: #f6ecdc; color: #6f5a4b; white-space: nowrap; }
.tg.go { background: #e3f1ea; color: #2f7d4f; font-weight: 600; }
.tg.go::before { content: "●"; font-size: 8px; margin-inline-end: 3px; vertical-align: 1px; }
.meter { border-top: 1px dashed #ecdcc4; padding: 9px 14px 11px; display: grid; gap: 6px; background: linear-gradient(180deg, rgba(251, 231, 179, .18), rgba(251, 231, 179, .4)); }
.mt { font-size: 12.5px; color: #9a6a12; font-weight: 600; }
.trk { height: 6px; border-radius: 3px; background: #efe2cc; overflow: hidden; }
.trk i { display: block; height: 100%; border-radius: 3px; background: linear-gradient(90deg, #e7b54a, #d39424); }
.tip { font-size: 12px; color: #8a6d4f; }

.sec { background: var(--paper); border-radius: 14px; box-shadow: 0 3px 12px rgba(90, 40, 15, .07); padding: 2px 14px 4px; display: grid; }
.sec h2 { margin: 0; display: flex; align-items: center; gap: 8px; padding: 11px 0 3px; font-size: 13px; font-weight: 700; color: var(--red-deep); }
.sec h2 .ic { width: 22px; height: 22px; border-radius: 7px; background: #f9dcd6; color: var(--red); display: grid; place-items: center; }
.fr { display: flex; align-items: flex-start; gap: 10px; padding: 10px 0; min-height: 44px; border: 0; border-bottom: 1px solid var(--line); background: none; font: inherit; color: var(--ink); text-align: start; width: 100%; cursor: pointer; }
.sec > .fr:last-child, .sec > .fr.exp:last-child { border-bottom: 0; }
.fr.exp { cursor: default; }
.fr .k { width: 68px; flex: none; color: var(--muted); font-size: 13px; padding-top: 1px; overflow-wrap: anywhere; }
.fr .k em { font-style: normal; color: var(--red); margin-inline-start: 1px; }
.fr .v { flex: 1; min-width: 0; font-size: 14px; display: grid; gap: 3px; overflow-wrap: anywhere; }
.fr .v.go { color: #2f7d4f; font-weight: 600; }
.fr .chev { font-style: normal; color: #c4b29c; font-size: 18px; line-height: 1; margin-top: 1px; }
.hint { display: block; font-size: 11.5px; color: var(--faint, #a8968a); }
.add { color: var(--red); font-size: 13.5px; border: 0; background: none; font: inherit; padding: 0; text-align: start; cursor: pointer; }
.pills { display: flex; flex-wrap: wrap; gap: 5px; }
.pl { font-size: 13px; line-height: 24px; padding: 0 10px; border-radius: 999px; background: #fff3ee; color: var(--red); border: 1px solid #efc4b8; font-weight: 600; }
.week { display: flex; gap: 5px; flex-wrap: wrap; }
.week i { font-style: normal; width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center; font-size: 12px; background: #f3eadc; color: #b7a48e; overflow: hidden; }
.week i.on { background: var(--red); color: #fff; font-weight: 700; }
.sub { font-size: 13.5px; }
.langs { display: flex !important; flex-wrap: wrap; gap: 6px 10px; }
.lang { display: inline-flex; align-items: center; gap: 4px; font-size: 13.5px; }
.lang small { font-size: 11px; color: #9a6a12; background: #fbe7b3; border-radius: 4px; padding: 0 4px; line-height: 16px; }
.lang small.n { color: #8a7a6a; background: #f1e9dd; }
.tl { display: grid; }
.tl button { display: grid; grid-template-columns: 12px minmax(0, 1fr) auto; gap: 8px; align-items: start; padding: 2px 0 8px; position: relative; border: 0; background: none; font: inherit; color: var(--ink); text-align: start; cursor: pointer; }
.tl button::before { content: ""; position: absolute; inset-inline-start: 5px; top: 12px; bottom: -2px; width: 2px; background: #efe0c8; }
.tl button:last-child::before { display: none; }
.tl .dot { width: 12px; height: 12px; border-radius: 50%; background: #f4cf73; border: 2px solid #fff; box-shadow: 0 0 0 1px #e6c475; margin-top: 4px; position: relative; z-index: 1; }
.tl b { font-size: 14px; font-weight: 600; }
.tl small { display: block; color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.yr { font-size: 12.5px; color: #9a6a12; font-weight: 700; background: #fbe7b3; border-radius: 5px; padding: 0 6px; line-height: 20px; white-space: nowrap; }
.quote { line-height: 1.6; color: #4a2e22; white-space: pre-wrap; }
.dash { margin: 8px 0 10px; border: 1.5px dashed #e3cdb0; border-radius: 10px; padding: 10px 12px; color: #a07a5c; font: inherit; font-size: 13px; display: flex; align-items: center; gap: 8px; background: rgba(255, 255, 255, .4); text-align: start; cursor: pointer; width: 100%; }
.dash .why { margin-inline-start: auto; font-size: 11px; color: #9a6a12; background: #fbe7b3; border-radius: 4px; padding: 0 5px; white-space: nowrap; }
.privacy { margin: 0; display: flex; gap: 8px; align-items: flex-start; font-size: 12px; color: var(--muted); line-height: 1.55; padding: 2px 6px; }
.privacy svg { color: #b39a7c; margin-top: 2px; flex: none; }
.lnk { border: 0; background: none; padding: 0; font: inherit; color: var(--red); cursor: pointer; white-space: nowrap; }
.sk-back { position: fixed; inset-inline: 0; bottom: 0; z-index: 30; padding: 10px 14px calc(12px + env(safe-area-inset-bottom)); background: linear-gradient(180deg, rgba(248, 239, 225, 0), var(--bg) 35%); }
.sk-back .btn { max-width: 520px; margin: 0 auto; }
.sk-toast { bottom: 88px; }
.scs-pv { z-index: 70; background: rgba(40, 20, 10, .45); }
.pvs { background: var(--paper); border-radius: 20px 20px 0 0; }
.pvs .hd { padding: 16px 16px 6px; }
.pvs .hd b { font-size: 17px; }
.pvs .hd p { margin: 2px 0 0; font-size: 12.5px; color: var(--muted); }
.pvs .bd { padding: 8px 16px; display: grid; gap: 10px; overflow-y: auto; }
.pvs .who { margin: 0; font-size: 12.5px; color: #6f5a4b; background: #f6ecdc; border-radius: 10px; padding: 8px 10px; line-height: 1.5; }
.pvs .ft { padding: 10px 16px calc(14px + env(safe-area-inset-bottom)); }
.pvs .ft .btn { border-radius: 999px; color: var(--red); border-color: #e2b8ac; background: #fff; }
@media (min-width: 768px) {
  .sk-hero { margin: 0; padding: 0; }
  .sk-hero::before { display: none; }
  .nc { box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
  .sec { padding: 2px 18px 4px; }
  .fr .k { width: 84px; }
  .pv { color: var(--red); }
  .pvs { border-radius: 16px; }
  .sk-back { position: sticky; bottom: 12px; padding: 0; background: none; }
  /* an iPad: one column kept readable; a computer gets the card beside it */
  .sk, .sk-none { max-width: 640px; }
}
/* a computer: the form on the left, the card a store gets on the right */
@media (min-width: 1024px) {
  .sk { grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr); gap: 20px; align-items: start; max-width: 1040px; }
  .sk-side { display: grid; gap: 10px; position: sticky; top: 16px; }
  .sk-side .cap { font-size: 13px; font-weight: 600; color: var(--muted); }
  .sk-side .note { margin: 0; font-size: 12px; color: var(--muted); line-height: 1.55; }
  .sk-back { grid-column: 1 / -1; }
}
</style>
