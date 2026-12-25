<script setup lang="ts">
// "活动" under the community (docs/MEETUP_DESIGN.md §11): the meetups whose
// post waits for a look, those reported, those live, all; one meetup's page
// with its host's record and keeping the host from holding meetups; the
// numbers; and each country's switch. Taking one down is its post's case,
// in the queue (one place decides, with its rule and appeal).
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../../api'
import { intlTag, t } from '../../../i18n'
import { catLook, catName, feeText, meetupPath, spanText, whenText } from '../../../meetups'
import { latest } from '../../../retry'
import { fmtDate } from '../util'
import './community'
import {
  ADMIN_MEETUP_TABS, adminMeetup, adminMeetups, adminNoShows, blockMeetupHost, decideNoShow, MEETUP_MODES, MEETUP_RULE_KEYS, meetupCountries, meetupRules, saveMeetupRules, setMeetupCountry,
  type AdminMeetup, type AdminMeetupPage, type AdminMeetupTab, type AdminNoShow, type MeetupCountry, type MeetupMode, type MeetupRules,
} from './meetupsAdmin'

const route = useRoute(), router = useRouter()
type Tab = AdminMeetupTab | 'noshows' | 'rules' | 'countries'
const TABS: Tab[] = [...ADMIN_MEETUP_TABS, 'noshows', 'rules', 'countries']
const tabOf = (q: unknown): Tab => TABS.includes(q as Tab) ? q as Tab : 'review'
const tab = ref<Tab>(tabOf(route.query.tab))
watch(tab, v => void router.replace({ query: { ...route.query, tab: v === 'review' ? undefined : v, id: undefined } }))
watch(() => route.query.tab, q => { if (tab.value !== tabOf(q)) tab.value = tabOf(q) })
const listTab = computed<AdminMeetupTab | null>(() => (ADMIN_MEETUP_TABS as string[]).includes(tab.value) ? tab.value as AdminMeetupTab : null)
const error = ref(''), note = ref(''), bad = ref(false)
function tell(s: string, wrong = false) { note.value = s; bad.value = wrong }
const say = (e: unknown) => e instanceof ApiError ? e.message : String(e)

// ---- the list ----
const f = reactive({ q: '', country: '' })
const list = ref<AdminMeetup[]>([]), more = ref(false), counts = reactive({ review: 0, reported: 0, noshows: 0 })
const turn = latest()
async function load(next = false) {
  const lt = listTab.value
  if (!lt) return
  const mine = turn.next()
  error.value = ''
  try {
    const r = await adminMeetups({ tab: lt, q: f.q.trim(), country: f.country.trim(), offset: next ? list.value.length : 0 })
    if (!mine()) return
    list.value = next ? [...list.value, ...r.meetups] : r.meetups
    more.value = r.more; counts.review = r.review; counts.reported = r.reported; counts.noshows = r.noshows
  } catch (e) { if (mine()) error.value = say(e) }
}
let typing = 0
onUnmounted(() => clearTimeout(typing))
watch(listTab, () => void load())
watch(() => [f.q, f.country], () => { clearTimeout(typing); typing = window.setTimeout(() => void load(), 300) })
onMounted(() => void load())
const phaseName = (m: AdminMeetup) => ['signing', 'full'].includes(m.phase) ? t('ad.hz.ph.' + m.phase) : t('hz.ph.' + m.phase)
const phaseBad = (m: { phase: string }) => ['removed', 'cancelled', 'folded'].includes(m.phase)
const postLine = (m: AdminMeetup) => [m.post_status !== 'published' ? t('ad.hz.post.' + m.post_status) : '', m.post_out ? t('ad.hz.post.out') : '']
  .filter(s => s && !s.startsWith('ad.hz.')).join(' · ')
const sourcesLine = (m: AdminMeetup) => m.sources.map(s => t('cy.src.' + s)).join('、')

// ---- one meetup ----
const openId = computed(() => Number(route.query.id) || 0)
const cur = ref<AdminMeetupPage | null>(null)
// its host's state and its case come with it: the list may be on another page, tab or search (review d70f746 F20-12)
const row = computed(() => cur.value?.row ?? list.value.find(m => m.id === openId.value) ?? null)
async function read(again = false) {
  const id = openId.value
  if (!again) cur.value = null
  if (!id) return
  try {
    const v = await adminMeetup(id)
    if (openId.value === id) cur.value = v
  } catch (e) { if (openId.value === id) error.value = say(e) }
}
const show = (id: number) => router.replace({ query: { ...route.query, id: String(id) } })
const placeLine = computed(() => {
  const m = cur.value
  if (!m) return ''
  return [m.place_name, m.place_line, m.area].filter(Boolean).join(' · ')
})
const blockLine = computed(() => {
  const m = row.value
  if (!m || m.host_kind !== 'customer') return ''
  const b = m.blocked_until
  const head = !b || new Date(b) <= new Date() ? t('ad.hz.not_blocked')
    : new Date(b).getFullYear() > 9000 ? t('ad.hz.blocked_forever') : t('ad.hz.blocked_until', { d: fmtDate(b) })
  return [head, m.host_removed ? t('ad.hz.removed90', { n: m.host_removed }) : ''].filter(Boolean).join(' · ')
})
const blocked = computed(() => !!row.value?.blocked_until && new Date(row.value.blocked_until) > new Date())

// ---- keeping its host from holding meetups ----
const why = ref(''), busy = ref(false)
watch(openId, () => { why.value = ''; void read() }, { immediate: true })
async function block(days: number) {
  const m = row.value ?? cur.value
  if (!m || busy.value) return
  note.value = ''
  if (days !== 0 && !why.value.trim()) { tell(t('ad.hz.need_why'), true); return }
  if (days !== 0 && !window.confirm(t('ad.hz.block_confirm', { name: m.host?.name ?? '' }))) return
  busy.value = true
  try {
    await blockMeetupHost(m.id, days, why.value.trim())
    why.value = ''; tell(t('ad.hz.done'))
    await Promise.all([read(true), load()])
  } catch (e) { tell(say(e), true) } finally { busy.value = false }
}

// ---- 没来 said why (HZ35) ----
const nsTab = ref<'said' | 'done'>('said'), noshows = ref<AdminNoShow[]>([]), nsMore = ref(false), nsNote = reactive<Record<string, string>>({})
const nsKey = (x: AdminNoShow) => `${x.meetup_id}:${x.customer_id}`
const nsTurn = latest()
async function loadNoShows(next = false) {
  const mine = nsTurn.next()
  try {
    const r = await adminNoShows(nsTab.value, next ? noshows.value.length : 0)
    if (!mine()) return
    noshows.value = next ? [...noshows.value, ...r.noshows] : r.noshows; nsMore.value = r.more
  } catch (e) { if (mine()) error.value = say(e) }
}
watch([tab, nsTab], ([v]) => { if (v === 'noshows') void loadNoShows() }, { immediate: true })
async function decideNs(x: AdminNoShow, lift: boolean) {
  note.value = ''
  try {
    await decideNoShow(x.meetup_id, x.customer_id, lift, nsNote[nsKey(x)] ?? '')
    noshows.value = noshows.value.filter(y => nsKey(y) !== nsKey(x))
    counts.noshows = Math.max(0, counts.noshows - 1)
    tell(t('ad.hz.saved'))
  } catch (e) { tell(say(e), true) }
}

// ---- the numbers ----
// read by the watcher below as the page is made, so it stands above it (review d70f746 F20-2)
const countries = ref<MeetupCountry[]>([])
const rules = ref<MeetupRules | null>(null)
const words = reactive({ block: '', held: '' })
const lines = (s: string) => s.split(/[\n,，、]/).map(w => w.trim()).filter(Boolean)
watch(tab, async v => {
  if (v === 'rules' && !rules.value) {
    rules.value = await meetupRules().catch(e => { error.value = say(e); return null })
    if (rules.value) { words.block = rules.value.block_words.join('\n'); words.held = rules.value.held_words.join('\n') }
  }
  if (v === 'countries' && !countries.value.length) countries.value = (await meetupCountries().catch(e => { error.value = say(e); return { countries: [] } })).countries
}, { immediate: true })
async function saveRules() {
  if (!rules.value) return
  note.value = ''
  try {
    rules.value = await saveMeetupRules({ ...rules.value, block_words: lines(words.block), held_words: lines(words.held) })
    words.block = rules.value.block_words.join('\n'); words.held = rules.value.held_words.join('\n')
    tell(t('ad.hz.saved'))
  } catch (e) { tell(say(e), true) }
}

// ---- each country's switch ----
const regions = (() => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }) } catch { return null } })()
const countryName = (cc: string) => { try { return regions?.of(cc) || cc } catch { return cc } }
async function setCountry(c: MeetupCountry): Promise<boolean> {
  note.value = ''
  try { await setMeetupCountry(c); tell(t('ad.hz.saved')); return true } catch (e) { tell(say(e), true); return false }
}
// the list shows what is kept: one not saved goes back to it (review d70f746 F20-11)
async function pickMode(e: Event, c: MeetupCountry) {
  const el = e.target as HTMLSelectElement, mode = el.value as MeetupMode
  if (await setCountry({ country: c.country, mode })) c.mode = mode
  el.value = c.mode
}
const adding = reactive({ cc: '', mode: 'off' as MeetupMode })
async function addCountry() {
  const cc = adding.cc.trim().toUpperCase()
  if (!/^[A-Z]{2}$/.test(cc)) return
  const c = { country: cc, mode: adding.mode }
  if (await setCountry(c)) {
    countries.value = [...countries.value.filter(x => x.country !== cc), c].sort((a, b) => a.country.localeCompare(b.country))
    adding.cc = ''
  }
}
</script>

<template>
  <div class="page cyh" data-testid="community-meetups">
    <p class="muted small" style="margin:0">{{ t('ad.hz.intro') }}</p>
    <div class="seg">
      <button v-for="k in TABS" :key="k" type="button" :class="{ on: tab === k }" :data-testid="'cyh-t-' + k" @click="tab = k">{{ t('ad.hz.t.' + k) }}
        <i v-if="k === 'review' && counts.review" class="n">{{ counts.review }}</i><i v-if="k === 'reported' && counts.reported" class="n hot">{{ counts.reported }}</i>
        <i v-if="k === 'noshows' && counts.noshows" class="n">{{ counts.noshows }}</i></button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner" :class="bad ? 'bad' : 'ok'" data-testid="cyh-note" @click="note = ''">{{ note }}</div>

    <template v-if="listTab">
      <div class="cyh-bar">
        <input v-model="f.q" type="search" maxlength="40" :placeholder="t('ad.hz.q')" data-testid="cyh-q" />
        <input v-model="f.country" class="cc" maxlength="2" :placeholder="t('ad.hz.country')" data-testid="cyh-country" />
      </div>
      <div class="cyh-cols">
        <div class="card cyh-list">
          <div v-if="!list.length" class="muted small none">{{ t('ad.hz.none') }}</div>
          <table v-else class="cyh-table">
            <thead><tr><th>{{ t('ad.hz.c_title') }}</th><th>{{ t('ad.hz.c_when') }}</th><th>{{ t('ad.hz.c_people') }}</th><th>{{ t('ad.hz.c_reports') }}</th><th>{{ t('ad.hz.c_phase') }}</th></tr></thead>
            <tbody>
              <tr v-for="m in list" :key="m.id" :class="{ on: openId === m.id }" data-testid="cyh-row" :data-id="m.id" :data-code="m.code" :data-phase="m.phase" @click="show(m.id)">
                <td><b><span class="dot" :style="{ background: catLook(m.category).bg }">{{ catLook(m.category).icon }}</span>{{ m.title }}</b>
                  <small>{{ t('ad.hz.row_line', { host: m.host?.name ?? '', country: m.country, d: fmtDate(m.created_at) }) }} · {{ m.code }}</small>
                  <small v-if="postLine(m)" class="warn-text">{{ postLine(m) }}</small></td>
                <td>{{ whenText(m) }}</td>
                <td>{{ m.going }}/{{ m.max_people }}<small v-if="m.on">{{ t('ad.hz.on') }}</small></td>
                <td :class="{ hot: m.reports > 0 }">{{ m.reports ? Math.round(m.reports * 10) / 10 : 0 }}<small v-if="m.sources.length">{{ sourcesLine(m) }}</small></td>
                <td><span class="tag" :class="{ bad: phaseBad(m), warn: m.phase === 'review' }">{{ phaseName(m) }}</span></td>
              </tr>
            </tbody>
          </table>
          <button v-if="more" type="button" class="btn link small more" data-testid="cyh-more" @click="load(true)">{{ t('ad.hz.more', { n: 20 }) }}</button>
        </div>

        <div v-if="!cur" class="card muted small none">{{ t('ad.hz.pick_one') }}</div>
        <div v-else class="cyh-detail" data-testid="cyh-detail" :data-id="cur.id">
          <div class="card">
            <div class="row between"><h3>{{ cur.title }}</h3><span class="tag" :class="{ bad: phaseBad(cur) }">{{ row ? phaseName(row) : cur.phase }}</span></div>
            <p class="small muted">{{ catName(cur.category) }} · {{ spanText(cur) }} · {{ cur.code }}</p>
            <div class="cyh-acts">
              <a class="btn small" :href="meetupPath(cur)" target="_blank" rel="noopener" data-testid="cyh-page">{{ t('ad.hz.to_page') }} ↗</a>
              <router-link v-if="row?.case_id" class="btn small primary" :to="{ path: '/admin/community', query: { case: row.case_id } }" data-testid="cyh-case">{{ t('ad.hz.to_case') }} ›</router-link>
            </div>
            <dl class="cyh-dl">
              <template v-if="cur.intro"><dt>{{ t('ad.hz.d.intro') }}</dt><dd>{{ cur.intro }}</dd></template>
              <dt>{{ t('ad.hz.d.place') }}</dt><dd>{{ placeLine }}</dd>
              <dt>{{ t('ad.hz.d.fee') }}</dt><dd>{{ feeText(cur) }}</dd>
              <dt>{{ t('ad.hz.d.people') }}</dt><dd>{{ t('ad.hz.people_line', { going: cur.going, max: cur.max_people, wait: cur.waiting, interested: cur.interested }) }}<template v-if="cur.min_people"> · {{ t('ad.hz.min_line', { n: cur.min_people }) }}</template></dd>
              <dt>{{ t('ad.hz.d.audience') }}</dt><dd>{{ t('ad.hz.aud.' + cur.audience) }}<template v-if="cur.groups?.length"> · {{ cur.groups.map(g => g.name).join('、') }}</template></dd>
              <template v-if="cur.questions.length"><dt>{{ t('ad.hz.d.questions') }}</dt><dd>{{ cur.questions.join(' / ') }}</dd></template>
              <template v-if="cur.end_why"><dt>{{ t('ad.hz.d.end') }}</dt><dd>{{ cur.end_why }}<template v-if="cur.end_note"> · {{ cur.end_note }}</template><template v-if="row?.late_cancel"> · {{ t('ad.hz.late') }}</template></dd></template>
            </dl>
            <div v-if="cur.photos.length" class="cyh-photos"><a v-for="(p, i) in cur.photos" :key="i" :href="p.url" target="_blank" rel="noopener"><img :src="p.url" alt="" loading="lazy" /></a></div>
          </div>

          <div class="card" data-testid="cyh-host">
            <h3>{{ cur.host_kind === 'customer' ? t('ad.hz.host') : t('ad.hz.host_store') }} · {{ cur.host?.name }}<small v-if="cur.host?.handle" class="muted"> @{{ cur.host.handle }}</small></h3>
            <p v-if="cur.host_stats" class="small muted">{{ t('ad.hz.host_line', { held: cur.host_stats.held, people: cur.host_stats.people, late: cur.host_stats.late_cancels }) }}</p>
            <template v-if="cur.host_kind === 'customer'">
              <p class="small" :class="{ 'warn-text': blocked }" data-testid="cyh-block">{{ blockLine }}</p>
              <label class="fld"><span class="small">{{ t('ad.hz.why') }}</span><input v-model="why" maxlength="300" data-testid="cyh-why" /></label>
              <div class="cyh-acts">
                <button v-if="blocked" type="button" class="btn small" :disabled="busy" data-testid="cyh-unblock" @click="block(0)">{{ t('ad.hz.unblock') }}</button>
                <template v-else>
                  <button type="button" class="btn small" :disabled="busy" data-testid="cyh-block30" @click="block(30)">{{ t('ad.hz.block30') }}</button>
                  <button type="button" class="btn small bad" :disabled="busy" data-testid="cyh-block-forever" @click="block(-1)">{{ t('ad.hz.block_forever') }}</button>
                </template>
              </div>
            </template>
            <p v-else class="small muted">{{ t('ad.hz.store_host') }}</p>
          </div>
        </div>
      </div>
    </template>

    <div v-else-if="tab === 'noshows'" class="card cyh-ns" data-testid="cyh-noshows">
      <p class="small muted">{{ t('ad.hz.ns.intro') }}</p>
      <div class="seg sm">
        <button type="button" :class="{ on: nsTab === 'said' }" @click="nsTab = 'said'">{{ t('ad.hz.ns.said') }}</button>
        <button type="button" :class="{ on: nsTab === 'done' }" @click="nsTab = 'done'">{{ t('ad.hz.ns.done') }}</button>
      </div>
      <p v-if="!noshows.length" class="muted small">{{ t('ad.hz.ns.none') }}</p>
      <div v-for="x in noshows" :key="nsKey(x)" class="ns-row" data-testid="cyh-noshow" :data-meetup="x.meetup_id" :data-customer="x.customer_id">
        <div class="ns-h"><a :href="`/events/${x.code}`" target="_blank" rel="noopener"><b>{{ x.title }}</b></a>
          <small class="muted">{{ whenText(x) }}</small></div>
        <div class="small">{{ t('ad.hz.ns.who') }}：<b>{{ x.who.name }}</b> <small class="muted">@{{ x.who.handle }} · {{ t('ad.hz.ns.count', { n: x.count }) }}</small>
          · {{ t('ad.hz.host') }}：{{ x.host.name }} <small class="muted">@{{ x.host.handle }}</small></div>
        <div class="small">{{ t('ad.hz.ns.when') }}：{{ whenText({ starts_at: x.noshow_at, tz: x.tz }) }}</div>
        <blockquote class="small">{{ t('ad.hz.ns.note') }}：{{ x.note }}</blockquote>
        <div v-if="x.state === 'said'" class="ns-ops">
          <input v-model="nsNote[nsKey(x)]" maxlength="200" :placeholder="t('ad.hz.ns.note_ph')" />
          <button type="button" class="btn small primary" data-testid="cyh-ns-lift" @click="decideNs(x, true)">{{ t('ad.hz.ns.lift') }}</button>
          <button type="button" class="btn small" data-testid="cyh-ns-keep" @click="decideNs(x, false)">{{ t('ad.hz.ns.keep') }}</button>
        </div>
        <small v-else class="muted">{{ t('ad.hz.ns.st.' + x.state) }}</small>
      </div>
      <button v-if="nsMore" type="button" class="btn small" @click="loadNoShows(true)">{{ t('ad.hz.more', { n: 20 }) }}</button>
    </div>

    <form v-else-if="tab === 'rules'" class="card cyh-rules" data-testid="cyh-rules" @submit.prevent="saveRules">
      <template v-if="rules">
        <label v-for="k in MEETUP_RULE_KEYS" :key="k" class="fld"><span class="small">{{ t('ad.hz.r.' + k) }}</span><input v-model.number="rules[k]" type="number" min="0" :data-key="k" /></label>
        <label class="fld"><span class="small">{{ t('ad.hz.r.block_words') }}</span><textarea v-model="words.block" rows="5" data-key="block_words"></textarea></label>
        <label class="fld"><span class="small">{{ t('ad.hz.r.held_words') }}</span><textarea v-model="words.held" rows="5" data-key="held_words"></textarea></label>
        <button class="btn primary" data-testid="cyh-rules-save">{{ t('ad.hz.save') }}</button>
      </template>
    </form>

    <div v-else class="card" data-testid="cyh-countries">
      <p class="small muted">{{ t('ad.hz.countries_h') }}</p>
      <table class="cyh-table">
        <thead><tr><th>{{ t('ad.hz.k_country') }}</th><th>{{ t('ad.hz.k_mode') }}</th></tr></thead>
        <tbody>
          <tr v-for="c in countries" :key="c.country" data-testid="cyh-country-row" :data-cc="c.country">
            <td>{{ countryName(c.country) }} <small>{{ c.country }}</small></td>
            <td><select :value="c.mode" data-testid="cyh-mode" @change="pickMode($event, c)"><option v-for="m in MEETUP_MODES" :key="m" :value="m">{{ t('ad.hz.m.' + m) }}</option></select></td>
          </tr>
        </tbody>
      </table>
      <form class="cyh-add" @submit.prevent="addCountry">
        <input v-model="adding.cc" maxlength="2" :placeholder="t('ad.hz.add_country')" data-testid="cyh-add-cc" />
        <select v-model="adding.mode"><option v-for="m in MEETUP_MODES" :key="m" :value="m">{{ t('ad.hz.m.' + m) }}</option></select>
        <button class="btn small" data-testid="cyh-add">{{ t('ad.hz.add') }}</button>
      </form>
    </div>
  </div>
</template>

<style scoped>
.cyh { display: grid; gap: 12px; }
.cyh-ns { display: grid; gap: 10px; }
.seg.sm button { padding: 4px 12px; }
.ns-row { display: grid; gap: 4px; border-top: 1px solid var(--line); padding-top: 10px; }
.ns-h { display: flex; gap: 8px; align-items: baseline; flex-wrap: wrap; }
.ns-row blockquote { margin: 2px 0; padding: 6px 10px; background: #faf6ef; border-radius: 8px; white-space: pre-wrap; }
.ns-ops { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
.ns-ops input { flex: 1 1 200px; padding: 4px 8px; }
.seg { display: inline-flex; flex-wrap: wrap; justify-self: start; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; padding: 0; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); border-radius: 0; background: none; color: var(--ink); padding: 6px 14px; cursor: pointer; font: inherit; font-size: 13px; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.seg .n { font-style: normal; margin-inline-start: 4px; font-size: 11px; background: #eee; color: var(--ink); border-radius: 9px; padding: 0 6px; }
.seg .n.hot { background: #fde3df; color: #b42318; }
.cyh-bar { display: flex; flex-wrap: wrap; gap: 8px; }
.cyh-bar input { flex: 1 1 220px; max-width: 360px; padding: 6px 8px; }
.cyh-bar input.cc { flex: 0 0 180px; text-transform: uppercase; }
.cyh-cols { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); align-items: start; }
.cyh-list { padding: 0; overflow-x: auto; }
.none { padding: 24px; text-align: center; }
.more { margin: 8px 10px; }
.cyh-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyh-table th, .cyh-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyh-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyh-list tbody tr { cursor: pointer; } .cyh-list tbody tr:hover, .cyh-list tr.on { background: #fff4ef; }
.cyh-table td small { display: block; color: var(--muted); }
.cyh-table td.hot { color: #b42318; font-weight: 600; }
.dot { display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: 6px; margin-inline-end: 6px; font-size: 12px; vertical-align: -4px; }
.cyh-detail { display: grid; gap: 12px; min-width: 0; }
h3 { margin: 0 0 8px; font-size: 15px; overflow-wrap: anywhere; }
.cyh-dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 8px 0; font-size: 13.5px; }
.cyh-dl dt { color: var(--muted); } .cyh-dl dd { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.cyh-photos { display: flex; flex-wrap: wrap; gap: 6px; }
.cyh-photos img { width: 96px; height: 96px; object-fit: cover; border-radius: 8px; display: block; }
.fld { display: grid; gap: 4px; }
.fld input, .fld textarea { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
.cyh-acts { display: flex; flex-wrap: wrap; gap: 6px; margin: 8px 0; align-items: center; }
.cyh-acts .bad { color: #b42318; border-color: #f0c4bd; }
.warn-text { color: #a15c07; margin: 4px 0; }
.cyh-rules { display: grid; gap: 10px; max-width: 560px; }
.cyh-add { display: flex; gap: 6px; margin-top: 10px; align-items: center; }
.cyh-add input { width: 140px; padding: 5px 8px; text-transform: uppercase; }
.cyh-add select { width: auto; }
@media (min-width: 1100px) { .cyh-cols { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
</style>
