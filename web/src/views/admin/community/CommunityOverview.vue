<script setup lang="ts">
// "社区总览" (docs/FEED_PLAZA_DESIGN.md §11.8, §15, Q34): a month of the
// community — what was written and reported, how long the queue took (the
// aim: what waits before going out is decided in 30 minutes), appeals and
// how many were turned round — the queue now and day by day, and what the
// plaza brought each city beside all the city's finished orders.
import { computed, onMounted, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { fmtDateTime } from '../util'
import KeptAt from '../../KeptAt.vue'
import { overview, shopViews, type CommunityOverview, type ShopViewDay } from './community'
import '../../chat/ccdStrings'

const data = ref<CommunityOverview | null>(null)
const month = ref('')
const at = ref(''), busy = ref(false)
const error = ref('')
async function load(fresh = false) {
  error.value = ''; busy.value = true
  try { const r = await overview(month.value, fresh); data.value = r.data; at.value = r.at; month.value = r.data.month } catch (e) { error.value = communityError(e) }
  busy.value = false
}
const shops = ref<ShopViewDay[]>([])
onMounted(() => { void load(); shopViews().then(r => { shops.value = r.days ?? [] }).catch(() => { /* the rest of the page stands */ }) })
watch(month, (m, old) => { if (old && m !== data.value?.month) void load() })

const c = computed(() => data.value?.counts)
const pct = (a: number, b: number) => b ? Math.round(a * 1000 / b) / 10 + '%' : '—'
// minutes as "1 小时 20 分" past an hour
const mins = (n: number) => n >= 60 ? t('cy.ov.hm', { h: Math.floor(n / 60), m: n % 60 }) : t('cy.ov.m', { n })
const queueNow = computed(() => data.value ? data.value.queue.p1 + data.value.queue.p2 + data.value.queue.p3 : 0)
const top = computed(() => Math.max(1, ...(data.value?.days ?? []).flatMap(d => [d.opened, d.closed])))
const mk = computed(() => data.value?.market)
const mkTop = computed(() => Math.max(1, ...(data.value?.days ?? []).flatMap(d => [d.listings ?? 0, d.sold ?? 0, d.applies ?? 0, d.hired ?? 0])))
const dayLabel = (d: string) => d.slice(5).replace('-', '/')
const cities = computed(() => (data.value?.cities ?? []).filter(x => x.customer_posts || x.store_posts || x.views || x.orders || x.all_orders))
const sum = computed(() => cities.value.reduce((s, x) => ({ views: s.views + x.views, opens: s.opens + x.opens, enters: s.enters + x.enters, orders: s.orders + x.orders, all: s.all + x.all_orders }),
  { views: 0, opens: 0, enters: 0, orders: 0, all: 0 }))
</script>

<template>
  <div class="page cyo" data-testid="community-overview">
    <div v-if="error" class="banner bad" data-testid="cyo-error">{{ error }}</div>
    <div class="head">
      <p class="muted small grow">{{ t('cy.ov.intro') }}</p>
      <label v-if="data" class="mon">{{ t('cy.ov.month') }}
        <select v-model="month" data-testid="cyo-month"><option v-for="m in data.months" :key="m" :value="m">{{ m }}</option></select></label>
      <KeptAt :at="at" :busy="busy" @refresh="load(true)" />
    </div>
    <template v-if="data && c">
      <div class="tiles" data-testid="cyo-counts">
        <div class="tile"><span class="l">{{ t('cy.ov.posts') }}</span><b data-testid="cyo-posts">{{ c.customer_posts + c.store_posts }}</b>
          <small>{{ t('cy.ov.posts_split', { c: c.customer_posts, s: c.store_posts }) }}</small></div>
        <div class="tile"><span class="l">{{ t('cy.ov.comments') }}</span><b>{{ c.comments }}</b></div>
        <div class="tile"><span class="l">{{ t('cy.ov.reports') }}</span><b data-testid="cyo-reports">{{ c.reports }}</b></div>
        <div class="tile"><span class="l">{{ t('cy.ov.cases') }}</span><b data-testid="cyo-cases">{{ c.cases_opened }}</b>
          <small>{{ t('cy.ov.closed', { n: c.cases_closed }) }}</small></div>
        <div class="tile"><span class="l">{{ t('cy.ov.avg') }}</span><b>{{ mins(c.avg_minutes) }}</b></div>
        <div class="tile" :class="{ warn: c.held && c.held_in_30 < c.held }"><span class="l">{{ t('cy.ov.held') }}</span><b data-testid="cyo-held">{{ pct(c.held_in_30, c.held) }}</b>
          <small>{{ t('cy.ov.held_sub', { n: c.held_in_30, all: c.held, avg: mins(c.held_avg_minutes) }) }}</small></div>
        <div class="tile"><span class="l">{{ t('cy.ov.removed') }}</span><b>{{ c.removed }}</b><small>{{ t('cy.ov.muted', { n: c.muted }) }}</small></div>
        <div class="tile"><span class="l">{{ t('cy.ov.appeals') }}</span><b>{{ c.appeals }}</b>
          <small>{{ t('cy.ov.overturned', { n: c.overturned, pct: pct(c.overturned, c.overturned + c.upheld) }) }}</small></div>
      </div>

      <div class="card">
        <h3>{{ t('cy.ov.queue') }}</h3>
        <p class="qnow" data-testid="cyo-queue" :data-n="queueNow">
          <span>{{ t('cy.ov.q_all', { n: queueNow }) }}</span>
          <span class="p1">P1 {{ data.queue.p1 }}</span><span>P2 {{ data.queue.p2 }}</span><span>P3 {{ data.queue.p3 }}</span>
          <span>{{ t('cy.ov.q_appeals', { n: data.queue.appeals }) }}</span>
          <span v-if="data.queue.oldest" class="muted">{{ t('cy.ov.q_oldest', { at: fmtDateTime(data.queue.oldest) }) }}</span>
          <router-link to="/admin/community" class="go">{{ t('cy.ov.q_go') }} ›</router-link>
        </p>
        <!-- hot posts read past their city now, and those that wait for the platform (docs/PLAZA_HEAT_DESIGN.md §9.4) -->
        <p v-if="data.heat?.on" class="qnow" data-testid="cyo-heat" :data-far="data.heat.far" :data-waiting="data.heat.waiting">
          <span>{{ t('cy.ov.heat_far', { n: data.heat.far }) }}</span>
          <span :class="{ p1: data.heat.waiting > 0 }">{{ t('cy.ov.heat_wait', { n: data.heat.waiting }) }}</span>
          <router-link to="/admin/community/heat" class="go">{{ t('cy.ov.heat_go') }} ›</router-link>
        </p>
        <div class="bars" role="img" :aria-label="t('cy.ov.days')">
          <div v-for="d in data.days" :key="d.day" class="bar" :title="t('cy.ov.day_tip', { day: d.day, o: d.opened, c: d.closed })">
            <span class="o" :style="{ height: (d.opened * 100 / top) + '%' }"></span><span class="c" :style="{ height: (d.closed * 100 / top) + '%' }"></span>
          </div>
        </div>
        <div class="axis"><span>{{ dayLabel(data.days[0]?.day ?? '') }}</span><span class="key"><i class="o"></i>{{ t('cy.ov.opened') }} <i class="c"></i>{{ t('cy.ov.closed_k') }}</span><span>{{ dayLabel(data.days[data.days.length - 1]?.day ?? '') }}</span></div>
      </div>

      <div v-if="mk" class="card" data-testid="cyo-market">
        <h3>{{ t('cy.ov.mk') }}</h3>
        <p class="muted small">{{ t('cy.ov.mk_hint') }}</p>
        <div class="tiles">
          <div class="tile"><span class="l">{{ t('cy.ov.mk_listings') }}</span><b data-testid="cyo-mk-listings">{{ mk.listings }}</b></div>
          <div class="tile"><span class="l">{{ t('cy.ov.mk_sold') }}</span><b data-testid="cyo-mk-sold">{{ mk.sold }}</b><small>{{ t('cy.ov.mk_rate', { pct: pct(mk.sold, mk.listings) }) }}</small></div>
          <div class="tile"><span class="l">{{ t('cy.ov.mk_deals') }}</span><b>{{ mk.deals }}</b></div>
          <div class="tile"><span class="l">{{ t('cy.ov.mk_tips') }}</span><b>{{ mk.tips }}</b></div>
          <div class="tile"><span class="l">{{ t('cy.ov.mk_jobs') }}</span><b data-testid="cyo-mk-jobs">{{ mk.jobs }}</b><small class="by" data-testid="cyo-mk-jobs-by">{{ t('cy.ov.mk_jobs_by', { s: mk.jobs_store ?? 0, h: mk.jobs_hire_only ?? 0, p: mk.jobs_person ?? 0 }) }}</small></div>
          <div class="tile"><span class="l">{{ t('cy.ov.mk_applies') }}</span><b data-testid="cyo-mk-applies">{{ mk.applies }}</b></div>
          <div class="tile"><span class="l">{{ t('cy.ov.mk_hired') }}</span><b>{{ mk.hired }}</b><small>{{ t('cy.ov.mk_hire_rate', { pct: pct(mk.hired, mk.applies) }) }}</small></div>
        </div>
        <div class="bars mkbars" role="img" :aria-label="t('cy.ov.mk')">
          <div v-for="d in data.days" :key="d.day" class="bar" :title="t('cy.ov.mk_day_tip', { day: d.day, l: d.listings ?? 0, s: d.sold ?? 0, a: d.applies ?? 0, h: d.hired ?? 0 })">
            <span class="ml" :style="{ height: ((d.listings ?? 0) * 100 / mkTop) + '%' }"></span><span class="ms" :style="{ height: ((d.sold ?? 0) * 100 / mkTop) + '%' }"></span>
            <span class="ma" :style="{ height: ((d.applies ?? 0) * 100 / mkTop) + '%' }"></span><span class="mh" :style="{ height: ((d.hired ?? 0) * 100 / mkTop) + '%' }"></span>
          </div>
        </div>
        <div class="axis"><span>{{ dayLabel(data.days[0]?.day ?? '') }}</span>
          <span class="key"><i class="ml"></i>{{ t('cy.ov.mk_listings') }} <i class="ms"></i>{{ t('cy.ov.mk_sold') }} <i class="ma"></i>{{ t('cy.ov.mk_applies') }} <i class="mh"></i>{{ t('cy.ov.mk_hired') }}</span>
          <span>{{ dayLabel(data.days[data.days.length - 1]?.day ?? '') }}</span></div>
      </div>

      <div class="card">
        <h3>{{ t('cy.ov.cities') }}</h3>
        <p class="muted small">{{ t('cy.ov.cities_hint') }}</p>
        <div class="scroll">
          <table class="tbl" data-testid="cyo-cities">
            <thead><tr><th>{{ t('cy.ov.city') }}</th><th>{{ t('cy.ov.c_posts') }}</th><th>{{ t('cy.ov.c_views') }}</th><th>{{ t('cy.ov.c_opens') }}</th><th>{{ t('cy.ov.c_enters') }}</th>
              <th>{{ t('cy.ov.c_orders') }}</th><th>{{ t('cy.ov.c_all') }}</th><th>{{ t('cy.ov.c_share') }}</th></tr></thead>
            <tbody>
              <tr v-if="!cities.length"><td colspan="8" class="muted">{{ t('cy.ov.none') }}</td></tr>
              <tr v-for="x in cities" :key="x.id" data-testid="cyo-city" :data-id="x.id" :data-orders="x.orders">
                <td>{{ x.name }} <small class="muted">{{ x.country }}</small></td>
                <td>{{ x.customer_posts }} / {{ x.store_posts }}</td><td>{{ x.views }}</td><td>{{ x.opens }}</td><td>{{ x.enters }}</td>
                <td><b>{{ x.orders }}</b></td><td>{{ x.all_orders }}</td><td>{{ pct(x.orders, x.all_orders) }}</td>
              </tr>
            </tbody>
            <tfoot v-if="cities.length > 1"><tr><td>{{ t('cy.ov.total') }}</td><td></td><td>{{ sum.views }}</td><td>{{ sum.opens }}</td><td>{{ sum.enters }}</td>
              <td><b>{{ sum.orders }}</b></td><td>{{ sum.all }}</td><td>{{ pct(sum.orders, sum.all) }}</td></tr></tfoot>
          </table>
        </div>
      </div>

      <div class="card">
        <h3>{{ t('ccd.adm.title') }}</h3>
        <p class="muted small">{{ t('ccd.adm.hint') }}</p>
        <div class="scroll">
          <table class="tbl" data-testid="cyo-shop-views">
            <thead><tr><th>{{ t('ccd.adm.day') }}</th><th>{{ t('ccd.adm.store') }}</th><th>{{ t('ccd.adm.n') }}</th><th>{{ t('ccd.adm.refused') }}</th></tr></thead>
            <tbody>
              <tr v-if="!shops.length"><td colspan="4" class="muted">{{ t('ccd.adm.none') }}</td></tr>
              <tr v-for="x in shops" :key="x.branch_id + x.day" data-testid="cyo-shop-view" :data-branch="x.branch_id" :class="{ near: x.n >= 400 || x.refused }">
                <td>{{ dayLabel(x.day) }}</td><td>{{ x.store }}</td><td><b>{{ x.n }}</b></td><td>{{ x.refused || '' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.cyo { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; max-width: 1100px; }
.head { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; }
.head .grow { flex: 1; min-width: 240px; margin: 0; }
.mon { display: inline-flex; gap: 8px; align-items: center; font-size: 14px; white-space: nowrap; }
.mon select { font: inherit; padding: 4px 8px; border: 1px solid var(--line); border-radius: 6px; }
.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; }
.tile { background: var(--card, #fff); border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; display: grid; gap: 2px; min-width: 0; }
.tile .l { color: var(--muted); font-size: 13px; }
.tile b { font-size: 22px; font-variant-numeric: tabular-nums; }
.tile small { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.tile.warn { border-color: #e6b34d; background: #fff8e8; }
h3 { margin: 0 0 8px; font-size: 15px; }
.qnow { display: flex; flex-wrap: wrap; gap: 6px 14px; align-items: center; margin: 0 0 12px; font-size: 14px; }
.qnow .p1 { color: var(--bad); font-weight: 600; }
.qnow .go { margin-inline-start: auto; }
.bars { display: grid; grid-template-columns: repeat(30, minmax(0, 1fr)); gap: 3px; height: 120px; align-items: end; border-bottom: 1px solid var(--line); }
.bar { display: flex; gap: 1px; align-items: flex-end; height: 100%; }
.bar span { flex: 1; min-height: 1px; border-radius: 2px 2px 0 0; }
.o { background: #c0392b; }
.c { background: #8fb9a8; }
.mkbars { margin-top: 12px; height: 90px; }
.ml { background: #d4a24c; }
.ms { background: #3e8f73; }
.ma { background: #5b7fb8; }
.mh { background: #8a5bb8; }
.axis { display: flex; justify-content: space-between; gap: 8px; font-size: 12px; color: var(--muted); margin-top: 4px; }
.key { display: inline-flex; gap: 6px; align-items: center; }
.key i { display: inline-block; width: 10px; height: 10px; border-radius: 2px; }
.scroll { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; font-variant-numeric: tabular-nums; }
.tbl th, .tbl td { text-align: start; padding: 6px 8px; border-bottom: 1px solid var(--line); white-space: nowrap; }
.tbl th { font-weight: 500; color: var(--muted); font-size: 12px; }
.tbl tfoot td { font-weight: 600; border-bottom: 0; }
.tbl tr.near td { background: #fff8e8; }
</style>
