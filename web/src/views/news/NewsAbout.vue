<script setup lang="ts">
// 关于河马新闻 and the editorial policy (docs/NEWS_DESIGN.md §4.3, §7.6). The
// text is the server's, the same that search engines read on these pages.
import { onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { newsError, newsTextPage } from '../../news'
import PlazaPage from '../plaza/PlazaPage.vue'
import NewsGoogle from './NewsGoogle.vue'

const props = defineProps<{ which: 'about' | 'policy' }>()
const page = ref<{ title: string; lines: string[] } | null>(null)
const error = ref('')

async function load() {
  error.value = ''; page.value = null
  try { page.value = await newsTextPage(props.which); document.title = page.value.title } catch (e) { error.value = newsError(e) }
}
onMounted(load)
watch(() => props.which, load)
</script>

<template>
  <PlazaPage channel="news" :title="t('nw.title')" back="/news" narrow>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!page" class="muted">{{ t('loading') }}</div>
    <article v-else class="card txt" :data-testid="'news-page-' + which">
      <h1>{{ page.title }}</h1>
      <p v-for="(l, i) in page.lines" :key="i">{{ l }}</p>
      <p class="links"><router-link v-if="which !== 'policy'" to="/news/policy">{{ t('nw.policy') }}</router-link>
        <router-link v-if="which !== 'about'" to="/news/about">{{ t('nw.about') }}</router-link>
        <router-link to="/news">{{ t('nw.title') }}</router-link></p>
    </article>
    <NewsGoogle v-if="page && which === 'about'" />
  </PlazaPage>
</template>

<style scoped>
.txt { display: grid; gap: 10px; padding: 18px 16px; }
.txt h1 { margin: 0 0 4px; font-size: 20px; }
.txt p { margin: 0; font-size: 15px; line-height: 1.75; white-space: pre-wrap; }
.links { display: flex; gap: 16px; flex-wrap: wrap; font-size: 13px; padding-top: 8px; border-top: 1px solid var(--line); }
.links a { color: var(--red); }
</style>
