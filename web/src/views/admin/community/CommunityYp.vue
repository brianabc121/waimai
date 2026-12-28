<script setup lang="ts">
// "黄页" under the community (docs/YELLOW_PAGES_DESIGN.md §13, HY56–HY62,
// 效果图 08): entries to look at (their post waits), reported, put away, all;
// one entry with its numbers and its lister, moving it to another category,
// 平台核实, putting it away or back and keeping its lister from listing; the
// categories with their modes; the numbers; each country's switch. Approving
// or taking one down is its post's case in the queue (one place decides,
// with its rule and appeal). 报错多的 lists those people said are wrong;
// 号码投诉 and 认领申请 are CommunityYpAsks (HY34, HY56, HY58). 平台登的 lists
// the platform's own entries, the longest not checked first; "+ 平台登记"
// lists one (CommunityYpForm, HY61), and its editors change, check again
// or delete theirs; 常用电话 is CommunityYpHotlines (HY60). 待核实 lists
// what the platform's keys put in, not checked yet or not for 180 days,
// checked here (平台核实, YY63, YY67); 导入 is CommunityYpImports, the ones
// that may be there already (YY65).
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../../api'
import { has, intlTag, t } from '../../../i18n'
import { opsSrcLine } from '../../../ops'
import { latest } from '../../../retry'
import { YP_KINDS, catName, hoursLines, whereText, type YpCategory } from '../../../yp'
import { fmtDate } from '../util'
import './community'
import CommunityYpAsks from './CommunityYpAsks.vue'
import CommunityYpForm from './CommunityYpForm.vue'
import CommunityYpHotlines from './CommunityYpHotlines.vue'
import CommunityYpImports from './CommunityYpImports.vue'
import {
  ADMIN_YP_TABS, YP_CAT_MODES, YP_COUNTRY_MODES, YP_RULE_KEYS, YP_WORD_KEYS, adminYp, adminYpCategories, adminYps, blockYpKeeper, confirmAdminYp,
  deleteAdminYp, deleteYpCategory,
  saveYpCategory, saveYpRules, setAdminYp, setYpCountry, ypCountries, ypRules,
  type AdminYp, type AdminYpPage, type AdminYpTab, type YpCountry, type YpRules, setYpStoreMap, ypStoreMap, type YpStoreMapRow,
} from './ypAdmin'

const route = useRoute(), router = useRouter()
type Tab = AdminYpTab | 'imports' | 'numbers' | 'claims' | 'cats' | 'hotlines' | 'rules' | 'countries'
// HY56's order: 待审核、举报、报错多的、号码投诉、认领申请、收起来的、全部、平台登的、分类、常用电话、设置、各国开关;
// what the keys put in, 待核实 and 导入, right after 待审核 (mockup 07)
const TABS: Tab[] = ['review', 'imported', 'imports', 'reported', 'flagged', 'numbers', 'claims', 'folded', 'all', 'platform', 'cats', 'hotlines', 'rules', 'countries']
const tabOf = (q: unknown): Tab => TABS.includes(q as Tab) ? q as Tab : 'review'
const tab = ref<Tab>(tabOf(route.query.tab))
watch(tab, v => void router.replace({ query: { ...route.query, tab: v === 'review' ? undefined : v, id: undefined, form: undefined } }))
watch(() => route.query.tab, q => { if (tab.value !== tabOf(q)) tab.value = tabOf(q) })
const listTab = computed<AdminYpTab | null>(() => (ADMIN_YP_TABS as string[]).includes(tab.value) ? tab.value as AdminYpTab : null)
const error = ref(''), note = ref(''), noteBad = ref(false)
const say = (e: unknown) => e instanceof ApiError ? e.message : String(e)
// what a press came to: done, or refused and nothing changed (never on green)
function told(s: string, bad = false) { note.value = s; noteBad.value = bad }
const refused = (e: unknown) => told(say(e), true)

// ---- the list ----
const f = reactive({ q: '', country: '' })
const list = ref<AdminYp[]>([]), more = ref(false)
const counts = reactive({ review: 0, reported: 0, folded: 0, flagged: 0, numbers: 0, claims: 0, platform: 0, hotlines: 0, imported: 0, imports: 0 })
const turn = latest()
async function load(next = false) {
  const lt = listTab.value ?? (['numbers', 'claims', 'hotlines', 'imports'].includes(tab.value) ? 'flagged' : null)
  if (!lt) return
  const mine = turn.next()
  error.value = ''
  try {
    const r = await adminYps({ tab: lt, q: f.q.trim(), country: f.country.trim(), offset: next ? list.value.length : 0 })
    if (!mine()) return
    Object.assign(counts, { review: r.review, reported: r.reported, folded: r.folded, flagged: r.flagged, numbers: r.numbers, claims: r.claims,
      platform: r.platform, hotlines: r.hotlines, imported: r.imported, imports: r.imports })
    if (!listTab.value) return // the numbers of the tabs only
    list.value = next ? [...list.value, ...r.entries] : r.entries
    more.value = r.more
  } catch (e) { if (mine()) error.value = say(e) }
}
let typing = 0
onUnmounted(() => clearTimeout(typing))
// the tabs' numbers again on every tab, 号码投诉 to 认领申请 too
watch(tab, () => void load())
watch(() => [f.q, f.country], () => { clearTimeout(typing); typing = window.setTimeout(() => void load(), 300) })
onMounted(() => void load())
const whyLine = (e: AdminYp) => [e.held ? t('ad.yp.held') : '', e.reports ? t('ad.yp.reports', { n: Math.round(e.reports * 10) / 10 }) : '',
  ...e.sources.map(s => t('cy.src.' + s)), e.flag_until ? t('ad.yp.bar_until', { d: fmtDate(e.flag_until) }) : '',
  ...Object.entries(e.flag_counts ?? {}).map(([k, n]) => `${t('yp.fr.' + k)} ×${n}`)].filter(Boolean).join(' · ')
const whoName = (e: AdminYp) => e.imported ? t('ad.yp.im.by') : e.by_platform ? t('ad.yp.by_platform') : e.keeper ? `${e.keeper.nickname} @${e.keeper.handle}` : e.adder ? `${e.adder.nickname} @${e.adder.handle}` : '—'
const stBad = (s: string) => ['folded', 'removed', 'deleted'].includes(s)

// ---- one entry ----
const openId = computed(() => Number(route.query.id) || 0)
const cur = ref<AdminYpPage | null>(null)
async function read() {
  const id = openId.value
  cur.value = null
  if (!id) return
  try {
    const v = await adminYp(id)
    if (openId.value === id) { cur.value = v; moveTo.value = '' }
  } catch (e) { if (openId.value === id) error.value = say(e) }
}
const show = (id: number) => router.replace({ query: { ...route.query, id: String(id), form: undefined } })
// the form (HY61): form=new lists one, form=edit changes the open one, the platform's
const form = computed(() => route.query.form === 'new' ? 'new' : route.query.form === 'edit' && cur.value?.by_platform ? 'edit' : '')
const openForm = (v: 'new' | 'edit') => router.replace({ query: { ...route.query, form: v, id: v === 'new' ? undefined : route.query.id } })
const closeForm = () => router.replace({ query: { ...route.query, form: undefined } })
async function formSaved(id: number) {
  told(t('ad.yp.saved'))
  await router.replace({ query: { ...route.query, form: undefined, id: String(id) } })
  await Promise.all([read(), load()])
}
async function confirmCur() {
  const e = cur.value
  if (!e || busy.value) return
  busy.value = true; note.value = ''
  try { await confirmAdminYp(e.id); told(t('ad.yp.pf.confirmed')); await Promise.all([read(), load()]) } catch (err) { refused(err) } finally { busy.value = false }
}
// one the keys put in (YY63, YY67): not checked yet, checked over 180 days ago, or checked on a day
const importLine = (e: AdminYp) => !e.verified ? t('ad.yp.im.unchecked') : e.due ? t('ad.yp.im.due') : t('ad.yp.im.checked', { d: fmtDate(e.confirmed_at) })
async function confirmImported() {
  const e = cur.value
  if (!e || busy.value) return
  busy.value = true; note.value = ''
  try { await confirmAdminYp(e.id); told(t('ad.yp.im.confirmed')); await Promise.all([read(), load()]) } catch (err) { refused(err) } finally { busy.value = false }
}
async function deleteCur() {
  const e = cur.value
  if (!e || busy.value) return
  note.value = ''
  if (!why.value.trim()) { told(t('ad.yp.need_why'), true); return }
  if (!window.confirm(t('ad.yp.pf.del_confirm', { name: e.name }))) return
  busy.value = true
  try {
    await deleteAdminYp(e.id, why.value.trim())
    why.value = ''; told(t('ad.yp.done'))
    await router.replace({ query: { ...route.query, id: undefined } })
    await load()
  } catch (err) { refused(err) } finally { busy.value = false }
}
const why = ref(''), busy = ref(false), moveTo = ref('')
watch(openId, () => { why.value = ''; void read() }, { immediate: true })
const who = computed(() => cur.value?.keeper ?? cur.value?.adder ?? null)
const blocked = computed(() => !!who.value?.blocked_until && new Date(who.value.blocked_until) > new Date())
const blockLine = computed(() => {
  const w = who.value
  if (!w) return ''
  const b = w.blocked_until
  const head = !b || new Date(b) <= new Date() ? '' : new Date(b).getFullYear() > 9000 ? t('ad.yp.blocked_forever') : t('ad.yp.blocked_until', { d: fmtDate(b) })
  return [head, w.removed ? t('ad.yp.who_line', { n: w.removed }) : ''].filter(Boolean).join(' · ')
})
async function set(v: { category?: string; verified?: boolean; fold?: boolean }) {
  const e = cur.value
  if (!e || busy.value) return
  note.value = ''
  if (v.fold && !why.value.trim()) { told(t('ad.yp.need_why'), true); return }
  busy.value = true
  try {
    await setAdminYp(e.id, { ...v, note: why.value.trim() })
    told(t('ad.yp.saved')); why.value = ''
    await Promise.all([read(), load()])
  } catch (err) { refused(err) } finally { busy.value = false }
}
async function block(days: number) {
  const e = cur.value
  if (!e || busy.value) return
  note.value = ''
  if (days !== 0 && !why.value.trim()) { told(t('ad.yp.need_why'), true); return }
  if (days !== 0 && !window.confirm(t('ad.yp.block_confirm', { name: who.value?.nickname ?? '' }))) return
  busy.value = true
  try {
    await blockYpKeeper(e.id, days, why.value.trim())
    why.value = ''; told(t('ad.yp.done'))
    await Promise.all([read(), load()])
  } catch (err) { refused(err) } finally { busy.value = false }
}

// ---- categories (HY59) ----
const cats = ref<YpCategory[]>([])
const allSubs = computed(() => cats.value.flatMap(c => (c.subs ?? []).map(s => ({ top: c, s }))))
const adding = reactive({ parent: '', slug: '', zh: '', en: '', icon: '' })
async function loadCats() {
  ;[cats.value, storeMap.value] = await Promise.all([adminYpCategories().catch(e => { error.value = say(e); return [] }), ypStoreMap().catch(() => [])])
  for (const c of cats.value) { keepCat(c); for (const x of c.subs ?? []) keepCat(x) }
  for (const m of storeMap.value) kept.set('map:' + m.source, m.category)
}
// what the server has of a row changed in place: put back when it refuses the
// change, so that the page never shows what was not saved
const kept = new Map<string, unknown>()
const catNow = (c: YpCategory) => ({ mode: c.mode, kinds: [...c.kinds], icon: c.icon, sort: c.sort, hidden: c.hidden })
const keepCat = (c: YpCategory) => { kept.set('cat:' + c.id, catNow(c)) }
// the shops' map (HY45): a business type, a mall category, the rest
const storeMap = ref<YpStoreMapRow[]>([])
const mapTo = computed(() => allSubs.value.filter(x => x.s.kinds.includes('business') && (x.s.mode === 'open' || x.s.mode === 'held')))
function srcName(m: YpStoreMapRow) {
  if (m.source === 'default') return t('ad.yp.src.default')
  if (m.source.startsWith('cat:')) return t('ad.yp.src.cat', { name: m.name || m.source.slice(4) })
  const k = 'ad.yp.src.' + m.source.replace(':', '.')
  return has(k) ? t(k) : m.source
}
async function setMap(m: YpStoreMapRow) {
  note.value = ''
  const want = m.category
  try { await setYpStoreMap(m.source, want); kept.set('map:' + m.source, want); told(t('ad.yp.saved')) } catch (e) { m.category = kept.get('map:' + m.source) as string; refused(e) }
}
async function saveCat(c: YpCategory, parent = '') {
  note.value = ''
  try {
    await saveYpCategory(c.id, { parent, slug: c.slug, names: c.names, mode: c.mode, kinds: c.kinds, icon: c.icon ?? '', sort: c.sort, hidden: !!c.hidden })
    keepCat(c)
    told(t('ad.yp.saved'))
  } catch (e) { Object.assign(c, kept.get('cat:' + c.id)); keepCat(c); refused(e) }
}
function toggleKind(c: YpCategory, parent: string, k: string) {
  c.kinds = c.kinds.includes(k as never) ? c.kinds.filter(x => x !== k) : [...c.kinds, k as never]
  void saveCat(c, parent)
}
async function addCat() {
  if (!adding.slug.trim() || !adding.zh.trim()) return
  note.value = ''
  const top = cats.value.find(c => c.slug === adding.parent)
  try {
    await saveYpCategory(0, { parent: adding.parent, slug: adding.slug.trim(), names: { zh: adding.zh.trim(), en: adding.en.trim() || adding.zh.trim() },
      mode: 'open', kinds: ['business', 'person', 'org'], icon: adding.parent ? '' : adding.icon.trim(), sort: ((top?.subs?.length ?? cats.value.length) + 1) * 10, hidden: false })
    Object.assign(adding, { slug: '', zh: '', en: '', icon: '' })
    told(t('ad.yp.saved'))
    await loadCats()
  } catch (e) { refused(e) }
}
async function delCat(c: YpCategory) {
  if (!window.confirm(t('ad.yp.cat_del_confirm', { name: catName(c) }))) return
  note.value = ''
  try { await deleteYpCategory(c.id); await loadCats() } catch (e) { refused(e) }
}

// ---- the numbers (HY62) ----
const rules = ref<YpRules | null>(null)
const words = reactive<Record<string, string>>({ reserved_words: '', banned_words: '', held_words: '', homes_words: '' })
const lines = (s: string) => s.split(/[\n,，、]/).map(w => w.trim()).filter(Boolean)
function wordsFrom(r: YpRules) { for (const k of YP_WORD_KEYS) words[k] = r[k].join('\n') }
async function saveRules() {
  if (!rules.value) return
  note.value = ''
  try {
    rules.value = await saveYpRules({ ...rules.value, reserved_words: lines(words.reserved_words), banned_words: lines(words.banned_words), held_words: lines(words.held_words), homes_words: lines(words.homes_words) })
    wordsFrom(rules.value)
    told(t('ad.yp.saved'))
  } catch (e) { refused(e) }
}

// ---- each country's switch ----
const countries = ref<YpCountry[]>([])
const regions = (() => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }) } catch { return null } })()
const countryName = (cc: string) => { try { return regions?.of(cc) || cc } catch { return cc } }
async function setCountry(c: YpCountry): Promise<boolean> {
  note.value = ''
  const want = c.mode
  try { await setYpCountry(c.code, want); kept.set('cc:' + c.code, want); told(t('ad.yp.saved')); return true } catch (e) {
    c.mode = (kept.get('cc:' + c.code) as YpCountry['mode'] | undefined) ?? c.mode
    refused(e)
    return false
  }
}
const addingCC = reactive({ cc: '', mode: 'off' as YpCountry['mode'] })
async function addCountry() {
  const cc = addingCC.cc.trim().toUpperCase()
  if (!/^[A-Z]{2}$/.test(cc)) return
  const c = { code: cc, mode: addingCC.mode, entries: 0 }
  if (await setCountry(c)) { countries.value = [...countries.value.filter(x => x.code !== cc), c].sort((a, b) => a.code.localeCompare(b.code)); addingCC.cc = '' }
}
watch(tab, async v => {
  if (v === 'cats' && !cats.value.length) await loadCats()
  if (v === 'rules' && !rules.value) { rules.value = await ypRules().catch(e => { error.value = say(e); return null }); if (rules.value) wordsFrom(rules.value) }
  if (v === 'countries' && !countries.value.length) {
    countries.value = await ypCountries().catch(e => { error.value = say(e); return [] })
    for (const c of countries.value) kept.set('cc:' + c.code, c.mode)
  }
}, { immediate: true })
// the categories to move an entry to
watch(cur, async v => { if (v && !cats.value.length) await loadCats() })
// the form's categories, the platform's own among them
watch(() => route.query.form, async v => { if (v && !cats.value.length) await loadCats() }, { immediate: true })
</script>

<template>
  <div class="page cyy" data-testid="community-yp">
    <p class="muted small" style="margin:0">{{ t('ad.yp.intro') }}</p>
    <div class="seg">
      <button v-for="k in TABS" :key="k" type="button" :class="{ on: tab === k }" :data-testid="'cyy-t-' + k" @click="tab = k">{{ t('ad.yp.t.' + k) }}
        <i v-if="k === 'review' && counts.review" class="n">{{ counts.review }}</i><i v-if="k === 'reported' && counts.reported" class="n hot">{{ counts.reported }}</i>
        <i v-if="k === 'folded' && counts.folded" class="n">{{ counts.folded }}</i><i v-if="k === 'flagged' && counts.flagged" class="n">{{ counts.flagged }}</i>
        <i v-if="k === 'numbers' && counts.numbers" class="n hot">{{ counts.numbers }}</i><i v-if="k === 'claims' && counts.claims" class="n">{{ counts.claims }}</i>
        <i v-if="k === 'platform' && counts.platform" class="n hot" :title="t('ad.yp.due_h')">{{ counts.platform }}</i>
        <i v-if="k === 'imported' && counts.imported" class="n hot" data-testid="cyy-imported-n">{{ counts.imported }}</i>
        <i v-if="k === 'imports' && counts.imports" class="n" data-testid="cyy-imports-n">{{ counts.imports }}</i>
        <i v-if="k === 'hotlines' && counts.hotlines" class="n hot" :title="t('ad.yp.due_h')" data-testid="cyy-hot-due">{{ counts.hotlines }}</i></button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner" :class="noteBad ? 'bad' : 'ok'" data-testid="cyy-note" :data-bad="noteBad || undefined" @click="note = ''">{{ note }}</div>

    <template v-if="listTab">
      <div class="cyy-bar">
        <input v-model="f.q" type="search" maxlength="40" :placeholder="t('ad.yp.q')" data-testid="cyy-q" />
        <input v-model="f.country" class="cc" maxlength="2" :placeholder="t('ad.yp.country')" data-testid="cyy-country" />
        <button type="button" class="btn small primary" data-testid="cyy-new" @click="openForm('new')">+ {{ t('ad.yp.pf.new') }}</button>
      </div>
      <p v-if="tab === 'platform'" class="small muted" style="margin:0">{{ t('ad.yp.pf.tab_note') }}</p>
      <p v-if="tab === 'imported'" class="small muted" style="margin:0">{{ t('ad.yp.im.tab_note') }}</p>
      <div class="cyy-cols">
        <div class="card cyy-list">
          <div v-if="!list.length" class="muted small none">{{ t('ad.yp.none') }}</div>
          <table v-else class="cyy-table">
            <thead><tr><th>{{ t('ad.yp.c_name') }}</th><th>{{ t('ad.yp.c_why') }}</th><th>{{ t('ad.yp.c_who') }}</th><th>{{ t('ad.yp.c_state') }}</th></tr></thead>
            <tbody>
              <tr v-for="e in list" :key="e.id" :class="{ on: openId === e.id }" data-testid="cyy-row" :data-id="e.id" :data-code="e.code" :data-state="e.state" @click="show(e.id)">
                <td><b>{{ e.category?.icon }} {{ e.name }}</b><small>{{ catName(e.category) }} · {{ whereText(e) }} · {{ e.country }} · {{ e.code }}</small></td>
                <td><small :class="{ hot: e.reports > 0 }">{{ whyLine(e) || '—' }}</small></td>
                <td><small>{{ whoName(e) }}</small><small>{{ fmtDate(e.created_at) }}</small></td>
                <td><span class="tag" :class="{ bad: stBad(e.state), warn: e.state === 'review' }">{{ t('ad.yp.st.' + e.state) }}</span>
                  <small v-if="e.by_platform" :class="{ hot: e.due }">{{ e.due ? t('ad.yp.pf.due') : t('ad.yp.pf.checked', { d: fmtDate(e.confirmed_at) }) }}</small>
                  <small v-else-if="e.imported" :class="{ hot: e.due }" data-testid="cyy-imported-state">{{ importLine(e) }}</small></td>
              </tr>
            </tbody>
          </table>
          <button v-if="more" type="button" class="btn link small more" @click="load(true)">{{ t('ad.yp.more', { n: 20 }) }}</button>
        </div>

        <CommunityYpForm v-if="form === 'new'" key="new" :cats="cats" @saved="formSaved" @close="closeForm" />
        <CommunityYpForm v-else-if="form === 'edit' && cur" :key="'edit' + cur.id" :cats="cats" :entry="cur" @saved="formSaved" @close="closeForm" />
        <div v-else-if="!cur" class="card muted small none">{{ t('ad.yp.pick_one') }}</div>
        <div v-else class="cyy-detail" data-testid="cyy-detail" :data-id="cur.id">
          <div class="card">
            <div class="row between"><h3>{{ cur.name }}</h3><span class="tag" :class="{ bad: stBad(cur.state) }">{{ t('ad.yp.st.' + cur.state) }}</span></div>
            <p class="small muted">{{ cur.tagline }}</p>
            <div class="cyy-acts">
              <a class="btn small" :href="`/directory/${cur.code}`" target="_blank" rel="noopener" data-testid="cyy-page">{{ t('ad.yp.to_page') }} ↗</a>
              <router-link v-if="cur.case_id" class="btn small primary" :to="{ path: '/admin/community', query: { case: cur.case_id } }" data-testid="cyy-case">{{ t('ad.yp.to_case') }} ›</router-link>
            </div>
            <dl class="cyy-dl">
              <dt>{{ t('ad.yp.d.kind') }}</dt><dd>{{ t('yp.kind.' + cur.kind) }} · {{ cur.marks.map(m => t('yp.mark.' + m)).join('、') || '—' }}</dd>
              <dt>{{ t('ad.yp.d.cat') }}</dt><dd>{{ catName(cur.category) }}</dd>
              <dt>{{ t('ad.yp.d.where') }}</dt><dd>{{ [cur.address, whereText(cur)].filter(Boolean).join(' · ') }}</dd>
              <dt>{{ t('ad.yp.d.phones') }}</dt><dd><span v-for="p in cur.phones" :key="p.n" class="pn">{{ p.n }} <small>({{ p.ok ? t('ad.yp.checked') : t('ad.yp.unchecked') }})</small></span></dd>
              <template v-if="Object.keys(cur.messengers).length"><dt>{{ t('ad.yp.d.msg') }}</dt><dd>{{ Object.entries(cur.messengers).map(([k, v]) => `${k}: ${v}`).join(' · ') }}</dd></template>
              <template v-if="cur.website"><dt>{{ t('ad.yp.d.web') }}</dt><dd>{{ cur.website }}</dd></template>
              <template v-if="cur.price_note"><dt>{{ t('ad.yp.d.price') }}</dt><dd>{{ cur.price_note }}</dd></template>
              <template v-if="cur.intro"><dt>{{ t('ad.yp.d.intro') }}</dt><dd>{{ cur.intro }}</dd></template>
              <dt>{{ t('yp.hours') }}</dt><dd>{{ cur.hours.mode === 'week' ? hoursLines(cur.hours).map(h => `${h.day} ${h.text}`).join('；') : t('yp.hours.' + cur.hours.mode) }}</dd>
              <template v-if="cur.flag_until || Object.keys(cur.flag_counts ?? {}).length"><dt>{{ t('ad.yp.d.flags') }}</dt>
                <dd data-testid="cyy-flags">{{ [cur.flag_until ? t('ad.yp.bar_until', { d: fmtDate(cur.flag_until) }) : '', ...Object.entries(cur.flag_counts ?? {}).map(([k, n]) => `${t('yp.fr.' + k)} ×${n}`)].filter(Boolean).join(' · ') }}</dd></template>
              <dt>{{ t('ad.yp.d.made') }}</dt><dd>{{ fmtDate(cur.created_at) }}<template v-if="cur.changed_at"> · {{ t('ad.yp.d.changed') }} {{ fmtDate(cur.changed_at) }}</template></dd>
            </dl>
            <p v-if="cur.post" class="small muted">{{ t('ad.yp.talk', { n: cur.post.comment_count }) }} · 👍 {{ cur.post.likes }}</p>
          </div>

          <div v-if="cur.imported" class="card" data-testid="cyy-imported">
            <h3>{{ t('ad.yp.im.h') }}</h3>
            <p class="small" :class="{ 'warn-text': cur.due }">{{ importLine(cur) }}</p>
            <p v-if="cur.ops" class="small" data-testid="cyy-imported-src">{{ opsSrcLine(cur.ops) }}<template v-if="cur.ops.url"> ·
              <a :href="cur.ops.url" target="_blank" rel="noopener nofollow">{{ t('ops.src.open') }}</a></template></p>
            <div class="cyy-acts">
              <button type="button" class="btn small primary" :disabled="busy" data-testid="cyy-im-confirm" @click="confirmImported">{{ cur.verified ? t('ad.yp.im.again') : t('ad.yp.im.confirm') }}</button>
            </div>
            <small class="muted">{{ t('ad.yp.im.note') }}</small>
          </div>

          <div v-if="cur.by_platform" class="card" data-testid="cyy-platform">
            <h3>{{ t('ad.yp.by_platform') }}</h3>
            <p class="small" :class="{ 'warn-text': cur.due }">{{ cur.due ? t('ad.yp.pf.due') + ' · ' : '' }}{{ t('ad.yp.pf.checked', { d: fmtDate(cur.confirmed_at) }) }}</p>
            <div class="cyy-acts">
              <button type="button" class="btn small primary" data-testid="cyy-edit" @click="openForm('edit')">{{ t('ad.yp.pf.edit') }}</button>
              <button type="button" class="btn small" :disabled="busy" data-testid="cyy-confirm" @click="confirmCur">{{ t('ad.yp.pf.confirm') }}</button>
              <button type="button" class="btn small bad" :disabled="busy" data-testid="cyy-delete" @click="deleteCur">{{ t('ad.yp.pf.delete') }}</button>
            </div>
            <small class="muted">{{ t('ad.yp.pf.del_note') }}</small>
          </div>

          <div class="card" data-testid="cyy-ops">
            <label class="fld"><span class="small">{{ t('ad.yp.why') }}</span><input v-model="why" maxlength="300" data-testid="cyy-why" /></label>
            <div class="cyy-acts">
              <select v-model="moveTo" data-testid="cyy-move"><option value="">{{ t('ad.yp.move') }}…</option>
                <optgroup v-for="c in cats" :key="c.slug" :label="catName(c)"><option v-for="s in c.subs ?? []" :key="s.slug" :value="s.slug">{{ catName(s) }}</option></optgroup></select>
              <button type="button" class="btn small" :disabled="!moveTo || busy" data-testid="cyy-move-go" @click="set({ category: moveTo })">{{ t('ad.yp.save') }}</button>
            </div>
            <div class="cyy-acts">
              <button type="button" class="btn small" :disabled="busy" data-testid="cyy-verify" @click="set({ verified: !cur.verified })">{{ cur.verified ? t('ad.yp.unverify') : t('ad.yp.verify') }}</button>
              <button v-if="cur.state === 'folded'" type="button" class="btn small" :disabled="busy" data-testid="cyy-unfold" @click="set({ fold: false })">{{ t('ad.yp.unfold') }}</button>
              <button v-else type="button" class="btn small bad" :disabled="busy" data-testid="cyy-fold" @click="set({ fold: true })">{{ t('ad.yp.fold') }}</button>
            </div>
          </div>

          <div v-if="who" class="card" data-testid="cyy-who">
            <h3>{{ cur.keeper ? t('ad.yp.keeper') : t('ad.yp.adder') }} · {{ who.nickname }} <small class="muted">@{{ who.handle }}</small></h3>
            <p v-if="blockLine" class="small" :class="{ 'warn-text': blocked }" data-testid="cyy-block-line">{{ blockLine }}</p>
            <div class="cyy-acts">
              <button v-if="blocked" type="button" class="btn small" :disabled="busy" data-testid="cyy-unblock" @click="block(0)">{{ t('ad.yp.unblock') }}</button>
              <template v-else>
                <button type="button" class="btn small" :disabled="busy" data-testid="cyy-block7" @click="block(7)">{{ t('ad.yp.block7') }}</button>
                <button type="button" class="btn small" :disabled="busy" data-testid="cyy-block30" @click="block(30)">{{ t('ad.yp.block30') }}</button>
                <button type="button" class="btn small bad" :disabled="busy" data-testid="cyy-block-forever" @click="block(-1)">{{ t('ad.yp.block_forever') }}</button>
              </template>
            </div>
            <small class="muted">{{ t('ad.yp.block_note') }}</small>
          </div>
        </div>
      </div>
    </template>

    <CommunityYpAsks v-else-if="tab === 'numbers' || tab === 'claims'" :key="tab" :kind="tab" @changed="load()" />

    <CommunityYpHotlines v-else-if="tab === 'hotlines'" @changed="load()" />

    <CommunityYpImports v-else-if="tab === 'imports'" @changed="load()" />

    <div v-else-if="tab === 'cats'" class="card" data-testid="cyy-cats">
      <p class="small muted">{{ t('ad.yp.cat_h') }}</p>
      <div v-for="c in cats" :key="c.id" class="cat-top" :data-slug="c.slug">
        <div class="cat-row top">
          <input v-model="c.icon" class="ic" maxlength="4" :aria-label="t('ad.yp.cat_icon')" @change="saveCat(c)" />
          <b>{{ catName(c) }}</b><small class="muted">{{ c.slug }}</small>
          <input v-model.number="c.sort" type="number" class="sort" :aria-label="t('ad.yp.cat_sort')" @change="saveCat(c)" />
          <label class="ck"><input v-model="c.hidden" type="checkbox" @change="saveCat(c)" />{{ t('ad.yp.cat_hidden') }}</label>
        </div>
        <div v-for="s in c.subs ?? []" :key="s.id" class="cat-row" data-testid="cyy-cat" :data-slug="s.slug">
          <span class="nm">{{ catName(s) }} <small class="muted">{{ s.slug }}</small></span>
          <select v-model="s.mode" :data-testid="'cyy-cat-mode-' + s.slug" @change="saveCat(s, c.slug)"><option v-for="m in YP_CAT_MODES" :key="m" :value="m">{{ t('ad.yp.cm.' + m) }}</option></select>
          <span class="kinds"><label v-for="k in YP_KINDS" :key="k" class="ck"><input type="checkbox" :checked="s.kinds.includes(k)" @change="toggleKind(s, c.slug, k)" />{{ t('yp.kind.' + k) }}</label></span>
          <input v-model.number="s.sort" type="number" class="sort" @change="saveCat(s, c.slug)" />
          <label class="ck"><input v-model="s.hidden" type="checkbox" @change="saveCat(s, c.slug)" />{{ t('ad.yp.cat_hidden') }}</label>
          <button type="button" class="btn link small bad" @click="delCat(s)">{{ t('ad.yp.cat_del') }}</button>
        </div>
      </div>
      <form class="cat-add" @submit.prevent="addCat">
        <select v-model="adding.parent"><option value="">{{ t('ad.yp.cat_add_top') }}</option><option v-for="c in cats" :key="c.slug" :value="c.slug">{{ t('ad.yp.cat_add') }} → {{ catName(c) }}</option></select>
        <input v-model="adding.slug" maxlength="31" :placeholder="t('ad.yp.cat_slug')" data-testid="cyy-cat-slug" />
        <input v-model="adding.zh" maxlength="20" :placeholder="t('ad.yp.cat_zh')" data-testid="cyy-cat-zh" />
        <input v-model="adding.en" maxlength="40" :placeholder="t('ad.yp.cat_en')" />
        <input v-if="!adding.parent" v-model="adding.icon" maxlength="4" class="ic" :placeholder="t('ad.yp.cat_icon')" />
        <button class="btn small" data-testid="cyy-cat-add">{{ t('ad.yp.add') }}</button>
      </form>
      <p class="small muted">{{ allSubs.length }}</p>
      <h3 class="map-h">{{ t('ad.yp.map_h') }}</h3>
      <p class="small muted">{{ t('ad.yp.map_note') }}</p>
      <div class="map-grid" data-testid="cyy-map">
        <label v-for="m in storeMap" :key="m.source" class="map-row" :data-source="m.source">
          <span>{{ srcName(m) }}</span>
          <select v-model="m.category" :data-testid="'cyy-map-' + m.source" @change="setMap(m)">
            <option v-if="m.source !== 'default'" value="">{{ t('ad.yp.map_next') }}</option>
            <optgroup v-for="c in cats" :key="c.slug" :label="catName(c)">
              <option v-for="x in mapTo.filter(y => y.top.slug === c.slug)" :key="x.s.slug" :value="x.s.slug">{{ catName(x.s) }}</option>
            </optgroup>
          </select>
        </label>
      </div>
    </div>

    <form v-else-if="tab === 'rules'" class="card cyy-rules" data-testid="cyy-rules" @submit.prevent="saveRules">
      <template v-if="rules">
        <label v-for="k in YP_RULE_KEYS" :key="k" class="fld"><span class="small">{{ t('ad.yp.r.' + k) }}</span><input v-model.number="rules[k]" type="number" min="0" :data-key="k" /></label>
        <label v-for="k in YP_WORD_KEYS" :key="k" class="fld"><span class="small">{{ t('ad.yp.r.' + k) }}</span><textarea v-model="words[k]" rows="5" :data-key="k"></textarea></label>
        <button class="btn primary" data-testid="cyy-rules-save">{{ t('ad.yp.save') }}</button>
      </template>
    </form>

    <div v-else class="card" data-testid="cyy-countries">
      <p class="small muted">{{ t('ad.yp.countries_h') }}</p>
      <table class="cyy-table">
        <thead><tr><th>{{ t('ad.yp.k_country') }}</th><th>{{ t('ad.yp.k_mode') }}</th><th>{{ t('ad.yp.k_entries') }}</th></tr></thead>
        <tbody>
          <tr v-for="c in countries" :key="c.code" data-testid="cyy-country-row" :data-cc="c.code">
            <td>{{ countryName(c.code) }} <small>{{ c.code }}</small></td>
            <td><select v-model="c.mode" data-testid="cyy-mode" @change="setCountry(c)"><option v-for="m in YP_COUNTRY_MODES" :key="m" :value="m">{{ t('ad.yp.m.' + m) }}</option></select></td>
            <td>{{ c.entries }}</td>
          </tr>
        </tbody>
      </table>
      <form class="cyy-add" @submit.prevent="addCountry">
        <input v-model="addingCC.cc" maxlength="2" :placeholder="t('ad.yp.add_country')" />
        <select v-model="addingCC.mode"><option v-for="m in YP_COUNTRY_MODES" :key="m" :value="m">{{ t('ad.yp.m.' + m) }}</option></select>
        <button class="btn small">{{ t('ad.yp.add') }}</button>
      </form>
    </div>
  </div>
</template>

<style scoped>
.cyy { display: grid; gap: 12px; }
.seg { display: inline-flex; flex-wrap: wrap; justify-self: start; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; padding: 0; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); border-radius: 0; background: none; color: var(--ink); padding: 6px 14px; cursor: pointer; font: inherit; font-size: 13px; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.seg .n { font-style: normal; margin-inline-start: 4px; font-size: 11px; background: #eee; color: var(--ink); border-radius: 9px; padding: 0 6px; }
.seg .n.hot { background: #fde3df; color: #b42318; }
.cyy-bar { display: flex; flex-wrap: wrap; gap: 8px; }
.cyy-bar input { flex: 1 1 220px; max-width: 360px; padding: 6px 8px; }
.cyy-bar input.cc { flex: 0 0 180px; text-transform: uppercase; }
.cyy-cols { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); align-items: start; }
.cyy-list { padding: 0; overflow-x: auto; }
.none { padding: 24px; text-align: center; }
.more { margin: 8px 10px; }
.cyy-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyy-table th, .cyy-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyy-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyy-list tbody tr { cursor: pointer; } .cyy-list tbody tr:hover, .cyy-list tr.on { background: #fff4ef; }
.cyy-table td small { display: block; color: var(--muted); }
.cyy-table td small.hot { color: #b42318; font-weight: 600; }
.cyy-detail { display: grid; gap: 12px; min-width: 0; }
h3 { margin: 0 0 8px; font-size: 15px; overflow-wrap: anywhere; }
.cyy-dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 8px 0; font-size: 13.5px; }
.cyy-dl dt { color: var(--muted); } .cyy-dl dd { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.pn { display: block; }
.fld { display: grid; gap: 4px; }
.fld input, .fld textarea { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
.cyy-acts { display: flex; flex-wrap: wrap; gap: 6px; margin: 8px 0; align-items: center; }
.cyy-acts select { width: auto; max-width: 260px; }
.bad { color: #b42318; border-color: #f0c4bd; }
.warn-text { color: #a15c07; margin: 4px 0; }
.cyy-rules { display: grid; gap: 10px; max-width: 560px; }
.cyy-add, .cat-add { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 10px; align-items: center; }
.cyy-add input { width: 140px; padding: 5px 8px; text-transform: uppercase; }
.cat-add input { width: 140px; padding: 5px 8px; }
.cyy-add select, .cat-add select { width: auto; }
.cat-top { border-top: 1px solid var(--line); padding: 8px 0; }
.cat-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 4px 0 4px 24px; font-size: 13.5px; }
.cat-row.top { padding-inline-start: 0; font-size: 14.5px; }
.cat-row .nm { min-width: 180px; }
.cat-row select { width: auto; }
.cat-row .sort { width: 64px; padding: 3px 6px; }
.cat-row .ic, .cat-add .ic { width: 48px; text-align: center; padding: 3px; }
.kinds { display: inline-flex; gap: 8px; }
.ck { display: inline-flex; align-items: center; gap: 4px; font-size: 12.5px; }
.ck input { width: auto; }
@media (min-width: 1100px) { .cyy-cols { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
.map-h { margin: 18px 0 4px; font-size: 15px; }
.map-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr)); gap: 6px 16px; }
.map-row { display: grid; grid-template-columns: minmax(0, 1fr) 170px; gap: 8px; align-items: center; font-size: 13.5px; }
.map-row select { width: 100%; }
</style>
