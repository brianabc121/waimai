<script setup lang="ts">
// An editor's page (docs/NEWS_DESIGN.md §7.6): who they are and what they
// wrote, newest first. Search engines read the same page from the server.
import { onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { newsAgo, newsAuthor, newsError, newsPath, type NewsAuthor } from '../../news'
import PlazaPage from '../plaza/PlazaPage.vue'

const props = defineProps<{ slug: string }>()
const page = ref<NewsAuthor | null>(null)
const error = ref(''), busy = ref(false)

async function load(reset = true) {
  busy.value = true; error.value = ''
  try {
    const p = await newsAuthor(props.slug, reset ? 0 : page.value?.items.length ?? 0)
    if (reset || !page.value) page.value = p
    else { page.value.items.push(...p.items); page.value.more = p.more }
    document.title = p.author.name + ' - ' + t('nw.title')
  } catch (e) { error.value = newsError(e) }
  busy.value = false
}
onMounted(() => void load())
watch(() => props.slug, () => void load())
</script>

<template>
  <PlazaPage channel="news" :title="t('nw.title')" back="/news">
    <div v-if="error" class="card empty" data-testid="news-author-error">{{ error }}</div>
    <div v-else-if="!page" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <section class="card who" data-testid="news-author-page">
        <span class="av"><img v-small="90" v-if="page.author.avatar" :src="page.author.avatar" alt="" /><i v-else>{{ [...page.author.name][0] }}</i></span>
        <div><h1>{{ page.author.name }}</h1><small>{{ t('nw.editor_page') }}</small>
          <p v-if="page.author.bio">{{ page.author.bio }}</p></div>
      </section>
      <section class="card list">
        <h2>{{ t('nw.author_works') }}</h2>
        <p v-if="!page.items.length" class="muted">{{ t('nw.none') }}</p>
        <router-link v-for="c in page.items" :key="c.id" :to="newsPath(c.id)" data-testid="news-item">
          <span class="tx"><b>{{ c.title }}</b><small>{{ [c.section, newsAgo(c.at)].filter(Boolean).join(' · ') }}</small></span>
          <img v-small="96" v-if="c.pic" :src="c.pic" alt="" loading="lazy" width="96" height="54" />
        </router-link>
        <button v-if="page.more" type="button" class="btn block" :disabled="busy" @click="load(false)">{{ t('fd.more') }}</button>
      </section>
    </template>
  </PlazaPage>
</template>

<style scoped>
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.who { display: flex; gap: 14px; align-items: flex-start; }
.av { flex: none; width: 60px; height: 60px; border-radius: 50%; overflow: hidden; background: var(--red); color: #fff; display: grid; place-items: center; font-size: 24px; font-weight: 700; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av i { font-style: normal; }
.who h1 { margin: 0; font-size: 20px; }
.who small { color: var(--muted); font-size: 12px; }
.who p { margin: 8px 0 0; font-size: 14px; line-height: 1.6; color: #5a4636; white-space: pre-wrap; }
.list { display: grid; gap: 0; }
.list h2 { margin: 0 0 6px; font-size: 16px; }
.list a { display: flex; gap: 12px; align-items: center; padding: 10px 0; border-top: 1px solid var(--line); color: var(--ink); text-decoration: none; }
.tx { flex: 1; display: grid; gap: 4px; min-width: 0; }
.tx b { font-size: 15px; font-weight: 600; line-height: 1.45; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.tx small { color: var(--muted); font-size: 12px; }
.list img { flex: none; width: 96px; height: 54px; object-fit: cover; border-radius: 6px; background: #efe3d0; }
.list .btn { margin-top: 8px; }
/* a computer: the stories two by two (docs/PAGE_WIDTH.md) */
@media (min-width: 1280px) {
  .list { grid-template-columns: repeat(2, minmax(0, 1fr)); column-gap: 40px; }
  .list > :not(a) { grid-column: 1 / -1; }
  .list .btn { width: 360px; justify-self: center; }
  .who p { max-width: 900px; }
}
</style>
