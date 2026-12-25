<script setup lang="ts">
// The story as others will see it (docs/NEWS_DESK_DESIGN.md §9): on a
// phone, on a computer, in search results and as the big link card that
// WhatsApp, Telegram and Facebook show. The card's picture is cut 1.91:1 as
// theirs is, so a title picture keeps its words (it was cut square before).
import { computed, ref } from 'vue'
import { t } from '../../../i18n'
import type { NewsIn } from './newsAdmin'

const props = defineProps<{ f: NewsIn; section: string; link?: string; start?: 'phone' | 'pc' | 'search' | 'share' }>()
const tab = ref(props.start ?? 'phone')
const searchTitle = computed(() => props.f.title + ' - ' + t('ad.nw.brand'))
const long = computed(() => [...searchTitle.value].length > 32)
const impact = computed(() => props.f.impact.filter(x => x.trim()))
const host = location.host
</script>

<template>
  <div class="npv" data-testid="news-preview">
    <div class="seg light tabs">
      <button v-for="x in (['phone', 'pc', 'search', 'share'] as const)" :key="x" type="button" :class="{ on: tab === x }" :data-pv="x" @click="tab = x">{{ t('ad.nw.d.v.' + x) }}</button>
    </div>
    <div v-if="tab === 'phone' || tab === 'pc'" class="frame" :class="tab">
      <article>
        <small class="sec">{{ section }}</small>
        <h1>{{ f.title }}</h1><p class="dek">{{ f.dek }}</p>
        <img v-if="f.cover" :src="f.cover.url" alt="" class="cvimg" />
        <template v-for="(b, i) in f.body" :key="i">
          <p v-if="b.t === 'p' && b.x">{{ b.x }}</p><h2 v-else-if="b.t === 'h' && b.x">{{ b.x }}</h2>
          <ul v-else-if="b.t === 'ul'"><li v-for="(it, j) in b.items" :key="j">{{ it }}</li></ul>
          <blockquote v-else-if="b.t === 'quote' && b.x">“{{ b.x }}” <cite>{{ b.by }}</cite></blockquote>
          <figure v-else-if="b.t === 'img' && b.url"><img :src="b.url" alt="" /><figcaption v-if="b.x || b.credit">{{ b.x }} <small>{{ b.credit }}</small></figcaption></figure>
          <table v-else-if="b.t === 'table'" class="tbl"><caption v-if="b.x">{{ b.x }}</caption>
            <thead><tr><th v-for="(h, j) in b.head" :key="j">{{ h }}</th></tr></thead>
            <tbody><tr v-for="(r, j) in b.rows" :key="j"><td v-for="(c, k) in r" :key="k">{{ c }}</td></tr></tbody></table>
          <div v-else-if="b.t === 'store' && b.id" class="stc" data-testid="news-preview-store"><i>{{ [...(b.store?.name ?? t('ad.nw.b.store'))][0] }}</i><b>{{ b.store?.name || t('ad.nw.b.store') + ' #' + b.id }}</b></div>
          <div v-else-if="b.t === 'bars'" class="bars"><b v-if="b.x" data-testid="news-preview-bars">{{ b.x }}</b><div v-for="(r, j) in b.rows" :key="j" class="bar">
            <span>{{ r[0] }}</span><i><s :style="{ width: Math.min(100, Number(r[1]) || 0) + '%' }"></s></i><span>{{ r[1] }}%</span></div></div>
        </template>
        <div v-if="impact.length" class="impact"><b>{{ t('ad.nw.f.impact') }}</b><ul><li v-for="(x, i) in impact" :key="i">{{ x }}</li></ul></div>
      </article>
    </div>
    <div v-else-if="tab === 'search'" class="serpw">
      <div class="serp"><cite>{{ host }}{{ link || '/news/…' }}</cite><h3>{{ searchTitle }}</h3><p>{{ f.dek }}</p></div>
      <small :class="long ? 'warnc' : 'okc'">{{ long ? t('ad.nw.title_long') : '✓ ' + t('ad.nw.d.v.search_ok') }}</small>
    </div>
    <div v-else class="sharew">
      <small class="muted">{{ t('ad.nw.d.v.share_hint') }}</small>
      <div class="share" data-testid="news-preview-share">
        <div class="pic"><img v-if="f.cover" :src="f.cover.url" alt="" /></div>
        <span><small>{{ host }}</small><b>{{ f.title }}</b><em>{{ f.dek }}</em></span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.npv { display: grid; gap: 12px; }
.tabs { display: flex; gap: 4px; width: fit-content; }
.frame { justify-self: center; width: 100%; }
.frame.phone { max-width: 390px; }
.frame.pc { max-width: 760px; }
.frame article { border: 1px solid var(--line); border-radius: 18px; padding: 16px; display: grid; gap: 10px; font-size: 16px; line-height: 1.75; max-height: 70vh; overflow: auto; background: #fff; }
.frame.pc article { border-radius: 10px; padding: 24px 32px; font-size: 17px; }
.frame h1 { margin: 0; font-size: 21px; line-height: 1.4; }
.frame.pc h1 { font-size: 27px; }
.frame h2 { margin: 6px 0 0; font-size: 18px; }
.frame .dek { margin: 0; color: #6f5a4b; font-size: 14.5px; }
.frame .sec { color: var(--red, #9b1c1c); }
.frame img { width: 100%; border-radius: 6px; display: block; }
.frame figure { margin: 0; display: grid; gap: 4px; }
.frame figcaption { font-size: 13px; color: #7a6a5c; }
.frame p, .frame ul, .frame blockquote { margin: 0; }
.frame blockquote { border-inline-start: 3px solid #d8c6ad; padding-inline-start: 12px; color: #4a3b30; }
.frame .impact { background: #fbf1df; border-radius: 10px; padding: 10px 12px; font-size: 14px; }
.frame .tbl { width: 100%; border-collapse: collapse; font-size: 14px; }
.frame .tbl th, .frame .tbl td { text-align: start; padding: 4px 6px; border-bottom: 1px solid var(--line); }
.frame .stc { display: flex; gap: 10px; align-items: center; padding: 10px; border: 1px solid var(--line); border-radius: 10px; background: #fbf5ec; font-size: 14px; }
.frame .stc i { width: 36px; height: 36px; border-radius: 8px; background: var(--red, #9b1c1c); color: #fff; font-style: normal; font-weight: 700; display: grid; place-items: center; flex: none; }
.frame .bars { display: grid; gap: 6px; font-size: 14px; }
.frame .bar { display: grid; grid-template-columns: 6em 1fr 3em; gap: 8px; align-items: center; }
.frame .bar i { height: 10px; border-radius: 6px; background: #efe3d0; overflow: hidden; }
.frame .bar s { display: block; height: 100%; background: var(--red, #9b1c1c); }
.serpw, .sharew { display: grid; gap: 8px; justify-items: start; }
.serp { border: 1px solid var(--line); border-radius: 8px; padding: 12px 14px; max-width: 600px; width: 100%; background: #fff; }
.serp cite { font-size: 12px; color: #4d5156; font-style: normal; }
.serp h3 { margin: 4px 0; color: #1a0dab; font-size: 18px; font-weight: 400; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 560px; }
.serp p { margin: 0; font-size: 13px; color: #4d5156; }
.share { width: 100%; max-width: 380px; border-radius: 10px; overflow: hidden; background: #e7f6e3; border: 1px solid #d4e9cf; }
.share .pic { aspect-ratio: 1.91 / 1; background: #d9e6d4; }
.share .pic img { display: block; width: 100%; height: 100%; object-fit: cover; }
.share span { display: grid; gap: 2px; padding: 8px 10px; font-size: 13px; }
.share small { color: #6b7a66; }
.share em { font-style: normal; color: #555; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.warnc { color: #9a5b00; } .okc { color: #2f6b2f; }
</style>
