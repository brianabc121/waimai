<script setup lang="ts">
// The plaza's frame (docs/FEED_PLAZA_DESIGN.md §7.2, brian chose "direction
// B" on 2026-12-01, mockup plaza-inbox-redesign/02): one red bar for its three
// channels 动态 · 二手闲置 · 求职招聘. On it the place (the plaza's city for
// 动态, the mall's place for the other two), a search box whose hint follows
// the channel, the way to "mine" of the channel, and the channels under them.
// Each channel keeps its own address (/plaza, /market, /jobs), so a channel
// is a link and Google still finds each page. On an iPad or a computer the
// red top bar is CustomerNav's, and this bar turns light under it.
// 新闻 is the fourth channel (docs/NEWS_DESIGN.md §5.1), after 动态; 活动
// (docs/MEETUP_DESIGN.md HZ25) the fifth, between 动态 and 新闻; 黄页
// (docs/YELLOW_PAGES_DESIGN.md HY1) the sixth and last, and the channels on a
// phone sit 20 apart so the six fit one line. 房屋 (docs/HOMES_DESIGN.md FY1)
// the seventh, after 二手闲置: on a phone 二手闲置 and 求职招聘 take their
// short names (二手, 招聘) so the seven fit one line of a 390 wide phone.
// On a computer (from 1024) there is no column on the left any more
// (docs/PLAZA_PC_DESIGN.md §21, brian chose direction A on 2026-12-16): two
// rows on top. The first (PlazaTop) is where to go: the place, the channels,
// the search, the page's button to write (#act) and "我的"; the second is how
// to look at the channel: its switch (#sort), then its kinds or filters
// (#tools), and at its end what is shown (#info, else the city's circle).
// 关注 (docs/FOLLOW_DESIGN.md GS21) is the first channel since 2026-12-25:
// what the accounts one follows wrote, wherever they are; a dot on it says
// there is something new (gold on the red bar of a phone, GS22).
// The content takes the whole width under them. The button to write is a
// floating button on a phone and an iPad.
// The cities to choose from (#cities, PlazaCities) open under the city on a
// computer and over the page from below on a phone (PLAZA_RADIUS_DESIGN §14.4).
import { computed, onMounted, watch } from 'vue'
import { customer, loginRoute } from '../../customer'
import { checkFollowDot, followDot } from '../../follows'
import { t } from '../../i18n'
import { mall } from '../../mall'
import { channels, checkChannels } from '../../plazaChannels'
import '../../plazaNav'
import '../../homesNav'
import { wide } from '../../wide'
import CustomerNav from '../me/CustomerNav.vue'
import CustomerTabs from '../me/CustomerTabs.vue'
import PlazaTop from './PlazaTop.vue'

const props = defineProps<{
  channel: 'following' | 'feed' | 'events' | 'news' | 'market' | 'homes' | 'jobs' | 'yp'
  where: string; whereId: string
  modelValue: string; query: string; placeholder: string; searchId: string
  country?: string
  // what the city takes in: at the end of the second row on a computer
  whereNote?: string
}>()
const emit = defineEmits<{ 'update:modelValue': [v: string]; search: []; clear: []; where: [] }>()

const MINE = { following: ['/me/community', 'fd.me_title', 'plaza-mine'], feed: ['/me/community', 'fd.me_title', 'plaza-mine'], events: ['/me/events', 'hz.mine_nav', 'meetups-mine'], news: ['/me/news', 'nw.mine', 'news-mine'], market: ['/me/listings', 'xz.mine', 'market-mine'], jobs: ['/me/jobs', 'jb.mine', 'jobs-mine'], yp: ['/me/directory', 'yp.mine', 'yp-mine'], homes: ['/me/homes', 'fy.mine', 'homes-mine'] } as const
const mine = computed(() => {
  const [to, label, id] = MINE[props.channel]
  return { to: customer.verified ? to : loginRoute(to), label: t(label), id }
})
const check = () => checkChannels(props.country)
onMounted(check)
// the dot on 关注: asked when a channel opens, and once someone signs in
onMounted(() => checkFollowDot())
watch(() => customer.verified, () => checkFollowDot(true))
watch(() => [props.country, mall.loc?.lat, mall.loc?.lng, mall.loc?.region?.country_code].join('|'), check)
</script>

<template>
  <div v-if="wide" class="pzf pzpc mepage warm" :data-channel="channel">
    <CustomerNav active="plaza" />
    <div class="pz-pc">
      <PlazaTop :channel="channel" :where="where" :where-id="whereId" :where-note="whereNote" @where="emit('where')">
        <template #search>
          <form class="pz-search" role="search" @submit.prevent="emit('search')">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
            <input :value="modelValue" type="search" enterkeyhint="search" maxlength="60" :placeholder="placeholder" :aria-label="placeholder" :data-testid="searchId"
              @input="emit('update:modelValue', ($event.target as HTMLInputElement).value)" />
            <button v-if="query" type="button" class="pz-x" :aria-label="t('close')" @click="emit('clear')">✕</button>
          </form>
        </template>
        <template v-if="$slots.act" #act><slot name="act" /></template>
        <template #cities><slot name="cities" /></template>
      </PlazaTop>
      <div v-if="$slots.sort || $slots.tools || $slots.info || whereNote" class="pz-row2" data-testid="plaza-row2">
        <slot name="sort" />
        <span v-if="$slots.sort && $slots.tools" class="pz-vsep" />
        <div class="pz-tools"><slot name="tools" /></div>
        <div class="pz-info"><slot name="info"><small v-if="whereNote" data-testid="plaza-city-note">{{ whereNote }}</small></slot></div>
      </div>
      <main class="pz-body">
        <slot />
      </main>
    </div>
    <slot name="after" />
  </div>
  <div v-else class="pzf mepage warm" :data-channel="channel">
    <CustomerNav active="plaza" />
    <header class="pz-top">
      <div class="pz-in">
        <div class="pz-row">
          <button type="button" class="pz-where" :data-testid="whereId" @click="emit('where')">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
            <b>{{ where }}</b>
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg>
          </button>
          <form class="pz-search" role="search" @submit.prevent="emit('search')">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
            <input :value="modelValue" type="search" enterkeyhint="search" maxlength="60" :placeholder="placeholder" :aria-label="placeholder" :data-testid="searchId"
              @input="emit('update:modelValue', ($event.target as HTMLInputElement).value)" />
            <button v-if="query" type="button" class="pz-x" :aria-label="t('close')" @click="emit('clear')">✕</button>
          </form>
          <router-link :to="mine.to" class="pz-mine" :title="mine.label" :aria-label="mine.label" :data-testid="mine.id">
            <svg v-if="channel === 'market'" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M5 8h14l-1.2 11.5H6.2zM9 8V6.5a3 3 0 0 1 6 0V8" /></svg>
            <svg v-else-if="channel === 'news'" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M6.5 4.5h11v16l-5.5-3.6-5.5 3.6z" /></svg>
            <svg v-else-if="channel === 'events'" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="4" y="5.5" width="16" height="14.5" rx="2" /><path d="M4 10h16M8.5 3.5v4M15.5 3.5v4" /></svg>
            <svg v-else-if="channel === 'homes'" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M4 11 12 4l8 7M6 9.5V20h12V9.5M10 20v-5h4v5" /></svg>
            <svg v-else-if="channel === 'yp'" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M6 4h11.5v16H6a1.5 1.5 0 0 1-1.5-1.5v-13A1.5 1.5 0 0 1 6 4zM8.5 8h6M8.5 11.5h6" /></svg>
            <svg v-else-if="channel === 'jobs'" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="3.5" y="7.5" width="17" height="12" rx="2" /><path d="M9 7.5V6a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 6v1.5M3.5 12.5h17" /></svg>
            <svg v-else viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="8.5" r="3.8" /><path d="M4.5 20c1.2-3.6 4-5.4 7.5-5.4s6.3 1.8 7.5 5.4" /></svg>
            <span class="lbl">{{ mine.label }}</span>
          </router-link>
        </div>
        <nav class="pz-chans" data-testid="plaza-channels">
          <router-link to="/plaza/following" :class="{ on: channel === 'following' }" data-testid="plaza-ch-following">{{ t('fo.nav') }}<i v-if="followDot.on && channel !== 'following'" class="dot" data-testid="plaza-follow-dot" /></router-link>
          <router-link to="/plaza" :class="{ on: channel === 'feed' }" data-testid="plaza-ch-feed">{{ t('fd.tab') }}</router-link>
          <router-link v-if="channels.events || channel === 'events'" to="/events" :class="{ on: channel === 'events' }" data-testid="plaza-ch-events">{{ t('hz.nav') }}</router-link>
          <router-link v-if="channels.news || channel === 'news'" to="/news" :class="{ on: channel === 'news' }" data-testid="plaza-ch-news">{{ t('nw.nav') }}</router-link>
          <router-link v-if="channels.market || channel === 'market'" to="/market" :class="{ on: channel === 'market' }" data-testid="plaza-ch-market">{{ t('fy.short_market') }}</router-link>
          <router-link v-if="channels.homes || channel === 'homes'" to="/homes" :class="{ on: channel === 'homes' }" data-testid="plaza-ch-homes">{{ t('fy.nav') }}</router-link>
          <router-link v-if="channels.jobs || channel === 'jobs'" to="/jobs" :class="{ on: channel === 'jobs' }" data-testid="plaza-ch-jobs">{{ t('fy.short_jobs') }}</router-link>
          <router-link v-if="channels.yp || channel === 'yp'" to="/directory" :class="{ on: channel === 'yp' }" data-testid="plaza-ch-yp">{{ t('yp.nav') }}</router-link>
        </nav>
      </div>
      <div class="pz-curve"></div>
    </header>
    <main class="pz-body">
      <div v-if="$slots.sort || $slots.tools" class="pz-sorts"><div v-if="$slots.sort" class="pz-sub"><slot name="sort" /></div><slot name="tools" /></div>
      <slot />
    </main>
    <slot name="act" />
    <slot name="cities" />
    <slot name="after" />
    <CustomerTabs active="plaza" />
  </div>
</template>

<style scoped>
.pzf { min-height: 100vh; padding-bottom: calc(var(--tabbar-h) + 28px + env(safe-area-inset-bottom)); }
.pz-top { position: sticky; top: 0; z-index: 20; background: var(--red-bg); color: #fff; }
.pz-in { padding: 4px 12px 0; }
.pz-row { display: flex; align-items: center; gap: 10px; height: 46px; min-width: 0; }
.pz-where { flex: 0 1 auto; display: inline-flex; align-items: center; gap: 3px; min-width: 0; max-width: 42%; border: 0; background: none; color: #fff; padding: 0; cursor: pointer; }
.pz-where b { font-size: 17px; font-weight: 700; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.pz-where svg { flex: none; }
.pz-where svg:first-child { opacity: .9; }
.pz-search { flex: 1 1 0; min-width: 96px; display: flex; align-items: center; gap: 6px; height: 36px; border-radius: 18px; background: rgba(255, 250, 242, .95); color: var(--muted); padding: 0 6px 0 12px; }
.pz-search input { flex: 1; min-width: 0; width: auto; height: 34px; border: 0; padding: 0; background: none; color: var(--ink); font-size: 16px; outline: none; -webkit-appearance: none; appearance: none; }
.pz-search input::placeholder { color: #a8968a; font-size: 14px; }
.pz-search input::-webkit-search-cancel-button { -webkit-appearance: none; appearance: none; }
.pz-x { flex: none; border: 0; background: none; color: var(--muted); width: 28px; height: 28px; cursor: pointer; padding: 0; }
.pz-mine { flex: none; width: 36px; height: 36px; border-radius: 50%; background: rgba(255, 246, 227, .16); color: #fff; display: grid; place-items: center; text-decoration: none; }
.pz-mine .lbl { display: none; }
.pz-chans { display: flex; gap: 20px; height: 42px; align-items: center; overflow-x: auto; scrollbar-width: none; }
.pz-chans::-webkit-scrollbar { display: none; }
.pz-chans a { position: relative; flex: none; color: rgba(255, 246, 227, .76); font-size: 16px; padding: 8px 0; white-space: nowrap; text-decoration: none; }
.pz-chans a.on { color: #fff; font-weight: 700; font-size: 17px; }
.pz-chans a.on::after { content: ""; position: absolute; left: 50%; bottom: 1px; width: 22px; height: 3px; margin-left: -11px; border-radius: 2px; background: var(--gold); }
.pz-chans a .dot { position: absolute; top: 6px; inset-inline-end: -8px; width: 7px; height: 7px; border-radius: 50%; background: var(--gold); }
.pz-curve { height: 12px; background: var(--bg); border-radius: 14px 14px 0 0; }
.pz-body { padding: 0 10px; display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; align-content: start; min-width: 0; }
@media (min-width: 768px) {
  .pzf { padding-bottom: 40px; }
  .pz-top { position: static; background: none; color: var(--ink); }
  .pz-in { padding: 18px 20px 0; }
  .pz-row { height: 44px; gap: 16px; }
  .pz-where { color: var(--ink); max-width: 30%; }
  .pz-where b { font-size: 20px; }
  .pz-search { max-width: 560px; background: var(--paper); border: 1px solid var(--line); }
  .pz-mine { margin-inline-start: auto; width: auto; height: 36px; border-radius: 999px; padding: 0 14px; gap: 6px; display: inline-flex; align-items: center; background: none; color: var(--red); box-shadow: inset 0 0 0 1px #e3cfb3; }
  .pz-mine .lbl { display: inline; font-size: 14px; white-space: nowrap; }
  .pz-chans { gap: 30px; border-bottom: 1px solid var(--line); margin-top: 6px; }
  .pz-chans a { color: var(--muted); }
  .pz-chans a.on { color: var(--red); }
  .pz-chans a .dot { background: var(--red); }
  .pz-chans a.on::after { background: var(--red); bottom: -1px; width: 100%; left: 0; margin-left: 0; }
  .pz-curve { display: none; }
  .pz-body { padding: 14px 20px 0; gap: 14px; }
}
/* a computer: the two rows, then the content as wide as the red bar above
   (docs/PLAZA_PC_DESIGN.md §21) */
.pz-pc { max-width: var(--page-max); margin: 0 auto; padding: 10px var(--page-pad) 0; }
.pzpc .pz-body { padding: 4px 0 0; gap: 14px; }
.pz-row2 { display: flex; align-items: center; gap: 10px; min-height: 58px; padding: 8px 0; min-width: 0; }
.pz-vsep { flex: none; width: 1px; height: 22px; background: var(--line); }
.pz-tools { flex: 0 1 auto; min-width: 0; display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.pz-info { flex: 1 1 0; min-width: 0; display: flex; align-items: center; justify-content: flex-end; gap: 12px; font-size: 13px; color: var(--muted); }
.pz-info > small, .pz-info > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; }
/* the search takes what the row leaves, up to 320: the city's name is not cut
   while the search is wider than its least ("M…" in brian's screenshot of 活动,
   2026-12-29); only then the city gives way. It takes it before the space
   before it (.pzt-grow) does. */
.pzpc .pz-search { flex: 1000 1 0; max-width: 320px; min-width: 160px; height: 38px; background: var(--paper); border: 1px solid var(--line); }
.pzpc .pz-search input { font-size: 14px; }
@media (max-width: 1279px) {
  .pz-pc { padding-top: 6px; }
  .pzpc .pz-search { max-width: 220px; min-width: 130px; }
}
/* the jobs: the industries have the row's room, the filters are at its end,
   under it when a language's words leave the industries too little
   (docs/JOBS_PAGE_DESIGN.md §3) */
.pzpc[data-channel=jobs] .pz-row2 { flex-wrap: wrap; }
.pzpc[data-channel=jobs] .pz-tools { flex: 1 1 260px; flex-wrap: nowrap; }
.pzpc[data-channel=jobs] .pz-info { flex: 0 1 auto; flex-wrap: wrap; gap: 8px; margin-inline-start: auto; }
</style>

<style>
/* what the three channels share under the bar: the small switch (推荐 · 最新 ·
   关注, 附近 · 最新 · …), the row of kinds, the button at the corner */
.pzf .pz-sub { display: flex; align-items: center; gap: 8px; min-width: 0; }
.pzf .pz-seg { display: flex; flex: none; background: #efe3d0; border-radius: 10px; padding: 3px; }
.pzf .pz-seg button { border: 0; background: none; min-height: 0; font-size: 13.5px; line-height: 1.4; padding: 4px 12px; border-radius: 8px; color: #6f5a4b; cursor: pointer; white-space: nowrap; }
.pzf .pz-seg button.on { background: #fff; color: var(--red); font-weight: 700; box-shadow: 0 1px 3px rgba(90, 40, 15, .12); }
.pzf .pz-end { margin-inline-start: auto; display: flex; align-items: center; gap: 8px; min-width: 0; font-size: 13px; color: var(--muted); }
.pzf .pz-end > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pzf .pz-filter { flex: none; display: inline-flex; align-items: center; gap: 3px; border: 0; background: none; padding: 4px 0; color: #6f5a4b; font-size: 13.5px; cursor: pointer; }
.pzf .pz-filter.on { color: var(--red); font-weight: 700; }
.pzf .pz-chips { display: flex; gap: 4px; overflow-x: auto; scrollbar-width: none; margin: 0 -2px; }
.pzf .pz-chips::-webkit-scrollbar { display: none; }
.pzf .pz-chips button { flex: none; border: 0; background: none; min-height: 0; color: #6f5a4b; font-size: 14px; line-height: 1.4; padding: 4px 12px; border-radius: 999px; cursor: pointer; white-space: nowrap; }
.pzf .pz-chips button.on { background: var(--gold-soft); color: var(--red-deep); font-weight: 700; }
.pzf .pz-fab { position: fixed; inset-inline-end: 16px; bottom: calc(var(--tabbar-h) + 18px + var(--video-pill, 0px) + env(safe-area-inset-bottom)); z-index: 24; display: inline-flex; align-items: center; gap: 5px; border: 0; border-radius: 999px; background: var(--red); color: #fff; font-size: 15px; font-weight: 700; padding: 10px 17px 10px 14px; box-shadow: 0 6px 16px rgba(143, 37, 27, .35), inset 0 0 0 1.5px rgba(244, 207, 115, .6); cursor: pointer; }
.pzf .pz-note { display: flex; align-items: center; gap: 8px; font-size: 12.5px; color: #8a6d4f; padding: 7px 10px; border-radius: 10px; background: rgba(251, 231, 179, .45); border: 1px dashed #e7c98e; }
.pzf .pz-note svg { flex: none; color: #c9962b; }
.pzf .pz-empty { display: grid; justify-items: center; text-align: center; gap: 6px; padding: 26px 18px 10px; color: var(--muted); font-size: 13px; line-height: 1.6; }
.pzf .pz-empty h3 { margin: 0; font-size: 16px; color: var(--ink); }
.pzf .pz-empty p { margin: 0; }
.pzf .pz-empty .acts { display: flex; flex-wrap: wrap; justify-content: center; gap: 10px; margin-top: 8px; }
/* the switch and the kinds: one under the other on a phone, one row from an
   iPad up, the kinds first (docs/PLAZA_PC_DESIGN.md §12) */
.pzf .pz-sorts { display: grid; gap: 10px; min-width: 0; }
@media (min-width: 768px) {
  .pzf .pz-sorts { display: flex; align-items: center; gap: 12px; }
  .pzf .pz-sorts > .pz-sub { order: 2; flex: none; }
  .pzf .pz-sorts > :not(.pz-sub) { flex: 1 1 auto; min-width: 0; }
}
/* the cards and buttons of the customer's pages (as MePage has them; the
   channels do not load MePage) */
.pzf .card { border: 0; border-radius: 12px; padding: 12px 14px; background: var(--paper); box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
.pzf .btn { border-radius: 999px; background: none; border-color: #d9c7ae; font-weight: 500; min-height: 36px; padding: 7px 16px; }
.pzf .btn.small { min-height: 28px; padding: 3px 12px; font-size: 12px; }
.pzf .btn.primary { background: var(--red); border-color: var(--red); color: #fff; }
.pzf .btn.primary:hover:not(:disabled) { background: var(--red-deep); }
.pzf .btn.gold { background: var(--gold); border-color: var(--gold); color: var(--red-deep); font-weight: 700; }
.pzf .btn.link { border: 0; min-height: 0; padding: 4px; }
.pzf .banner { font-size: 13px; }
@media (min-width: 768px) {
  .pzf .pz-fab { bottom: calc(32px + var(--video-pill, 0px)); inset-inline-end: 24px; }
}
/* a computer: the button to write sits in the first row, beside the search */
.pzf .pzt-act .pz-fab { position: static; height: 38px; padding: 0 18px 0 14px; font-size: 15px; box-shadow: 0 3px 10px rgba(143, 37, 27, .22), inset 0 0 0 1.5px rgba(244, 207, 115, .55); white-space: nowrap; }
.pzf .pzt-act .pz-fab:hover { background: var(--red-deep); }
/* the second row: the kinds keep to one line beside the switch */
.pzf.pzpc .pz-row2 .pz-chips { flex-wrap: nowrap; margin: 0; }
.pzf.pzpc .pz-row2 .pz-seg { flex: none; }
.pzf.pzpc .pz-tools > .pz-chips { min-width: 0; }
.pzf .pz-reset { flex: none; border: 0; background: none; min-height: 0; padding: 2px 0; color: var(--red); font: inherit; font-size: 13px; cursor: pointer; white-space: nowrap; }
</style>
