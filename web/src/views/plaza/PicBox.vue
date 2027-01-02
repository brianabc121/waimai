<script setup lang="ts">
// The pictures on the left of a post's or a listing's page on an iPad or a
// computer (docs/POST_PAGE_DESIGN.md §3): one large, the whole of it, with
// the same one blurred behind where its shape is another than the box's;
// ‹ › and "1 / 3" on it, the small ones in a row under it. A press on it is
// to see it full screen (zoom). Something else in its place, as a video, in
// the slot. --box-h: how tall it may be, for the page's buttons to stay in sight.
import { t } from '../../i18n'

const props = defineProps<{ media: { t?: string; url: string }[]; shape: number; tid: string; dark?: boolean }>()
const at = defineModel<number>('at', { required: true })
const emit = defineEmits<{ zoom: [] }>()
const turn = (d: number) => { at.value = (at.value + d + props.media.length) % props.media.length }
</script>

<template>
  <div class="pb" :class="{ dark, many: media.length > 1 }" :style="{ aspectRatio: String(shape) }" :data-testid="tid">
    <slot>
      <button v-if="media[at]" type="button" class="pic" :aria-label="t('pz.zoom')" @click="emit('zoom')"><img class="fill" :src="media[at].url" alt="" aria-hidden="true" /><img :src="media[at].url" alt="" /></button>
    </slot>
    <template v-if="media.length > 1">
      <button type="button" class="turn prev" aria-label="‹" :data-testid="`${tid}-prev`" @click="turn(-1)">‹</button>
      <button type="button" class="turn next" aria-label="›" :data-testid="`${tid}-next`" @click="turn(1)">›</button>
      <span class="count" :data-testid="`${tid}-count`">{{ at + 1 }} / {{ media.length }}</span>
    </template>
  </div>
  <div v-if="media.length > 1" class="thumbs">
    <button v-for="(m, i) in media" :key="i" type="button" :class="{ on: i === at }" :aria-label="`${i + 1} / ${media.length}`" :aria-current="i === at" :data-testid="`${tid}-thumb`" @click="at = i">
      <i v-if="m.t === 'video'" aria-hidden="true">▶</i><img v-else v-small="130" :src="m.url" alt="" /></button>
  </div>
</template>

<style scoped>
.pb { position: relative; width: 100%; max-height: var(--box-h, calc(100vh - 236px)); min-height: 240px; border-radius: 12px; background: #f3e7d4; display: grid; place-items: center; overflow: hidden; }
.pb.many { max-height: calc(var(--box-h, calc(100vh - 236px)) - 75px); }
.pb.dark { background: #17100c; }
.pic { border: 0; padding: 0; background: none; width: 100%; height: 100%; min-height: 0; cursor: zoom-in; display: block; }
.pic img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; display: block; }
.pic .fill { object-fit: cover; filter: blur(28px) brightness(.92); transform: scale(1.15); }
.turn { position: absolute; top: 50%; width: 38px; height: 38px; margin-top: -19px; border: 0; border-radius: 50%; background: rgba(255, 250, 242, .9); color: var(--ink); font-size: 24px; line-height: 1; cursor: pointer; display: grid; place-items: center; box-shadow: 0 2px 8px rgba(0, 0, 0, .2); }
.turn.prev { inset-inline-start: 12px; }
.turn.next { inset-inline-end: 12px; }
.count { position: absolute; bottom: 12px; inset-inline-end: 12px; border-radius: 999px; padding: 2px 11px; background: rgba(36, 20, 12, .62); color: #fff; font-size: 13px; }
.thumbs { display: flex; gap: 10px; margin-top: 12px; }
.thumbs button { flex: 0 1 84px; min-width: 0; aspect-ratio: 4 / 3; border: 0; padding: 0; border-radius: 8px; overflow: hidden; background: #f1e7da; opacity: .72; cursor: pointer; display: grid; place-items: center; }
.thumbs button:hover { opacity: 1; }
.thumbs button.on { opacity: 1; outline: 2px solid var(--red); outline-offset: 2px; }
.thumbs img { width: 100%; height: 100%; object-fit: cover; display: block; }
.thumbs i { font-style: normal; color: var(--muted); }
</style>
