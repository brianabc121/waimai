<script setup lang="ts">
// The plaza's left column on a computer (docs/PLAZA_PC_DESIGN.md §5, 效果图
// 02): the city and the way to change it, the button to write (发言 /
// 发闲置), the four channels one under another, what a channel lets one
// narrow its list by, and "mine". It stays in view as the page scrolls
// (sticky). A phone and an iPad held upright keep the bar on top instead.
import { computed } from 'vue'
import { customer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { channels } from '../../plazaChannels'

const props = defineProps<{
  channel: 'feed' | 'news' | 'market' | 'jobs'
  where: string; whereId?: string; whereNote?: string
}>()
const emit = defineEmits<{ where: [] }>()

// what "mine" holds in each channel; the first is the one the bar had
const MINE: Record<string, [string, string, string][]> = {
  feed: [['/me/community', 'fd.me_title', 'plaza-mine'], ['/me/blocks', 'pz.blocklist', 'rail-blocks'], ['/me/privacy', 'pz.privacy', 'rail-privacy']],
  news: [['/me/news', 'nw.mine', 'news-mine']],
  market: [['/me/listings', 'xz.mine', 'market-mine']],
  jobs: [['/me/jobs', 'jb.mine', 'jobs-mine'], ['/me/jobs/card', 'jb.card', 'rail-seeker-card'], ['/me/hiring', 'hp.nav', 'rail-my-hiring']],
}
const mine = computed(() => MINE[props.channel].map(([to, label, id]) => ({ to: customer.verified ? to : loginRoute(to), label: t(label), id })))
const shown = computed(() => [
  { k: 'feed', to: '/plaza', label: t('fd.tab'), id: 'plaza-ch-feed', on: true },
  { k: 'news', to: '/news', label: t('nw.nav'), id: 'plaza-ch-news', on: channels.news },
  { k: 'market', to: '/market', label: t('xz.nav'), id: 'plaza-ch-market', on: channels.market },
  { k: 'jobs', to: '/jobs', label: t('jb.nav'), id: 'plaza-ch-jobs', on: channels.jobs },
].filter(c => c.on || c.k === props.channel))
const ICON: Record<string, string> = {
  feed: 'M4.5 5.5h6v6h-6zM13.5 5.5h6v4h-6zM13.5 12.5h6v6h-6zM4.5 14.5h6v4h-6z',
  news: 'M5 5h11v14H6.5A1.5 1.5 0 0 1 5 17.5zM16 9h3v8.5a1.5 1.5 0 0 1-3 0M8 9h5M8 12.5h5M8 16h3',
  market: 'M5 8h14l-1.2 11.5H6.2zM9 8V6.5a3 3 0 0 1 6 0V8',
  jobs: 'M3.5 7.5h17v12h-17zM9 7.5V6a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 6v1.5M3.5 12.5h17',
}
</script>

<template>
  <aside class="pz-rail" data-testid="plaza-rail">
    <div class="rl-in">
      <section class="rl-city">
        <div class="rl-where">
          <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
          <b :title="where">{{ where }}</b>
          <button type="button" class="rl-switch" :data-testid="whereId" @click="emit('where')">{{ t('pz.switch') }}</button>
        </div>
        <small v-if="whereNote" data-testid="rail-city-note">{{ whereNote }}</small>
      </section>
      <div v-if="$slots.act" class="rl-act"><slot name="act" /></div>
      <nav class="rl-chans" data-testid="plaza-channels">
        <router-link v-for="c in shown" :key="c.k" :to="c.to" :class="{ on: channel === c.k }" :data-testid="c.id">
          <svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round"><path :d="ICON[c.k]" /></svg>
          <span>{{ c.label }}</span>
        </router-link>
      </nav>
      <slot name="rail" />
      <section class="rl-mine">
        <h4>{{ t('me.me') }}</h4>
        <router-link v-for="m in mine" :key="m.id" :to="m.to" :data-testid="m.id">{{ m.label }}</router-link>
      </section>
      <p class="rl-foot">
        <router-link to="/me/rules">{{ t('pz.rules') }}</router-link>
        <router-link v-if="channel === 'news'" to="/news/policy">{{ t('nw.policy') }}</router-link>
      </p>
    </div>
  </aside>
</template>

<style scoped>
/* it stays in view as the page goes down (it is the grid's item, so it can) */
.pz-rail { min-width: 0; position: sticky; top: 16px; align-self: start; max-height: calc(100vh - 32px); overflow-y: auto; scrollbar-width: thin; }
.rl-in { display: grid; gap: 14px; padding-bottom: 8px; }
.rl-city { background: var(--paper); border-radius: 14px; padding: 12px 14px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); display: grid; gap: 4px; }
.rl-where { display: flex; align-items: center; gap: 6px; min-width: 0; color: var(--red); }
.rl-where svg { flex: none; }
.rl-where b { flex: 1; min-width: 0; font-size: 17px; color: var(--ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rl-switch { flex: none; border: 1px solid #e3cfb3; background: none; color: var(--red); border-radius: 999px; font-size: 12px; padding: 2px 10px; cursor: pointer; min-height: 0; line-height: 1.5; }
.rl-switch:hover { background: var(--gold-soft); }
.rl-city small { color: var(--muted); font-size: 12px; line-height: 1.5; overflow-wrap: anywhere; }
.rl-act { display: grid; }
.rl-chans { display: grid; gap: 2px; }
.rl-chans a { display: flex; align-items: center; gap: 10px; min-height: 40px; padding: 6px 12px; border-radius: 10px; color: #5d4637; font-size: 15px; text-decoration: none; }
.rl-chans a span { min-width: 0; overflow-wrap: anywhere; line-height: 1.3; }
.rl-chans a svg { flex: none; color: #a48a73; }
.rl-chans a:hover { background: rgba(251, 231, 179, .45); }
.rl-chans a.on { background: var(--gold-soft); color: var(--red-deep); font-weight: 700; }
.rl-chans a.on svg { color: var(--red); }
.rl-mine { display: grid; gap: 2px; border-top: 1px solid var(--line); padding-top: 10px; }
.rl-mine h4 { margin: 0 0 4px; padding: 0 12px; font-size: 12px; font-weight: 500; color: var(--muted); }
.rl-mine a { padding: 6px 12px; border-radius: 8px; color: #5d4637; font-size: 14px; text-decoration: none; line-height: 1.35; overflow-wrap: anywhere; }
.rl-mine a:hover { background: rgba(251, 231, 179, .45); color: var(--red); }
.rl-foot { margin: 0; padding: 0 12px; display: flex; flex-wrap: wrap; gap: 4px 12px; font-size: 12px; }
.rl-foot a { color: var(--muted); text-decoration: none; }
.rl-foot a:hover { color: var(--red); }
</style>
