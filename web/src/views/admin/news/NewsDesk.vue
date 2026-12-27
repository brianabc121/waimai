<script setup lang="ts">
// 稿件 (docs/NEWS_DESIGN.md §6.2, 效果图 08 左): every story by its state,
// with the filters of the section, the country, the kind and "mine"; each
// row opens the writing page, and a published one its page. In front, the
// quick picks with their counts (docs/NEWS_DESK_DESIGN.md §12.1): my drafts,
// each saying what it lacks, and the stories waiting for me to review, each
// saying for how long; a brief past its time says so.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { fmtDateTime } from '../util'
import { countryName } from '../../../coupons'
import { copyArticle, deskError, deskInfo, deskList, KINDS, missingWord, STATUSES, type NewsDeskInfo, type NewsDeskPage, type NewsDeskRow } from './newsAdmin'
import './newsWriteStrings'
import { latest } from '../../../retry'

const route = useRoute(), router = useRouter()
const info = ref<NewsDeskInfo | null>(null)
const page = ref<NewsDeskPage | null>(null)
const f = reactive({ status: String(route.query.status ?? ''), view: String(route.query.view ?? ''), kind: '', section: 0, country: '', mine: false, q: '', page: 1 })
const typed = ref('')
const error = ref(''), busy = ref(false)

// the last search asked for is the one shown: an answer to an earlier one
// that comes later is dropped (review 5b80f72 F07b-11)
const turn = latest()
async function load() {
  const mine = turn.next()
  busy.value = true; error.value = ''
  try {
    const r = await deskList(f)
    if (mine()) page.value = r
  } catch (e) { if (mine()) error.value = deskError(e) }
  if (mine()) busy.value = false
}
onMounted(async () => {
  try { info.value = await deskInfo() } catch (e) { error.value = deskError(e) }
  await load()
})
// a filter changed: back to the first page, read once (the page's own watch
// reads it when the page number moves)
watch(() => [f.status, f.view, f.kind, f.section, f.country, f.mine, f.q].join('|'), () => {
  void router.replace({ query: { status: f.status || undefined, view: f.view || undefined } })
  if (f.page !== 1) f.page = 1
  else void load()
})
watch(() => f.page, load)

const pages = computed(() => Math.max(1, Math.ceil((page.value?.total ?? 0) / 50)))
const where = (r: NewsDeskRow) => r.scope === 'city' ? (r.plaza || t('ad.nw.sc.city')) : r.scope === 'country' ? countryName(r.country) : t('ad.nw.sc.global')
const when = (r: NewsDeskRow) => fmtDateTime(r.published_at ?? r.publish_at ?? r.removed_at ?? r.updated_at)
async function copy(r: NewsDeskRow) {
  try { const { id } = await copyArticle(r.id); await router.push(`/admin/news/${id}`) } catch (e) { error.value = deskError(e) }
}
const noByline = computed(() => info.value && info.value.admin && !info.value.editor)
// a quick pick and a state are one choice. What waits for me to review is
// by others: 只看我的 with it was always an empty list (review d70f746 F24-34)
function pick(view: string, status: string) { f.view = view; f.status = status; if (view === 'review_me') f.mine = false }
// the quick picks; 待我复核 · 来自接口 when the operations API wrote for me (docs/OPS_API_DESIGN.md YY74)
const quick = computed(() => ['mine', 'review_me', ...(page.value?.counts.ops_me || f.view === 'ops_me' ? ['ops_me'] : [])])
const lack = (r: NewsDeskRow) => (r.missing ?? []).map(missingWord).join('、')
const waitedMin = (r: NewsDeskRow) => r.submitted_at ? Math.max(0, Math.round((Date.now() - new Date(r.submitted_at).getTime()) / 60000)) : 0
function waited(r: NewsDeskRow) {
  const m = waitedMin(r)
  return m < 60 ? t('ad.nw.min', { n: m }) : m < 1440 ? t('ad.nw.hours', { n: Math.floor(m / 60) }) : t('ad.nw.days', { n: Math.floor(m / 1440) })
}
</script>

<template>
  <div class="page nwd" data-testid="news-desk">
    <div class="row between">
      <p class="muted small intro">{{ t('ad.nw.intro') }}</p>
      <span class="row">
        <router-link :to="{ path: '/admin/news/new', query: { kind: 'brief' } }" class="btn" data-testid="news-new-brief">⚡ {{ t('ad.nw.write_brief') }}</router-link>
        <router-link to="/admin/news/new" class="btn primary" data-testid="news-new">{{ t('ad.nw.write') }}</router-link>
      </span>
    </div>
    <div v-if="noByline" class="banner info small" data-testid="news-no-byline">{{ t('ad.nw.no_byline') }} <router-link to="/admin/news/editors">{{ t('ad.nw.editors') }} ›</router-link></div>
    <div class="seg light tabs">
      <button v-for="v in quick" :key="v" type="button" class="quick" :class="{ on: f.view === v }" :data-view="v" @click="pick(v, '')">
        {{ t('ad.nw.v.' + v) }}<b v-if="page?.counts[v]" class="n" :class="{ hot: v !== 'mine' }">{{ page.counts[v] }}</b></button>
      <span class="sep"></span>
      <button type="button" :class="{ on: !f.status && !f.view }" data-status="" @click="pick('', '')">{{ t('ad.nw.st.all') }}</button>
      <button v-for="s in STATUSES" :key="s" type="button" :class="{ on: f.status === s && !f.view }" :data-status="s" @click="pick('', s)">
        {{ t('ad.nw.st.' + s) }}<b v-if="page?.counts[s]" class="n" :class="{ hot: s === 'review' }">{{ page.counts[s] }}</b></button>
    </div>
    <div class="bar">
      <select v-model="f.kind"><option value="">{{ t('ad.nw.k_all') }}</option><option v-for="k in KINDS" :key="k" :value="k">{{ t('ad.nw.k.' + k) }}</option></select>
      <select v-model.number="f.section"><option :value="0">{{ t('ad.nw.sec_all') }}</option><option v-for="s in info?.sections ?? []" :key="s.id" :value="s.id">{{ s.name }}</option></select>
      <select v-model="f.country"><option value="">{{ t('ad.nw.cc_all') }}</option><option v-for="c in info?.countries ?? []" :key="c" :value="c">{{ countryName(c) }}</option></select>
      <label class="chk"><input v-model="f.mine" type="checkbox" :disabled="f.view === 'review_me'" data-testid="news-desk-mine" /> {{ t('ad.nw.mine') }}</label>
      <form class="q" @submit.prevent="f.q = typed.trim()"><input v-model="typed" type="search" :placeholder="t('ad.nw.search')" data-testid="news-desk-q" /></form>
    </div>
    <div v-if="error" class="banner bad" data-testid="news-desk-error">{{ error }}</div>
    <div class="card tbl-wrap">
      <table class="data">
        <thead><tr>
          <th>{{ t('ad.nw.col.title') }}</th><th>{{ t('ad.nw.col.kind') }}</th><th>{{ t('ad.nw.col.section') }}</th><th>{{ t('ad.nw.col.where') }}</th>
          <th>{{ t('ad.nw.col.author') }}</th><th>{{ t('ad.nw.col.status') }}</th><th>{{ t('ad.nw.col.time') }}</th>
          <th class="n">{{ t('ad.nw.col.views') }}</th><th class="n">{{ t('ad.nw.col.comments') }}</th><th class="n">{{ t('ad.nw.col.shares') }}</th><th></th>
        </tr></thead>
        <tbody>
          <tr v-if="page && !page.items.length"><td colspan="11" class="muted none">{{ t('ad.nw.none') }}</td></tr>
          <tr v-for="r in page?.items ?? []" :key="r.id" data-testid="news-desk-row" :data-id="r.id" :data-status="r.status">
            <td class="ttl"><router-link :to="`/admin/news/${r.id}`"><i v-if="r.pinned" class="tag gold">{{ t('ad.nw.pinned') }}</i>
              <i v-if="r.weight !== 'normal'" class="tag" :class="r.weight === 'top' ? 'bad' : 'warn'">{{ t('ad.nw.w.' + r.weight) }}</i>{{ r.title || '—' }}</router-link>
              <i v-if="r.expired" class="tag" data-testid="news-row-expired">{{ t('ad.nw.expired') }}</i>
              <i v-if="r.mentioned" class="tag bad" data-testid="news-row-at">{{ t('ad.nw.at_you') }}</i>
              <i v-if="r.ops" class="tag info" :title="t('ad.nw.ops_tip', { key: r.ops })" data-testid="news-row-ops">{{ t('ad.nw.ops_tag') }}</i>
              <i v-if="r.pending" class="tag warn" data-testid="news-row-pending">{{ r.pending_review ? t('ad.nw.pending_review') : r.ops_pending ? t('ad.nw.pending_ops') : t('ad.nw.pending') }}</i>
              <small v-if="r.editing" class="editing" data-testid="news-row-editing">✎ {{ t('ad.nw.editing', { name: r.editing }) }}</small>
              <small v-if="r.status === 'draft' && r.missing" class="lack" :class="{ ok: !r.missing.length }" data-testid="news-row-lack">
                {{ r.missing.length ? t('ad.nw.lack', { what: lack(r) }) : '✓ ' + t('ad.nw.lack_none') }}</small>
              <small v-if="(r.status === 'review' || r.pending_review) && r.submitted_at" class="lack" :class="{ late: waitedMin(r) > 30 }" data-testid="news-row-waited">{{ t('ad.nw.waited', { t: waited(r) }) }}<template v-if="r.submits > 1"> · <span data-testid="news-row-submits">{{ t('ad.nw.submits', { n: r.submits }) }}</span></template></small>
              <small v-if="r.waiting" class="wait">{{ t('ad.nw.waiting', { n: r.waiting }) }}</small></td>
            <td>{{ t('ad.nw.k.' + r.kind) }}</td>
            <td><span :class="{ alert: r.alert }">{{ r.section }}</span></td>
            <td>{{ where(r) }}</td>
            <td>{{ r.author }}</td>
            <td class="stc"><span class="st" :data-st="r.status">{{ t('ad.nw.st.' + r.status) }}</span></td>
            <td class="small when">{{ when(r) }}</td>
            <td class="n">{{ r.views }}</td><td class="n">{{ r.comments }}</td><td class="n">{{ r.shares }}</td>
            <td class="ops">
              <a v-if="r.status === 'published'" :href="`/news/${r.id}`" target="_blank" rel="noopener" class="btn sm">{{ t('ad.nw.open_page') }}</a>
              <button type="button" class="btn sm" @click="copy(r)">{{ t('ad.nw.copy') }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="pages > 1" class="row pager">
      <button type="button" class="btn sm" :disabled="f.page <= 1 || busy" @click="f.page--">‹</button>
      <span class="small">{{ f.page }} / {{ pages }}</span>
      <button type="button" class="btn sm" :disabled="f.page >= pages || busy" @click="f.page++">›</button>
    </div>
  </div>
</template>

<style scoped>
.nwd { display: grid; gap: 12px; }
.intro { margin: 0; max-width: 760px; }
.row { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.tabs { display: flex; flex-wrap: wrap; gap: 4px; }
.tabs .n { margin-inline-start: 4px; font-size: 11px; background: #eee; border-radius: 8px; padding: 0 6px; }
.tabs .n.hot { background: var(--bad, #c0392b); color: #fff; }
.tabs .sep { width: 1px; align-self: stretch; background: #e3d9cc; margin: 2px 6px; }
.ttl .lack { display: block; color: #9b1c1c; font-size: 12px; }
.ttl .lack.ok { color: #2f6b2f; }
.ttl .lack:not(.ok):not(.late)[data-testid=news-row-waited] { color: #7a6a5c; }
.ttl .lack.late { color: #a06a00; font-weight: 600; }
.bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.bar select { width: auto; max-width: 100%; }
.chk { display: inline-flex; gap: 4px; align-items: center; }
.q input { width: 240px; max-width: 100%; }
.tbl-wrap { overflow-x: auto; padding: 0; }

table.data td { vertical-align: top; }
table.data .n { text-align: end; white-space: nowrap; }
.ttl { min-width: 260px; max-width: 420px; }
.ttl a { color: inherit; font-weight: 600; }
.ttl .tag { font-style: normal; margin-inline-end: 4px; }
.ttl .wait { display: block; color: #a06a00; }
.alert { color: #7a5200; background: #fbe7a6; border-radius: 4px; padding: 0 4px; }
.st { font-size: 12px; border-radius: 4px; padding: 1px 6px; background: #eee; white-space: nowrap; }
.st[data-st=review] { background: #fbe9c8; color: #9a5b00; }
.st[data-st=scheduled] { background: #e3edfb; color: #1f4f99; }
.st[data-st=published] { background: #e6f2e6; color: #2f6b2f; }
.st[data-st=removed] { background: #fde2e2; color: #9b1c1c; }
.ops { white-space: nowrap; }
.ops .btn + .btn { margin-inline-start: 6px; }
.none { text-align: center; padding: 24px; }
.pager { justify-content: center; }
.ttl .editing { display: block; color: #1f4f99; font-size: 12px; }
/* a phone: each story a card, its title, state and time (§12.3) */
@media (max-width: 760px) {
  .tbl-wrap { overflow: visible; background: none; border: 0; box-shadow: none; }
  table.data thead { display: none; }
  table.data, table.data tbody, table.data tr { display: block; }
  table.data tr { background: #fff; border: 1px solid var(--line, #eadfd2); border-radius: 10px; padding: 10px 12px; margin-bottom: 8px; display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: center; }
  table.data td { display: none; border: 0; padding: 0; }
  table.data td.ttl, table.data td.stc, table.data td.when { display: block; }
  table.data td.ttl { flex-basis: 100%; min-width: 0; max-width: none; }
  table.data td.none { display: block; flex-basis: 100%; }
  .q input { width: 100%; }
}
</style>
