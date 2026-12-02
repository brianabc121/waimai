<script setup lang="ts">
// The platform's page of the search engines (docs/SEO_DESIGN.md §13.2): the
// codes Google and Bing check the site by, how many stores or jobs a city
// needs before its pages are listed, the AI crawlers, the switch that keeps
// the whole site out; what the sitemaps hold, what was told to IndexNow and
// to Google, the cities; and "看首屏": what the server gives for an address.
// The "AI 搜索" tab (docs/GEO_DESIGN.md §10) is AdminSEOAI.vue, the "AI 抽查"
// tab (§8) AdminSEOCheck.vue.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, put } from '../../api'
import { t } from '../../i18n'
import { fmtDateTime } from './util'
import AdminSEOAI from './AdminSEOAI.vue'
import AdminSEOCheck from './AdminSEOCheck.vue'

const route = useRoute(), router = useRouter()
type Tab = 'engines' | 'ai' | 'check'
const tab = ref<Tab>(route.query.tab === 'ai' || route.query.tab === 'check' ? route.query.tab : 'engines')
watch(tab, v => { void router.replace({ query: { ...route.query, tab: v === 'engines' ? undefined : v } }) })

interface Rules { city_stores: number; jobs_city: number; market_city: number; ai_search: boolean; ai_training: boolean; noindex: boolean
  google_verify: string; bing_verify: string; indexnow_on: boolean; indexnow_key: string; google_jobs_on: boolean
  index_market: boolean; index_plaza: boolean; index_people: boolean; same_as: string[] }
interface Notify { kind: string; last_at: string | null; last_count: number; last_error: string }
interface Log { kind: string; url: string; action: string; status: number; error: string; at: string }
interface City { id: number; country: string; slug: string; name: string; open: string; stores: number; jobs: number; market: number; listed: boolean; jobs_listed: boolean; market_listed: boolean
  plaza_listed: boolean; market_off: boolean; plaza_off: boolean }
interface Status { rules: Rules; noindex_env: boolean; noindex: boolean; indexing_key: boolean; sitemaps: Record<string, number>
  notify: Notify[]; log: Log[]; cities: City[]; key_url: string; origin: string; bots: Record<string, string[]>; from: Record<string, number> }
interface Inspect { url: string; public: boolean; private: boolean; status?: number; location?: string; canonical?: string; robots?: string
  lang?: string; title?: string; description?: string; alternates?: { lang: string; url: string }[]; jsonld?: string; head?: string; body?: string }

const view = ref<Status | null>(null)
const form = reactive<Rules>({ city_stores: 3, jobs_city: 3, market_city: 5, ai_search: true, ai_training: true, noindex: false, google_verify: '', bing_verify: '',
  indexnow_on: true, indexnow_key: '', google_jobs_on: true, index_market: true, index_plaza: true, index_people: true, same_as: [] })
// the platform's other pages, one a line (docs/GEO_DESIGN.md §11.2)
const sameAs = computed({
  get: () => (form.same_as ?? []).join('\n'),
  set: (v: string) => { form.same_as = v.split('\n').map(s => s.trim()).filter(Boolean) },
})
const error = ref(''), saved = ref(false), busy = ref(false)
const address = ref(''), seen = ref<Inspect | null>(null), looking = ref(false), lookErr = ref('')

async function load() {
  try {
    const v = await get<Status>('/admin/seo')
    view.value = v
    Object.assign(form, v.rules)
  } catch (e) { error.value = (e as ApiError).message }
}
onMounted(load)

async function save() {
  busy.value = true; error.value = ''; saved.value = false
  try {
    await put('/admin/seo', { ...form, city_stores: Number(form.city_stores), jobs_city: Number(form.jobs_city), market_city: Number(form.market_city) })
    saved.value = true
    await load()
  } catch (e) { error.value = (e as ApiError).message }
  busy.value = false
}

async function inspect() {
  if (!address.value.trim()) return
  looking.value = true; lookErr.value = ''; seen.value = null
  try { seen.value = await get<Inspect>('/admin/seo/inspect?url=' + encodeURIComponent(address.value.trim())) } catch (e) { lookErr.value = (e as ApiError).message }
  looking.value = false
}
const richTest = computed(() => seen.value ? 'https://search.google.com/test/rich-results?url=' + encodeURIComponent(seen.value.url) : '')
const kindName = (k: string) => t('ad.seo.k_' + k)

// a city's second-hand or plaza kept out of search engines, or let in again (§13.2)
const cityBusy = ref(0)
async function cityOff(c: City, what: 'market' | 'plaza', off: boolean) {
  const name = t(what === 'market' ? 'ad.seo.market' : 'ad.seo.plaza')
  if (off && !confirm(t('ad.seo.off_confirm', { city: c.name, what: name }))) return
  cityBusy.value = c.id; error.value = ''
  try {
    await put(`/admin/seo/cities/${c.id}`, { market_off: what === 'market' ? off : c.market_off, plaza_off: what === 'plaza' ? off : c.plaza_off })
    await load()
  } catch (e) { error.value = (e as ApiError).message }
  cityBusy.value = 0
}
const FROM = ['search', 'gbp', 'social', 'ai', 'direct'] as const
const fromTotal = computed(() => FROM.reduce((a, k) => a + (view.value?.from[k] ?? 0), 0))
</script>

<template>
  <div class="adm-page adm-seo">
    <div class="tabs seo-tabs" role="tablist">
      <button :class="{ on: tab === 'engines' }" role="tab" data-testid="seo-tab-engines" @click="tab = 'engines'">{{ t('ad.seo.tab_engines') }}</button>
      <button :class="{ on: tab === 'ai' }" role="tab" data-testid="seo-tab-ai" @click="tab = 'ai'">{{ t('ad.seo.tab_ai') }}</button>
      <button :class="{ on: tab === 'check' }" role="tab" data-testid="seo-tab-check" @click="tab = 'check'">{{ t('ad.seo.tab_check') }}</button>
    </div>
    <AdminSEOAI v-if="tab === 'ai'" />
    <AdminSEOCheck v-else-if="tab === 'check'" />
    <template v-else>
    <div class="banner info">{{ t('ad.seo.intro') }}</div>
    <div v-if="view?.noindex" class="banner warn" data-testid="seo-noindex">{{ view.noindex_env ? t('ad.seo.noindex_env') : t('ad.seo.noindex_on') }}</div>
    <div v-if="error" class="banner bad" data-testid="seo-error">{{ error }}</div>
    <div v-if="saved" class="banner ok" data-testid="seo-saved">{{ t('ad.set.saved') }}</div>
    <div v-if="view" class="seo-cols">
      <div>
        <div class="card">
          <div class="head"><h2>{{ t('ad.seo.verify') }}</h2></div>
          <label class="f"><b>Google Search Console</b>
            <input v-model="form.google_verify" data-testid="seo-google" placeholder="google-site-verification" />
            <small>{{ t('ad.seo.google_hint') }}</small></label>
          <label class="f"><b>Bing Webmaster Tools</b>
            <input v-model="form.bing_verify" data-testid="seo-bing" placeholder="msvalidate.01" />
            <small>{{ t('ad.seo.bing_hint') }}</small></label>
          <div class="f"><b>IndexNow</b>
            <label class="check"><input v-model="form.indexnow_on" type="checkbox" />{{ t('ad.seo.indexnow_on') }}</label>
            <small>{{ t('ad.seo.indexnow_key') }} <a :href="view.key_url" target="_blank" rel="noopener" class="mono">{{ view.key_url }}</a></small></div>
          <div class="f"><b>Google Indexing API</b>
            <label class="check"><input v-model="form.google_jobs_on" type="checkbox" />{{ t('ad.seo.jobs_on') }}</label>
            <small>{{ view.indexing_key ? t('ad.seo.indexing_set') : t('ad.seo.indexing_none') }}
              <router-link to="/admin/settings">{{ t('ad.settings') }} ›</router-link></small></div>
        </div>
        <div class="card">
          <div class="head"><h2>{{ t('ad.seo.same_as') }}</h2></div>
          <label class="f"><textarea v-model.lazy="sameAs" rows="4" data-testid="seo-same-as" placeholder="https://www.youtube.com/@…"></textarea>
            <small>{{ t('ad.seo.same_as_hint') }}</small></label>
        </div>
        <div class="card">
          <div class="head"><h2>{{ t('ad.seo.rules') }}</h2></div>
          <div class="grid2">
            <label class="f"><b>{{ t('ad.seo.city_stores') }}</b><input v-model.number="form.city_stores" type="number" min="1" max="100" data-testid="seo-city-stores" /></label>
            <label class="f"><b>{{ t('ad.seo.jobs_city') }}</b><input v-model.number="form.jobs_city" type="number" min="1" max="100" /></label>
            <label class="f"><b>{{ t('ad.seo.market_city') }}</b><input v-model.number="form.market_city" type="number" min="1" max="100" data-testid="seo-market-city" /></label>
          </div>
          <div class="f"><b>{{ t('ad.seo.ugc') }}</b>
            <label class="check"><input v-model="form.index_market" type="checkbox" data-testid="seo-index-market" />{{ t('ad.seo.index_market') }}</label>
            <label class="check"><input v-model="form.index_plaza" type="checkbox" data-testid="seo-index-plaza" />{{ t('ad.seo.index_plaza') }}</label>
            <label class="check"><input v-model="form.index_people" type="checkbox" :disabled="!form.index_plaza" data-testid="seo-index-people" />{{ t('ad.seo.index_people') }}</label>
            <small>{{ t('ad.seo.ugc_hint') }}</small></div>
          <div class="f"><b>{{ t('ad.seo.ai') }}</b>
            <label class="check"><input v-model="form.ai_search" type="checkbox" data-testid="seo-ai-search" />{{ t('ad.seo.ai_search') }}</label>
            <small class="mono">{{ view.bots.search?.join(', ') }}</small>
            <label class="check"><input v-model="form.ai_training" type="checkbox" data-testid="seo-ai-training" />{{ t('ad.seo.ai_training') }}</label>
            <small class="mono">{{ view.bots.training?.join(', ') }}</small></div>
          <div class="f danger"><label class="check"><input v-model="form.noindex" type="checkbox" data-testid="seo-noindex-box" /><b>{{ t('ad.seo.noindex') }}</b></label>
            <small>{{ t('ad.seo.noindex_hint') }}</small></div>
          <div class="foot"><button class="btn primary" :disabled="busy" data-testid="seo-save" @click="save">{{ t('save') }}</button></div>
        </div>
      </div>
      <div>
        <div class="card">
          <div class="head"><h2>{{ t('ad.seo.state') }}</h2></div>
          <div v-for="k in ['mall', 'stores', 'jobs', 'market', 'plaza']" :key="k" class="stat" :data-sitemap="k"><span>sitemap-{{ k }}.xml</span><b>{{ view.sitemaps[k] ?? 0 }}</b></div>
          <div v-for="n in view.notify" :key="n.kind" class="stat" :data-kind="n.kind">
            <span>{{ kindName(n.kind) }} · {{ n.last_at ? fmtDateTime(n.last_at) : t('ad.seo.never') }}</span><b>{{ n.last_count }}</b>
            <small v-if="n.last_error" class="bad">{{ n.last_error }}</small></div>
          <details v-if="view.log.length"><summary>{{ t('ad.seo.log') }}</summary>
            <table class="tbl"><tbody><tr v-for="(l, i) in view.log" :key="i">
              <td class="small">{{ fmtDateTime(l.at) }}</td><td class="small">{{ kindName(l.kind) }}</td>
              <td class="small mono">{{ l.url }}</td><td class="small">{{ l.action }}</td><td class="small" :class="{ bad: l.error }">{{ l.error || l.status }}</td></tr></tbody></table>
          </details>
        </div>
        <div class="card">
          <div class="head"><h2>{{ t('ad.seo.cities') }}</h2><router-link to="/admin/community/plazas" class="small">{{ t('ad.seo.cities_edit') }} ›</router-link></div>
          <table class="tbl" data-testid="seo-cities"><thead><tr><th>{{ t('ad.seo.city') }}</th><th class="right">{{ t('ad.seo.stores') }}</th><th class="right">{{ t('ad.seo.jobs') }}</th><th class="right">{{ t('ad.seo.market') }}</th><th class="right">{{ t('ad.seo.plaza') }}</th></tr></thead>
            <tbody><tr v-for="c in view.cities" :key="c.id" :data-city="c.slug">
              <td><a :href="`${view.origin}/mall/${c.country.toLowerCase()}/${c.slug}`" target="_blank" rel="noopener">{{ c.name }}</a> <span class="muted small">{{ c.country }} · {{ c.slug }}</span></td>
              <td class="right"><span :class="c.listed ? 'ok' : 'muted'">{{ c.stores }} {{ c.listed ? '✓' : '' }}</span></td>
              <td class="right"><span :class="c.jobs_listed ? 'ok' : 'muted'">{{ c.jobs }} {{ c.jobs_listed ? '✓' : '' }}</span></td>
              <td class="right"><span :class="c.market_listed ? 'ok' : 'muted'">{{ c.market }} {{ c.market_listed ? '✓' : '' }}</span>
                <button type="button" class="btn link small" :class="{ bad: !c.market_off }" :disabled="cityBusy === c.id" data-testid="seo-city-market"
                  @click="cityOff(c, 'market', !c.market_off)">{{ c.market_off ? t('ad.seo.let_in') : t('ad.seo.keep_out') }}</button></td>
              <td class="right"><span :class="c.plaza_listed ? 'ok' : 'muted'">{{ c.plaza_listed ? '✓' : '—' }}</span>
                <button type="button" class="btn link small" :class="{ bad: !c.plaza_off }" :disabled="cityBusy === c.id" data-testid="seo-city-plaza"
                  @click="cityOff(c, 'plaza', !c.plaza_off)">{{ c.plaza_off ? t('ad.seo.let_in') : t('ad.seo.keep_out') }}</button></td></tr></tbody></table>
          <small class="muted">{{ t('ad.seo.cities_hint') }}</small>
          <small class="muted">{{ t('ad.seo.off_hint') }}</small>
        </div>
        <div class="card" data-testid="seo-from">
          <div class="head"><h2>{{ t('ad.seo.from') }}</h2></div>
          <div v-for="k in FROM" :key="k" class="stat" :data-from="k"><span>{{ t('ad.seo.f_' + k) }}</span>
            <b>{{ view.from[k] ?? 0 }}<small v-if="fromTotal" class="muted"> · {{ Math.round((view.from[k] ?? 0) * 100 / fromTotal) }}%</small></b></div>
          <small class="muted">{{ t('ad.seo.from_hint') }}</small>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="head"><h2>{{ t('ad.seo.inspect') }}</h2></div>
      <form class="look" @submit.prevent="inspect">
        <input v-model="address" :placeholder="(view?.origin || 'https://order.example.com') + '/mall/ph/makati'" data-testid="seo-inspect-url" />
        <button class="btn" :disabled="looking" data-testid="seo-inspect">{{ t('ad.seo.look') }}</button>
      </form>
      <div v-if="lookErr" class="banner bad">{{ lookErr }}</div>
      <div v-if="seen" class="seen" data-testid="seo-seen">
        <p v-if="!seen.public">{{ seen.private ? t('ad.seo.private') : t('ad.seo.not_public') }}</p>
        <template v-else>
          <div class="kv"><span>HTTP</span><b data-testid="seo-seen-status">{{ seen.status }}<template v-if="seen.location"> → {{ seen.location }}</template></b></div>
          <div class="kv"><span>title</span><b>{{ seen.title }}</b></div>
          <div class="kv"><span>description</span><b>{{ seen.description }}</b></div>
          <div class="kv"><span>canonical</span><b class="mono">{{ seen.canonical }}</b></div>
          <div class="kv"><span>robots</span><b>{{ seen.robots || 'index, follow' }}</b></div>
          <div v-if="seen.alternates?.length" class="kv"><span>hreflang</span><b class="mono small"><template v-for="a in seen.alternates" :key="a.lang">{{ a.lang }} {{ a.url }}<br /></template></b></div>
          <a :href="richTest" target="_blank" rel="noopener" class="small">{{ t('ad.seo.rich_test') }} ›</a>
          <details v-if="seen.jsonld"><summary>JSON-LD</summary><pre>{{ seen.jsonld }}</pre></details>
          <details v-if="seen.body"><summary>{{ t('ad.seo.first_screen') }}</summary><pre>{{ seen.body }}</pre></details>
        </template>
      </div>
    </div>
    </template>
  </div>
</template>

<style scoped>
.seo-tabs { justify-self: start; }
.seo-cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 16px; align-items: start; }
.seo-cols .card { margin-bottom: 16px; }
@media (max-width: 900px) { .seo-cols { grid-template-columns: 1fr; } }
.f { display: block; font-size: 13px; margin-bottom: 14px; min-width: 0; }
.f b { display: block; margin-bottom: 5px; }
.f input:not([type]), .f input[type=number] { width: 100%; box-sizing: border-box; }
.f small { display: block; margin-top: 4px; color: var(--muted, #8a929c); font-size: 12px; word-break: break-all; }
.f .check { display: flex; align-items: center; gap: 6px; margin-top: 4px; }
.f.danger b { display: inline; color: var(--bad, #c62828); }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 16px; }
.foot { display: flex; gap: 8px; }
.stat { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0 12px; padding: 8px 0; border-top: 1px solid var(--line, #eee); font-size: 13.5px; }
.stat:first-of-type { border-top: 0; }
.stat small { grid-column: 1 / -1; }
.stat b { word-break: break-all; text-align: end; }
.bad { color: var(--bad, #c62828); }
.ok { color: var(--ok, #16803c); }
.kv { display: grid; grid-template-columns: 100px minmax(0, 1fr); gap: 0 12px; padding: 8px 0; border-top: 1px solid var(--line, #eee); font-size: 13.5px; }
.kv span { color: var(--muted, #8a929c); }
.kv b { font-weight: 500; word-break: break-all; }
.tbl th { text-align: start; }
.tbl th.right { text-align: end; }
.look { display: flex; gap: 8px; margin-bottom: 10px; }
.look input { flex: 1; min-width: 0; }
pre { white-space: pre-wrap; word-break: break-all; font-size: 12px; background: #f7f7f8; padding: 8px; border-radius: 6px; max-height: 420px; overflow: auto; }
.mono { font-family: ui-monospace, Menlo, Consolas, monospace; }
</style>
