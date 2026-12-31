<script setup lang="ts">
// "自建群" under the community (docs/USER_GROUP_DESIGN.md §10, ZQ26–ZQ28):
// the groups customers made, those reported most first, with four numbers
// over the list; one group's page with who keeps it, what was reported of
// it (the messages themselves: their reporters handed them over), its
// record, and what the platform does to it; the numbers; and each country's
// switch. The platform does not read these groups: what is around a
// reported message opens only with a reason, which the server keeps.
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../../api'
import { has, intlTag, t } from '../../../i18n'
// the reasons' names are the feed's (fd.r.*), in posts.ts
import '../../../posts'
import { latest } from '../../../retry'
import { fmtDate, fmtDateTime } from '../util'
import './community'
import {
  adminOwnAct, adminOwnContext, adminOwnGroup, adminOwnGroups, OWN_RULE_KEYS, ownCountries, ownRules, saveOwnRules, setOwnCountry,
  type AdminOwnGroup, type AdminOwnReport, type AdminOwnStats, type AdminOwnView, type OwnAct, type OwnAround, type OwnCountryRow, type OwnLogLine, type OwnRules,
} from './ownGroupsAdmin'

const route = useRoute(), router = useRouter()
type Tab = 'list' | 'rules' | 'countries'
const tabOf = (q: unknown): Tab => (['rules', 'countries'] as Tab[]).includes(q as Tab) ? q as Tab : 'list'
const tab = ref<Tab>(tabOf(route.query.tab))
watch(tab, v => void router.replace({ query: { ...route.query, tab: v === 'list' ? undefined : v } }))
watch(() => route.query.tab, q => { if (tab.value !== tabOf(q)) tab.value = tabOf(q) })
const error = ref(''), note = ref('')
const say = (e: unknown) => e instanceof ApiError ? e.message : String(e)

// ---- the list and its numbers ----
const f = reactive({ q: '', state: '', pick: '' })
const list = ref<AdminOwnGroup[]>([]), stats = ref<AdminOwnStats | null>(null)
const turn = latest()
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = await adminOwnGroups(f)
    if (mine()) { list.value = r.groups; stats.value = r.stats }
  } catch (e) { if (mine()) error.value = say(e) }
}
let typing = 0
onUnmounted(() => clearTimeout(typing))
watch(() => [f.state, f.pick], () => void load())
watch(() => f.q, () => { clearTimeout(typing); typing = window.setTimeout(() => void load(), 300) })
onMounted(load)
const STATS = ['new_today', 'active', 'reports', 'no_join'] as const

// ---- one group ----
const openId = computed(() => Number(route.query.id) || 0)
const cur = ref<AdminOwnView | null>(null)
// what is around a reported message, under the report it was opened from
// (several people report one message); declared here: read() runs at setup
const around = ref<{ report: number; list: OwnAround[] } | null>(null)
async function read() {
  const id = openId.value
  cur.value = null; around.value = null; error.value = ''
  if (!id) return
  try {
    const v = await adminOwnGroup(id)
    if (openId.value !== id) return
    cur.value = v
    // from the queue's case of a message: what is around it, asked for at once
    const seq = Number(route.query.seq) || 0
    const first = seq ? v.report_list.find(r => r.seq === seq) : undefined
    if (first) void openAround(first)
  } catch (e) { if (openId.value === id) error.value = say(e) }
}
// a country no store is in has no name from the server: the browser's own
const regions = (() => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }) } catch { return null } })()
const countryName = (c: OwnCountryRow) => { try { return c.name || regions?.of(c.country_code) || c.country_code } catch { return c.name || c.country_code } }
const reasonName = (r: string) => has('fd.r.' + r) ? t('fd.r.' + r) : has('cy.rr.' + r) ? t('cy.rr.' + r) : r
const show = (id: number) => router.replace({ query: { ...route.query, id: String(id), seq: undefined } })
// why it closed or stopped; one the page has no words for yet closed by itself
const howName = (how: string) => t(has('ad.ug.how.' + how) ? 'ad.ug.how.' + how : 'ad.ug.how.auto')
const stateLine = (g: AdminOwnGroup) => [g.how ? howName(g.how) : '', g.note ?? ''].filter(Boolean).join(' · ')
const settings = computed(() => {
  const g = cur.value
  if (!g) return ''
  return [t(g.speak === 'admins' ? 'ad.ug.set.admins_speak' : 'ad.ug.set.all_speak'), g.slow_secs ? t('ad.ug.set.slow', { n: g.slow_secs }) : '',
    g.join_approval ? t('ad.ug.set.approval') : '', g.invite_by_members ? '' : t('ad.ug.set.no_invite')].filter(Boolean).join(' · ')
})
const blockLine = computed(() => {
  const b = cur.value?.owner_block
  if (!b) return ''
  const head = !b.blocked ? t('ad.ug.block.ok') : b.until ? t('ad.ug.block.until', { d: fmtDate(b.until) }) : t('ad.ug.block.forever')
  return [head, b.closed ? t('ad.ug.block.closed', { n: b.closed }) : '', b.manual && b.note ? t('ad.ug.block.manual', { note: b.note }) : ''].filter(Boolean).join(' · ')
})

// ---- what the platform does ----
const why = ref(''), rule = ref(0), busy = ref(false)
watch(openId, () => { why.value = ''; rule.value = 0; void read() }, { immediate: true })
const NO_WHY = ['joins_on', 'resume', 'restore', 'unblock_owner']
async function act(a: OwnAct, confirmText = '') {
  const g = cur.value
  if (!g || busy.value) return
  note.value = ''; error.value = ''
  if (!NO_WHY.includes(a.action) && !why.value.trim()) { error.value = t('ad.ug.need_why'); return }
  if (a.action === 'dissolve' && !rule.value) { error.value = t('ad.ug.need_rule'); return }
  if (confirmText && !window.confirm(confirmText)) return
  busy.value = true
  try {
    await adminOwnAct(g.id, { ...a, note: why.value.trim(), rule: a.action === 'dissolve' ? rule.value : undefined })
    why.value = ''; rule.value = 0; note.value = t('ad.ug.done')
    await Promise.all([read(), load()])
  } catch (e) { error.value = say(e) } finally { busy.value = false }
}
const dissolve = () => act({ action: 'dissolve' }, t('ad.ug.dissolve_confirm', { name: cur.value?.name ?? '' }))
const removeWriter = (r: AdminOwnReport) => act({ action: 'remove_member', handle: r.who_handle }, t('ad.ug.remove_confirm', { name: r.who ?? '' }))

// ---- what is around a reported message: asked with a reason (the server keeps it) ----
async function openAround(of: AdminOwnReport) {
  const g = cur.value
  if (!g || !of.seq) return
  error.value = ''
  try {
    const r = await adminOwnContext(g.id, of.seq)
    if (cur.value?.id === g.id) around.value = { report: of.id, list: r.messages }
  } catch (e) { if (!(e instanceof ApiError && e.code === 'VIEW_REASON')) error.value = say(e) }
}
function logLine(l: OwnLogLine): string {
  const key = 'ad.ug.log.' + l.action, s = t(key, { who: l.customer || '—', by: l.platform ? t('ad.ug.platform') : l.by || '—' })
  const how = (l.action === 'joins_off' || l.action === 'dissolve') && typeof l.detail?.how === 'string' ? ` · ${howName(l.detail.how)}` : ''
  const noteOf = typeof l.detail?.note === 'string' && l.detail.note ? ` · ${l.detail.note}` : ''
  return (s === key ? l.action : s) + how + noteOf
}

// ---- the numbers, and each country's switch ----
// both before the watch: it reads them at setup, on the tab the address names
const rules = ref<OwnRules | null>(null)
const countries = ref<OwnCountryRow[]>([])
watch(tab, async v => {
  error.value = ''; note.value = ''
  if (v === 'rules' && !rules.value) rules.value = await ownRules().catch(e => { error.value = say(e); return null })
  if (v === 'countries' && !countries.value.length) countries.value = (await ownCountries().catch(e => { error.value = say(e); return { countries: [] } })).countries
}, { immediate: true })
async function saveRules() {
  if (!rules.value) return
  note.value = ''; error.value = ''
  try { rules.value = await saveOwnRules(rules.value); note.value = t('ad.ug.saved') } catch (e) { error.value = say(e) }
}

// a switch that was not kept goes back to what is
async function setCountry(c: OwnCountryRow, e: Event) {
  const el = e.target as HTMLSelectElement, own_mode = el.value as OwnCountryRow['own_mode']
  note.value = ''; error.value = ''
  try { await setOwnCountry({ ...c, own_mode }); c.own_mode = own_mode; note.value = t('ad.ug.saved') } catch (e) { error.value = say(e) } finally { el.value = c.own_mode }
}
</script>

<template>
  <div class="page cyo" data-testid="community-own-groups">
    <p class="muted small" style="margin:0">{{ t('ad.ug.intro') }}</p>
    <div class="seg">
      <button type="button" :class="{ on: tab === 'list' }" data-testid="cyo-t-list" @click="tab = 'list'">{{ t('ad.ug.t_list') }}</button>
      <button type="button" :class="{ on: tab === 'rules' }" data-testid="cyo-t-rules" @click="tab = 'rules'">{{ t('ad.ug.t_rules') }}</button>
      <button type="button" :class="{ on: tab === 'countries' }" data-testid="cyo-t-countries" @click="tab = 'countries'">{{ t('ad.ug.t_countries') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="cyo-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyo-note" @click="note = ''">{{ note }}</div>

    <template v-if="tab === 'list'">
      <div v-if="stats" class="cyo-stats" data-testid="cyo-stats">
        <div v-for="k in STATS" :key="k" class="card" :data-key="k"><b>{{ stats[k] }}</b><small>{{ t('ad.ug.s.' + k) }}</small></div>
      </div>
      <div class="cyo-bar">
        <input v-model="f.q" type="search" maxlength="40" :placeholder="t('ad.ug.q')" data-testid="cyo-q" />
        <select v-model="f.state" data-testid="cyo-state"><option v-for="s in ['', 'active', 'nojoin', 'paused', 'dissolved']" :key="s" :value="s">{{ t('ad.ug.st.' + s) }}</option></select>
        <select v-model="f.pick" data-testid="cyo-pick"><option v-for="s in ['', 'reported', 'new', 'growing']" :key="s" :value="s">{{ t('ad.ug.pick.' + s) }}</option></select>
      </div>
      <div class="cyo-cols">
        <div class="card cyo-list">
          <div v-if="!list.length" class="muted small none">{{ t('ad.ug.none') }}</div>
          <table v-else class="cyo-table">
            <thead><tr><th>{{ t('ad.ug.c_name') }}</th><th>{{ t('ad.ug.c_members') }}</th><th>{{ t('ad.ug.c_joined') }}</th><th>{{ t('ad.ug.c_reports') }}</th><th>{{ t('ad.ug.c_cases') }}</th><th>{{ t('ad.ug.c_state') }}</th></tr></thead>
            <tbody>
              <tr v-for="g in list" :key="g.id" :class="{ on: openId === g.id }" data-testid="cyo-row" :data-id="g.id" :data-state="g.state" @click="show(g.id)">
                <td><b>{{ g.name }}</b><small>{{ g.owner }} · {{ g.country }} · {{ fmtDate(g.created_at) }}</small></td>
                <td>{{ g.members }}</td><td>{{ g.joined }}</td>
                <td :class="{ hot: g.reports > 0 }">{{ g.reports }}</td><td :class="{ hot: g.cases > 0 }">{{ g.cases }}</td>
                <td><span class="tag" :class="{ warn: g.state === 'nojoin' || g.state === 'paused', bad: g.state === 'dissolved' }">{{ t('ad.ug.st.' + g.state) }}</span></td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="!cur" class="card muted small none">{{ t('ad.ug.pick_one') }}</div>
        <div v-else class="cyo-detail" data-testid="cyo-detail" :data-id="cur.id" :data-state="cur.state">
          <div class="card">
            <div class="row between"><h3>{{ cur.name }}</h3><span class="tag" :class="{ warn: cur.state === 'nojoin' || cur.state === 'paused', bad: cur.state === 'dissolved' }" data-testid="cyo-state-tag">{{ t('ad.ug.st.' + cur.state) }}</span></div>
            <p class="small muted">{{ t('ad.ug.owner_line', { name: cur.owner, id: cur.owner_id, country: cur.country, n: cur.members, d: fmtDate(cur.created_at) }) }} · {{ t('ad.ug.week', { joined: cur.joined, left: cur.left }) }}</p>
            <p v-if="stateLine(cur)" class="small warn-text" data-testid="cyo-how">{{ stateLine(cur) }}</p>
            <dl class="cyo-dl">
              <template v-if="cur.intro"><dt>{{ t('ad.ug.about') }}</dt><dd>{{ cur.intro }}</dd></template>
              <template v-if="cur.notice"><dt>{{ t('ad.ug.notice') }}</dt><dd>{{ cur.notice }}</dd></template>
              <dt>{{ t('ad.ug.set') }}</dt><dd>{{ settings }}</dd>
              <dt>{{ t('ad.ug.keepers') }}</dt>
              <dd><span v-for="k in cur.keepers" :key="k.customer_id" class="cyo-keeper">{{ t('ad.ug.role.' + k.role) }} {{ k.name }}
                <router-link class="small" :to="{ path: '/admin/community/people', query: { id: k.customer_id } }">{{ t('ad.ug.cust', { id: k.customer_id }) }}</router-link></span></dd>
            </dl>
            <p class="small" :class="{ 'warn-text': cur.owner_block.blocked }" data-testid="cyo-block">{{ blockLine }}</p>
            <label class="fld"><span class="small">{{ t('ad.ug.why') }}</span><input v-model="why" maxlength="300" data-testid="cyo-why" /></label>
            <div class="cyo-acts">
              <template v-if="cur.state !== 'dissolved'">
                <button v-if="cur.state === 'active'" type="button" class="btn small" :disabled="busy" data-testid="cyo-joins-off" @click="act({ action: 'joins_off' })">{{ t('ad.ug.a.joins_off') }}</button>
                <button v-if="cur.state === 'nojoin'" type="button" class="btn small" :disabled="busy" data-testid="cyo-joins-on" @click="act({ action: 'joins_on' })">{{ t('ad.ug.a.joins_on') }}</button>
                <button v-if="cur.state !== 'paused'" type="button" class="btn small" :disabled="busy" data-testid="cyo-pause" @click="act({ action: 'pause' })">{{ t('ad.ug.a.pause') }}</button>
                <button v-else type="button" class="btn small" :disabled="busy" data-testid="cyo-resume" @click="act({ action: 'resume' })">{{ t('ad.ug.a.resume') }}</button>
                <select v-model.number="rule" class="cyo-rule" :aria-label="t('ad.ug.rule')" data-testid="cyo-rule">
                  <option :value="0">{{ t('ad.ug.rule') }}</option><option v-for="n in 6" :key="n" :value="n">{{ t('cy.rule.' + n) }}</option></select>
                <button type="button" class="btn small bad" :disabled="busy" data-testid="cyo-dissolve" @click="dissolve">{{ t('ad.ug.a.dissolve') }}</button>
              </template>
              <button v-else-if="cur.how === 'platform'" type="button" class="btn small" :disabled="busy" data-testid="cyo-restore" @click="act({ action: 'restore' })">{{ t('ad.ug.a.restore') }}</button>
              <template v-if="cur.owner_id">
                <button v-if="cur.owner_block.manual" type="button" class="btn small" :disabled="busy" data-testid="cyo-unblock" @click="act({ action: 'unblock_owner' })">{{ t('ad.ug.a.unblock') }}</button>
                <template v-else>
                  <button type="button" class="btn small" :disabled="busy" data-testid="cyo-block30" @click="act({ action: 'block_owner', days: 30 })">{{ t('ad.ug.a.block30') }}</button>
                  <button type="button" class="btn small bad" :disabled="busy" data-testid="cyo-block-forever" @click="act({ action: 'block_owner', days: -1 })">{{ t('ad.ug.a.block_forever') }}</button>
                </template>
              </template>
            </div>
            <p class="small muted">{{ t('ad.ug.pause_h') }}</p>
          </div>

          <div class="card" data-testid="cyo-reports">
            <h3>{{ t('ad.ug.reports') }}</h3>
            <div v-if="!cur.report_list.length" class="muted small">{{ t('ad.ug.no_reports') }}</div>
            <div v-for="r in cur.report_list" :key="r.id" class="cyo-report" data-testid="cyo-report" :data-kind="r.kind" :data-seq="r.seq || null">
              <div class="row between small"><b>{{ r.kind === 'group' ? t('ad.ug.r_group') : t('ad.ug.r_msg', { who: r.who || '—' }) }} · {{ reasonName(r.reason) }}</b>
                <span class="muted">{{ t('ad.ug.r_by', { by: r.by, t: fmtDateTime(r.at) }) }}</span></div>
              <p v-if="r.note" class="small cyo-note">{{ r.note }}</p>
              <template v-if="r.kind === 'gmsg'">
                <div v-if="r.body || r.image || r.msg_kind === 'voice'" class="cyo-msg" data-testid="cyo-msg">
                  <a v-if="r.image" :href="r.image" target="_blank" rel="noopener"><img v-small.asis :src="r.image" alt="" loading="lazy" /></a>
                  <!-- a voice message someone reported: this one the platform may play -->
                  <audio v-if="r.voice" :src="r.voice" controls preload="none" data-testid="cyo-voice"></audio>
                  <span v-else-if="r.msg_kind === 'voice'">{{ t('ad.ug.voice_gone') }}</span>
                  <span v-if="r.body">{{ r.body }}</span>
                  <i v-if="r.status && r.status !== 'published'" class="tag warn">{{ t('ad.ug.msg_status.' + r.status) }}</i>
                </div>
                <div v-else class="small muted">{{ t('ad.ug.msg_gone') }}</div>
              </template>
              <div class="cyo-racts">
                <span v-if="r.case_id" class="tag" :class="{ warn: r.case_status === 'open' }">{{ t(r.case_status === 'open' ? 'ad.ug.case.open' : 'ad.ug.case.closed') }}</span>
                <router-link v-if="r.case_id && r.case_status === 'open'" class="btn link small" :to="{ path: '/admin/community', query: { case: r.case_id } }" data-testid="cyo-case">{{ t('ad.ug.to_case') }} ›</router-link>
                <button v-if="r.seq" type="button" class="btn link small" data-testid="cyo-around" @click="openAround(r)">{{ t('ad.ug.around') }}</button>
                <button v-if="r.who_handle && cur.state !== 'dissolved'" type="button" class="btn link small bad" :disabled="busy" data-testid="cyo-remove" @click="removeWriter(r)">{{ t('ad.ug.a.remove_member') }}</button>
              </div>
              <div v-if="around && around.report === r.id" class="cyo-around" data-testid="cyo-around-list">
                <div class="row between small"><span class="muted">{{ t('ad.ug.around_h') }}</span><button type="button" class="btn link small" @click="around = null">{{ t('ad.ug.around_close') }}</button></div>
                <div v-for="a in around.list" :key="a.seq" class="ar" :class="{ this: a.this, gone: a.status !== 'published' }" :data-this="a.this || null">
                  <b>{{ a.who }}</b><span>{{ a.body }}</span><small class="muted">{{ fmtDateTime(a.at) }}</small></div>
              </div>
            </div>
          </div>

          <div v-if="cur.actions.length" class="card" data-testid="cyo-past">
            <h3>{{ t('ad.ug.past') }}</h3>
            <div v-for="p in cur.actions" :key="p.id" class="row between small cyo-log">
              <span>{{ t('ad.ug.past_line', { kind: t('cy.a.' + p.kind), rule: p.rule }) }}<template v-if="p.note"> · {{ p.note }}</template>
                <template v-if="p.appeal && p.appeal !== 'none'"> · {{ t('ad.ug.appeal.' + p.appeal) }}</template></span>
              <span class="muted">{{ p.by }} {{ fmtDateTime(p.at) }}</span></div>
          </div>
          <div class="card" data-testid="cyo-log">
            <h3>{{ t('ad.ug.log') }}</h3>
            <div v-for="(l, i) in cur.log" :key="i" class="row between small cyo-log" :data-action="l.action"><span>{{ logLine(l) }}</span><span class="muted">{{ fmtDateTime(l.at) }}</span></div>
          </div>
        </div>
      </div>
    </template>

    <form v-else-if="tab === 'rules'" class="card cyo-rules" data-testid="cyo-rules" @submit.prevent="saveRules">
      <template v-if="rules">
        <label v-for="k in OWN_RULE_KEYS" :key="k" class="fld"><span class="small">{{ t('ad.ug.r.' + k) }}</span><input v-model.number="rules[k]" type="number" min="0" :data-key="k" /></label>
        <button class="btn primary" data-testid="cyo-rules-save">{{ t('ad.ug.save') }}</button>
      </template>
    </form>

    <div v-else class="card" data-testid="cyo-countries">
      <p class="small muted">{{ t('ad.ug.countries_h') }}</p>
      <table class="cyo-table">
        <thead><tr><th>{{ t('ad.ug.k_country') }}</th><th>{{ t('ad.ug.k_groups') }}</th><th>{{ t('ad.ug.k_mode') }}</th></tr></thead>
        <tbody>
          <tr v-for="c in countries" :key="c.country_code" data-testid="cyo-country" :data-cc="c.country_code">
            <td>{{ countryName(c) }} <small>{{ c.country_code }}</small></td><td>{{ c.groups }}</td>
            <td><select :value="c.own_mode" data-testid="cyo-mode" @change="setCountry(c, $event)"><option v-for="m in ['open', 'join_only', 'closed']" :key="m" :value="m">{{ t('ad.ug.m.' + m) }}</option></select></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.cyo { display: grid; gap: 12px; }
.seg { display: inline-flex; justify-self: start; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; padding: 0; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); border-radius: 0; background: none; color: var(--ink); padding: 6px 14px; cursor: pointer; font: inherit; font-size: 13px; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.cyo-stats { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; }
.cyo-stats .card { display: grid; gap: 2px; padding: 12px 14px; }
.cyo-stats b { font-size: 22px; } .cyo-stats small { color: var(--muted); }
.cyo-bar { display: flex; flex-wrap: wrap; gap: 8px; }
.cyo-bar input { flex: 1 1 220px; max-width: 360px; }
.cyo-bar input, .cyo-bar select { padding: 6px 8px; }
.cyo-bar select { width: auto; max-width: 100%; }
.cyo-cols { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); align-items: start; }
.cyo-list { padding: 0; overflow-x: auto; }
.none { padding: 24px; text-align: center; }
.cyo-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyo-table th, .cyo-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyo-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyo-list tbody tr { cursor: pointer; } .cyo-list tbody tr:hover, .cyo-list tr.on { background: #fff4ef; }
.cyo-table td small { display: block; color: var(--muted); }
.cyo-table td.hot { color: #b42318; font-weight: 600; }
.cyo-detail { display: grid; gap: 12px; min-width: 0; }
h3 { margin: 0 0 8px; font-size: 15px; overflow-wrap: anywhere; }
.cyo-dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 8px 0; font-size: 13.5px; }
.cyo-dl dt { color: var(--muted); } .cyo-dl dd { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.cyo-keeper { display: inline-block; margin-inline-end: 12px; }
.fld { display: grid; gap: 4px; }
.fld input { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
.cyo-acts { display: flex; flex-wrap: wrap; gap: 6px; margin: 8px 0; align-items: center; }
.cyo-acts .bad, .cyo-racts .bad { color: #b42318; border-color: #f0c4bd; }
.cyo-rule { width: auto; max-width: 240px; padding: 5px 6px; font-size: 13px; }
.warn-text { color: #a15c07; margin: 4px 0; }
.cyo-report { padding: 10px 0; border-bottom: 1px solid var(--line); display: grid; gap: 6px; }
.cyo-report:last-child { border-bottom: 0; }
.cyo-note { margin: 0; color: var(--muted); overflow-wrap: anywhere; }
.cyo-msg { background: #f6f1ea; border-radius: 10px; padding: 8px 10px; display: flex; flex-wrap: wrap; gap: 8px; align-items: flex-start; font-size: 14px; overflow-wrap: anywhere; white-space: pre-wrap; }
.cyo-msg img { max-width: 180px; max-height: 180px; border-radius: 8px; display: block; }
.cyo-racts { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; }
.cyo-around { display: grid; gap: 4px; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
.cyo-around .ar { display: grid; grid-template-columns: minmax(60px, 120px) 1fr auto; gap: 8px; font-size: 13px; padding: 2px 4px; border-radius: 4px; overflow-wrap: anywhere; }
.cyo-around .ar.this { background: #fff0e8; } .cyo-around .ar.gone span { text-decoration: line-through; color: var(--muted); }
.cyo-log { padding: 5px 0; border-bottom: 1px solid var(--line); gap: 10px; }
.cyo-rules { display: grid; gap: 10px; max-width: 560px; }
@media (min-width: 1100px) { .cyo-cols { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
</style>
