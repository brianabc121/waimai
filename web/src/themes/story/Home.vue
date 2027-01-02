<script setup lang="ts">
// The story template's page (theme.json pages.home): a brand's own front
// page on the delivery channel: the bar along the top, a full screen of its
// picture or video with its words, then the owner's blocks (the story, the
// signature goods, a customer's words, the goods, reviews, where to find
// it) and the cart at the foot.
import { computed, onMounted, ref } from 'vue'
import {
  t, useChannel, useMedia, useSections, useSettings, useStore,
  HmCartBar, HmImg, HmLangButton, HmLink, HmPage, HmReportLink, HmSections, HmSkipLink, HmStatusBar, type Media as MediaItem,
} from '@hm/theme'
import Menu from './sections/Menu.vue'
import Quote from './sections/Quote.vue'
import Reviews from './sections/Reviews.vue'
import Signature from './sections/Signature.vue'
import Story from './sections/Story.vue'
import Visit from './sections/Visit.vue'

const store = useStore()
const channel = useChannel()
const settings = useSettings()
const media = useMedia()
const sections = useSections()
const blocks = { story: Story, signature: Signature, quote: Quote, menu: Menu, reviews: Reviews, visit: Visit }
// the links along the top: to the blocks the page has
const has = (kind: string) => sections.value.some(s => s.type === kind)
const links = computed(() => [
  { to: 'sy-menu', label: t('menu'), on: has('menu') },
  { to: 'sy-story', label: t('story.nav.story'), on: has('story') },
  { to: 'sy-reviews', label: t('sf.tab_reviews'), on: has('reviews') },
  { to: 'sy-visit', label: t('story.nav.visit'), on: has('visit') },
].filter(l => l.on))

// the first screen: the picture the owner chose, else the cover, else the first of the store's pictures
const still = ref(true)
onMounted(() => { still.value = !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches })
const chosen = computed<MediaItem | null>(() => media.value.find(m => m.id === Number(settings.value.picture)) ?? null)
const hero = computed(() => {
  const m = chosen.value ?? (store.value.cover ? null : media.value[0] ?? null)
  if (m?.kind === 'video') return { video: still.value ? '' : m.url, picture: m.poster, alt: m.title }
  if (m) return { video: '', picture: m.url, alt: m.title }
  return { video: '', picture: store.value.cover, alt: '' }
})
const headline = computed(() => String(settings.value.headline || '') || store.value.name)
const kicker = computed(() => String(settings.value.kicker || ''))
const rating = computed(() => store.value.rating)
const allDay = computed(() => store.value.hours.open === store.value.hours.close)
const go = (id: string) => document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
</script>

<template>
  <HmPage look="brand" class="sy">
    <HmSkipLink to="sy-menu" />
    <header class="sy-bar">
      <HmLink v-if="channel.inMall" to="mall" class="sy-back" :aria-label="t('ml.back_mall')">
        <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" /></svg>
      </HmLink>
      <HmImg v-if="store.logo" class="sy-logo" :src="store.logo" alt="" ratio="1" eager />
      <h1>{{ store.name }}</h1>
      <nav class="sy-links" :aria-label="t('story.nav')">
        <a v-for="l in links" :key="l.to" :href="'#' + l.to">{{ l.label }}</a>
      </nav>
      <HmLangButton class="sy-lang" />
    </header>

    <section class="sy-hero">
      <video v-if="hero.video" class="sy-fill" :src="hero.video" :poster="hero.picture" autoplay muted loop playsinline aria-hidden="true"></video>
      <HmImg v-else-if="hero.picture" class="sy-fill" :src="hero.picture" :alt="hero.alt" eager />
      <div class="sy-words">
        <p v-if="kicker" class="sy-kicker">{{ kicker }}</p>
        <p class="sy-headline">{{ headline }}</p>
        <p class="sy-facts">
          <span v-if="rating">★ {{ rating.average.toFixed(1) }}<template v-if="rating.count"> · {{ t('story.reviews_n', { n: rating.count }) }}</template></span>
          <span v-if="store.status === 'open' && store.openNow">{{ allDay ? t('story.all_day') : t('story.until', { time: store.hours.close }) }}</span>
        </p>
        <div class="sy-go">
          <button type="button" class="sy-btn" @click="go('sy-menu')">{{ t('story.start') }}</button>
          <button v-if="has('story')" type="button" class="sy-btn ghost" @click="go('sy-story')">{{ t('story.our_story') }}</button>
        </div>
      </div>
    </section>
    <HmStatusBar />

    <HmSections :blocks="blocks" />

    <footer class="sy-foot">
      <p>{{ store.name }}</p>
      <HmReportLink />
    </footer>
    <HmCartBar place="bottom" />
  </HmPage>
</template>

<style scoped>
.sy { min-height: 100vh; background: var(--hm-bg); color: var(--hm-ink); font-family: var(--hm-font); padding-bottom: calc(96px + var(--tabs, 0px)); }
.sy-bar { position: sticky; top: var(--hm-top, 0px); z-index: 20; display: flex; align-items: center; gap: 10px; min-height: 60px; padding: 8px max(16px, calc((100% - var(--hm-page-w)) / 2)); background: var(--hm-brand); color: var(--hm-on-brand); }
.sy-back { flex: none; display: grid; place-items: center; width: 36px; height: 36px; margin-inline-start: -6px; color: inherit; border-radius: 999px; }
.sy-logo { flex: none; width: 38px; height: 38px; border-radius: 999px; border: 2px solid var(--hm-on-brand); }
.sy-bar h1 { flex: 1; min-width: 0; margin: 0; font-size: 17px; font-weight: 600; line-height: 1.3; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sy-links { display: flex; gap: 4px; }
.sy-links a { display: grid; place-items: center; min-height: 40px; padding: 0 8px; color: inherit; text-decoration: none; font-size: 15px; white-space: nowrap; border-radius: 6px; }
.sy-links a:hover { text-decoration: underline; }
.sy-lang { flex: none; min-height: 36px; padding: 0 12px; border: 1px solid currentColor; border-radius: 999px; background: none; color: inherit; font: inherit; font-size: 14px; cursor: pointer; }
.sy-hero { position: relative; display: flex; align-items: flex-end; min-height: min(78vh, 720px); overflow: hidden; background: var(--hm-brand); color: #fff; }
.sy-fill { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.sy-hero::after { content: ''; position: absolute; inset: 0; background: linear-gradient(180deg, rgba(0, 0, 0, .05) 20%, rgba(0, 0, 0, .68) 100%); }
.sy-words { position: relative; z-index: 1; width: 100%; padding: 32px max(20px, calc((100% - var(--hm-page-w)) / 2)) 40px; }
.sy-kicker { margin: 0 0 10px; font-size: 13px; letter-spacing: .24em; text-transform: uppercase; opacity: .9; }
.sy-headline { margin: 0; max-width: 14em; font-size: clamp(34px, 9vw, 64px); line-height: 1.15; font-weight: 600; overflow-wrap: anywhere; text-shadow: 0 2px 16px rgba(0, 0, 0, .3); }
.sy-facts { display: flex; flex-wrap: wrap; gap: 4px 14px; margin: 14px 0 0; font-size: 15px; opacity: .95; }
.sy-go { display: flex; flex-wrap: wrap; gap: 12px; margin-top: 22px; }
.sy-btn { min-height: 48px; padding: 0 24px; border-radius: 999px; border: 1.5px solid #fff; background: #fff; color: #1b1b1b; font: inherit; font-size: 16px; font-weight: 600; cursor: pointer; }
.sy-btn.ghost { background: transparent; color: #fff; }
.sy-btn:focus-visible { outline: 3px solid #fff; outline-offset: 3px; }
.sy-foot { margin-top: 48px; padding: 32px 16px 12px; text-align: center; color: var(--hm-muted); border-top: 1px solid var(--hm-line); }
.sy-foot p { margin: 0 0 6px; font-size: 18px; color: var(--hm-ink); }
.sy-foot :deep(button) { background: none; border: 0; color: inherit; text-decoration: underline; cursor: pointer; font: inherit; min-height: 32px; }
@media (max-width: 767.98px) {
  .sy-links { display: none; }
  .sy-hero { min-height: min(72vh, 600px); }
}
</style>
