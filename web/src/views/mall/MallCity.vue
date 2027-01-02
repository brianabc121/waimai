<script setup lang="ts">
// A country's cities, a city's stores, a city's stores of one kind
// (docs/SEO_DESIGN.md §8.2): the stores that are in the city, open first,
// with where each is; whether one delivers to the customer is known once
// they choose an address (the mall's home). The kinds and the other cities
// are links, so that search engines find every page. The server names it
// all in the page's language.
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { cityPage, type CityPage } from '../../cities'
import { locale, t } from '../../i18n'
import { mall, type MallCategory } from '../../mall'
import { canonical, pageTitle } from '../../seo'
import { ApiError } from '../../api'
import { goneStatus } from '../../httpStatus'
import MePage from '../me/MePage.vue'
import CityRanks from './CityRanks.vue'
import StoreCard from './StoreCard.vue'

const props = defineProps<{ cc: string; city?: string; cat?: string }>()
const route = useRoute(), router = useRouter()
const page = ref<CityPage | null>(null)
const missing = ref(false), busy = ref(false)
// trouble reading it (a dropped line): try again, not "not found" (F11a-23)
const failed = ref('')

const num = computed(() => Math.max(1, Number(route.query.page) || 1))
// the kinds named as the cards name them
const kinds = computed<MallCategory[]>(() => (page.value?.cats ?? []).map((k, i) =>
  ({ id: -1 - i, code: k.code, name: k.name, name_en: k.name, name_tr: k.name, icon: k.icon ?? '', sort: i, active: true })))
const words = (k: string) => page.value?.texts[k] ?? ''
const pageQuery = (n: number) => n > 1 ? { page: String(n) } : {}

let seq = 0
async function load() {
  const n = ++seq
  busy.value = true
  try {
    const p = await cityPage('mall', props.cc, props.city ?? '', props.cat ?? '', num.value)
    if (n !== seq) return
    if (p.moved) { void router.replace({ path: p.moved, query: route.query }); return }
    page.value = p; missing.value = false; failed.value = ''
    const at = p.page > 1 ? ' · ' + words('page') : ''
    pageTitle(`${p.h1}${at} - ${t('ml.brand')}`)
    canonical(location.origin + p.path + (p.page > 1 ? `?page=${p.page}` : ''))
  } catch (e) {
    if (n === seq) {
      if (e instanceof ApiError && goneStatus(e.status, e.code)) { missing.value = true; page.value = null; failed.value = '' }
      else failed.value = t('load_failed')
    }
  }
  if (n === seq) busy.value = false
}
watch(() => [props.cc, props.city, props.cat, num.value, locale.value].join('|'), () => { void load(); window.scrollTo({ top: 0 }) }, { immediate: true })
</script>

<template>
  <MePage :title="page?.city?.name || page?.country_name || t('ml.brand')" open back="/" active="home" layout="one">
    <div v-if="missing" class="card empty" data-testid="city-missing">{{ t('not_found') }}</div>
    <div v-else-if="failed" class="card empty" data-testid="city-failed">{{ failed }}
      <button type="button" class="btn small" data-testid="city-retry" @click="failed = ''; load()">{{ t('retry') }}</button></div>
    <div v-else-if="!page" class="muted">{{ t('loading') }}</div>
    <div v-else class="cityp" :class="{ dim: busy }" data-testid="city-page" :data-total="page.total">
      <nav class="crumbs">
        <router-link to="/">{{ words('mall') }}</router-link> ›
        <router-link :to="`/mall/${page.country}`">{{ page.country_name }}</router-link>
        <template v-if="page.city"> › <router-link :to="page.city.path">{{ page.city.name }}</router-link></template>
        <template v-if="page.cat"> › <router-link :to="page.cat.path">{{ page.cat.name }}</router-link></template>
      </nav>
      <h1>{{ page.h1 }}<small v-if="page.page > 1"> · {{ words('page') }}</small></h1>
      <p class="intro" data-testid="city-intro">{{ page.intro }}</p>

      <template v-if="page.city">
        <p class="note">{{ words('region_note') }}
          <router-link v-if="mall.loc" to="/" class="near" data-testid="city-near">{{ words('near_me') }} ›</router-link></p>
        <nav class="kinds" data-testid="city-kinds">
          <router-link :to="page.city.path" :class="{ on: !page.cat }">{{ words('all') }} <i>{{ page.city.stores }}</i></router-link>
          <router-link v-for="k in page.cats" :key="k.code" :to="k.path" :class="{ on: page.cat?.code === k.code }" :data-code="k.code">
            <span v-if="k.icon">{{ k.icon }}</span>{{ k.name }} <i>{{ k.n }}</i></router-link>
        </nav>
        <CityRanks v-if="page.lists?.length" :lists="page.lists" />
        <router-link v-if="page.report" :to="page.report.path" class="card report" data-testid="city-report">
          <span class="ico" aria-hidden="true">📊</span>
          <span class="txt"><small>{{ words('data') }}</small><b>{{ page.report.title }}</b><span v-if="page.report.dek">{{ page.report.dek }}</span></span>
          <span aria-hidden="true">›</span>
        </router-link>
        <div v-if="page.stores.length" class="grid" data-testid="city-stores">
          <StoreCard v-for="s in page.stores" :key="s.slug" :store="s" :categories="kinds" />
        </div>
        <div v-else class="card empty">{{ words('none') }}</div>
        <nav v-if="page.pages > 1" class="pager" data-testid="city-pager">
          <router-link v-if="page.page > 1" :to="{ path: page.path, query: pageQuery(page.page - 1) }" rel="prev">‹ {{ words('prev') }}</router-link>
          <span>{{ page.page }} / {{ page.pages }}</span>
          <router-link v-if="page.page < page.pages" :to="{ path: page.path, query: pageQuery(page.page + 1) }" rel="next">{{ words('next') }} ›</router-link>
        </nav>
      </template>

      <section v-if="page.cities.length" class="others" data-testid="city-others">
        <h2>{{ words('cities') }}</h2>
        <nav class="kinds">
          <router-link v-for="c in page.cities" :key="c.slug" :to="c.path">{{ c.name }} <i>{{ c.stores }}</i></router-link>
        </nav>
      </section>
    </div>
  </MePage>
</template>

<style scoped>
.cityp { display: grid; gap: 12px; }
.cityp.dim { opacity: .6; }
.crumbs { font-size: 12px; color: var(--muted); }
.crumbs a { color: inherit; }
h1 { margin: 0; font-size: 20px; color: var(--red, #9b1c1c); }
h1 small { font-size: 14px; color: var(--muted); font-weight: 500; }
.intro { margin: 0; color: #5b4636; font-size: 14px; line-height: 1.6; }
.note { margin: 0; padding: 8px 10px; border-inline-start: 3px solid var(--gold, #c9a24a); background: #f8eedb; font-size: 13px; color: #5b4636; }
.near { display: inline-block; margin-inline-start: 6px; color: var(--red, #9b1c1c); font-weight: 600; }
.kinds { display: flex; flex-wrap: wrap; gap: 8px; }
.kinds a { display: inline-flex; align-items: center; gap: 4px; padding: 5px 12px; border: 1px solid #e3d5c0; border-radius: 999px; background: var(--paper); color: #5b4636; text-decoration: none; font-size: 14px; }
.kinds a i { font-style: normal; color: var(--muted); font-size: 12px; }
.kinds a.on { background: #3b2416; border-color: #3b2416; color: #fff; }
.kinds a.on i { color: #e8d9c4; }
.grid { display: grid; gap: 10px; }
@media (min-width: 768px) { .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (min-width: 1100px) { .grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (min-width: 1600px) { .grid { grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 14px; } }
.pager { display: flex; align-items: center; justify-content: center; gap: 18px; font-size: 14px; color: var(--muted); }
.pager a { color: var(--red, #9b1c1c); font-weight: 600; }
.others h2 { font-size: 15px; margin: 8px 0; color: #3b2416; }
.report { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 12px; align-items: center; padding: 12px 14px;
  background: #fffaf2; border: 1px solid #eadcc6; border-radius: 14px; color: #3b2416; text-decoration: none; }
.report .ico { font-size: 26px; }
.report .txt { display: grid; gap: 2px; min-width: 0; }
.report small { color: var(--muted); font-size: 12px; }
.report b { font-size: 15px; font-weight: 600; }
.report .txt span { font-size: 13px; color: #6b5442; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
</style>
