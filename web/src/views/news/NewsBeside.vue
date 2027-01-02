<script setup lang="ts">
// 相关新闻, 要闻, 更多新闻: a few news beside one (side) or under it on a
// phone; with their small pictures where the column has room for them
// (docs/NEWS_WIDE_DESIGN.md §3).
import { newsAgo, newsPath, type NewsCard } from '../../news'

defineProps<{ title: string; items: NewsCard[]; side?: boolean; pics?: boolean }>()
</script>

<template>
  <section class="card nwb" :class="{ side, pics }">
    <h2>{{ title }}</h2>
    <router-link v-for="r in items" :key="r.id" :to="newsPath(r.id)">
      <span class="tx"><b>{{ r.title }}</b><small>{{ [r.section, newsAgo(r.at)].filter(Boolean).join(' · ') }}</small></span>
      <img v-if="pics && r.pic" v-small="128" :src="r.pic" alt="" loading="lazy" width="128" height="72" /></router-link>
  </section>
</template>

<style scoped>
.nwb { display: grid; gap: 2px; align-content: start; }
.nwb h2 { margin: 0 0 4px; }
.nwb a { display: flex; align-items: flex-start; gap: 12px; padding: 8px 0; border-top: 1px solid var(--line); color: var(--ink); text-decoration: none; }
.nwb a:first-of-type { border-top: 0; }
.nwb a:hover b { color: var(--red); }
.tx { flex: 1; min-width: 0; display: grid; gap: 2px; }
.nwb b { font-size: 15px; font-weight: 500; }
.nwb small { color: var(--muted); font-size: 12px; }
.nwb img { flex: none; width: 112px; height: 63px; object-fit: cover; border-radius: 6px; background: #efe3d0; }
.side h2 { font-size: 15px; }
.side b { font-size: 14px; line-height: 1.45; }
@media (min-width: 1280px) {
  .side b { font-size: 15px; }
  .side .tx { gap: 4px; }
  .pics a { padding: 11px 0; }
  .pics b { display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
}
@media (min-width: 1600px) {
  .pics b { font-size: 16px; }
  .pics img { width: 128px; height: 72px; }
}
</style>
