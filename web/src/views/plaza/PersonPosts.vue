<script setup lang="ts">
// A person's posts on their page (docs/PERSON_PAGE_DESIGN.md §3): by day, the
// day big on the left; each post its words, its pictures large (one or a video
// in its own shape, up to four in a row) and a line with the hour, the city,
// the topic, the likes and the comments. On a phone the pictures are a square
// beside the words, as in MomentsAlbum.vue, which a store's back office keeps.
// city: say where a post is (not when its writer keeps the city to themselves).
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import type { CardView } from '../../cards'
import { houseCardPrice, houseCardTag } from '../../homesNav'
import { intlTag, t } from '../../i18n'
import { catLook, whenText } from '../../meetups'
import { coverOf } from '../../plaza'
import '../../plazaNav'
import '../../plazaRuns'
import { vPostSeen } from '../../postStats'
import type { FeedPost, PostMedia } from '../../posts'
import { albumDays } from '../../profile'
import { runTitle } from '../../runs'
import { clock } from '../../video/plan'
import '../../video/strings'
import { tablet } from '../../wide'
import { ypIcon, ypTone } from '../../yp'
import '../profile/pfStrings'

const props = defineProps<{ posts: FeedPost[]; to: (id: number) => RouteLocationRaw; city?: boolean }>()
const days = computed(() => albumDays(props.posts))
const SHOWN = 4
const video = (p: FeedPost) => p.media.find(m => m.t === 'video')
const pics = (p: FeedPost) => p.media.filter(m => m.t !== 'video')
const upright = (m: PostMedia) => !!m.w && !!m.h && m.h > m.w
// its own shape, but no sliver of a very tall or a very wide one
const shape = (m: PostMedia) => m.w && m.h ? Math.min(2.6, Math.max(.56, m.w / m.h)) : 4 / 3
// how wide a picture is shown, for the copy of it to fetch (pics.ts)
const across = (n: number, m?: PostMedia) => !tablet.value ? 104 : n > 1 ? [0, 0, 337, 285, 215][n] : Math.round((m && m.t === 'video' && upright(m) ? 340 : 240) * (m ? shape(m) : 1))
const TOPICS = ['show', 'ask', 'new', 'deal', 'run']
const hour = (p: FeedPost) => new Date(p.at).toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' })
const waits = (p: FeedPost) => p.status === 'published' ? '' : t(p.status !== 'preparing' ? 'ps.st.checking' : video(p)?.way?.state === 'failed' ? 'vdo.s.failed' : 'ps.st.preparing')
// what it is about, before its words: the store ordered from, the event it shows
const tag = (p: FeedPost) => {
  const store = p.tag?.store?.name || p.tag?.store?.store, event = p.media.length ? p.cards.find(c => c.k === 'meetup')?.meetup : undefined
  return store ? t('pf.at_store', { store }) : event ? t('hz.sh.badge', { title: event.title }) : ''
}
// a post that passes something on (an event, a home, a story …) and has no pictures of its own: that stands for it
interface Passed { what: string; title: string; sub?: string; pic?: string; icon?: string; tone?: string }
function passed(p: FeedPost): Passed | null {
  if (p.media.length) return null
  const is = (k: CardView['k']) => p.cards.find(c => c.k === k)
  const meetup = is('meetup')?.meetup, yp = is('yp'), house = is('house'), news = is('news'), go = is('run') ?? is('gorder')
  if (meetup) return { what: t('hz.nav'), title: meetup.title, sub: whenText(meetup), pic: meetup.cover, icon: catLook(meetup.category).icon, tone: catLook(meetup.category).bg }
  if (yp) return { what: t('yp.nav'), title: yp.name ?? '', sub: yp.yp?.tagline, pic: yp.pic, icon: yp.yp ? ypIcon(yp.yp.category) : '📒', tone: yp.yp ? ypTone(yp.yp.category) : undefined }
  if (house) return { what: house.house ? houseCardTag(house.house) : t('fy.nav'), title: house.name ?? '', sub: house.state === 'ok' ? houseCardPrice(house) : undefined, pic: house.pic, icon: '🏠' }
  if (news) return { what: t('nw.title'), title: news.name ?? '', pic: news.state === 'ok' ? news.pic : undefined }
  if (go) return { what: t('gc.kind'), title: go.run ? runTitle(go.run, go.run.timezone) : go.store || go.gorder?.store || '', pic: go.run?.pic || go.logo || go.gorder?.logo }
  return null
}
// "Aujourd’hui" and "Сегодня" in the column "今天" stands in: as large as the longest word goes in, not cut in two
const longest = (s: string) => Math.max(...s.split(/\s/).map(w => w.replace(/\p{M}/gu, '').length))
// "2026年12月" goes on in a second line after the year, where it does not fit
const rows = computed(() => days.value.map(d => ({ ...d, small: d.small?.replace('年', '年\u200b'), posts: d.posts.map(p => ({ p, v: video(p), im: pics(p), card: passed(p), tag: tag(p), waits: waits(p) })) })))
</script>

<template>
  <div class="pp">
    <section v-for="d in rows" :key="d.key" class="pp-day" :data-day="d.key">
      <h3><b :style="{ '--n': longest(d.big) }">{{ d.big }}</b><small v-if="d.small">{{ d.small }}</small></h3>
      <div class="pp-its">
        <router-link v-for="{ p, v, im, card, tag: about, waits: state } in d.posts" :key="p.id" v-post-seen="[p.id, 'person']" :to="to(p.id)" class="pp-it" :class="{ pic: p.media.length, plain: !p.media.length && !card }"
          data-testid="person-post" :data-id="p.id">
          <p v-if="p.body || about"><em v-if="about" class="pp-tag" data-testid="album-tag">{{ about }}</em>{{ p.body }}</p>
          <span v-if="v" class="pp-m one" :class="{ tall: upright(v) }"><span :style="{ aspectRatio: String(shape(v)) }">
            <img v-if="coverOf(p)" v-small="across(1, v)" :src="coverOf(p)!.url" alt="" loading="lazy" decoding="async" />
            <i class="play" aria-hidden="true"><svg viewBox="0 0 24 24" width="26" height="26"><path d="M8 5.5v13l11-6.5z" fill="currentColor" /></svg></i>
            <em v-if="v.secs" class="secs">{{ clock(v.secs) }}</em></span></span>
          <span v-else-if="im.length === 1" class="pp-m one"><span :style="{ aspectRatio: String(shape(im[0])) }"><img v-small="across(1, im[0])" :src="im[0].url" alt="" loading="lazy" decoding="async" /></span></span>
          <span v-else-if="im.length" class="pp-m" :class="'n' + Math.min(SHOWN, im.length)">
            <span v-for="(m, i) in im.slice(0, SHOWN)" :key="i"><img v-small="across(Math.min(SHOWN, im.length))" :src="m.url" alt="" loading="lazy" decoding="async" />
              <u v-if="i === SHOWN - 1 && im.length > SHOWN" data-testid="person-post-more">+{{ im.length - SHOWN }}</u></span></span>
          <span v-else-if="card" class="pp-card" data-testid="person-post-card">
            <span class="cv" :style="card.pic || !card.tone ? {} : { background: card.tone }"><img v-if="card.pic" v-small="96" :src="card.pic" alt="" loading="lazy" decoding="async" /><i v-else-if="card.icon" aria-hidden="true">{{ card.icon }}</i></span>
            <span class="tx"><small>{{ card.what }}</small><b>{{ card.title }}</b><small v-if="card.sub">{{ card.sub }}</small></span></span>
          <span class="pp-ft">
            <span>{{ hour(p) }}</span>
            <span v-if="city && p.city" class="far"><svg viewBox="0 0 24 24" width="13" height="13" aria-hidden="true"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>{{ p.city }}</span>
            <span v-if="p.topic && TOPICS.includes(p.topic)" class="far tp">{{ t('pz.topic.' + p.topic) }}</span>
            <span v-if="state" class="wait">{{ state }}</span>
            <span class="grow"></span>
            <span data-testid="person-post-likes" :class="{ on: p.liked }"><svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" /></svg>{{ p.likes }}</span>
            <span data-testid="person-post-comments"><svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><path d="M4.5 5.5h15V16H11l-4 3.5V16H4.5z" /></svg>{{ p.comment_count }}</span>
          </span>
        </router-link>
      </div>
    </section>
  </div>
</template>

<style scoped>
.pp-day h3 { margin: 0; display: flex; flex-direction: column; line-height: 1.15; }
.pp-day h3 b { font-weight: 700; }
.pp-day h3 small { font-weight: 500; color: var(--muted); }
.pp-its { min-width: 0; }
.pp-it { color: var(--ink); text-decoration: none; min-width: 0; }
.pp-it > p { margin: 0; overflow-wrap: anywhere; white-space: pre-line; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.pp-it:hover > p, .pp-it:hover .tx b { color: var(--red); }
.pp-it:focus-visible { outline: 2px solid var(--red); outline-offset: 2px; border-radius: 8px; }
.pp-it.plain > p { background: linear-gradient(180deg, #fbefdc, #f6e6cc); border-radius: 12px; }
.pp-tag { font-style: normal; font-size: 12px; color: var(--red); background: #fde8e3; border-radius: 4px; padding: 1px 6px; margin-inline-end: 6px; vertical-align: 1px; }
.pp-m { display: grid; }
.pp-m > span { position: relative; overflow: hidden; background: #efe3d1; display: block; min-width: 0; min-height: 0; }
.pp-m img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
.pp-m u { position: absolute; inset: 0; display: grid; place-items: center; background: rgba(0, 0, 0, .42); color: #fff; font-size: 22px; font-weight: 700; text-decoration: none; }
.play { position: absolute; inset: 0; margin: auto; border-radius: 50%; background: rgba(0, 0, 0, .45); color: #fff; display: grid; place-items: center; }
.secs { position: absolute; bottom: 8px; inset-inline-end: 8px; background: rgba(0, 0, 0, .6); color: #fff; font-style: normal; font-size: 12px; border-radius: 5px; padding: 1px 6px; font-variant-numeric: tabular-nums; }
.pp-card { display: flex; align-items: center; gap: 12px; padding: 10px; border-radius: 12px; background: #fbefdc; }
.pp-card .cv { position: relative; flex: none; width: 96px; aspect-ratio: 4 / 3; border-radius: 8px; overflow: hidden; background: #f1e3cf; display: grid; place-items: center; }
.pp-card .cv:empty { display: none; }
.pp-card .cv img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.pp-card .cv i { font-style: normal; font-size: 32px; }
.pp-card .tx { min-width: 0; display: grid; gap: 2px; justify-items: start; }
.pp-card .tx b { font-size: 15px; line-height: 1.45; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
.pp-card .tx small { font-size: 12.5px; color: #8a6d4f; }
.pp-card .tx small:first-child { color: var(--red); font-weight: 600; }
.pp-ft { display: flex; align-items: center; color: var(--muted); font-size: 13px; }
.pp-ft > span { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
.pp-ft svg { fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; flex: none; }
.pp-ft .on { color: var(--red); }
.pp-ft .on svg { fill: currentColor; }
.pp-ft .wait { color: #b7791f; }
.pp-ft .tp { background: #f3e6d2; border-radius: 5px; padding: 1px 7px; font-size: 12px; }

/* a phone: the pictures a square beside the words */
@media (max-width: 767px) {
  .pp { padding: 0 16px; }
  .pp-day { display: grid; grid-template-columns: 58px minmax(0, 1fr); gap: 8px; }
  .pp-day + .pp-day, .pp-it + .pp-it { border-top: 1px solid var(--line); }
  .pp-day h3 { padding-top: 15px; gap: 3px; }
  .pp-day h3 b { font-size: clamp(11px, calc(84px / var(--n)), 22px); line-height: 25px; overflow-wrap: anywhere; }
  .pp-day h3 small { font-size: 11.5px; line-height: 1.3; word-break: keep-all; }
  .pp-it { display: grid; gap: 9px; padding: 15px 0; }
  .pp-it > p { font-size: 15.5px; line-height: 1.45; align-self: start; }
  .pp-it.plain > p { padding: 11px 13px; -webkit-line-clamp: 4; line-clamp: 4; }
  .pp-it.pic { grid-template-columns: 104px minmax(0, 1fr); grid-template-rows: minmax(0, 1fr) auto; gap: 0 11px; }
  .pp-it.pic > p { grid-area: 1 / 2; }
  .pp-it.pic > .pp-ft { grid-area: 2 / 2; margin-top: 6px; }
  .pp-m { grid-area: 1 / 1 / 3 / 2; height: 104px; align-self: start; border-radius: 9px; overflow: hidden; gap: 2px; }
  .pp-m > span { aspect-ratio: auto !important; }
  .pp-m.n2, .pp-m.n3, .pp-m.n4 { grid-template-columns: 1fr 1fr; }
  .pp-m.n3, .pp-m.n4 { grid-template-rows: 1fr 1fr; }
  .pp-m.n3 > span:first-child { grid-row: span 2; }
  .pp-m u { font-size: 16px; }
  .play { width: 34px; height: 34px; }
  .play svg { width: 18px; height: 18px; }
  .secs { bottom: 5px; inset-inline-end: 5px; font-size: 11px; }
  .pp-ft { flex-wrap: wrap; gap: 4px 12px; }
  .pp-ft .far, .pp-ft .grow { display: none; }
  .pp-card .cv { width: 72px; }
}
/* an iPad and a computer: the pictures large, under the words */
@media (min-width: 768px) {
  .pp { padding: 0 24px; }
  .pp-day { display: grid; grid-template-columns: 76px minmax(0, 1fr); }
  .pp-day + .pp-day { border-top: 1px solid var(--line); }
  .pp-day h3 { padding-top: 18px; padding-inline-end: 6px; gap: 2px; }
  .pp-day h3 b { font-size: clamp(11px, calc(101px / var(--n)), 22px); line-height: 25px; }
  .pp-day h3 small { margin-inline-end: -6px; }
  .pp-day h3 small { font-size: 12.5px; }
  .pp-it { display: block; padding: 18px 0 16px; }
  .pp-it + .pp-it { border-top: 1px dashed var(--line); }
  .pp-it > p { font-size: 17px; line-height: 1.6; max-width: 40em; }
  .pp-it > p + * { margin-top: 11px; }
  .pp-it.plain > p { max-width: none; padding: 16px 18px; -webkit-line-clamp: 6; line-clamp: 6; }
  .pp-m { gap: 6px; }
  .pp-m > span { border-radius: 10px; }
  .pp-m.one > span { height: 240px; max-width: 100%; justify-self: start; }
  .pp-m.one.tall > span { height: 340px; }
  .pp-m.n2 { grid-template-columns: repeat(2, minmax(0, 337px)); }
  .pp-m.n3 { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .pp-m.n4 { grid-template-columns: repeat(4, minmax(0, 1fr)); }
  .pp-m.n2 > span, .pp-m.n3 > span { aspect-ratio: 4 / 3; }
  .pp-m.n4 > span { aspect-ratio: 6 / 5; }
  .play { width: 54px; height: 54px; }
  .pp-card { max-width: 460px; }
  .pp-ft { gap: 14px; margin-top: 11px; }
  .pp-ft .grow { flex: 1; }
}
@media (min-width: 1024px) {
  .pp { padding: 2px 26px; background: var(--paper); border-radius: 16px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
  .pp-day { grid-template-columns: 84px minmax(0, 1fr); }
  .pp-day h3 { padding-top: 20px; }
  .pp-day h3 b { font-size: clamp(11px, calc(113px / var(--n)), 25px); line-height: 29px; }
  .pp-it { padding-top: 20px; }
}
</style>
