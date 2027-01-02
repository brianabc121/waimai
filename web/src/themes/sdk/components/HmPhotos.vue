<script setup lang="ts">
// The store's pictures and videos standing still (可选, SDK 1.7): on a phone
// a strip to swipe with "店内照片 1 / 6", on a tablet or a computer up to
// three side by side with "全部 6 张". A tap opens them large. Without any the
// cover is shown; without that nothing is drawn.
import { computed, defineAsyncComponent, ref } from 'vue'
import { useWide } from '../../../grid'
import { t } from '../../../i18n'
import { cropStyle } from '../../../media'
import type { PromoMedia } from '../../../types'
import '../../../views/service/lookStrings'
import { useShell } from '../shell'

const PhotoBox = defineAsyncComponent(() => import('../../../views/service/PhotoBox.vue'))
const sh = useShell()
const wide = useWide(768)
const WHOLE = { x: 0, y: 0, w: 1, h: 1 }
const media = computed<PromoMedia[]>(() => {
  const s = sh.store.value
  return s.media?.length ? s.media : s.cover ? [{ id: 0, kind: 'image', url: s.cover, poster_url: '', title: '', crop: WHOLE, trim_start: 0, trim_end: 0, active: true, size: 0, created_at: '' }] : []
})
const shown = computed(() => wide.value ? media.value.slice(0, 3) : media.value)
const at = ref(0), seen = ref(1), open = ref(-1)
// the next picture is fetched a swipe ahead, not with the page
function onScroll(e: Event) {
  const el = e.target as HTMLElement
  at.value = Math.round(Math.abs(el.scrollLeft) / el.clientWidth)
  seen.value = Math.max(seen.value, at.value + 1)
}
const bare = (m: PromoMedia) => m.id === 0 || m.kind === 'video'
</script>

<template>
  <div v-if="media.length" class="hp" :class="[wide ? 'wall' : 'strip', 'n' + shown.length]" data-testid="store-photos">
    <div class="track" @scroll.passive="onScroll" @touchstart.passive="seen = Math.max(seen, at + 2)">
      <button v-for="(m, i) in shown" :key="m.id" type="button" class="one" :aria-label="m.title_tr || m.title || t('bk.s.photo_at', { i: i + 1, n: media.length })" @click="open = i">
        <span class="fr"><img v-if="m.kind !== 'video' || m.poster_url" :src="wide || i <= seen ? m.poster_url || m.url : undefined" alt="" :class="{ whole: bare(m) }" :style="bare(m) ? undefined : cropStyle(m.crop)"
          :loading="i ? 'lazy' : 'eager'" :fetchpriority="i ? undefined : 'high'" draggable="false" /></span>
        <i v-if="m.kind === 'video'" class="play" aria-hidden="true">▶</i></button>
    </div>
    <span v-if="media.length > 1" class="n">{{ wide ? t('bk.s.photos_n', { n: media.length }) : t('bk.s.photo_at', { i: at + 1, n: media.length }) }}</span>
    <PhotoBox v-if="open >= 0" :media="media" :start="open" @close="open = -1" />
  </div>
</template>

<style scoped>
.hp { position: relative; }
.one { position: relative; display: block; border: 0; padding: 0; margin: 0; background: #e9dcc8; overflow: hidden; cursor: pointer; container-type: size; }
/* the store's own 16:9 cut, over the whole of a frame of another shape */
.fr { position: absolute; top: 50%; left: 50%; transform: translate(-50%, -50%); width: max(100cqw, 177.8cqh); aspect-ratio: 16 / 9; overflow: hidden; }
.fr img { position: absolute; max-width: none; object-fit: fill; display: block; }
.fr .whole { inset: 0; width: 100%; height: 100%; object-fit: cover; }
.play { position: absolute; inset: 0; margin: auto; width: 46px; height: 46px; border-radius: 50%; background: rgba(40, 30, 24, .6); color: #fff; display: grid; place-items: center; font-style: normal; padding-inline-start: 3px; }
.n { position: absolute; bottom: var(--promo-foot, 12px); inset-inline-end: 12px; padding: 2px 10px; border-radius: 999px; background: rgba(40, 30, 24, .62); color: #fff; font-size: 12px; line-height: 19px; pointer-events: none; }
/* left to right in Arabic too: scrollLeft counts from the left */
.strip .track { direction: ltr; display: flex; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; }
.strip .track::-webkit-scrollbar { display: none; }
.strip .one { flex: 0 0 100%; aspect-ratio: 5 / 2.1; scroll-snap-align: start; scroll-snap-stop: always; }
.wall .track { display: grid; gap: 8px; height: 272px; }
.wall .one { border-radius: 11px; min-width: 0; min-height: 0; }
.wall.n2 .track { grid-template-columns: 1fr 1fr; }
.wall.n3 .track { grid-template-columns: 2fr 1fr; grid-template-rows: 1fr 1fr; } .wall.n3 .one:first-child { grid-row: 1 / 3; }
</style>
