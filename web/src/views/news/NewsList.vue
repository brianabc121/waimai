<script setup lang="ts">
// A list of news (docs/NEWS_DESIGN.md §7.1): a country's (/news/ph), a
// section of a country (/news/ph/visa), a city's (/news/ph/manila), the
// China and world sections (/news/china) and a topic's (/news/topic/x),
// newest first. Search engines read the same page from the server.
import { computed, onActivated, onMounted, ref, watch } from 'vue'
import { intlTag, t } from '../../i18n'
import { newsError, newsList, seenNews, type NewsList } from '../../news'
import PlazaPage from '../plaza/PlazaPage.vue'
import NewsRow from './NewsRow.vue'

const props = defineProps<{ place?: string; sub?: string; topic?: string }>()
const page = ref<NewsList | null>(null)
const error = ref(''), busy = ref(false), more = ref('')
const seen = ref(seenNews())

const regions = (() => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }) } catch { return null } })()
const countryName = (cc?: string) => { if (!cc) return ''; try { return regions?.of(cc) ?? cc } catch { return cc } }

const name = computed(() => {
  const p = page.value
  if (!p) return ''
  switch (p.kind) {
    case 'topic': return p.topic?.name ?? ''
    case 'global': return p.section?.name ?? ''
    case 'country': return countryName(p.country)
    case 'section': return t('nw.place_sec', { place: countryName(p.country), section: p.section?.name ?? '' })
    case 'city': return p.city ?? ''
  }
  return ''
})
const heading = computed(() => page.value?.kind === 'topic' ? name.value : t('nw.list_title', { name: name.value }))
// the country's page above a section's or a city's
const up = computed(() => {
  const p = page.value
  if (!p || (p.kind !== 'section' && p.kind !== 'city') || !p.country) return null
  return { to: `/news/${p.country.toLowerCase()}`, text: t('nw.list_title', { name: countryName(p.country) }) }
})

// a list asked later wins: one that comes back after it is dropped
let seq = 0
async function load(reset = true) {
  const n = reset ? ++seq : seq
  busy.value = true; error.value = ''; more.value = ''
  try {
    const p = await newsList({ place: props.place, sub: props.sub, topic: props.topic }, reset ? 0 : page.value?.items.length ?? 0)
    if (n !== seq) return
    if (reset || !page.value) page.value = p
    else { page.value.items.push(...p.items.filter(x => !page.value?.items.some(y => y.id === x.id))); page.value.more = p.more }
    titled()
  } catch (e) {
    if (n !== seq) return
    // a page that did not come keeps what is shown: only say so above the button
    if (reset || !page.value) { error.value = newsError(e); page.value = null } else more.value = newsError(e)
  } finally { if (n === seq) busy.value = false }
}
onMounted(() => void load())
const titled = () => { document.title = heading.value + ' - ' + t('nw.title') }
// kept while a story is read (App.vue): what was read turns grey
onActivated(() => { if (page.value) { titled(); seen.value = seenNews() } })
watch(() => [props.place, props.sub, props.topic].join('|'), () => { window.scrollTo({ top: 0 }); void load() })
</script>

<template>
  <PlazaPage channel="news" :title="t('nw.title')" back="/news">
    <div v-if="error" class="card empty" data-testid="news-list-error">{{ error }}
      <div style="margin-top:12px"><router-link to="/news" class="btn">{{ t('nw.title') }}</router-link></div></div>
    <div v-else-if="!page" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <section class="card head" :class="{ topic: page.kind === 'topic' }" data-testid="news-list" :data-kind="page.kind">
        <img v-if="page.topic?.cover" :src="page.topic.cover.url" alt="" :width="page.topic.cover.w || 1200" :height="page.topic.cover.h || 675" />
        <div class="in">
          <small v-if="page.kind === 'topic'" class="tag">{{ t('nw.topics') }}</small>
          <h1 data-testid="news-list-title">{{ heading }}</h1>
          <p v-if="page.topic?.intro">{{ page.topic.intro }}</p>
          <small v-if="page.kind === 'topic'" class="muted">{{ t('nw.topic_n', { n: page.topic?.articles ?? page.items.length }) }}</small>
          <router-link v-if="up" :to="up.to" class="up">{{ up.text }} ›</router-link>
        </div>
      </section>
      <div v-if="!page.items.length" class="card empty" data-testid="news-empty">{{ t('nw.none') }}</div>
      <ul v-else class="card nw-list">
        <NewsRow v-for="c in page.items" :key="c.id" :c="c" :seen="seen.has(c.id)" :sectionless="page.kind === 'global' || page.kind === 'section'"
          @opened="id => seen.add(id)" />
      </ul>
      <div v-if="more" class="banner bad" data-testid="news-more-error">{{ more }}</div>
      <button v-if="page.more" type="button" class="btn block" :disabled="busy" data-testid="news-more" @click="load(false)">{{ t('fd.more') }}</button>
    </template>
  </PlazaPage>
</template>

<style scoped>
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.head { padding: 0; overflow: hidden; }
.head .in { display: grid; gap: 6px; padding: 14px 16px; }
.head img { display: block; width: 100%; height: auto; aspect-ratio: 16 / 9; object-fit: cover; background: #efe3d0; }
.head h1 { margin: 0; font-size: 20px; line-height: 1.4; }
.head p { margin: 0; font-size: 14px; line-height: 1.6; color: #5a4636; white-space: pre-wrap; }
.head .tag { width: fit-content; font-size: 11px; font-weight: 700; color: #fff; background: var(--red); border-radius: 4px; padding: 1px 6px; }
.head .up { color: var(--red); font-size: 13px; }
.nw-list { list-style: none; margin: 0; padding: 0 14px; }
.nw-list li + li { border-top: 1px solid var(--line); }
@media (min-width: 768px) and (max-width: 1279px) {
  .head, .nw-list, .btn.block { max-width: 720px; justify-self: center; width: 100%; }
}
/* a computer: as wide as the channels over it (docs/PAGE_WIDTH.md), the stories
   two by two and a topic's picture beside its words */
@media (min-width: 1280px) {
  .head:has(> img) { display: grid; grid-template-columns: 480px minmax(0, 1fr); align-items: center; }
  .head .in { padding: 16px 20px; }
  .head p { max-width: 900px; }
  .nw-list { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 40px; padding: 0 18px; }
  .nw-list li:nth-child(2) { border-top: 0; }
  .btn.block { max-width: 360px; justify-self: center; }
}
</style>
