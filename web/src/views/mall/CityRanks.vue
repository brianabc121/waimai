<script setup lang="ts">
// A city page's lists (docs/GEO_DESIGN.md §6.7, 效果图 03): one card, a chip
// for each list, the first five stores and the rest on a tap, and under them
// how the list is ranked and the day it was worked out — the same words the
// page's first screen gives search engines. The server names it all.
import { computed, ref, watch } from 'vue'
import type { CityRank } from '../../cities'
import { extend, t } from '../../i18n'
import { storePath } from '../../site'

extend({
  'crk.label': ['榜单', 'Lists'],
  'crk.more': ['查看前 {n} 名', 'See the top {n}'],
  'crk.less': ['收起', 'Show fewer'],
})

const props = defineProps<{ lists: CityRank[] }>()
const SHOW = 5
const on = ref<string>(props.lists[0]?.key ?? '')
const all = ref(false)
watch(() => props.lists, l => { if (!l.some(x => x.key === on.value)) on.value = l[0]?.key ?? ''; all.value = false })
const list = computed(() => props.lists.find(l => l.key === on.value) ?? props.lists[0])
const shown = computed(() => list.value ? (all.value ? list.value.items : list.value.items.slice(0, SHOW)) : [])
function pick(k: string) { on.value = k; all.value = false }
</script>

<template>
  <section v-if="list" class="card ranks" data-testid="city-ranks" :aria-label="t('crk.label')">
    <div class="chips" role="tablist">
      <button v-for="l in lists" :key="l.key" type="button" role="tab" :aria-selected="l.key === list.key" :class="{ on: l.key === list.key }"
        :data-key="l.key" @click="pick(l.key)">{{ l.title }}</button>
    </div>
    <ol class="rows" role="tabpanel" :data-key="list.key">
      <li v-for="(s, i) in shown" :key="s.slug">
        <router-link :to="storePath(s.slug)" class="row" data-testid="city-rank-item">
          <b class="n" :class="{ top: i < 3 }">{{ i + 1 }}</b>
          <img v-small="60" v-if="s.logo" :src="s.logo" alt="" class="pic" loading="lazy" />
          <span v-else class="pic" aria-hidden="true"></span>
          <span class="who"><span class="name">{{ s.name }}</span><span class="place">{{ s.place }}</span></span>
          <span class="nums"><span v-if="s.metric">{{ s.metric }}</span><span v-if="s.rating != null" class="star">★{{ s.rating.toFixed(1) }}</span></span>
        </router-link>
      </li>
    </ol>
    <button v-if="list.items.length > SHOW" type="button" class="more" data-testid="city-rank-more" @click="all = !all">
      {{ all ? t('crk.less') : t('crk.more', { n: list.items.length }) }} ›</button>
    <p class="note" data-testid="city-rank-note">{{ list.note }}</p>
  </section>
</template>

<style scoped>
.ranks { display: grid; gap: 10px; padding: 14px; background: #fffaf2; border: 1px solid #eadcc6; border-radius: 14px; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { padding: 5px 12px; border: 1px solid var(--red, #9b1c1c); border-radius: 999px; background: #fff; color: var(--red, #9b1c1c);
  font-size: 14px; line-height: 1.3; cursor: pointer; }
.chips button.on { background: var(--red, #9b1c1c); color: #fff; }
.rows { list-style: none; margin: 0; padding: 0; display: grid; }
.rows li + li { border-top: 1px dashed #e3d5c0; }
.row { display: grid; grid-template-columns: 28px 48px minmax(0, 1fr) auto; gap: 10px; align-items: center; padding: 10px 0; color: inherit; text-decoration: none; }
.n { display: grid; place-items: center; width: 26px; height: 26px; border-radius: 6px; background: #f3e4cc; color: var(--red, #9b1c1c); font-size: 14px; }
.n.top { background: var(--red, #9b1c1c); color: #fff; }
.pic { width: 48px; height: 48px; border-radius: 10px; object-fit: cover; background: #efe3d0; }
.who { display: grid; gap: 2px; min-width: 0; }
.name { font-size: 15px; color: #3b2416; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.place { font-size: 12px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nums { display: grid; justify-items: end; gap: 2px; font-size: 12px; color: #5b4636; text-align: end; }
.star { color: #5b4636; }
.more { justify-self: center; border: 0; background: none; color: #5b4636; font-size: 13px; cursor: pointer; }
.note { margin: 0; padding: 8px 10px; border-radius: 8px; background: #f8eedb; color: #6b5442; font-size: 12px; line-height: 1.6; }
</style>
