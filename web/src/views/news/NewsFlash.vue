<script setup lang="ts">
// 快讯: the briefs of the last day with their time, on the news' home and
// beside a news on a wide screen (docs/NEWS_WIDE_DESIGN.md §3).
import { t } from '../../i18n'
import { newsPath, newsTime, type NewsCard } from '../../news'

defineProps<{ items: NewsCard[]; seen?: Set<number> }>()
const emit = defineEmits<{ more: [] }>()
const title = (c: NewsCard) => c.title + (c.unconfirmed ? t('nw.unconfirmed') : '')
</script>

<template>
  <section class="card nw-flash" data-testid="news-flash">
    <header><b>{{ t('nw.flash') }}</b><button type="button" class="link" data-testid="news-flash-more" @click="emit('more')">{{ t('nw.flash_more') }} ›</button></header>
    <router-link v-for="c in items" :key="c.id" :to="newsPath(c.id)" :class="{ seen: seen?.has(c.id) }" data-testid="news-brief">
      <time>{{ newsTime(c.at).split(' ').pop() }}</time><span><i v-if="c.alert" class="al">{{ t('nw.alert') }}</i>{{ title(c) }}</span></router-link>
  </section>
</template>

<style scoped>
.nw-flash { display: grid; gap: 2px; padding: 10px 14px; }
.nw-flash header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; }
.nw-flash header b { color: var(--red); font-size: 15px; }
.nw-flash header .link { border: 0; background: none; color: var(--muted); font-size: 13px; cursor: pointer; padding: 0; }
.nw-flash a { display: flex; gap: 10px; color: var(--ink); text-decoration: none; font-size: 14px; line-height: 1.5; padding: 5px 0; border-top: 1px dashed var(--line); }
.nw-flash a:first-of-type { border-top: 0; }
.nw-flash time { flex: none; color: var(--red); font-variant-numeric: tabular-nums; font-size: 13px; padding-top: 1px; }
.nw-flash .seen span { color: #9b8b7d; }
.al { font-style: normal; font-size: 11px; font-weight: 700; border-radius: 4px; padding: 0 5px; margin-inline-end: 5px; vertical-align: 2px; background: #fbe7a6; color: #7a5200; }
</style>
