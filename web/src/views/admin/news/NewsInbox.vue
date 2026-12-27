<script setup lang="ts">
// 采集箱 (docs/NEWS_DESIGN.md §6.4, 效果图 09 左): the titles read from the
// sources' feeds, the reports of one event as one lead, put in Chinese with
// a section and a weight by AI. Each lead is written up (the writing page
// opens with its sources and the reference text), made a link, ignored or
// put into another lead.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { fmtDateTime } from '../util'
import {
  deskError, deskInfo, LEAD_WEIGHTS, linkLead, loadDeskCounts, newsInbox, SCOPES, setLead, writeLead, type NewsDeskInfo, type NewsInboxPage, type NewsLead,
} from './newsAdmin'

const router = useRouter(), route = useRoute()
const info = ref<NewsDeskInfo | null>(null)
const page = ref<NewsInboxPage | null>(null)
const q = reactive({ status: 'new', section: 0, country: '', weight: String(route.query.weight || ''), q: '', page: 1 })
const error = ref(''), busy = ref(0)
const linking = ref<null | { lead: NewsLead; item_id: number; title: string; dek: string; section_id: number; scope: string; country: string; plaza_id: number }>(null)
const done = ref('')

async function load() {
  error.value = ''
  try { page.value = await newsInbox(q) } catch (e) { error.value = deskError(e) }
}
onMounted(async () => {
  try { info.value = await deskInfo() } catch (e) { error.value = deskError(e) }
  await load()
})
watch(() => [q.status, q.section, q.country, q.weight], () => { q.page = 1; void load() })

const pages = computed(() => Math.max(1, Math.ceil((page.value?.total ?? 0) / 30)))
const where = (l: NewsLead) => [l.city, l.country ? countryName(l.country) : ''].filter(Boolean).join(' · ')

async function act(l: NewsLead, f: () => Promise<unknown>) {
  busy.value = l.id; error.value = ''
  try { await f(); await load(); void loadDeskCounts().catch(() => null) } catch (e) { error.value = deskError(e) }
  busy.value = 0
}
const write = (l: NewsLead) => act(l, async () => { const { id } = await writeLead(l.id); await router.push(`/admin/news/${id}`) })
const ignore = (l: NewsLead) => act(l, () => setLead(l.id, 'ignore'))
const reopen = (l: NewsLead) => act(l, () => setLead(l.id, 'reopen'))
function merge(l: NewsLead) {
  const into = Number(prompt(t('ad.nw.i.merge_ask')))
  if (into > 0 && into !== l.id) void act(l, () => setLead(l.id, 'merge', into))
}
function startLink(l: NewsLead) {
  const sec = info.value?.sections.find(s => s.id === l.section_id)
  linking.value = {
    lead: l, item_id: l.items[0]?.id ?? 0, title: l.title, dek: l.note ?? '', section_id: l.section_id || info.value?.sections.find(s => s.active)?.id || 0,
    scope: sec?.scope === 'global' ? 'global' : l.plaza_id ? 'city' : 'country', country: l.country ?? '', plaza_id: l.plaza_id,
  }
}
async function sendLink() {
  const k = linking.value
  if (!k) return
  await act(k.lead, async () => {
    const r = await linkLead(k.lead.id, { item_id: k.item_id, title: k.title.trim(), dek: k.dek.trim(), section_id: k.section_id, scope: k.scope,
      country: k.scope === 'global' ? '' : k.country, plaza_id: k.scope === 'city' ? k.plaza_id : 0 })
    done.value = r.status === 'review' ? t('ad.nw.i.link_review') : t('ad.nw.i.link_out')
    linking.value = null
  })
}
const places = computed(() => (info.value?.places ?? []).filter(p => !linking.value?.country || p.country === linking.value.country))
// another country: a city of the one before is not kept (review 5b80f72 F07b-8)
watch(() => linking.value?.country, () => {
  const l = linking.value
  if (l && info.value && l.plaza_id && !places.value.some(p => p.id === l.plaza_id)) l.plaza_id = 0
})
const len = (s: string) => [...s].length
</script>

<template>
  <div class="page nwi" data-testid="news-inbox">
    <p class="muted small" style="margin:0">{{ t('ad.nw.i.intro') }}</p>
    <div class="row between">
      <div class="seg light">
        <button v-for="s in ['new', 'written', 'ignored', 'all']" :key="s" type="button" :class="{ on: q.status === s }" :data-st="s" @click="q.status = s">
          {{ t('ad.nw.i.st.' + s) }}<template v-if="page && s !== 'all' && page.counts[s]"> {{ page.counts[s] }}</template></button>
      </div>
      <span class="row filters">
        <span v-if="page?.counts.urgent" class="urgent" data-testid="inbox-urgent">{{ t('ad.nw.i.urgent_n', { n: page.counts.urgent }) }}</span>
        <select v-model="q.weight"><option value="">{{ t('ad.nw.i.w_all') }}</option><option v-for="w in LEAD_WEIGHTS" :key="w" :value="w">{{ t('ad.nw.i.w.' + w) }}</option></select>
        <select v-model.number="q.section"><option :value="0">{{ t('ad.nw.sec_all') }}</option><option v-for="s in info?.sections ?? []" :key="s.id" :value="s.id">{{ s.name }}</option></select>
        <select v-model="q.country"><option value="">{{ t('ad.nw.cc_all') }}</option><option v-for="c in info?.countries ?? []" :key="c" :value="c">{{ countryName(c) }}</option></select>
        <form @submit.prevent="q.page = 1; load()"><input v-model="q.q" type="search" :placeholder="t('ad.nw.search')" /></form>
      </span>
    </div>
    <div v-if="page && !page.ai" class="banner warn small" data-testid="inbox-ai-off">{{ t('ad.nw.i.ai_off') }}</div>
    <div v-if="error" class="banner bad" data-testid="inbox-error">{{ error }}</div>
    <div v-if="done" class="banner ok small" @click="done = ''">{{ done }}</div>

    <section v-if="linking" class="card form" data-testid="inbox-link-form">
      <b class="full">{{ t('ad.nw.i.link_title') }}</b>
      <label class="full">{{ t('ad.nw.i.link_item') }}<select v-model.number="linking.item_id" data-testid="link-item">
        <option v-for="it in linking.lead.items" :key="it.id" :value="it.id">{{ it.source }} · {{ it.title }}</option></select></label>
      <label class="full">{{ t('ad.nw.f.title') }} <small class="cnt">{{ len(linking.title) }} / 40</small><input v-model="linking.title" data-testid="link-title" /></label>
      <label class="full">{{ t('ad.nw.f.dek') }} <small class="cnt">{{ len(linking.dek) }} / 80</small><textarea v-model="linking.dek" rows="2" data-testid="link-dek"></textarea></label>
      <label>{{ t('ad.nw.f.section') }}<select v-model.number="linking.section_id"><option v-for="s in info?.sections.filter(s => s.active) ?? []" :key="s.id" :value="s.id">{{ s.name }}</option></select></label>
      <label>{{ t('ad.nw.f.scope') }}<select v-model="linking.scope"><option v-for="s in SCOPES" :key="s" :value="s">{{ t('ad.nw.sc.' + s) }}</option></select></label>
      <label v-if="linking.scope !== 'global'">{{ t('ad.nw.f.country') }}<select v-model="linking.country"><option value="">—</option>
        <option v-for="c in info?.countries ?? []" :key="c" :value="c">{{ countryName(c) }}</option></select></label>
      <label v-if="linking.scope === 'city'">{{ t('ad.nw.f.city') }}<select v-model.number="linking.plaza_id"><option :value="0">—</option>
        <option v-for="p in places" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
      <div class="row full"><button type="button" class="btn primary" :disabled="!!busy || !linking.title.trim() || !linking.dek.trim() || !linking.item_id" data-testid="link-go" @click="sendLink">{{ t('ad.nw.i.link_go') }}</button>
        <button type="button" class="btn" @click="linking = null">{{ t('cancel') }}</button></div>
    </section>

    <p v-if="page && !page.items.length" class="card muted" data-testid="inbox-none">{{ t('ad.nw.i.none') }}</p>
    <article v-for="l in page?.items ?? []" :key="l.id" class="card lead" :class="['w-' + l.weight, 'st-' + l.status]" data-testid="lead" :data-id="l.id" :data-weight="l.weight">
      <header class="row between">
        <span class="ttl"><i v-if="l.weight !== 'normal'" class="wt">{{ t('ad.nw.i.w.' + l.weight) }}</i><b data-testid="lead-title">{{ l.title }}</b></span>
        <small class="muted">#{{ l.id }}</small>
      </header>
      <p class="meta muted small">{{ [l.section, where(l), fmtDateTime(l.first_at), t('ad.nw.i.reports', { n: l.items.length })].filter(Boolean).join(' · ') }}
        <template v-if="!l.ai_read && page?.ai"> · {{ t('ad.nw.i.ai_waiting') }}</template></p>
      <p v-if="l.note" class="note">{{ l.note }}</p>
      <ul class="items">
        <li v-for="it in l.items" :key="it.id"><i v-if="it.ops" class="tag info" :title="t('ad.nw.ib.ops_tip', { key: it.ops })" data-testid="ni-ops">{{ t('ad.nw.ib.ops') }}</i>
          <b>{{ it.source }}</b><small v-if="it.trust" class="muted"> · {{ t('ad.nw.tr.' + it.trust) }}</small>：
          <a :href="it.url" target="_blank" rel="noopener noreferrer">{{ it.title }}</a>
          <small v-if="it.published_at" class="muted"> · {{ fmtDateTime(it.published_at) }}</small>
          <p v-if="it.summary" class="sum small muted">{{ it.summary }}</p></li>
      </ul>
      <div class="row acts">
        <template v-if="l.status === 'new'">
          <button type="button" class="btn primary sm" :disabled="busy === l.id" data-testid="lead-write" @click="write(l)">{{ t('ad.nw.i.write') }}</button>
          <button type="button" class="btn sm" :disabled="busy === l.id" data-testid="lead-link" @click="startLink(l)">{{ t('ad.nw.i.link') }}</button>
          <button type="button" class="btn sm" :disabled="busy === l.id" data-testid="lead-ignore" @click="ignore(l)">{{ t('ad.nw.i.ignore') }}</button>
          <button type="button" class="btn link sm" :disabled="busy === l.id" data-testid="lead-merge" @click="merge(l)">{{ t('ad.nw.i.merge') }}</button>
        </template>
        <router-link v-else-if="l.status === 'written' && l.article_id" :to="`/admin/news/${l.article_id}`" class="btn sm">{{ t('ad.nw.i.open') }}</router-link>
        <button v-else-if="l.status === 'ignored'" type="button" class="btn sm" :disabled="busy === l.id" data-testid="lead-reopen" @click="reopen(l)">{{ t('ad.nw.i.reopen') }}</button>
      </div>
    </article>
    <div v-if="pages > 1" class="row pager">
      <button type="button" class="btn sm" :disabled="q.page <= 1" @click="q.page--; load()">‹</button>
      <span>{{ q.page }} / {{ pages }}</span>
      <button type="button" class="btn sm" :disabled="q.page >= pages" @click="q.page++; load()">›</button>
    </div>
  </div>
</template>

<style scoped>
.nwi { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.between { justify-content: space-between; }
.filters select { width: auto; max-width: 180px; }
.filters input { width: 180px; }
.urgent { color: #fff; background: #c62828; border-radius: 10px; padding: 1px 8px; font-size: 12px; font-weight: 700; }
.form { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.form input, .form select, .form textarea { width: 100%; color: var(--ink); }
.full { grid-column: 1 / -1; }
.cnt { color: var(--muted); font-weight: 400; }
.lead { display: grid; gap: 6px; }
.lead.w-urgent { border-inline-start: 4px solid #c62828; }
.lead.w-important { border-inline-start: 4px solid #e0a100; }
.lead.st-ignored { opacity: .6; }
.lead .ttl b { font-size: 15px; }
.wt { font-style: normal; font-size: 11px; font-weight: 700; border-radius: 4px; padding: 0 6px; margin-inline-end: 6px; color: #fff; background: #e0a100; }
.w-urgent .wt { background: #c62828; }
.meta, .note { margin: 0; }
.note { font-size: 13px; color: #5a4636; }
.items { margin: 0; padding-inline-start: 1.2em; display: grid; gap: 4px; font-size: 13px; }
.items a { color: var(--red, #b8322a); overflow-wrap: anywhere; }
.sum { margin: 2px 0 0; }
.acts { padding-top: 4px; border-top: 1px solid var(--line); }
.pager { justify-content: center; }
</style>
