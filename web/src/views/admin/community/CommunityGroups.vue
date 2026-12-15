<script setup lang="ts">
// "客户群" under the community (docs/CUSTOMER_GROUP_DESIGN.md §12.5, §12.6,
// mockup 11): every store's groups, those losing people or reported most
// first; one group's messages, read only, with what was done to it and the
// platform's actions; the default numbers, a store's own limits, what
// each country allows, and joining gifts taken by many new accounts at once.
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { seedStickers, type StickerSide } from '../../../stickers'
import {
  adminGroup, adminGroupAct, adminGroups, groupCountries, groupError, groupLimits, groupRules, saveGroupRules, setGroupCountry, setGroupLimits,
  speakLine, whenShort, type AdminGroup, type AdminGroupView, type GroupCountryRow, type GroupMsg, type GroupRules,
} from '../../../groups'
import '../../groups/deskStrings'
import GroupBubble from '../../groups/GroupBubble.vue'
import GiftAlerts from './GiftAlerts.vue'
import { fmtDateTime } from '../util'
import './groupsAdmin'
import '../../chat/chatpane.css'
import { latest } from '../../../retry'

const route = useRoute(), router = useRouter()
const side: StickerSide = { kind: 'platform' }
type Tab = 'list' | 'rules' | 'countries' | 'alerts'
const tabOf = (q: unknown): Tab => (['rules', 'countries', 'alerts'] as Tab[]).includes(q as Tab) ? q as Tab : 'list'
const tab = ref<Tab>(tabOf(route.query.tab))
watch(tab, v => void router.replace({ query: { ...route.query, tab: v === 'list' ? undefined : v } }))
// the address changed from inside (a group's number in 进群礼异常 opens it
// in the list): the tab follows (review 5b80f72 F07b-4)
watch(() => route.query.tab, q => { if (tab.value !== tabOf(q)) tab.value = tabOf(q) })
const error = ref(''), note = ref('')

// ---- the list ----
const f = reactive({ country: '', q: '', status: '' })
const list = ref<AdminGroup[]>([])
const countries = ref<GroupCountryRow[]>([])
// the last search asked for is the one shown (review 5b80f72 F07b-11)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = (await adminGroups(f)).groups
    if (mine()) list.value = r
  } catch (e) { if (mine()) error.value = groupError(e) }
}
onUnmounted(() => clearTimeout(typing))
let typing = 0
watch(() => [f.country, f.status], () => void load())
watch(() => f.q, () => { clearTimeout(typing); typing = window.setTimeout(() => void load(), 300) })
onMounted(async () => {
  void load()
  countries.value = (await groupCountries().catch(() => ({ countries: [] }))).countries
})
const pct = (n: number) => `${Math.round(n * 1000) / 10}%`

// ---- one group ----
const openId = computed(() => Number(route.query.id) || 0)
const cur = ref<AdminGroupView | null>(null), msgs = ref<GroupMsg[]>([])
// another group opened meanwhile: what comes back for this one is dropped
// (review 5b80f72 F07b-5)
async function read() {
  const id = openId.value
  cur.value = null; msgs.value = []
  if (!id) return
  try {
    const v = await adminGroup(id)
    if (openId.value !== id) return
    cur.value = v; msgs.value = v.messages_list ?? []
    seedStickers(side, msgs.value.flatMap(m => m.sticker ? [m.sticker] : []))
  } catch (e) { if (openId.value === id) error.value = groupError(e) }
}
watch(openId, read, { immediate: true })
const show = (id: number) => router.replace({ query: { ...route.query, id: String(id) } })
async function older() {
  if (!cur.value || !msgs.value.length) return
  const id = cur.value.id
  const v = await adminGroup(id, msgs.value[0].seq).catch(e => { error.value = groupError(e); return null })
  if (!v || cur.value?.id !== id) return
  seedStickers(side, v.messages_list.flatMap(m => m.sticker ? [m.sticker] : []))
  msgs.value = [...v.messages_list, ...msgs.value]
  cur.value.more = v.more
}
const why = ref(''), busy = ref(false)
// another group: the reason written for the one before goes (review 5b80f72 F07b-13)
watch(openId, () => { why.value = '' })
async function act(action: string, days = 0) {
  const g = cur.value
  if (!g || busy.value) return
  if (action === 'dissolve' && (!why.value.trim() || !window.confirm(t('ad.grp.dissolve_confirm')))) { if (!why.value.trim()) note.value = t('ad.grp.why'); return }
  busy.value = true; note.value = ''
  try {
    await adminGroupAct(g.id, action, days, why.value.trim())
    why.value = ''; note.value = t('ad.grp.done')
    await Promise.all([read(), load()])
  } catch (e) { note.value = groupError(e) } finally { busy.value = false }
}
const paused = computed(() => !!cur.value?.offers_paused_until && new Date(cur.value.offers_paused_until) > new Date())
function logLine(l: AdminGroupView['log'][number]) {
  const by = l.platform ? t('grpd.platform') : l.by || '—'
  return t('grpd.log.' + l.action, { who: l.customer || '—', by, src: l.source ? t('grpd.src.' + l.source) : '—' })
}

// ---- the defaults and a store's own limits ----
const rules = ref<GroupRules | null>(null)
const ruleKeys: (keyof GroupRules)[] = ['max_groups', 'max_members', 'per_customer', 'joins_per_day', 'join_burst', 'history_days', 'slow_default',
  'customer_day', 'limited_day', 'images_hour', 'repeat_max', 'staff_minute', 'notify_gap_minutes',
  // the store's offers (§11.1), polls (§10.4) and the brake (§11.5)
  'offers_day', 'quiet_from', 'quiet_to', 'max_polls', 'brake_pct', 'brake_min', 'brake_days']
watch(tab, async v => { if (v === 'rules' && !rules.value) rules.value = await groupRules().catch(e => { error.value = groupError(e); return null }) }, { immediate: true })
async function saveRules() {
  if (!rules.value) return
  try { rules.value = await saveGroupRules(rules.value); note.value = t('ad.grp.saved') } catch (e) { note.value = groupError(e) }
}
// the limits shown are the store's they were read for: saved to it, and put
// away once another number is typed (review 5b80f72 F07b-6)
const lim = reactive({ bid: 0, at: 0, loaded: false, max_groups: '' as number | '', max_members: '' as number | '', offers_day: '' as number | '' })
watch(() => lim.bid, b => { if (b !== lim.at) lim.loaded = false })
async function loadLimits() {
  if (!lim.bid) return
  const bid = lim.bid
  try {
    const l = await groupLimits(bid)
    if (lim.bid !== bid) return
    Object.assign(lim, { at: bid, loaded: true, max_groups: l.max_groups ?? '', max_members: l.max_members ?? '', offers_day: l.offers_day ?? '' })
  } catch (e) { note.value = groupError(e) }
}
async function saveLimits() {
  if (!lim.loaded || !lim.at) return
  try {
    const n = (v: number | '') => v === '' ? null : Number(v)
    await setGroupLimits(lim.at, { max_groups: n(lim.max_groups), max_members: n(lim.max_members), offers_day: n(lim.offers_day) })
    note.value = t('ad.grp.saved')
  } catch (e) { note.value = groupError(e) }
}

// ---- countries ----
async function setCountry(c: GroupCountryRow) {
  try {
    await setGroupCountry({ country_code: c.country_code, mode: c.mode, local_only: c.local_only })
    note.value = t('ad.grp.saved')
  } catch (e) { note.value = groupError(e) }
}
</script>

<template>
  <div class="page cyg" data-testid="community-groups">
    <p class="muted small" style="margin:0">{{ t('ad.grp.intro') }}</p>
    <div class="seg">
      <button type="button" :class="{ on: tab === 'list' }" data-testid="cyg-t-list" @click="tab = 'list'">{{ t('ad.grp.t_list') }}</button>
      <button type="button" :class="{ on: tab === 'rules' }" data-testid="cyg-t-rules" @click="tab = 'rules'">{{ t('ad.grp.t_rules') }}</button>
      <button type="button" :class="{ on: tab === 'countries' }" data-testid="cyg-t-countries" @click="tab = 'countries'">{{ t('ad.grp.t_countries') }}</button>
      <button type="button" :class="{ on: tab === 'alerts' }" data-testid="cyg-t-alerts" @click="tab = 'alerts'">{{ t('ad.grp.t_alerts') }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyg-note" @click="note = ''">{{ note }}</div>

    <template v-if="tab === 'list'">
      <div class="cyg-bar">
        <input v-model="f.q" type="search" :placeholder="t('ad.grp.q')" data-testid="cyg-q" />
        <select v-model="f.country"><option value="">{{ t('ad.grp.any_country') }}</option><option v-for="c in countries" :key="c.country_code" :value="c.country_code">{{ c.name || c.country_code }}</option></select>
        <select v-model="f.status" data-testid="cyg-status"><option v-for="s in ['', 'active', 'paused', 'staff', 'dissolved']" :key="s" :value="s">{{ t('ad.grp.st.' + s) }}</option></select>
      </div>
      <div class="cyg-cols">
        <div class="card cyg-list">
          <div v-if="!list.length" class="muted small none">{{ t('ad.grp.none') }}</div>
          <table v-else class="cyg-table">
            <thead><tr><th>{{ t('ad.grp.c_name') }}</th><th>{{ t('ad.grp.c_members') }}</th><th>{{ t('ad.grp.c_week') }}</th><th>{{ t('ad.grp.c_rate') }}</th><th>{{ t('ad.grp.c_msgs') }}</th><th>{{ t('ad.grp.c_reports') }}</th><th>{{ t('ad.grp.c_status') }}</th></tr></thead>
            <tbody>
              <tr v-for="g in list" :key="g.id" :class="{ on: openId === g.id }" data-testid="cyg-row" :data-id="g.id" @click="show(g.id)">
                <td><b>{{ g.name }}</b><small>{{ g.store }}<template v-if="g.brand && g.brand !== g.store"> · {{ g.brand }}</template> · {{ g.city || g.country }}</small></td>
                <td>{{ g.members }}</td><td>{{ g.joined }} / {{ g.left }}</td>
                <td :class="{ hot: g.left_rate >= 0.1 }">{{ pct(g.left_rate) }}</td><td>{{ g.messages }}</td>
                <td :class="{ hot: g.reports > 0 }">{{ g.reports }}</td>
                <td><span class="tag" :class="{ warn: g.status === 'paused' || g.status === 'staff', bad: g.status === 'dissolved' }">{{ t('ad.grp.st.' + g.status) }}</span></td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="!cur" class="card muted small none">{{ t('ad.grp.pick') }}</div>
        <div v-else class="cyg-detail" data-testid="cyg-detail">
          <div class="card">
            <div class="row between"><h3>{{ cur.name }}</h3><span class="tag" :class="{ warn: cur.status !== 'active' }">{{ t('ad.grp.st.' + cur.status) }}</span></div>
            <p class="small muted">{{ cur.store }}<template v-if="cur.brand && cur.brand !== cur.store"> · {{ cur.brand }}</template> · {{ cur.city || cur.country }} · {{ t('grp.members', { n: cur.members }) }} · {{ speakLine(cur.speak) }} · {{ cur.slow_secs ? t('ad.grp.slow', { n: cur.slow_secs }) : t('ad.grp.slow_off') }} · {{ fmtDateTime(cur.created_at) }}</p>
            <p v-if="paused" class="small warn-text">{{ t('ad.grp.paused_until', { t: whenShort(cur.offers_paused_until!) }) }}<template v-if="cur.paused_note"> · {{ cur.paused_note }}</template></p>
            <p v-if="cur.platform_staff_only" class="small warn-text">{{ t('ad.grp.st.staff') }}<template v-if="cur.staff_only_note"> · {{ cur.staff_only_note }}</template></p>
            <p v-if="cur.dissolved_note" class="small warn-text">{{ cur.dissolved_note }}</p>
            <dl class="cyg-dl">
              <template v-if="cur.intro"><dt>{{ t('ad.grp.about') }}</dt><dd>{{ cur.intro }}</dd></template>
              <template v-if="cur.notice"><dt>{{ t('ad.grp.notice') }}</dt><dd>{{ cur.notice }}</dd></template>
              <template v-if="cur.welcome"><dt>{{ t('ad.grp.welcome') }}</dt><dd>{{ cur.welcome }}</dd></template>
            </dl>
            <label class="fld"><span class="small">{{ t('ad.grp.why') }}</span><input v-model="why" maxlength="300" data-testid="cyg-why" /></label>
            <div class="cyg-acts">
              <template v-if="cur.status !== 'dissolved'">
                <template v-if="!paused">
                  <button type="button" class="btn small" :disabled="busy" data-testid="cyg-pause7" @click="act('pause', 7)">{{ t('ad.grp.a.pause7') }}</button>
                  <button type="button" class="btn small" :disabled="busy" @click="act('pause', 30)">{{ t('ad.grp.a.pause30') }}</button>
                </template>
                <button v-else type="button" class="btn small" :disabled="busy" data-testid="cyg-unpause" @click="act('unpause')">{{ t('ad.grp.a.unpause') }}</button>
                <button v-if="!cur.platform_staff_only" type="button" class="btn small" :disabled="busy" data-testid="cyg-staff" @click="act('staff_only')">{{ t('ad.grp.a.staff_only') }}</button>
                <button v-else type="button" class="btn small" :disabled="busy" data-testid="cyg-open" @click="act('open_up')">{{ t('ad.grp.a.open_up') }}</button>
                <button type="button" class="btn small bad" :disabled="busy" data-testid="cyg-dissolve" @click="act('dissolve')">{{ t('ad.grp.a.dissolve') }}</button>
              </template>
              <button v-else type="button" class="btn small" :disabled="busy" data-testid="cyg-restore" @click="act('restore')">{{ t('ad.grp.a.restore') }}</button>
            </div>
          </div>
          <div class="card">
            <h3>{{ t('ad.grp.messages') }}</h3>
            <div class="cyg-msgs">
              <button v-if="cur.more" type="button" class="btn link small" @click="older">{{ t('ad.grp.more') }}</button>
              <GroupBubble v-for="m in msgs" :key="m.seq" :m="m" viewer="platform" :side="side" :brand="cur.brand" />
            </div>
          </div>
          <div class="card">
            <h3>{{ t('ad.grp.log') }}</h3>
            <div v-for="(l, i) in cur.log" :key="i" class="row between small cyg-log"><span>{{ logLine(l) }}</span><span class="muted">{{ fmtDateTime(l.at) }}</span></div>
          </div>
        </div>
      </div>
    </template>

    <template v-else-if="tab === 'rules'">
      <form v-if="rules" class="card cyg-rules" data-testid="cyg-rules" @submit.prevent="saveRules">
        <label v-for="k in ruleKeys" :key="k" class="fld"><span class="small">{{ t('ad.grp.r.' + k) }}</span><input v-model.number="rules[k]" type="number" min="0" :data-key="k" /></label>
        <button class="btn primary" data-testid="cyg-rules-save">{{ t('ad.grp.save') }}</button>
      </form>
      <form class="card cyg-rules" @submit.prevent="saveLimits">
        <h3>{{ t('ad.grp.store_limits') }}</h3>
        <div class="row" style="gap:8px"><label class="fld"><span class="small">{{ t('ad.grp.branch_id') }}</span><input v-model.number="lim.bid" type="number" min="1" data-testid="cyg-lim-bid" /></label>
          <button type="button" class="btn small" @click="loadLimits">{{ t('ad.grp.load') }}</button></div>
        <template v-if="lim.loaded">
          <label class="fld"><span class="small">{{ t('ad.grp.r.max_groups') }}</span><input v-model="lim.max_groups" type="number" min="1" :placeholder="t('ad.grp.blank_default')" /></label>
          <label class="fld"><span class="small">{{ t('ad.grp.r.max_members') }}</span><input v-model="lim.max_members" type="number" min="1" :placeholder="t('ad.grp.blank_default')" /></label>
          <label class="fld"><span class="small">{{ t('ad.grp.r.offers_day') }}</span><input v-model="lim.offers_day" type="number" min="0" max="20" :placeholder="t('ad.grp.blank_default')" data-testid="cyg-lim-offers" /></label>
          <button class="btn primary">{{ t('ad.grp.save') }}</button>
        </template>
      </form>
    </template>

    <GiftAlerts v-else-if="tab === 'alerts'" />
    <div v-else class="card" data-testid="cyg-countries">
      <p class="small muted">{{ t('ad.grp.countries_hint') }}</p>
      <table class="cyg-table">
        <thead><tr><th>{{ t('ad.grp.k_country') }}</th><th>{{ t('ad.grp.k_stores') }}</th><th>{{ t('ad.grp.k_groups') }}</th><th>{{ t('ad.grp.k_mode') }}</th><th>{{ t('ad.grp.k_local') }}</th></tr></thead>
        <tbody>
          <tr v-for="c in countries" :key="c.country_code" data-testid="cyg-country" :data-cc="c.country_code">
            <td>{{ c.name || c.country_code }} <small>{{ c.country_code }}</small></td><td>{{ c.stores }}</td><td>{{ c.groups }}</td>
            <td><select v-model="c.mode" @change="setCountry(c)"><option v-for="m in ['open', 'staff', 'closed']" :key="m" :value="m">{{ t('ad.grp.m.' + m) }}</option></select></td>
            <td><input v-model="c.local_only" type="checkbox" @change="setCountry(c)" /></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.cyg { display: grid; gap: 12px; }
.seg { display: inline-flex; justify-self: start; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; padding: 0; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); border-radius: 0; background: none; color: var(--ink); padding: 6px 14px; cursor: pointer; font: inherit; font-size: 13px; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.cyg-bar { display: flex; flex-wrap: wrap; gap: 8px; }
.cyg-bar input { flex: 1 1 220px; max-width: 360px; }
.cyg-bar input, .cyg-bar select { padding: 6px 8px; }
.cyg-bar select { width: auto; max-width: 100%; }
.cyg-cols { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); align-items: start; }
.cyg-list { padding: 0; overflow-x: auto; }
.none { padding: 24px; text-align: center; }
.cyg-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyg-table th, .cyg-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyg-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyg-table tbody tr { cursor: pointer; } .cyg-table tbody tr:hover, .cyg-table tr.on { background: #fff4ef; }
.cyg-table td small { display: block; color: var(--muted); }
.cyg-table td.hot { color: #b42318; font-weight: 600; }
.cyg-detail { display: grid; gap: 12px; min-width: 0; }
h3 { margin: 0 0 8px; font-size: 15px; }
.cyg-dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 8px 0; font-size: 13.5px; }
.cyg-dl dt { color: var(--muted); } .cyg-dl dd { margin: 0; white-space: pre-wrap; }
.fld { display: grid; gap: 4px; }
.fld input { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
.cyg-acts { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
.cyg-acts .bad { color: #b42318; border-color: #f0c4bd; }
.warn-text { color: #a15c07; margin: 4px 0; }
.cyg-msgs { display: flex; flex-direction: column; gap: 10px; background: #f6f1ea; border-radius: 10px; padding: 12px; max-height: 60vh; overflow-y: auto; }
.cyg-log { padding: 5px 0; border-bottom: 1px solid var(--line); gap: 10px; }
.cyg-rules { display: grid; gap: 10px; max-width: 520px; }
@media (min-width: 1100px) { .cyg-cols { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
</style>
