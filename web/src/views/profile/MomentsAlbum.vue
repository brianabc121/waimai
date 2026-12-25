<script setup lang="ts">
// A customer's posts as WeChat's "个人相册" (docs/PROFILE_MOMENTS_DESIGN.md
// §6.1, mockup 02): by day, the day big on the left; each post a line with
// a square of its pictures (one, or up to four as a grid; a video's still
// with ▶) and two lines of its words, or its words on grey. A tagged post
// says where it was ordered. Tapping one opens the post as before.
import { computed } from 'vue'
import { RouterLink, useRouter, type RouteLocationRaw } from 'vue-router'
import { coverOf } from '../../plaza'
import { t } from '../../i18n'
import { vPostSeen } from '../../postStats'
import type { FeedPost } from '../../posts'
import { albumDays } from '../../profile'

// tab: a store's back office reading a customer's posts (§8.3) opens each
// in a new tab, and its reading is not counted as a customer's
const props = defineProps<{ posts: FeedPost[]; to: (id: number) => RouteLocationRaw; tab?: boolean }>()
const router = useRouter()
const link = (id: number) => props.tab ? { href: router.resolve(props.to(id)).href, target: '_blank', rel: 'noopener' } : { to: props.to(id) }
const days = computed(() => albumDays(props.posts))
const pics = (p: FeedPost) => p.media.filter(m => m.t !== 'video').slice(0, 4)
const video = (p: FeedPost) => p.media.find(m => m.t === 'video')
const tagName = (p: FeedPost) => p.tag?.store?.name || p.tag?.store?.store || ''
</script>

<template>
  <div class="mo-album" data-testid="person-album">
    <section v-for="d in days" :key="d.key" class="mo-day" :data-day="d.key">
      <h3 class="mo-date"><b>{{ d.big }}</b><small v-if="d.small">{{ d.small }}</small></h3>
      <div class="mo-items">
        <component :is="tab ? 'a' : RouterLink" v-for="p in d.posts" :key="p.id" v-post-seen="tab ? undefined : [p.id, 'person']" v-bind="link(p.id)"
          class="mo-it" :class="{ plain: !p.media.length }" data-testid="person-post" :data-id="p.id">
          <span v-if="video(p)" class="mo-sq one"><img v-small="100" v-if="coverOf(p)" :src="coverOf(p)!.url" alt="" loading="lazy" /><i class="play" aria-hidden="true">▶</i></span>
          <span v-else-if="pics(p).length" class="mo-sq" :class="'n' + pics(p).length">
            <img v-small="100" v-for="(m, i) in pics(p)" :key="i" :src="m.url" alt="" loading="lazy" /></span>
          <span class="mo-tx">
            <span class="mo-body"><em v-if="tagName(p)" class="mo-tag" data-testid="album-tag">{{ t('pf.at_store', { store: tagName(p) }) }}</em>{{ p.body }}</span>
            <small v-if="video(p)">{{ t('pf.video') }}</small>
            <small v-else-if="p.media.length > 1">{{ t('pf.n_pics', { n: p.media.length }) }}</small>
            <small v-if="p.status !== 'published'" class="mo-wait">{{ t(p.status === 'preparing' ? 'ps.st.preparing' : 'ps.st.checking') }}</small>
          </span>
        </component>
      </div>
    </section>
  </div>
</template>

<style scoped>
.mo-album { padding: 14px 16px 8px; display: grid; gap: 18px; }
.mo-day { display: grid; grid-template-columns: 64px minmax(0, 1fr); gap: 10px; }
.mo-date { margin: 0; display: flex; align-items: baseline; gap: 2px; font-weight: 700; line-height: 1.1; flex-wrap: wrap; }
.mo-date b { font-size: 24px; }
.mo-date small { font-size: 12px; font-weight: 500; color: var(--muted); }
.mo-items { display: grid; gap: 12px; min-width: 0; }
.mo-it { display: flex; gap: 10px; color: var(--ink); text-decoration: none; min-width: 0; }
.mo-it:hover .mo-body { color: var(--red); }
.mo-sq { position: relative; width: 76px; height: 76px; flex: none; display: grid; gap: 2px; overflow: hidden; background: #efe3d1; }
.mo-sq img { width: 100%; height: 100%; object-fit: cover; display: block; min-height: 0; }
.mo-sq.n2 { grid-template-columns: 1fr 1fr; }
.mo-sq.n3 { grid-template-columns: 1fr 1fr; grid-template-rows: 1fr 1fr; }
.mo-sq.n3 img:first-child { grid-row: span 2; }
.mo-sq.n4 { grid-template-columns: 1fr 1fr; grid-template-rows: 1fr 1fr; }
.mo-sq .play { position: absolute; inset: 0; display: grid; place-items: center; color: #fff; font-style: normal; font-size: 18px; text-shadow: 0 1px 4px rgba(0, 0, 0, .6); }
.mo-tx { display: grid; align-content: start; gap: 4px; min-width: 0; }
.mo-body { display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; font-size: 15px; line-height: 1.45; overflow-wrap: anywhere; white-space: pre-line; }
.mo-tx small { color: var(--muted); font-size: 12px; }
.mo-tag { font-style: normal; font-size: 11px; color: var(--red); background: #fde8e3; border-radius: 4px; padding: 0 5px; margin-inline-end: 6px; vertical-align: 1px; }
.mo-wait { color: #b7791f !important; }
.mo-it.plain { background: #f1e7d9; padding: 8px 10px; border-radius: 4px; }
.mo-it.plain .mo-body { font-size: 14px; }
@media (min-width: 1024px) {
  .mo-album { padding: 18px 22px; background: var(--paper); border-radius: 16px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
  .mo-day { grid-template-columns: 80px minmax(0, 1fr); }
  .mo-sq { width: 96px; height: 96px; }
}
</style>
