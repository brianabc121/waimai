<script setup lang="ts">
// The plaza's channel 黄页 (docs/YELLOW_PAGES_DESIGN.md §5, HY1–HY3, 效果图 01
// and 03): like an early telephone book, the categories first. On a computer
// twelve blocks, each with its categories as lines of links and how many in
// the city's circle (none: pale); on a phone the twelve as tiles, each opening
// its list. Then what was listed lately and what is most recommended, and at
// the end "没找到？登记一条 / 推荐一家". The search finds names, categories and
// words; a number finds the business or organisation it is of (HY8).
// A country that turned the directory off has no channel; one that made it
// read-only shows it without "登记一条". 常用电话 (HY60) beside the directory on
// a computer, under it on a phone.
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { onBack } from '../../kept'
import { mall, regionName, shortPlace, start } from '../../mall'
import { channelCity, type PlazaCity } from '../../plaza'
import { wide } from '../../wide'
import { YP_MARKS, YP_POPULAR, catName, ypError, ypFresh, ypHome, ypListTo, ypReads, type YpCategory, type YpHome } from '../../yp'
import MallLocation from '../mall/MallLocation.vue'
import PlazaCities from '../plaza/PlazaCities.vue'
import PlazaFrame from '../plaza/PlazaFrame.vue'
import YpHotlines from './YpHotlines.vue'
import YpItem from './YpItem.vue'

const router = useRouter()
const home = ref<YpHome | null>(null), error = ref(''), typed = ref(''), cat = ref('')
const showLoc = ref(false)
const { list: cityList, city, choosing, init: initCity, pick } = channelCity()
const place = computed(() => city.value?.name ?? (mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc')))
const subs = computed(() => {
  const m = new Map<string, YpCategory>()
  for (const c of home.value?.categories ?? []) for (const s of c.subs ?? []) m.set(s.slug, s)
  return m
})
const popular = computed(() => YP_POPULAR.map(s => subs.value.get(s)).filter((c): c is YpCategory => !!c))
const listOf = (slug: string) => ypListTo(city.value, slug)

let seq = 0
async function load() {
  const n = ++seq
  error.value = ''
  try {
    const h = await ypHome(city.value?.id)
    if (n === seq) home.value = h
  } catch (e) { if (n === seq) error.value = ypError(e) }
}
watch(() => [city.value?.id, mall.loc?.lat, mall.loc?.lng].join('|'), () => void load())
// kept while an entry is read (App.vue)
onBack(t => {
  const h = home.value
  if (h) { h.new = ypFresh(h.new, t); h.top = ypFresh(h.top, t) }
}, () => void load(), ypReads.madeSince)
function search() {
  const q = typed.value.trim()
  if (!q && !cat.value) return
  void router.push(ypListTo(city.value, cat.value, { q: q || undefined }))
}
function pickCity(c: PlazaCity) { pick(c) }
// the session is read first, as the other channels' buttons do
async function create(own = true) {
  const to = own ? '/directory/new' : '/directory/new?add=1'
  void router.push((await loadCustomer()) ? to : loginRoute(to))
}
onMounted(async () => {
  void start()
  const c = await initCity()
  if (!c) void load()
})
</script>

<template>
  <PlazaFrame channel="yp" data-testid="yp-home" :where="place" where-id="yp-loc" :country="home?.country || city?.country"
    v-model="typed" query="" :placeholder="t('yp.search_ph')" search-id="yp-search" @search="search" @clear="typed = ''"
    @where="cityList ? choosing = true : showLoc = true">
    <template v-if="wide && home && home.mode !== 'off'" #info>
      <small data-testid="yp-total">{{ t('yp.total', { n: home.total }) }}<template v-if="city"> · {{ t('jb.city_km', { km: city.radius_km }) }}</template></small>
    </template>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!home" class="muted">{{ t('loading') }}</div>
    <div v-else-if="home.mode === 'off'" class="card empty" data-testid="yp-off">{{ t('yp.off') }}</div>
    <div v-else class="yh" :class="{ pc: wide }">
      <div class="yh-main">
        <p v-if="home.mode === 'view'" class="pz-note" data-testid="yp-view-only">{{ t('yp.view_only') }}</p>
        <section class="yh-dir" data-testid="yp-directory">
          <h2 v-if="wide"><span class="tag">{{ t('yp.nav') }}</span>{{ city ? t('yp.title', { city: city.name }) : t('yp.title_here') }}</h2>
          <form v-if="wide" class="yh-q" role="search" @submit.prevent="search">
            <select v-model="cat" :aria-label="t('yp.cats_all')" data-testid="yp-home-cat">
              <option value="">{{ t('yp.cats_all') }}</option>
              <option v-for="c in home.categories" :key="c.slug" :value="c.slug">{{ catName(c) }}</option>
            </select>
            <input v-model="typed" type="search" maxlength="60" :placeholder="t('yp.search_ph')" data-testid="yp-home-q" />
            <button class="go">{{ t('yp.search') }}</button>
          </form>
          <p v-if="popular.length" class="yh-pop"><span>{{ t('yp.popular') }}：</span>
            <router-link v-for="c in popular" :key="c.slug" :to="listOf(c.slug)" :data-cat="c.slug">{{ catName(c) }}</router-link></p>

          <div v-if="wide" class="yh-blocks">
            <div v-for="c in home.categories" :key="c.slug" class="yb-block" :data-top="c.slug">
              <span class="ic" aria-hidden="true">{{ c.icon }}</span>
              <div>
                <router-link :to="listOf(c.slug)" class="tt" data-testid="yp-top">{{ catName(c) }}</router-link> <small>{{ c.count }}</small>
                <p class="ss">
                  <router-link v-for="s in c.subs ?? []" :key="s.slug" :to="listOf(s.slug)" :class="{ zero: !s.count }" data-testid="yp-sub" :data-cat="s.slug">{{ catName(s) }}<small>({{ s.count }})</small></router-link>
                </p>
              </div>
            </div>
          </div>
          <div v-else class="yh-tiles">
            <router-link v-for="c in home.categories" :key="c.slug" :to="listOf(c.slug)" class="tile" data-testid="yp-top" :data-top="c.slug">
              <span class="ic" aria-hidden="true">{{ c.icon }}</span><b>{{ catName(c) }}</b><small>{{ c.count }}</small></router-link>
          </div>

          <div v-if="home.mode === 'open'" class="yh-none">
            <span>{{ t('yp.not_found') }}</span>
            <button type="button" class="lnk" data-testid="yp-home-new" @click="create(true)">{{ t('yp.new') }}</button><small>（{{ t('yp.own_sub') }}）</small>
            <button type="button" class="lnk" data-testid="yp-home-add" @click="create(false)">{{ t('yp.add') }}</button><small>（{{ t('yp.add_sub') }}）</small>
          </div>
        </section>
        <YpHotlines v-if="!wide && home.hotlines.length" :list="home.hotlines" />

        <section v-if="home.new.length" class="yh-sec" data-testid="yp-new-list">
          <h3>{{ t('yp.new_h') }} <small>{{ t('yp.new_sub', { n: home.new_days }) }}</small>
            <router-link :to="ypListTo(city, '', { sort: 'new' })" class="all">{{ t('yp.all') }} ›</router-link></h3>
          <div class="yh-grid"><YpItem v-for="e in home.new" :key="e.code" :e="e" small /></div>
        </section>
        <section v-if="home.top.length" class="yh-sec" data-testid="yp-top-list">
          <h3>{{ t('yp.top_h') }} <small>{{ t('yp.top_sub') }}</small>
            <router-link :to="ypListTo(city, '', { sort: 'rec' })" class="all">{{ t('yp.all') }} ›</router-link></h3>
          <div class="yh-list"><YpItem v-for="e in home.top" :key="e.code" :e="e" /></div>
        </section>
        <div v-if="!home.total" class="card empty" data-testid="yp-empty">{{ home.mode === 'open' ? t('yp.empty') : t('yp.none_filtered') }}</div>
      </div>

      <aside v-if="wide" class="yh-side">
        <YpHotlines v-if="home.hotlines.length" :list="home.hotlines" />
        <router-link to="/me/directory" class="card side-mine" data-testid="yp-side-mine"><b>{{ t('yp.mine') }}</b><small>{{ t('yp.mine_intro') }} ›</small></router-link>
        <div class="card side-marks">
          <h4>{{ t('yp.marks_h') }}</h4>
          <p v-for="m in YP_MARKS" :key="m"><span class="ymk" :class="'m-' + m">{{ t('yp.mark.' + m) }}</span>{{ t('yp.mark_d.' + m) }}</p>
          <small class="muted">{{ t('yp.mark_note') }}</small>
        </div>
        <div class="card side-safe">
          <h4>🛡 {{ t('yp.safety_h') }}</h4>
          <p>{{ t('yp.safety') }}</p>
        </div>
      </aside>
    </div>

    <template v-if="home?.mode === 'open'" #act>
      <button type="button" class="pz-fab" data-testid="yp-new" @click="create(true)">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg>{{ t('yp.new') }}</button>
    </template>
    <template #cities><PlazaCities v-if="choosing && cityList" :list="cityList" :chosen="city?.id ?? 0" @pick="pickCity" @close="choosing = false" /></template>
    <template #after>
      <MallLocation v-if="showLoc" @close="showLoc = false" />
    </template>
  </PlazaFrame>
</template>

<style scoped>
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.yh { display: grid; gap: 14px; }
.yh.pc { grid-template-columns: minmax(0, 1fr) 340px; align-items: start; gap: 20px; }
.yh-main { display: grid; gap: 14px; min-width: 0; }
.yh-dir { display: grid; gap: 12px; padding: 14px; border-radius: 14px; background: #fff8e6; border: 1px solid #f1dcae; }
.yh-dir h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 19px; font-weight: 600; }
.yh-dir h2 .tag { font-size: 12.5px; background: var(--gold, #e8b84a); color: var(--red-deep, #7a1d14); border-radius: 4px; padding: 1px 7px; font-weight: 700; }
.yh-q { display: flex; border: 2px solid var(--red); border-radius: 10px; overflow: hidden; background: #fff; }
.yh-q select { border: 0; border-inline-end: 1px solid #ecd9c6; padding: 0 10px; font: inherit; font-size: 14px; background: #fff; width: auto; max-width: 160px; }
.yh-q input { flex: 1; border: 0; padding: 10px 12px; font: inherit; font-size: 15px; min-width: 0; outline: none; }
.yh-q .go { border: 0; background: var(--red); color: #fff; font: inherit; font-weight: 700; padding: 0 26px; cursor: pointer; }
.yh-pop { margin: 0; display: flex; flex-wrap: wrap; gap: 4px 12px; font-size: 13.5px; color: var(--muted); }
.yh-pop a { color: var(--red); text-decoration: underline; text-underline-offset: 3px; }
.yh-blocks { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); border-top: 1px dashed #e7cf9e; }
.yb-block { display: grid; grid-template-columns: 34px minmax(0, 1fr); gap: 10px; padding: 14px 10px; border-bottom: 1px dashed #e7cf9e; }
.yb-block:not(:nth-child(3n)) { border-inline-end: 1px dashed #e7cf9e; }
.yb-block .ic { width: 34px; height: 34px; border-radius: 9px; background: #fff; display: grid; place-items: center; font-size: 19px; box-shadow: 0 1px 3px rgba(90, 40, 15, .12); }
.yb-block .tt { font-size: 16.5px; font-weight: 600; color: var(--red-deep, #7a1d14); text-decoration: none; }
.yb-block .tt + small { color: var(--muted); font-size: 12.5px; }
.ss { margin: 6px 0 0; display: flex; flex-wrap: wrap; gap: 4px 12px; font-size: 14px; line-height: 1.7; }
.ss a { color: #a3412f; text-decoration: none; }
.ss a:hover { text-decoration: underline; }
.ss a small { color: #b39a86; font-size: 12px; margin-inline-start: 1px; }
.ss a.zero { color: #c4b2a2; }
.yh-tiles { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; }
.tile { display: grid; justify-items: center; gap: 2px; padding: 10px 2px; text-decoration: none; color: var(--ink); border-radius: 10px; }
.tile:active { background: #fdecc4; }
.tile .ic { width: 46px; height: 46px; border-radius: 50%; background: #fff; display: grid; place-items: center; font-size: 24px; box-shadow: 0 2px 6px rgba(90, 40, 15, .12); }
.tile b { font-size: 13px; font-weight: 500; text-align: center; line-height: 1.3; }
.tile small { font-size: 11.5px; color: var(--muted); }
.yh-none { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 6px; font-size: 13.5px; color: var(--muted); border-top: 1px dashed #e7cf9e; padding-top: 10px; }
.lnk { border: 0; background: none; padding: 0; color: var(--red); font: inherit; font-weight: 600; cursor: pointer; min-height: 0; }
.yh-sec h3 { display: flex; align-items: baseline; gap: 8px; margin: 4px 2px 10px; font-size: 17px; }
.yh-sec h3 small { font-size: 12.5px; color: var(--muted); font-weight: 400; }
.yh-sec .all { margin-inline-start: auto; font-size: 13px; color: var(--red); font-weight: 400; text-decoration: none; }
.yh-grid { display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); }
.yh-list { display: grid; gap: 8px; }
@media (min-width: 768px) { .yh-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (min-width: 1600px) { .yh-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
.yh-side { display: grid; gap: 14px; position: sticky; top: 12px; }
.side-mine { display: grid; gap: 2px; text-decoration: none; color: var(--ink); }
.side-mine small { color: var(--muted); }
.yh-side h4 { margin: 0 0 8px; font-size: 15px; }
.side-marks p { margin: 0 0 6px; font-size: 13px; display: flex; gap: 6px; align-items: baseline; }
.ymk { flex: none; font-size: 11.5px; padding: 0 6px; border-radius: 4px; background: #eef0f4; color: #4b5563; white-space: nowrap; }
.ymk.m-phone { background: #e6f4ec; color: #23784b; } .ymk.m-claimed { background: #e8eefc; color: #3554a5; }
.ymk.m-store { background: var(--gold-soft, #fbe7b3); color: var(--red-deep, #7a1d14); } .ymk.m-platform { background: var(--red); color: #fff; }
.side-safe { background: #fff8e6; }
.side-safe p { margin: 0; font-size: 13px; line-height: 1.7; color: #8a5a24; }
@media (max-width: 1279px) { .yh.pc { grid-template-columns: minmax(0, 1fr) 280px; } .yh-blocks { grid-template-columns: repeat(2, minmax(0, 1fr)); } .yb-block:not(:nth-child(3n)) { border-inline-end: 0; } .yb-block:nth-child(odd) { border-inline-end: 1px dashed #e7cf9e; } }
</style>
