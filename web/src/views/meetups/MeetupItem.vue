<script setup lang="ts">
// One meetup in a list (docs/MEETUP_DESIGN.md HZ28, 效果图 04): its cover
// (or its kind's colour), when on its place's clock, the title, where and
// how far, how many go and how far it got, the cost. A store's has "商家" on
// its cover; the one looking's place in it is a tag.
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { t } from '../../i18n'
import { catLook, countText, doneText, feeText, meetupPath, mineText, phaseText, placeText, progressText, whenText, type MeetupCard } from '../../meetups'

// still: not a link (the back office's preview of one being written)
const props = defineProps<{ m: MeetupCard; to?: string; still?: boolean }>()
const look = computed(() => catLook(props.m.category))
const stopped = computed(() => ['done', 'cancelled', 'removed', 'folded'].includes(props.m.phase))
const note = computed(() => doneText(props.m) || phaseText(props.m) || progressText(props.m))
</script>

<template>
  <component :is="still ? 'div' : RouterLink" :to="still ? undefined : to ?? meetupPath(m)" class="mi" :class="{ stopped }" data-testid="meetup-item" :data-code="m.code" :data-phase="m.phase">
    <span class="cv" :style="m.cover ? {} : { background: look.bg }">
      <img v-small="130" v-if="m.cover" :src="m.cover" alt="" loading="lazy" decoding="async" /><i v-else aria-hidden="true">{{ look.icon }}</i>
      <em v-if="m.host_kind === 'brand'" class="store">{{ t('hz.store_mark') }}</em>
    </span>
    <span class="bd">
      <small class="when">{{ whenText(m) }}</small>
      <b class="tt">{{ m.title }}</b>
      <small class="pl">{{ placeText(m) }}</small>
      <span class="pg"><b>{{ countText(m) }}</b><span v-if="note" :class="{ on: m.on, need: !m.on && !stopped }" data-testid="meetup-item-note">· {{ note }}</span></span>
      <small class="fee">{{ feeText(m) }}<template v-if="m.mine"> · <i class="mine" data-testid="meetup-item-mine">{{ mineText(m) }}</i></template></small>
    </span>
  </component>
</template>

<style scoped>
.mi { display: flex; gap: 12px; padding: 10px; background: var(--paper); border-radius: 12px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); color: var(--ink); text-decoration: none; min-width: 0; }
.mi:hover { box-shadow: 0 4px 14px rgba(90, 40, 15, .12); }
.cv { position: relative; flex: none; width: 96px; height: 96px; border-radius: 10px; overflow: hidden; display: grid; place-items: center; background: #f1e3cf; }
.cv img { width: 100%; height: 100%; object-fit: cover; display: block; }
.cv i { font-style: normal; font-size: 40px; line-height: 1; filter: drop-shadow(0 2px 3px rgba(0, 0, 0, .2)); }
.store { position: absolute; top: 6px; inset-inline-start: 6px; font-style: normal; font-size: 11px; font-weight: 700; color: var(--red-deep, #7a1f17); background: var(--gold, #f4cf73); border-radius: 4px; padding: 0 5px; line-height: 18px; }
.bd { flex: 1; min-width: 0; display: grid; gap: 2px; align-content: start; }
.when { color: var(--red); font-weight: 600; font-size: 13px; }
.tt { font-size: 15.5px; line-height: 1.4; overflow: hidden; text-overflow: ellipsis; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow-wrap: anywhere; }
.pl, .fee { color: var(--muted); font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pg { font-size: 13px; display: flex; gap: 4px; flex-wrap: wrap; }
.pg b { font-weight: 600; }
.pg .need { color: var(--red); }
.pg .on { color: #23784b; }
.mine { font-style: normal; color: #23784b; font-weight: 600; }
.stopped .cv { filter: grayscale(.6); opacity: .8; }
.stopped .when { color: var(--muted); }
</style>
