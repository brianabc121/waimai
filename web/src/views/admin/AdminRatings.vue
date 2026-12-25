<script setup lang="ts">
// 商家评分 (docs/RATING_DESIGN.md): the platform's rules of a store's score
// (the default score, the months whose reviews count, how many reviews a
// store needs) and every store's score under them.
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { get, put } from '../../api'
import { t } from '../../i18n'
import { latest } from '../../retry'
import Pager from './Pager.vue'
import './ratingStrings'
import { fmtDate, fmtDateTime, qs } from './util'

interface RatingRules { default_score: number; months: number; min_reviews: number; updated_at: string; updated_by: string }
interface RatingStoreRow {
  brand_id: number; branch_id: number; store: string; brand?: string; slug: string; merchant_id: number; merchant: string; city: string
  reviews: number; average: number; recent: number; recent_avg: number; score: number; default: boolean
  // reviews their writers deleted in the months of a score, the bad ones (1 or 2 stars) among them, and
  // whether that is many: 5 bad ones or more, and half of the period's bad reviews or more (docs/STORE_REVIEW_DESIGN.md PJ11)
  removed: number; removed_bad: number; removed_flag: boolean
}
interface RatingStoreList { items: RatingStoreRow[]; total: number; counts: Record<string, number>; rules: RatingRules; since: string }

const SIZE = 20
const SHOWS = ['', 'scored', 'default', 'removed'] as const
const f = ref<RatingRules | null>(null), error = ref(''), saved = ref(false), saving = ref(false)
const q = ref(''), show = ref<string>(''), page = ref(1), list = ref<RatingStoreList | null>(null), listError = ref('')

// the last pick wins, however late an earlier one answers
const reads = latest()
async function loadList() {
  const mine = reads.next()
  try {
    const r = await get<RatingStoreList>('/admin/rating-stores' + qs({ q: q.value, show: show.value, page: page.value, page_size: SIZE }))
    if (!mine()) return
    list.value = r; listError.value = ''
  } catch (e) { if (mine()) listError.value = (e as Error).message }
}
onMounted(async () => {
  try { f.value = await get<RatingRules>('/admin/rating-rules') } catch (e) { error.value = (e as Error).message }
  void loadList()
})
let timer = 0
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(() => { page.value = 1; void loadList() }, 250) })
function pick(s: string) { show.value = s; page.value = 1; void loadList() }
function go(p: number) { page.value = p; void loadList() }

// "saved" is of the numbers saved, not of those typed since
watch(() => [f.value?.default_score, f.value?.months, f.value?.min_reviews], () => { saved.value = false })
async function save() {
  if (!f.value || saving.value) return
  saving.value = true; error.value = ''; saved.value = false
  try {
    f.value = await put<RatingRules>('/admin/rating-rules', { default_score: Number(f.value.default_score), months: f.value.months, min_reviews: f.value.min_reviews })
    await nextTick() // the numbers as the server wrote them are not typed ones
    saved.value = true
    page.value = 1
    void loadList()
  } catch (e) { error.value = (e as Error).message } finally { saving.value = false }
}

const one = (n: number) => n.toFixed(1)
// the rules as saved, for the table's headings
const months = computed(() => list.value?.rules.months ?? f.value?.months ?? 2)
</script>

<template>
  <div class="rt" data-testid="rating-page">
    <p class="small muted" style="margin:0">{{ t('ad.rt.intro') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="rt-grid">
      <form v-if="f" class="card rt-form" data-testid="rating-rules" @submit.prevent="save">
        <h2>{{ t('ad.rt.rules') }}</h2>
        <div class="rt-row">
          <div><b>{{ t('ad.rt.default') }}</b><div class="small muted">{{ t('ad.rt.default_hint') }}</div></div>
          <label class="rt-num"><input v-model.number="f.default_score" type="number" min="1" max="5" step="0.1" required data-testid="rt-default" /> {{ t('ad.rt.stars') }}</label>
        </div>
        <div class="rt-row">
          <div><b>{{ t('ad.rt.months') }}</b><div class="small muted">{{ t('ad.rt.months_hint') }}</div></div>
          <label class="rt-num">{{ t('ad.rt.last') }} <input v-model.number="f.months" type="number" min="1" max="24" step="1" required data-testid="rt-months" /> {{ t('ad.rt.n_months') }}</label>
        </div>
        <div class="rt-row">
          <div><b>{{ t('ad.rt.min') }}</b><div class="small muted">{{ t('ad.rt.min_hint') }}</div></div>
          <label class="rt-num"><input v-model.number="f.min_reviews" type="number" min="1" max="1000" step="1" required data-testid="rt-min" /> {{ t('ad.rt.n_reviews') }}</label>
        </div>
        <ul class="rt-sum" data-testid="rt-summary">
          <li>{{ t('ad.rt.sum_scored', { m: f.months, n: f.min_reviews }) }}</li>
          <li>{{ t('ad.rt.sum_default', { s: one(Number(f.default_score) || 0) }) }}</li>
        </ul>
        <div class="rt-foot">
          <span class="small muted">{{ f.updated_by ? t('ad.rt.updated', { who: f.updated_by, time: fmtDateTime(f.updated_at) }) : t('ad.rt.never') }}</span>
          <span class="grow"></span>
          <span v-if="saved" class="small" style="color:var(--ok)" data-testid="rt-saved">✓ {{ t('ad.rt.saved') }}</span>
          <button class="btn primary" :disabled="saving" data-testid="rt-save">{{ t('ad.rt.save') }}</button>
        </div>
      </form>

      <div v-if="list" class="card rt-now" data-testid="rating-now">
        <h2>{{ t('ad.rt.now') }}</h2>
        <div class="rt-cards">
          <div><b data-testid="rt-count-all">{{ list.counts.all }}</b><span class="small muted">{{ t('ad.rt.c_all') }}</span></div>
          <div><b data-testid="rt-count-scored">{{ list.counts.scored }}</b><span class="small muted">{{ t('ad.rt.c_scored') }}</span></div>
          <div><b data-testid="rt-count-default">{{ list.counts.default }}</b><span class="small muted">{{ t('ad.rt.c_default') }}</span></div>
        </div>
        <div class="small muted">{{ t('ad.rt.since', { date: fmtDate(list.since) }) }}</div>
      </div>
    </div>

    <div class="row wrap">
      <div class="rt-chips">
        <button v-for="s in SHOWS" :key="s" type="button" :class="{ on: show === s }" :data-show="s || 'all'" @click="pick(s)">
          {{ t('ad.rt.show.' + (s || 'all')) }} {{ list?.counts[s || 'all'] ?? 0 }}</button>
      </div>
      <span class="grow"></span>
      <input v-model="q" :placeholder="t('ad.rt.search')" style="width:260px" data-testid="rt-search" />
    </div>
    <div v-if="listError" class="banner bad">{{ listError }}</div>
    <div class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('ad.rt.col.store') }}</th><th>{{ t('ad.rt.col.city') }}</th><th class="num">{{ t('ad.rt.col.all') }}</th>
          <th class="num">{{ t('ad.rt.col.recent', { m: months }) }}</th><th>{{ t('ad.rt.col.score') }}</th>
          <th class="num">{{ t('ad.rt.col.removed', { m: months }) }}</th></tr></thead>
        <tbody>
          <tr v-for="r in list?.items ?? []" :key="r.brand_id" :class="{ 'rt-many': r.removed_flag }" data-testid="rt-row" :data-store="r.store" :data-brand="r.brand ?? ''">
            <td><a :href="'/s/' + r.slug" target="_blank" rel="noopener"><b>{{ r.store }}</b><template v-if="r.brand"> · {{ r.brand }}</template></a>
              <div class="small muted">{{ r.merchant }}</div></td>
            <td>{{ r.city || '—' }}</td>
            <td class="num">{{ r.reviews ? t('ad.rt.n_avg', { n: r.reviews, avg: one(r.average) }) : '—' }}</td>
            <td class="num">{{ r.recent ? t('ad.rt.n_avg', { n: r.recent, avg: one(r.recent_avg) }) : '—' }}</td>
            <td><b class="rt-score" data-testid="rt-score">★ {{ one(r.score) }}</b>
              <span class="tag" :class="{ ok: !r.default }" data-testid="rt-kind" :data-default="r.default">{{ t(r.default ? 'ad.rt.tag_default' : 'ad.rt.tag_scored') }}</span></td>
            <!-- what customers deleted: how many, the bad ones among them, never their words (they are not kept) -->
            <td class="num" data-testid="rt-removed" :data-removed="r.removed" :data-bad="r.removed_bad">
              <template v-if="r.removed">{{ t('ad.rt.removed_n', { n: r.removed }) }}<b :class="{ 'rt-bad': r.removed_bad > 0 }">{{ t('ad.rt.removed_bad', { n: r.removed_bad }) }}</b>
                <span v-if="r.removed_flag" class="tag warn" data-testid="rt-many">{{ t('ad.rt.many') }}</span></template>
              <template v-else>—</template></td>
          </tr>
          <tr v-if="list && list.items.length === 0"><td colspan="6" class="muted">{{ t('ad.rt.empty') }}</td></tr>
        </tbody>
      </table>
    </div>
    <Pager :total="list?.total ?? 0" :page="page" :size="SIZE" @go="go" />
    <p class="small muted" style="margin:0" data-testid="rt-removed-note">{{ t('ad.rt.removed_note', { m: months }) }}</p>
  </div>
</template>

<style scoped>
.rt { display: grid; gap: 14px; }
.rt-grid { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(260px, 1fr); gap: 14px; align-items: start; }
.rt-form h2, .rt-now h2 { margin: 0 0 4px; font-size: 16px; }
.rt-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 6px 16px; align-items: center; padding: 12px 0; border-bottom: 1px solid var(--line); }
.rt-num { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.rt-num input { width: 80px; }
.rt-sum { margin: 12px 0 0; padding: 10px 12px 10px 28px; background: #fdf5dd; color: #7a5300; border-radius: 10px; font-size: 13px; }
.rt-sum li + li { margin-top: 4px; }
.rt-foot { display: flex; align-items: center; gap: 12px; padding-top: 14px; }
.rt-cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; margin: 10px 0; }
.rt-cards div { display: flex; flex-direction: column; gap: 2px; background: #f6f7f9; border-radius: 10px; padding: 10px 12px; }
.rt-cards b { font-size: 22px; }
.rt-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.rt-chips button { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 14px; font: inherit; font-weight: 600; cursor: pointer; white-space: nowrap; }
.rt-chips button.on { border-color: var(--brand); color: var(--brand-dark, var(--brand)); background: #fff4ef; }
.rt-score { color: #d48806; margin-inline-end: 6px; white-space: nowrap; }
.rt-many > td { background: #fff7e2; }
.rt-bad { color: #c0392b; }
td[data-testid=rt-removed] b { font-weight: 600; }
td[data-testid=rt-removed] .tag { margin-inline-start: 6px; }
@media (max-width: 1000px) { .rt-grid { grid-template-columns: 1fr; } }
@media (max-width: 767px) { .rt-row { grid-template-columns: 1fr; } }
</style>
