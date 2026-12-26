<script setup lang="ts">
// "我的 ▾" at the end of the plaza's top row on a computer
// (docs/PLAZA_PC_DESIGN.md §21, 效果图 plaza-simple-screens/03): one menu for
// what is one's own in every channel (what one wrote, one's listings, one's
// applications and seeker card, the jobs one posts, the stories one keeps),
// then the people one blocked, privacy and the rules. The same menu on
// every channel; a channel a country has turned off is left out.
import { computed, ref } from 'vue'
import { customer, loginRoute } from '../../customer'
import { t } from '../../i18n'
// the menu's words live with each channel: load them all, the menu shows every channel
import '../../jobs'
import '../../market'
import '../../meetups'
import '../../news'
import '../../plaza'
import '../../posts'
import '../../yp'
import '../../follows'
import '../../homesNav'
import { channels } from '../../plazaChannels'
import { usePop } from './pop'

const props = defineProps<{ channel: 'following' | 'feed' | 'events' | 'news' | 'market' | 'homes' | 'jobs' | 'yp' }>()
const root = ref<HTMLElement | null>(null)
const open = usePop(root)

const ICON: Record<string, string> = {
  rec: 'M5 4.5h14v15H5zM8.5 9h7M8.5 12.5h7M8.5 16h4',
  cal: 'M4 5.5h16V20H4zM4 10h16M8.5 3.5v4M15.5 3.5v4',
  market: 'M5 8h14l-1.2 11.5H6.2zM9 8V6.5a3 3 0 0 1 6 0V8',
  jobs: 'M3.5 7.5h17v12h-17zM9 7.5V6a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 6v1.5M3.5 12.5h17',
  card: 'M3 5h18v14H3zM14.5 10h4M14.5 13.5h3M5.8 16.2c.7-1.6 1.8-2.4 3.2-2.4s2.5.8 3.2 2.4M9 8.8a2.2 2.2 0 1 0 0 4.4 2.2 2.2 0 0 0 0-4.4z',
  horn: 'M4 10v4h3l6 4V6L7 10zM17 9a4 4 0 0 1 0 6',
  mark: 'M6.5 4.5h11v16l-5.5-3.6-5.5 3.6z',
  block: 'M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16zM6.5 6.5l11 11',
  lock: 'M5 10.5h14v10H5zM8 10.5V8a4 4 0 0 1 8 0v2.5',
  book: 'M6 4h11.5v16H6a1.5 1.5 0 0 1-1.5-1.5v-13A1.5 1.5 0 0 1 6 4zM8.5 8h6M8.5 11.5h6',
  people: 'M9 11.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20c.8-3.4 3.2-5.2 6.500-5.200s5.700 1.800 6.500 5.200M16 4.800a3.500 3.500 0 0 1 0 6.400M18.200 15.200c1.700.800 2.800 2.400 3.300 4.800',
  house: 'M4 11 12 4l8 7M6 9.5V20h12V9.5M10 20v-5h4v5',
}
// [where, text, its id for the tests, icon, the channel it belongs to]
const OWN: [string, string, string, string, string][] = [
  ['/me/community', 'fd.me_title', 'plaza-mine', 'rec', 'feed'],
  ['/me/saves', 'fd.saves', 'mine-saves', 'mark', 'feed'],
  ['/plaza/following/list', 'fo.list', 'mine-follows', 'people', 'feed'],
  ['/me/events', 'hz.mine_nav', 'meetups-mine', 'cal', 'events'],
  ['/me/listings', 'xz.mine', 'market-mine', 'market', 'market'],
  ['/me/homes', 'fy.mine', 'homes-mine', 'house', 'homes'],
  ['/me/jobs', 'jb.mine', 'jobs-mine', 'jobs', 'jobs'],
  ['/me/jobs/card', 'jb.card', 'mine-seeker-card', 'card', 'jobs'],
  ['/me/hiring', 'hp.nav', 'mine-my-hiring', 'horn', 'jobs'],
  ['/me/news', 'nw.mine', 'news-mine', 'mark', 'news'],
  ['/me/directory', 'yp.mine', 'yp-mine', 'book', 'yp'],
]
const SET: [string, string, string, string][] = [
  ['/me/blocks', 'pz.blocklist', 'mine-blocks', 'block'],
  ['/me/privacy', 'pz.privacy', 'mine-privacy', 'lock'],
]
const shown = (c: string) => c === 'feed' || c === props.channel || channels[c as 'news' | 'market' | 'jobs' | 'events' | 'yp' | 'homes']
const go = (to: string) => customer.verified ? to : loginRoute(to)
const own = computed(() => OWN.filter(o => shown(o[4])).map(([to, label, id, icon]) => ({ to: go(to), label: t(label), id, icon })))
const set = computed(() => SET.map(([to, label, id, icon]) => ({ to: go(to), label: t(label), id, icon })))
</script>

<template>
  <div ref="root" class="pzm" :class="{ open }">
    <button type="button" class="pzm-b" :aria-expanded="open" aria-haspopup="menu" data-testid="plaza-me" @click="open = !open">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="12" cy="8.5" r="3.8" /><path d="M4.5 20c1.2-3.6 4-5.4 7.5-5.4s6.3 1.8 7.5 5.4" /></svg>
      <span>{{ t('me.me') }}</span>
      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg>
    </button>
    <nav v-if="open" class="pzm-p" role="menu" data-testid="plaza-me-menu" @click="open = false">
      <router-link v-for="m in own" :key="m.id" :to="m.to" role="menuitem" :data-testid="m.id">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="ICON[m.icon]" /></svg>{{ m.label }}</router-link>
      <hr />
      <router-link v-for="m in set" :key="m.id" :to="m.to" role="menuitem" :data-testid="m.id">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="ICON[m.icon]" /></svg>{{ m.label }}</router-link>
      <hr />
      <p class="pzm-foot">
        <router-link to="/me/rules" role="menuitem" data-testid="mine-rules">{{ t('pz.rules') }}</router-link>
        <router-link v-if="channel === 'news'" to="/news/policy" role="menuitem">{{ t('nw.policy') }}</router-link>
      </p>
    </nav>
  </div>
</template>

<style scoped>
.pzm { position: relative; flex: none; }
.pzm-b { display: inline-flex; align-items: center; gap: 6px; height: 38px; min-height: 0; padding: 0 12px 0 14px; border: 0; border-radius: 999px; background: none; color: var(--red); box-shadow: inset 0 0 0 1px #e3cfb3; font: inherit; font-size: 14px; white-space: nowrap; cursor: pointer; }
.pzm-b:hover, .pzm.open .pzm-b { background: var(--gold-soft); box-shadow: inset 0 0 0 1px #e8c97e; }
.pzm-p { position: absolute; top: calc(100% + 8px); inset-inline-end: 0; z-index: 45; width: 240px; display: grid; padding: 8px; border-radius: 14px; background: #fff; box-shadow: 0 12px 36px rgba(60, 30, 10, .22), 0 0 0 1px rgba(90, 40, 15, .06); }
.pzm-p a { display: flex; align-items: center; gap: 10px; min-height: 38px; padding: 6px 10px; border-radius: 9px; color: #4b3528; font-size: 14px; line-height: 1.35; text-decoration: none; overflow-wrap: anywhere; }
.pzm-p a svg { flex: none; color: #a48a73; }
.pzm-p a:hover, .pzm-p a:focus-visible { background: var(--gold-soft); color: var(--red-deep); }
.pzm-p hr { border: 0; border-top: 1px solid #f0e4d3; margin: 6px 4px; }
.pzm-foot { margin: 0; display: flex; flex-wrap: wrap; gap: 0 14px; padding: 0 2px; }
.pzm-foot a { min-height: 30px; padding: 4px 8px; font-size: 12.5px; color: var(--muted); }
</style>
