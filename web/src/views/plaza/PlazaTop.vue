<script setup lang="ts">
// The plaza's first row on a computer (docs/PLAZA_PC_DESIGN.md §21, brian
// chose direction A on 2026-12-16, 效果图 plaza-simple-screens/03): where
// one is looking (the city, with the way to change it), the channels side by
// side (活动 since docs/MEETUP_DESIGN.md HZ25, 黄页 the sixth and last since
// docs/YELLOW_PAGES_DESIGN.md HY1, 房屋 after 二手闲置 since docs/HOMES_DESIGN.md
// FY1) with the one open underlined, then the search, the page's
// button to write (发言 · 发闲置 · 发招聘; the news has none) and "我的".
// It took the place of the column on the left, whose city card, channels,
// filters and "mine" made the page too busy. Each channel keeps its own
// address (/plaza, /news, /market, /homes, /jobs, /directory); a channel the country turned off
// is not shown, unless it is the one open.
// 关注 is the first channel (docs/FOLLOW_DESIGN.md GS21, GS22): what the
// accounts one follows wrote, with a dot when there is something new.
import { computed } from 'vue'
import { followDot } from '../../follows'
import { t } from '../../i18n'
import { channels } from '../../plazaChannels'
import '../../plazaNav'
import '../../homesNav'
import PlazaMine from './PlazaMine.vue'

const props = defineProps<{ channel: 'following' | 'feed' | 'events' | 'news' | 'market' | 'homes' | 'jobs' | 'yp'; where: string; whereId?: string; whereNote?: string }>()
const emit = defineEmits<{ where: [] }>()
const shown = computed(() => [
  { k: 'following', to: '/plaza/following', label: t('fo.nav'), id: 'plaza-ch-following', on: true, dot: followDot.on && props.channel !== 'following' },
  { k: 'feed', to: '/plaza', label: t('fd.tab'), id: 'plaza-ch-feed', on: true },
  { k: 'events', to: '/events', label: t('hz.nav'), id: 'plaza-ch-events', on: channels.events },
  { k: 'news', to: '/news', label: t('nw.nav'), id: 'plaza-ch-news', on: channels.news },
  { k: 'market', to: '/market', label: t('xz.nav'), id: 'plaza-ch-market', on: channels.market },
  { k: 'homes', to: '/homes', label: t('fy.nav'), id: 'plaza-ch-homes', on: channels.homes },
  { k: 'jobs', to: '/jobs', label: t('jb.nav'), id: 'plaza-ch-jobs', on: channels.jobs },
  { k: 'yp', to: '/directory', label: t('yp.nav'), id: 'plaza-ch-yp', on: channels.yp },
].filter(c => c.on || c.k === props.channel))
</script>

<template>
  <div class="pzt" data-testid="plaza-top">
    <div class="pzt-where">
      <button type="button" class="pzt-city" :title="whereNote || where" :data-testid="whereId" @click="emit('where')">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
        <b>{{ where }}</b>
        <svg class="dn" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg>
      </button>
      <slot name="cities" />
    </div>
    <span class="pzt-sep" />
    <nav class="pzt-chans" data-testid="plaza-channels">
      <router-link v-for="c in shown" :key="c.k" :to="c.to" :class="{ on: channel === c.k }" :aria-current="channel === c.k ? 'page' : undefined" :data-testid="c.id">{{ c.label }}<i v-if="'dot' in c && c.dot" class="dot" data-testid="plaza-follow-dot" /></router-link>
    </nav>
    <span class="pzt-grow" />
    <slot name="search" />
    <div v-if="$slots.act" class="pzt-act"><slot name="act" /></div>
    <PlazaMine :channel="channel" />
  </div>
</template>

<style scoped>
.pzt { display: flex; align-items: center; gap: 14px; min-height: 60px; border-bottom: 1px solid var(--line); min-width: 0; }
.pzt-where { position: relative; flex: 0 1 auto; min-width: 0; max-width: 220px; display: flex; }
.pzt-city { min-width: 0; display: inline-flex; align-items: center; gap: 6px; height: 38px; min-height: 0; padding: 0 12px 0 10px; border: 0; border-radius: 999px; background: var(--paper); box-shadow: 0 2px 8px rgba(90, 40, 15, .08), inset 0 0 0 1px #ecdcc4; color: var(--red); font: inherit; cursor: pointer; }
.pzt-city b { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 16px; color: var(--ink); }
.pzt-city svg { flex: none; }
.pzt-city .dn { color: var(--muted); }
.pzt-city:hover { box-shadow: 0 2px 8px rgba(90, 40, 15, .08), inset 0 0 0 1px #d9be92; }
.pzt-sep { flex: none; width: 1px; height: 22px; background: var(--line); }
.pzt-chans { flex: none; display: flex; align-items: stretch; gap: 28px; align-self: stretch; }
.pzt-chans a { position: relative; display: flex; align-items: center; font-size: 16.5px; color: #6b5444; white-space: nowrap; text-decoration: none; }
.pzt-chans a:hover { color: var(--red); }
.pzt-chans a.on { color: var(--red); font-weight: 700; }
.pzt-chans a.on::after { content: ""; position: absolute; inset-inline: 0; bottom: -1px; height: 3px; border-radius: 2px; background: var(--red); }
.pzt-chans a .dot { position: absolute; top: 50%; inset-inline-end: -9px; margin-top: -13px; width: 7px; height: 7px; border-radius: 50%; background: var(--red); }
.pzt-grow { flex: 1 1 0; min-width: 0; }
.pzt-act { flex: none; display: flex; }
@media (max-width: 1279px) {
  .pzt { gap: 12px; }
  .pzt-chans { gap: 20px; }
  .pzt-chans a { font-size: 15.5px; }
  .pzt-where { max-width: 170px; }
}
</style>
