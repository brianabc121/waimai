<script setup lang="ts">
// How the customer's own pages sit on a wider screen. A phone sees only the
// page. An iPad adds the red top bar and centres the page. A computer adds the
// list of every page of "me" on the left, and the page fills the rest.
import { defineAsyncComponent, onMounted } from 'vue'
import { inPane } from '../../im/pane'
import CustomerNav from './CustomerNav.vue'
import MeSide from './MeSide.vue'
import { loadProfile, me } from './me'

// solo: a page that is not one of "me" (booking at a store) goes without the list
defineProps<{ active: 'home' | 'plaza' | 'messages' | 'orders' | 'me'; solo?: boolean }>()
// the bar and the side show who is logged in, also on pages that do not load it themselves
onMounted(() => { if (!me.profile && window.matchMedia('(min-width: 768px)').matches) void loadProfile().catch(() => null) })
// in the messages' two halves the bar is already above and the inbox on the left
const pane = inPane()
// a level they went up to is cheered once (docs/USER_LEVEL_DESIGN.md §9.3); loaded only then
const LevelCheer = defineAsyncComponent(() => import('../../level/LevelCheer.vue'))
</script>

<template>
  <slot v-if="pane" />
  <template v-else>
    <CustomerNav :active="active" />
    <div class="cframe" :class="{ solo }">
      <MeSide v-if="!solo" />
      <div class="cf-main"><slot /></div>
    </div>
    <LevelCheer v-if="me.profile?.lv_cheer" />
  </template>
</template>

<style>
.cf-main { min-width: 0; }
@media (min-width: 768px) {
  .cframe { max-width: 760px; margin: 0 auto; padding: 18px 20px 0; }
}
@media (min-width: 1024px) {
  .cframe { max-width: var(--page-max); padding: 20px var(--page-pad) 0; display: grid; grid-template-columns: 220px minmax(0, 1fr); gap: 24px; align-items: start; }
  .cframe.solo { display: block; }
}
@media (min-width: 1600px) {
  .cframe { grid-template-columns: 240px minmax(0, 1fr); gap: 28px; }
}
</style>
