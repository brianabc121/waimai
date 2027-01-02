<script setup lang="ts">
// The messages on an iPad or a computer (docs/IM_UX_DESIGN.md §5.10, mockup
// 10): the inbox on the left and the conversation on the right, like WhatsApp
// on the web. The address follows the conversation (/chat/<store>,
// /groups/12 …), so reloading, sharing and the browser's back all work. A
// phone sees one page at a time, as before. On 1280 or wider the open
// conversation's information is a third column, which can be put away (§6.16).
// In the window a computer's message button opens (imPop.ts) the window has
// the red bar's place, and the numbers read here go to the page under it.
import { computed, onBeforeUnmount, provide, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { t } from '../../i18n'
import { IN_PANE, aboutFits, aboutShown, openConv, setAboutShown } from '../../im/pane'
import CustomerNav from '../me/CustomerNav.vue'
import InboxView from './InboxView.vue'
import ConvAbout from './ConvAbout.vue'
import { popped, tellPage } from '../../imPop'
import { inboxCount } from '../../inboxBadge'
import { me } from '../me/me'

const route = useRoute()
const mq = typeof window.matchMedia === 'function' ? window.matchMedia('(min-width: 768px)') : null
const wide = ref(!!mq?.matches)
const mq3 = typeof window.matchMedia === 'function' ? window.matchMedia('(min-width: 1280px)') : null
const onWidth = () => { wide.value = !!mq?.matches; aboutFits.value = !!mq3?.matches }
onWidth()
mq?.addEventListener('change', onWidth)
mq3?.addEventListener('change', onWidth)
onBeforeUnmount(() => { mq?.removeEventListener('change', onWidth); mq3?.removeEventListener('change', onWidth); aboutFits.value = false })
provide(IN_PANE, wide)
// the information column: a conversation is open and there is room
const third = computed(() => aboutFits.value && aboutShown.value && !!openConv.value)

// the inbox's own address: nothing is open on the right yet
const home = computed(() => route.matched[route.matched.length - 1]?.meta.inbox === true)

// a conversation read in the window takes its number off the page's message button
if (popped) watch([inboxCount, () => me.profile?.unread], ([total, notices]) => tellPage({ unread: { total, notices } }))
</script>

<template>
  <!-- keyed: one store's or group's page is not reused for the next (review 58fcf7d M29, L43) -->
  <router-view v-if="!wide" :key="route.path" />
  <div v-else class="mlx warm" data-testid="messages-two" :data-open="home ? null : route.path">
    <CustomerNav v-if="!popped" active="messages" />
    <div class="mlx-body" :class="{ three: third }">
      <aside class="mlx-list"><InboxView /></aside>
      <section class="mlx-chat" data-testid="messages-pane">
        <div v-if="home" class="mlx-pick" data-testid="messages-pick">
          <svg viewBox="0 0 64 64" width="72" height="72" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
            <path d="M12 14h40a4 4 0 0 1 4 4v22a4 4 0 0 1-4 4H30l-10 8v-8h-8a4 4 0 0 1-4-4V18a4 4 0 0 1 4-4z" />
            <path d="M21 27h22M21 34h14" />
          </svg>
          <b>{{ t('ix.pick') }}</b>
          <span>{{ t('ix.pick_hint') }}</span>
        </div>
        <router-view v-else :key="route.path" />
      </section>
      <aside v-if="third && openConv" class="mlx-about" data-testid="messages-about">
        <ConvAbout :kind="openConv.kind" :id="openConv.id" side @close="setAboutShown(false)" />
      </aside>
    </div>
  </div>
</template>

<style>
.mlx { height: 100dvh; display: flex; flex-direction: column; background: var(--bg); overflow: hidden; }
.mlx > .cnav { flex: none; }
.mlx-body { flex: 1; min-height: 0; width: 100%; margin: 0 auto; display: grid; grid-template-columns: 340px minmax(0, 1fr);
  background: var(--paper); border-inline: 1px solid var(--line); }
/* as wide as what every page has under the bar (pageWidth.css); in the window
   over a page it fills the window */
@media (min-width: 1024px) {
  .mlx-body { grid-template-columns: 380px minmax(0, 1fr); }
  .mlx > .cnav + .mlx-body { width: calc(100% - 2 * var(--page-pad)); max-width: var(--page-w); }
}
.mlx-body.three { grid-template-columns: 320px minmax(0, 1fr) 300px; }
@media (min-width: 1600px) { .mlx-body.three { grid-template-columns: 380px minmax(0, 1fr) 340px; } }
.mlx-about { min-height: 0; overflow-y: auto; overscroll-behavior: contain; border-inline-start: 1px solid var(--line); background: var(--bg); }
.mlx-list { min-height: 0; overflow-y: auto; overscroll-behavior: contain; border-inline-end: 1px solid var(--line); background: var(--paper); }
.mlx-chat { min-height: 0; overflow-y: auto; overscroll-behavior: contain; position: relative; background: var(--bg); }
/* the pages were made to fill a phone's screen: here they fill the half */
.mlx .mlx-chat > .phone, .mlx .mlx-list > .phone { max-width: none; min-height: 0; margin: 0; padding-bottom: 0; }
.mlx .mlx-chat > .chatpage { height: 100%; }
.mlx .mlx-chat > .mepage { min-height: 100%; padding-bottom: 24px; }
.mlx-pick { height: 100%; display: grid; place-content: center; justify-items: center; gap: 8px; color: #c9b49a; text-align: center; padding: 24px; }
.mlx-pick b { color: var(--ink); font-size: 17px; font-weight: 600; }
.mlx-pick span { color: var(--muted); font-size: 13px; max-width: 280px; }
</style>
