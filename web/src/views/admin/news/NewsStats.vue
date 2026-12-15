<script setup lang="ts">
// 新闻数据 (docs/NEWS_DESIGN.md §6.8, 效果图 10): the reads of 7, 30 or 90
// days (a person once a day), how many read to the end, the shares and where
// they went, the reads and sign-ups they brought, the reads from search
// engines and pushes; by day, by section, each news; the sources written up,
// the editors; the addresses of a month by country, with Singapore's against
// its online news licence (§2.3); the pushes sent. Only those who may review.
import { computed, onMounted, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { fmtDate, fmtDateTime } from '../util'
import { deskError, newsStats, type NewsStatsPage } from './newsAdmin'
import { latest } from '../../../retry'
import { countryName } from '../../../coupons'

const days = ref(7)
const page = ref<NewsStatsPage | null>(null)
const error = ref(''), busy = ref(false)

// the days last picked are the ones shown: an answer for days picked before
// that comes later is dropped (review 5b80f72 F07b-11)
const turn = latest()
async function load() {
  const mine = turn.next()
  busy.value = true; error.value = ''
  try {
    const r = await newsStats(days.value)
    if (mine()) page.value = r
  } catch (e) { if (mine()) error.value = deskError(e) }
  if (mine()) busy.value = false
}
onMounted(load)
watch(days, load)

const n = (x: number) => x.toLocaleString()
const pct = (a: number, b: number) => b ? Math.round(a / b * 100) + '%' : '—'
const total = computed(() => page.value?.total)
const sections = computed(() => (page.value?.sections ?? []).filter(s => s.reads > 0 || s.articles > 0).sort((a, b) => b.reads - a.reads))
const maxSection = computed(() => Math.max(1, ...sections.value.map(s => s.reads)))
const ways = computed(() => Object.entries(page.value?.total.ways ?? {}).sort((a, b) => b[1] - a[1]))
const maxWay = computed(() => Math.max(1, ...ways.value.map(w => w[1])))
const maxDay = computed(() => Math.max(1, ...(page.value?.days ?? []).map(d => d.reads)))
const wayName = (w: string) => { const k = 'ad.nw.way.' + w, s = t(k); return s === k ? w : s }
const waysOf = (m: Record<string, number>) => Object.entries(m).sort((a, b) => b[1] - a[1]).map(([w, c]) => `${wayName(w)} ${c}`).join(' · ')
// in the language the page is in, not the browser's (review 5b80f72 F07b-22)
const country = (cc: string) => countryName(cc)
</script>

<template>
  <div class="page nws" data-testid="news-stats">
    <div class="row between">
      <p class="muted small" style="margin:0">{{ t('ad.nw.da.intro') }}</p>
      <div class="seg light">
        <button v-for="d in [7, 30, 90]" :key="d" type="button" :class="{ on: days === d }" :data-days="d" @click="days = d">{{ t('ad.nw.da.days', { n: d }) }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="news-stats-error">{{ error }}</div>
    <div v-if="!page" class="muted">{{ busy ? t('loading') : '' }}</div>
    <template v-else-if="total">
      <div class="kpis" data-testid="news-stats-kpis">
        <div class="card kpi"><small>{{ t('ad.nw.da.reads') }}</small><b data-testid="stat-reads">{{ n(total.reads) }}</b></div>
        <div class="card kpi"><small>{{ t('ad.nw.da.done') }}</small><b data-testid="stat-done">{{ pct(total.done, total.reads) }}</b></div>
        <div class="card kpi"><small>{{ t('ad.nw.da.shares') }}</small><b data-testid="stat-shares">{{ n(total.shares) }}</b></div>
        <div class="card kpi"><small>{{ t('ad.nw.da.from_share') }}</small><b data-testid="stat-from-share">{{ n(total.from_share) }}</b>
          <em data-testid="stat-signups">{{ t('ad.nw.da.signups', { n: total.signups }) }}</em></div>
        <div class="card kpi"><small>{{ t('ad.nw.da.from_search') }}</small><b data-testid="stat-from-search">{{ n(total.from_search) }}</b>
          <em>{{ t('ad.nw.da.from_push') }} {{ n(total.from_push) }}</em></div>
      </div>

      <div class="card sg" :class="{ near: page.singapore.near }" data-testid="news-stats-sg">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="9" /><path d="M12 7v6M12 16.5v.5" /></svg>
        <span><b v-if="page.singapore.near">{{ t('ad.nw.da.sg_near') }}<br /></b>{{ t('ad.nw.da.sg', { this: n(page.singapore.this), last: n(page.singapore.last), limit: n(page.singapore.limit) }) }}</span>
      </div>

      <section class="card">
        <h3>{{ t('ad.nw.da.by_day') }}</h3>
        <div class="days" :class="{ many: page.days.length > 31 }">
          <div v-for="d in page.days" :key="d.day" class="day" :title="`${d.day} · ${n(d.reads)}`">
            <i :style="{ height: (d.reads / maxDay * 100) + '%' }"><i :style="{ height: d.reads ? (d.done / d.reads * 100) + '%' : 0 }"></i></i>
            <small v-if="page.days.length <= 31">{{ d.day.slice(5) }}</small>
          </div>
        </div>
      </section>

      <div class="two">
        <section class="card">
          <h3>{{ t('ad.nw.da.by_section') }}</h3>
          <div v-for="s in sections" :key="s.code" class="bar" data-testid="stat-section" :data-code="s.code">
            <span>{{ s.name }}</span><i><i :style="{ width: (s.reads / maxSection * 100) + '%' }"></i></i><b>{{ n(s.reads) }}</b></div>
          <p v-if="!sections.length" class="muted small">{{ t('ad.nw.da.none') }}</p>
        </section>
        <section class="card">
          <h3>{{ t('ad.nw.da.ways') }}</h3>
          <div v-for="[w, c] in ways" :key="w" class="bar gold" data-testid="stat-way" :data-way="w">
            <span>{{ wayName(w) }}</span><i><i :style="{ width: (c / maxWay * 100) + '%' }"></i></i><b>{{ n(c) }}</b></div>
          <p v-if="!ways.length" class="muted small">{{ t('ad.nw.da.none') }}</p>
        </section>
      </div>

      <section class="card tbl-wrap">
        <h3>{{ t('ad.nw.da.articles') }}</h3>
        <table class="data">
          <thead><tr><th>{{ t('ad.nw.da.title') }}</th><th class="num">{{ t('ad.nw.da.reads') }}</th><th class="num">{{ t('ad.nw.da.done') }}</th>
            <th class="num">{{ t('ad.nw.da.from_search') }}</th><th class="num">{{ t('ad.nw.da.from_push') }}</th><th class="num">{{ t('ad.nw.da.likes') }}</th>
            <th class="num">{{ t('ad.nw.da.comments') }}</th><th class="num">{{ t('ad.nw.da.saves') }}</th><th>{{ t('ad.nw.da.shares') }}</th>
            <th class="num">{{ t('ad.nw.da.from_share') }}</th><th class="num">{{ t('ad.nw.da.signups_h') }}</th></tr></thead>
          <tbody>
            <tr v-for="a in page.articles" :key="a.id" data-testid="stat-article" :data-id="a.id">
              <td class="tt"><router-link :to="`/admin/news/${a.id}`">{{ a.title }}</router-link><br />
                <small class="muted">{{ [a.section, a.published_at ? fmtDate(a.published_at) : '', a.status === 'removed' ? t('ad.nw.st.removed') : ''].filter(Boolean).join(' · ') }}</small></td>
              <td class="num" data-testid="stat-article-reads">{{ n(a.reads) }}</td><td class="num" data-testid="stat-article-done">{{ pct(a.done, a.reads) }}</td>
              <td class="num">{{ n(a.from_search) }}</td><td class="num">{{ n(a.from_push) }}</td><td class="num">{{ n(a.likes) }}</td>
              <td class="num">{{ n(a.comments) }}</td><td class="num">{{ n(a.saves) }}</td>
              <td><b>{{ n(a.shares) }}</b><br /><small class="muted" data-testid="stat-article-ways">{{ waysOf(a.ways) }}</small></td>
              <td class="num" data-testid="stat-article-from-share">{{ n(a.from_share) }}</td><td class="num" data-testid="stat-article-signups">{{ n(a.signups) }}</td>
            </tr>
            <tr v-if="!page.articles.length"><td colspan="11" class="muted">{{ t('ad.nw.da.none') }}</td></tr>
          </tbody>
        </table>
      </section>

      <div class="two">
        <section class="card tbl-wrap">
          <h3>{{ t('ad.nw.da.editors') }}</h3>
          <table class="data">
            <thead><tr><th>{{ t('ad.nw.da.editor') }}</th><th class="num">{{ t('ad.nw.da.n_articles') }}</th><th class="num">{{ t('ad.nw.da.reads') }}</th><th class="num">{{ t('ad.nw.da.avg') }}</th></tr></thead>
            <tbody>
              <tr v-for="e in page.editors" :key="e.name"><td>{{ e.name }}</td><td class="num">{{ e.articles }}</td><td class="num">{{ n(e.reads) }}</td><td class="num">{{ e.avg_reads ?? 0 }}</td></tr>
              <tr v-if="!page.editors.length"><td colspan="4" class="muted">{{ t('ad.nw.da.none') }}</td></tr>
            </tbody>
          </table>
        </section>
        <section class="card tbl-wrap">
          <h3>{{ t('ad.nw.da.sources') }}</h3>
          <table class="data">
            <thead><tr><th>{{ t('ad.nw.da.source') }}</th><th class="num">{{ t('ad.nw.da.times') }}</th></tr></thead>
            <tbody>
              <tr v-for="s in page.sources" :key="s.name"><td>{{ s.name }}</td><td class="num">{{ s.articles }}</td></tr>
              <tr v-if="!page.sources.length"><td colspan="2" class="muted">{{ t('ad.nw.da.none') }}</td></tr>
            </tbody>
          </table>
        </section>
      </div>

      <div class="two">
        <section class="card tbl-wrap">
          <h3>{{ t('ad.nw.da.ips') }}</h3>
          <table class="data">
            <thead><tr><th>{{ t('ad.nw.da.country') }}</th><th>{{ t('ad.nw.da.month') }}</th><th class="num">IP</th></tr></thead>
            <tbody>
              <tr v-for="x in page.ips" :key="x.country + x.month" data-testid="stat-ip" :data-country="x.country"><td>{{ country(x.country) }}</td><td>{{ x.month }}</td><td class="num">{{ n(x.ips) }}</td></tr>
              <tr v-if="!page.ips.length"><td colspan="3" class="muted">{{ t('ad.nw.da.none') }}</td></tr>
            </tbody>
          </table>
        </section>
        <section class="card tbl-wrap">
          <h3>{{ t('ad.nw.da.pushes') }}</h3>
          <table class="data">
            <thead><tr><th>{{ t('ad.nw.da.title') }}</th><th>{{ t('ad.nw.da.where') }}</th><th class="num">{{ t('ad.nw.da.sent') }}</th><th>{{ t('ad.nw.da.when') }}</th></tr></thead>
            <tbody>
              <tr v-for="(p, i) in page.pushes" :key="i" data-testid="stat-push" :data-kind="p.kind">
                <td><small class="tag" :class="p.kind">{{ t('ad.nw.da.push_kind.' + p.kind) }}</small><br />
                  <router-link v-if="p.article_id" :to="`/admin/news/${p.article_id}`">{{ p.title }}</router-link><span v-else>{{ p.title }}</span></td>
                <td>{{ [p.country ? country(p.country) : '', p.city].filter(Boolean).join(' · ') || '—' }}</td>
                <td class="num">{{ n(p.sent) }}</td><td>{{ fmtDateTime(p.at) }}</td></tr>
              <tr v-if="!page.pushes.length"><td colspan="4" class="muted">{{ t('ad.nw.da.none') }}</td></tr>
            </tbody>
          </table>
        </section>
      </div>
    </template>
  </div>
</template>

<style scoped>
.nws { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
h3 { margin: 0 0 10px; font-size: 15px; }
.kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; }
.kpi { display: grid; gap: 4px; padding: 12px 14px; }
.kpi small { color: var(--muted); font-size: 12px; }
.kpi b { font-size: 24px; font-variant-numeric: tabular-nums; }
.kpi em { font-style: normal; font-size: 12px; color: #a06a00; }
.sg { display: flex; gap: 8px; align-items: flex-start; background: #fff8e6; border: 1px solid #f1d590; color: #7a5200; font-size: 13px; line-height: 1.6; }
.sg svg { flex: none; margin-top: 2px; }
.sg.near { background: #fdecea; border-color: #f3b8b0; color: #a12619; }
.days { display: flex; align-items: flex-end; gap: 4px; height: 140px; padding-bottom: 18px; position: relative; }
.days.many { gap: 1px; padding-bottom: 0; }
.day { flex: 1; min-width: 0; height: 100%; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; position: relative; }
.day > i { display: flex; flex-direction: column; justify-content: flex-end; width: 100%; max-width: 28px; background: #e8c9c3; border-radius: 3px 3px 0 0; min-height: 1px; }
.day > i > i { display: block; background: #a02c20; border-radius: 3px 3px 0 0; }
.day small { position: absolute; bottom: -18px; font-size: 10px; color: var(--muted); white-space: nowrap; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
@media (max-width: 900px) { .two { grid-template-columns: 1fr; } }
.bar { display: grid; grid-template-columns: 96px 1fr 64px; gap: 10px; align-items: center; font-size: 13px; padding: 3px 0; }
.bar span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar > i { height: 10px; background: #f3ece2; border-radius: 5px; overflow: hidden; }
.bar > i > i { display: block; height: 100%; background: #a02c20; border-radius: 5px; }
.bar.gold > i > i { background: #d4952d; }
.bar b { text-align: end; font-variant-numeric: tabular-nums; }
.tbl-wrap { overflow-x: auto; }
table.data td { vertical-align: top; }
.num { text-align: end; font-variant-numeric: tabular-nums; white-space: nowrap; }
td.tt { min-width: 220px; max-width: 360px; }
.tag { border-radius: 4px; padding: 0 6px; font-size: 11px; background: #eef1f6; color: #3b4a63; }
.tag.alert { background: #fbe7a6; color: #7a5200; }
</style>
